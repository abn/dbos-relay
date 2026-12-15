package auth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	stdhash "hash"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"
)

var (
	ErrKeySetUnavailable = errors.New("OIDC key set unavailable (failed closed)")
	ErrInvalidToken      = errors.New("invalid or malformed token")
	ErrTokenExpired      = errors.New("token is expired")
	ErrTokenNotYetValid  = errors.New("token is not yet valid")
	ErrIssuerMismatch    = errors.New("token issuer does not match configured issuer")
	ErrAudienceMismatch  = errors.New("token audience does not match configured audience")
	ErrUnknownKey        = errors.New("signing key not found in key set")
)

// Audience handles unmarshaling single strings or string arrays in JWT claims.
type Audience []string

func (a *Audience) UnmarshalJSON(data []byte) error {
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		*a = []string{single}
		return nil
	}
	var list []string
	if err := json.Unmarshal(data, &list); err != nil {
		return err
	}
	*a = list
	return nil
}

// Contains reports whether the audience list contains the target audience.
func (a Audience) Contains(target string) bool {
	for _, aud := range a {
		if aud == target {
			return true
		}
	}
	return false
}

// Claims represents the standard OIDC claims extracted from a validated JWT.
type Claims struct {
	Subject           string   `json:"sub"`
	Email             string   `json:"email"`
	EmailVerified     *bool    `json:"email_verified,omitempty"`
	PreferredUsername string   `json:"preferred_username"`
	Name              string   `json:"name"`
	Issuer            string   `json:"iss"`
	Audience          Audience `json:"aud"`
	Nonce             string   `json:"nonce,omitempty"`
	ExpiresAt         int64    `json:"exp"`
	NotBefore         int64    `json:"nbf"`
}

// Validator validates raw JWT tokens against an identity provider.
type Validator interface {
	Validate(ctx context.Context, rawToken string) (*Claims, error)
}

type verificationKey struct {
	pub crypto.PublicKey
	alg string
}

// OIDCValidator validates JWT tokens against an OIDC provider with cached JWKS.
type OIDCValidator struct {
	issuer     string
	audience   string
	httpClient *http.Client

	mu                    sync.RWMutex
	jwksURI               string
	authorizationEndpoint string
	tokenEndpoint         string
	endSessionEndpoint    string
	keys                  map[string]*verificationKey
	fetchedAt             time.Time
	lastAttemptAt         time.Time
	cacheTTL              time.Duration
	negCache              map[string]time.Time

	fetchMu sync.Mutex
}

type discoveryEndpoints struct {
	authorizationEndpoint string
	tokenEndpoint         string
	endSessionEndpoint    string
}

// NewOIDCValidator constructs a new OIDCValidator.
func NewOIDCValidator(issuer, audience string, hc *http.Client) *OIDCValidator {
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	return &OIDCValidator{
		issuer:     issuer,
		audience:   audience,
		httpClient: hc,
		keys:       make(map[string]*verificationKey),
		negCache:   make(map[string]time.Time),
		cacheTTL:   10 * time.Minute,
	}
}

// Init fetches the JWKS immediately, returning an error if it fails.
func (v *OIDCValidator) Init(ctx context.Context) error {
	v.fetchMu.Lock()
	defer v.fetchMu.Unlock()

	jwksURI, newKeys, endpoints, err := v.fetchJWKS(ctx, "")
	if err != nil {
		return err
	}

	v.mu.Lock()
	v.jwksURI = jwksURI
	v.keys = newKeys
	v.fetchedAt = time.Now()
	v.lastAttemptAt = time.Now()
	if endpoints != nil {
		v.authorizationEndpoint = endpoints.authorizationEndpoint
		v.tokenEndpoint = endpoints.tokenEndpoint
		v.endSessionEndpoint = endpoints.endSessionEndpoint
	}
	v.mu.Unlock()
	return nil
}

// Issuer returns the configured issuer URL.
func (v *OIDCValidator) Issuer() string {
	if v == nil {
		return ""
	}
	return v.issuer
}

// AuthorizationEndpoint returns the discovery document's authorization
// endpoint, or an empty string before discovery succeeds.
func (v *OIDCValidator) AuthorizationEndpoint() string {
	if v == nil {
		return ""
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.authorizationEndpoint
}

// TokenEndpoint returns the discovery document's token endpoint, or an empty
// string before discovery succeeds.
func (v *OIDCValidator) TokenEndpoint() string {
	if v == nil {
		return ""
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.tokenEndpoint
}

// EndSessionEndpoint returns the discovery document's end-session endpoint, or
// an empty string when the provider does not advertise one.
func (v *OIDCValidator) EndSessionEndpoint() string {
	if v == nil {
		return ""
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.endSessionEndpoint
}

// SetCacheTTL adjusts the key cache expiration time (useful in tests).
func (v *OIDCValidator) SetCacheTTL(ttl time.Duration) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.cacheTTL = ttl
}

// Validate parses, verifies, and extracts claims from a raw JWT string.
func (v *OIDCValidator) Validate(ctx context.Context, rawToken string) (*Claims, error) {
	parts := strings.Split(rawToken, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("%w: expected 3 dot-separated parts", ErrInvalidToken)
	}

	headerJSON, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, fmt.Errorf("%w: decoding header: %w", ErrInvalidToken, err)
	}

	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(headerJSON, &header); err != nil {
		return nil, fmt.Errorf("%w: unmarshaling header: %w", ErrInvalidToken, err)
	}

	if header.Alg == "" || strings.ToLower(header.Alg) == "none" {
		return nil, fmt.Errorf("%w: 'none' algorithm is not allowed", ErrInvalidToken)
	}

	key, err := v.getKey(ctx, header.Kid)
	if err != nil {
		return nil, err
	}

	// Verify signature
	signedContent := []byte(parts[0] + "." + parts[1])
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return nil, fmt.Errorf("%w: decoding signature: %w", ErrInvalidToken, err)
	}

	if err := verifySignature(key, header.Alg, signedContent, sig); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}

	// Unmarshal claims
	payloadJSON, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("%w: decoding payload: %w", ErrInvalidToken, err)
	}

	var claims Claims
	if err := json.Unmarshal(payloadJSON, &claims); err != nil {
		return nil, fmt.Errorf("%w: unmarshaling payload: %w", ErrInvalidToken, err)
	}

	// Validate claims
	if strings.TrimSpace(claims.Subject) == "" {
		return nil, fmt.Errorf("%w: subject is required", ErrInvalidToken)
	}

	if claims.Issuer != v.issuer {
		return nil, fmt.Errorf("%w: got %q, want %q", ErrIssuerMismatch, claims.Issuer, v.issuer)
	}

	if v.audience == "" || !claims.Audience.Contains(v.audience) {
		return nil, fmt.Errorf("%w: audience %q not found in %+v", ErrAudienceMismatch, v.audience, claims.Audience)
	}

	now := time.Now().Unix()
	const leeway = 60 // 60 seconds leeway for clock skew
	if claims.ExpiresAt > 0 && now > claims.ExpiresAt+leeway {
		return nil, ErrTokenExpired
	}

	if claims.NotBefore > 0 && now+leeway < claims.NotBefore {
		return nil, ErrTokenNotYetValid
	}

	return &claims, nil
}

func verifySignature(key *verificationKey, alg string, content, sig []byte) error {
	if key == nil || key.pub == nil {
		return errors.New("missing verification key")
	}
	if key.alg != "" && key.alg != alg {
		return fmt.Errorf("algorithm %q does not match key alg %q", alg, key.alg)
	}

	h, ch, err := hashForAlgorithm(alg)
	if err != nil {
		return err
	}
	h.Write(content)
	digest := h.Sum(nil)

	switch pub := key.pub.(type) {
	case *rsa.PublicKey:
		switch alg {
		case "RS256", "RS384", "RS512":
			return rsa.VerifyPKCS1v15(pub, ch, digest, sig)
		case "PS256", "PS384", "PS512":
			return rsa.VerifyPSS(pub, ch, digest, sig, &rsa.PSSOptions{
				SaltLength: rsa.PSSSaltLengthEqualsHash,
				Hash:       ch,
			})
		default:
			return fmt.Errorf("algorithm %q is not compatible with RSA key", alg)
		}
	case *ecdsa.PublicKey:
		switch alg {
		case "ES256", "ES384", "ES512":
		default:
			return fmt.Errorf("algorithm %q is not compatible with EC key", alg)
		}
		curveName, err := ecCurveForAlgorithm(alg)
		if err != nil {
			return err
		}
		if pub.Curve == nil || pub.X == nil || pub.Y == nil {
			return errors.New("invalid EC public key")
		}
		if pub.Curve.Params().Name != curveName {
			return fmt.Errorf("EC curve %q does not match algorithm %q", pub.Curve.Params().Name, alg)
		}
		size := (pub.Curve.Params().BitSize + 7) / 8
		if len(sig) != 2*size {
			return fmt.Errorf("invalid ECDSA signature length %d, want %d", len(sig), 2*size)
		}
		r := new(big.Int).SetBytes(sig[:size])
		s := new(big.Int).SetBytes(sig[size:])
		if !ecdsa.Verify(pub, digest, r, s) {
			return errors.New("ECDSA signature verification failed")
		}
		return nil
	default:
		return fmt.Errorf("unsupported key type %T", key.pub)
	}
}

func hashForAlgorithm(alg string) (stdhash.Hash, crypto.Hash, error) {
	switch alg {
	case "RS256", "PS256", "ES256":
		return sha256.New(), crypto.SHA256, nil
	case "RS384", "PS384", "ES384":
		return sha512.New384(), crypto.SHA384, nil
	case "RS512", "PS512", "ES512":
		return sha512.New(), crypto.SHA512, nil
	default:
		return nil, 0, fmt.Errorf("unsupported algorithm %q", alg)
	}
}

func ecCurveForAlgorithm(alg string) (string, error) {
	switch alg {
	case "ES256":
		return "P-256", nil
	case "ES384":
		return "P-384", nil
	case "ES512":
		return "P-521", nil
	default:
		return "", fmt.Errorf("algorithm %q is not an ECDSA algorithm", alg)
	}
}

func (v *OIDCValidator) getKey(ctx context.Context, kid string) (*verificationKey, error) {
	const negTTL = 30 * time.Second

	// 1. Fast path under read lock
	v.mu.RLock()
	key, exists := v.keys[kid]
	fresh := time.Since(v.fetchedAt) < v.cacheTTL
	negTime, isNeg := v.negCache[kid]
	negFresh := isNeg && time.Since(negTime) < negTTL
	v.mu.RUnlock()

	if exists && fresh && key != nil {
		return key, nil
	}
	if negFresh {
		return nil, fmt.Errorf("%w: kid %q (negative cache)", ErrUnknownKey, kid)
	}

	// 2. Fetch lock ensures at most one network fetch at a time without blocking readers
	v.fetchMu.Lock()
	defer v.fetchMu.Unlock()

	// Double check under read lock
	v.mu.RLock()
	if key, exists := v.keys[kid]; exists && time.Since(v.fetchedAt) < v.cacheTTL && key != nil {
		v.mu.RUnlock()
		return key, nil
	}
	if negTime, isNeg := v.negCache[kid]; isNeg && time.Since(negTime) < negTTL {
		v.mu.RUnlock()
		return nil, fmt.Errorf("%w: kid %q (negative cache)", ErrUnknownKey, kid)
	}
	if time.Since(v.lastAttemptAt) < 5*time.Second {
		v.mu.RUnlock()
		return nil, fmt.Errorf("%w: kid %q (throttled)", ErrUnknownKey, kid)
	}
	cachedJwksURI := v.jwksURI
	v.mu.RUnlock()

	// 3. HTTP fetch outside v.mu
	fetchCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	newJwksURI, newKeys, endpoints, err := v.fetchJWKS(fetchCtx, cachedJwksURI)

	// 4. Update state under write lock
	v.mu.Lock()
	v.lastAttemptAt = time.Now()
	if err == nil {
		v.jwksURI = newJwksURI
		v.keys = newKeys
		v.fetchedAt = time.Now()
		v.negCache = make(map[string]time.Time)
		if endpoints != nil {
			v.authorizationEndpoint = endpoints.authorizationEndpoint
			v.tokenEndpoint = endpoints.tokenEndpoint
			v.endSessionEndpoint = endpoints.endSessionEndpoint
		}
	}
	if key, exists := v.keys[kid]; exists && key != nil {
		v.mu.Unlock()
		return key, nil
	}
	v.negCache[kid] = time.Now()
	v.mu.Unlock()

	if err != nil && len(v.keys) == 0 {
		return nil, fmt.Errorf("%w: %w", ErrKeySetUnavailable, err)
	}
	return nil, fmt.Errorf("%w: kid %q", ErrUnknownKey, kid)
}

func (v *OIDCValidator) fetchJWKS(ctx context.Context, currentJwksURI string) (string, map[string]*verificationKey, *discoveryEndpoints, error) {
	jwksURI := currentJwksURI
	var endpoints *discoveryEndpoints
	if jwksURI == "" {
		discoveryURL := v.issuer + "/.well-known/openid-configuration"
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, discoveryURL, nil)
		if err != nil {
			return "", nil, nil, err
		}

		resp, err := v.httpClient.Do(req)
		if err != nil {
			return "", nil, nil, fmt.Errorf("discovery request failed: %w", err)
		}
		defer func() { _ = resp.Body.Close() }()

		if resp.StatusCode != http.StatusOK {
			return "", nil, nil, fmt.Errorf("discovery endpoint returned %s", resp.Status)
		}

		var doc struct {
			JwksURI               string `json:"jwks_uri"`
			AuthorizationEndpoint string `json:"authorization_endpoint"`
			TokenEndpoint         string `json:"token_endpoint"`
			EndSessionEndpoint    string `json:"end_session_endpoint"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
			return "", nil, nil, fmt.Errorf("decoding discovery doc: %w", err)
		}
		if doc.JwksURI == "" {
			return "", nil, nil, errors.New("discovery document missing jwks_uri")
		}
		jwksURI = doc.JwksURI
		endpoints = &discoveryEndpoints{
			authorizationEndpoint: doc.AuthorizationEndpoint,
			tokenEndpoint:         doc.TokenEndpoint,
			endSessionEndpoint:    doc.EndSessionEndpoint,
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURI, nil)
	if err != nil {
		return "", nil, nil, err
	}

	resp, err := v.httpClient.Do(req)
	if err != nil {
		return "", nil, nil, fmt.Errorf("jwks request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return "", nil, nil, fmt.Errorf("jwks endpoint returned %s", resp.Status)
	}

	var jwks struct {
		Keys []struct {
			Kty string `json:"kty"`
			Alg string `json:"alg"`
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
			Crv string `json:"crv"`
			X   string `json:"x"`
			Y   string `json:"y"`
		} `json:"keys"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&jwks); err != nil {
		return "", nil, nil, fmt.Errorf("decoding jwks: %w", err)
	}

	newKeys := make(map[string]*verificationKey)
	for _, k := range jwks.Keys {
		if k.Kid == "" {
			continue
		}

		switch k.Kty {
		case "RSA":
			if k.N == "" || k.E == "" {
				continue
			}
			if k.Alg != "" && !supportedRSAAlgorithm(k.Alg) {
				continue
			}

			nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
			if err != nil {
				continue
			}

			eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
			if err != nil {
				continue
			}

			n := new(big.Int).SetBytes(nBytes)
			var eInt int
			for _, b := range eBytes {
				eInt = (eInt << 8) | int(b)
			}
			if n.Sign() <= 0 || eInt < 2 {
				continue
			}

			newKeys[k.Kid] = &verificationKey{
				pub: &rsa.PublicKey{N: n, E: eInt},
				alg: k.Alg,
			}
		case "EC":
			curve, expectedAlg, size, ok := jwksECCurve(k.Crv)
			if !ok || k.X == "" || k.Y == "" {
				continue
			}
			if k.Alg != "" && k.Alg != expectedAlg {
				continue
			}

			xBytes, err := base64.RawURLEncoding.DecodeString(k.X)
			if err != nil || len(xBytes) != size {
				continue
			}
			yBytes, err := base64.RawURLEncoding.DecodeString(k.Y)
			if err != nil || len(yBytes) != size {
				continue
			}

			x := new(big.Int).SetBytes(xBytes)
			y := new(big.Int).SetBytes(yBytes)
			if !curve.IsOnCurve(x, y) {
				continue
			}

			newKeys[k.Kid] = &verificationKey{
				pub: &ecdsa.PublicKey{Curve: curve, X: x, Y: y},
				alg: k.Alg,
			}
		}
	}

	if len(newKeys) == 0 {
		return "", nil, nil, errors.New("no valid signing keys found in JWKS")
	}

	return jwksURI, newKeys, endpoints, nil
}

func supportedRSAAlgorithm(alg string) bool {
	switch alg {
	case "RS256", "RS384", "RS512", "PS256", "PS384", "PS512":
		return true
	default:
		return false
	}
}

func jwksECCurve(crv string) (elliptic.Curve, string, int, bool) {
	switch crv {
	case "P-256":
		return elliptic.P256(), "ES256", 32, true
	case "P-384":
		return elliptic.P384(), "ES384", 48, true
	case "P-521":
		return elliptic.P521(), "ES512", 66, true
	default:
		return nil, "", 0, false
	}
}
