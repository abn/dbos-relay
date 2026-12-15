package auth_test

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/abn/relay/internal/auth"
)

type mockSigner struct {
	kid  string
	jwk  map[string]any
	sign func(alg string, content []byte) ([]byte, error)
}

type mockOIDCServer struct {
	server  *httptest.Server
	signers map[string]*mockSigner
}

func newMockOIDCServerWithSigners(t *testing.T, signers []*mockSigner, extraKeys ...map[string]any) *mockOIDCServer {
	t.Helper()

	m := &mockOIDCServer{signers: make(map[string]*mockSigner)}
	keys := make([]map[string]any, 0, len(signers)+len(extraKeys))
	for _, s := range signers {
		m.signers[s.kid] = s
		keys = append(keys, s.jwk)
	}
	keys = append(keys, extraKeys...)

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer":                 base,
			"jwks_uri":               base + "/jwks.json",
			"authorization_endpoint": base + "/oauth/authorize",
			"token_endpoint":         base + "/oauth/token",
			"end_session_endpoint":   base + "/oauth/logout",
		})
	})

	mux.HandleFunc("/jwks.json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": keys})
	})

	m.server = httptest.NewServer(mux)
	t.Cleanup(m.server.Close)
	return m
}

func newMockOIDCServer(t *testing.T) *mockOIDCServer {
	t.Helper()
	signer := newRSAKeySigner(t, "test-key-1", "RS256")
	return newMockOIDCServerWithSigners(t, []*mockSigner{signer})
}

func rsaJWK(kid string, pub *rsa.PublicKey, alg string) map[string]any {
	jwk := map[string]any{
		"kty": "RSA",
		"kid": kid,
		"n":   base64.RawURLEncoding.EncodeToString(pub.N.Bytes()),
		"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(pub.E)).Bytes()),
		"use": "sig",
	}
	if alg != "" {
		jwk["alg"] = alg
	}
	return jwk
}

func ecJWK(kid string, pub *ecdsa.PublicKey, crv, alg string) map[string]any {
	size := (pub.Curve.Params().BitSize + 7) / 8
	x := make([]byte, size)
	y := make([]byte, size)
	pub.X.FillBytes(x)
	pub.Y.FillBytes(y)

	jwk := map[string]any{
		"kty": "EC",
		"kid": kid,
		"crv": crv,
		"x":   base64.RawURLEncoding.EncodeToString(x),
		"y":   base64.RawURLEncoding.EncodeToString(y),
		"use": "sig",
	}
	if alg != "" {
		jwk["alg"] = alg
	}
	return jwk
}

func cloneJWK(jwk map[string]any) map[string]any {
	out := make(map[string]any, len(jwk))
	for k, v := range jwk {
		out[k] = v
	}
	return out
}

func newRSAKeySigner(t *testing.T, kid, alg string) *mockSigner {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	return &mockSigner{
		kid: kid,
		jwk: rsaJWK(kid, &priv.PublicKey, alg),
		sign: func(alg string, content []byte) ([]byte, error) {
			return signRSA(priv, alg, content)
		},
	}
}

func newECKeySigner(t *testing.T, kid, crv, alg string) *mockSigner {
	t.Helper()
	var curve elliptic.Curve
	switch crv {
	case "P-256":
		curve = elliptic.P256()
	case "P-384":
		curve = elliptic.P384()
	case "P-521":
		curve = elliptic.P521()
	default:
		t.Fatalf("unsupported test curve %q", crv)
	}
	priv, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	return &mockSigner{
		kid: kid,
		jwk: ecJWK(kid, &priv.PublicKey, crv, alg),
		sign: func(alg string, content []byte) ([]byte, error) {
			return signECDSA(priv, alg, content)
		},
	}
}

func digestForAlgorithm(alg string, content []byte) (crypto.Hash, []byte, error) {
	switch alg {
	case "RS256", "PS256", "ES256":
		sum := sha256.Sum256(content)
		return crypto.SHA256, sum[:], nil
	case "RS384", "PS384", "ES384":
		sum := sha512.Sum384(content)
		return crypto.SHA384, sum[:], nil
	case "RS512", "PS512", "ES512":
		sum := sha512.Sum512(content)
		return crypto.SHA512, sum[:], nil
	default:
		return 0, nil, fmt.Errorf("unsupported test algorithm %q", alg)
	}
}

func signRSA(priv *rsa.PrivateKey, alg string, content []byte) ([]byte, error) {
	ch, digest, err := digestForAlgorithm(alg, content)
	if err != nil {
		return nil, err
	}
	switch {
	case strings.HasPrefix(alg, "RS"):
		return rsa.SignPKCS1v15(rand.Reader, priv, ch, digest)
	case strings.HasPrefix(alg, "PS"):
		return rsa.SignPSS(rand.Reader, priv, ch, digest, &rsa.PSSOptions{
			SaltLength: rsa.PSSSaltLengthEqualsHash,
			Hash:       ch,
		})
	default:
		return nil, fmt.Errorf("algorithm %q is not an RSA algorithm", alg)
	}
}

func signECDSA(priv *ecdsa.PrivateKey, alg string, content []byte) ([]byte, error) {
	if !strings.HasPrefix(alg, "ES") {
		return nil, fmt.Errorf("algorithm %q is not an ECDSA algorithm", alg)
	}
	_, digest, err := digestForAlgorithm(alg, content)
	if err != nil {
		return nil, err
	}
	r, s, err := ecdsa.Sign(rand.Reader, priv, digest)
	if err != nil {
		return nil, err
	}
	size := (priv.Curve.Params().BitSize + 7) / 8
	sig := make([]byte, 2*size)
	r.FillBytes(sig[:size])
	s.FillBytes(sig[size:])
	return sig, nil
}

func buildToken(t *testing.T, kid, headerAlg string, claims map[string]any, sign func(content []byte) ([]byte, error)) string {
	t.Helper()
	header := map[string]string{
		"alg": headerAlg,
		"kid": kid,
		"typ": "JWT",
	}
	hBytes, err := json.Marshal(header)
	if err != nil {
		t.Fatalf("marshal header: %v", err)
	}
	pBytes, err := json.Marshal(claims)
	if err != nil {
		t.Fatalf("marshal claims: %v", err)
	}

	hPart := base64.RawURLEncoding.EncodeToString(hBytes)
	pPart := base64.RawURLEncoding.EncodeToString(pBytes)
	content := hPart + "." + pPart

	sig, err := sign([]byte(content))
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return content + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func (m *mockOIDCServer) mintTokenWith(t *testing.T, kid, alg string, claims map[string]any) string {
	t.Helper()
	signer, ok := m.signers[kid]
	if !ok {
		t.Fatalf("no signer for kid %q", kid)
	}
	return buildToken(t, kid, alg, claims, func(content []byte) ([]byte, error) {
		return signer.sign(alg, content)
	})
}

func (m *mockOIDCServer) mintToken(t *testing.T, claims map[string]any) string {
	t.Helper()
	return m.mintTokenWith(t, "test-key-1", "RS256", claims)
}

func validClaims(issuer string) map[string]any {
	return map[string]any{
		"sub": "user-123",
		"iss": issuer,
		"aud": "test-audience",
		"exp": time.Now().Add(time.Hour).Unix(),
	}
}

func TestOIDCValidator_DiscoveryEndpoints(t *testing.T) {
	mock := newMockOIDCServer(t)
	validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

	if err := validator.Init(context.Background()); err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	if got := validator.Issuer(); got != mock.server.URL {
		t.Errorf("Issuer() = %q, want %q", got, mock.server.URL)
	}
	if got, want := validator.AuthorizationEndpoint(), mock.server.URL+"/oauth/authorize"; got != want {
		t.Errorf("AuthorizationEndpoint() = %q, want %q", got, want)
	}
	if got, want := validator.TokenEndpoint(), mock.server.URL+"/oauth/token"; got != want {
		t.Errorf("TokenEndpoint() = %q, want %q", got, want)
	}
	if got, want := validator.EndSessionEndpoint(), mock.server.URL+"/oauth/logout"; got != want {
		t.Errorf("EndSessionEndpoint() = %q, want %q", got, want)
	}

	var nilValidator *auth.OIDCValidator
	if nilValidator.Issuer() != "" || nilValidator.AuthorizationEndpoint() != "" || nilValidator.TokenEndpoint() != "" || nilValidator.EndSessionEndpoint() != "" {
		t.Fatal("nil validator getters should return empty strings")
	}
}

func TestOIDCValidator_ValidToken(t *testing.T) {
	mock := newMockOIDCServer(t)
	validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

	token := mock.mintToken(t, map[string]any{
		"sub":                "user-123",
		"email":              "user@example.com",
		"preferred_username": "alice",
		"iss":                mock.server.URL,
		"aud":                "test-audience",
		"exp":                time.Now().Add(time.Hour).Unix(),
	})

	claims, err := validator.Validate(context.Background(), token)
	if err != nil {
		t.Fatalf("Validate failed: %v", err)
	}

	if claims.Subject != "user-123" || claims.Email != "user@example.com" || claims.PreferredUsername != "alice" {
		t.Errorf("unexpected claims: %+v", claims)
	}
}

func TestOIDCValidator_EmailVerifiedClaim(t *testing.T) {
	mock := newMockOIDCServer(t)
	validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

	base := func() map[string]any {
		return map[string]any{
			"sub": "user-123",
			"iss": mock.server.URL,
			"aud": "test-audience",
			"exp": time.Now().Add(time.Hour).Unix(),
		}
	}

	absentClaims := base()
	token := mock.mintToken(t, absentClaims)
	claims, err := validator.Validate(context.Background(), token)
	if err != nil {
		t.Fatalf("Validate absent: %v", err)
	}
	if claims.EmailVerified != nil {
		t.Errorf("absent email_verified = %v, want nil", *claims.EmailVerified)
	}

	falseClaims := base()
	falseClaims["email_verified"] = false
	token = mock.mintToken(t, falseClaims)
	claims, err = validator.Validate(context.Background(), token)
	if err != nil {
		t.Fatalf("Validate false: %v", err)
	}
	if claims.EmailVerified == nil || *claims.EmailVerified {
		t.Errorf("false email_verified = %v, want explicit false", claims.EmailVerified)
	}

	trueClaims := base()
	trueClaims["email_verified"] = true
	token = mock.mintToken(t, trueClaims)
	claims, err = validator.Validate(context.Background(), token)
	if err != nil {
		t.Fatalf("Validate true: %v", err)
	}
	if claims.EmailVerified == nil || !*claims.EmailVerified {
		t.Errorf("true email_verified = %v, want true", claims.EmailVerified)
	}
}

func TestOIDCValidator_ArrayAudience(t *testing.T) {
	mock := newMockOIDCServer(t)
	validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

	token := mock.mintToken(t, map[string]any{
		"sub": "user-123",
		"iss": mock.server.URL,
		"aud": []string{"other-aud", "test-audience"},
		"exp": time.Now().Add(time.Hour).Unix(),
	})

	claims, err := validator.Validate(context.Background(), token)
	if err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	if claims.Subject != "user-123" {
		t.Errorf("subject = %q, want user-123", claims.Subject)
	}
}

func TestOIDCValidator_FailClosedOnUnavailableJWKS(t *testing.T) {
	// Point to invalid port that refuses connections
	validator := auth.NewOIDCValidator("http://127.0.0.1:59999", "test-audience", nil)

	// Attempting to validate should fail closed with ErrKeySetUnavailable
	_, err := validator.Validate(context.Background(), "eyJhbGciOiJSUzI1NiIsImtpZCI6IjEifQ.eyJzdWIiOiIxIn0.c2ln")
	if err == nil {
		t.Fatal("expected validation to fail closed when JWKS is unreachable")
	}
}

func TestOIDCValidator_RejectsMissingOrEmptySubject(t *testing.T) {
	mock := newMockOIDCServer(t)
	validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

	cases := []struct {
		name   string
		claims map[string]any
	}{
		{
			name: "missing subject",
			claims: map[string]any{
				"iss": mock.server.URL,
				"aud": "test-audience",
				"exp": time.Now().Add(time.Hour).Unix(),
			},
		},
		{
			name: "empty subject",
			claims: map[string]any{
				"sub": "",
				"iss": mock.server.URL,
				"aud": "test-audience",
				"exp": time.Now().Add(time.Hour).Unix(),
			},
		},
		{
			name: "whitespace subject",
			claims: map[string]any{
				"sub": "   ",
				"iss": mock.server.URL,
				"aud": "test-audience",
				"exp": time.Now().Add(time.Hour).Unix(),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			token := mock.mintToken(t, tc.claims)
			if _, err := validator.Validate(context.Background(), token); !errors.Is(err, auth.ErrInvalidToken) {
				t.Fatalf("Validate error = %v, want ErrInvalidToken", err)
			}
		})
	}
}

func TestOIDCValidator_RejectsMismatchedIssuer(t *testing.T) {
	mock := newMockOIDCServer(t)
	validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

	token := mock.mintToken(t, map[string]any{
		"sub": "user-123",
		"iss": "http://malicious-issuer.com",
		"aud": "test-audience",
		"exp": time.Now().Add(time.Hour).Unix(),
	})

	_, err := validator.Validate(context.Background(), token)
	if err == nil {
		t.Fatal("expected error on mismatched issuer")
	}
}

func TestOIDCValidator_RejectsExpiredToken(t *testing.T) {
	mock := newMockOIDCServer(t)
	validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

	token := mock.mintToken(t, map[string]any{
		"sub": "user-123",
		"iss": mock.server.URL,
		"aud": "test-audience",
		"exp": time.Now().Add(-10 * time.Minute).Unix(),
	})

	_, err := validator.Validate(context.Background(), token)
	if err == nil {
		t.Fatal("expected error on expired token")
	}
}

func TestOIDCValidator_RejectsTamperedSignature(t *testing.T) {
	mock := newMockOIDCServer(t)
	validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

	token := mock.mintToken(t, map[string]any{
		"sub": "user-123",
		"iss": mock.server.URL,
		"aud": "test-audience",
		"exp": time.Now().Add(time.Hour).Unix(),
	})

	// Tamper payload
	tampered := token[:len(token)-5] + "XXXXX"
	_, err := validator.Validate(context.Background(), tampered)
	if err == nil {
		t.Fatal("expected error on tampered signature")
	}
}

func TestOIDCValidator_ClockSkewLeeway(t *testing.T) {
	mock := newMockOIDCServer(t)
	validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

	// Token expired 30s ago: within 60s leeway, should pass
	withinLeeway := mock.mintToken(t, map[string]any{
		"sub": "user-leeway-1",
		"iss": mock.server.URL,
		"aud": "test-audience",
		"exp": time.Now().Add(-30 * time.Second).Unix(),
	})
	claims, err := validator.Validate(context.Background(), withinLeeway)
	if err != nil {
		t.Fatalf("expected token expired within leeway to pass, got err: %v", err)
	}
	if claims.Subject != "user-leeway-1" {
		t.Fatalf("expected subject user-leeway-1, got %s", claims.Subject)
	}

	// Token expired 90s ago: exceeds 60s leeway, must fail
	exceedsLeeway := mock.mintToken(t, map[string]any{
		"sub": "user-leeway-2",
		"iss": mock.server.URL,
		"aud": "test-audience",
		"exp": time.Now().Add(-90 * time.Second).Unix(),
	})
	_, err = validator.Validate(context.Background(), exceedsLeeway)
	if err == nil {
		t.Fatal("expected error for token expiring beyond 60s leeway")
	}

	// Token with nbf 30s in future: within 60s leeway, should pass
	nbfWithin := mock.mintToken(t, map[string]any{
		"sub": "user-leeway-3",
		"iss": mock.server.URL,
		"aud": "test-audience",
		"exp": time.Now().Add(time.Hour).Unix(),
		"nbf": time.Now().Add(30 * time.Second).Unix(),
	})
	claims, err = validator.Validate(context.Background(), nbfWithin)
	if err != nil {
		t.Fatalf("expected token with future nbf within leeway to pass, got err: %v", err)
	}
	if claims.Subject != "user-leeway-3" {
		t.Fatalf("expected subject user-leeway-3, got %s", claims.Subject)
	}
}

func TestOIDCValidator_NegativeCaching(t *testing.T) {
	mock := newMockOIDCServer(t)
	validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

	// Token signed with an unknown kid
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"non-existent-kid","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user-x","iss":"` + mock.server.URL + `","aud":"test-audience","exp":` + fmt.Sprintf("%d", time.Now().Add(time.Hour).Unix()) + `}`))
	fakeToken := header + "." + payload + ".fakeSig"

	_, err := validator.Validate(context.Background(), fakeToken)
	if err == nil {
		t.Fatal("expected error for unknown kid")
	}

	// Second validation should hit negative cache
	_, err = validator.Validate(context.Background(), fakeToken)
	if err == nil {
		t.Fatal("expected error on second attempt for unknown kid")
	}
	if !strings.Contains(err.Error(), "negative cache") {
		t.Fatalf("expected error to mention negative cache, got: %v", err)
	}
}

func TestOIDCValidator_AcceptsRSAAlgorithms(t *testing.T) {
	for _, alg := range []string{"RS256", "RS384", "RS512", "PS256", "PS384", "PS512"} {
		t.Run(alg, func(t *testing.T) {
			kid := "rsa-" + strings.ToLower(alg)
			mock := newMockOIDCServerWithSigners(t, []*mockSigner{
				newRSAKeySigner(t, kid, alg),
			})
			validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

			token := mock.mintTokenWith(t, kid, alg, validClaims(mock.server.URL))
			claims, err := validator.Validate(context.Background(), token)
			if err != nil {
				t.Fatalf("Validate with %s failed: %v", alg, err)
			}
			if claims.Subject != "user-123" {
				t.Errorf("subject = %q, want user-123", claims.Subject)
			}
		})
	}
}

func TestOIDCValidator_AcceptsECAlgorithms(t *testing.T) {
	cases := []struct {
		alg string
		crv string
	}{
		{"ES256", "P-256"},
		{"ES384", "P-384"},
		{"ES512", "P-521"},
	}
	for _, tc := range cases {
		t.Run(tc.alg, func(t *testing.T) {
			kid := "ec-" + strings.ToLower(tc.alg)
			mock := newMockOIDCServerWithSigners(t, []*mockSigner{
				newECKeySigner(t, kid, tc.crv, tc.alg),
			})
			validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

			token := mock.mintTokenWith(t, kid, tc.alg, validClaims(mock.server.URL))
			claims, err := validator.Validate(context.Background(), token)
			if err != nil {
				t.Fatalf("Validate with %s failed: %v", tc.alg, err)
			}
			if claims.Subject != "user-123" {
				t.Errorf("subject = %q, want user-123", claims.Subject)
			}
		})
	}
}

func TestOIDCValidator_AcceptsKeysWithoutAlgMetadata(t *testing.T) {
	t.Run("RSA PS256", func(t *testing.T) {
		kid := "rsa-noalg"
		mock := newMockOIDCServerWithSigners(t, []*mockSigner{
			newRSAKeySigner(t, kid, ""),
		})
		validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

		token := mock.mintTokenWith(t, kid, "PS256", validClaims(mock.server.URL))
		claims, err := validator.Validate(context.Background(), token)
		if err != nil {
			t.Fatalf("Validate with PS256 failed: %v", err)
		}
		if claims.Subject != "user-123" {
			t.Errorf("subject = %q, want user-123", claims.Subject)
		}
	})

	t.Run("EC ES384", func(t *testing.T) {
		kid := "ec-noalg"
		mock := newMockOIDCServerWithSigners(t, []*mockSigner{
			newECKeySigner(t, kid, "P-384", ""),
		})
		validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

		token := mock.mintTokenWith(t, kid, "ES384", validClaims(mock.server.URL))
		claims, err := validator.Validate(context.Background(), token)
		if err != nil {
			t.Fatalf("Validate with ES384 failed: %v", err)
		}
		if claims.Subject != "user-123" {
			t.Errorf("subject = %q, want user-123", claims.Subject)
		}
	})
}

func TestOIDCValidator_RejectsECCurveAlgorithmMismatch(t *testing.T) {
	signer := newECKeySigner(t, "ec-p384", "P-384", "")
	mock := newMockOIDCServerWithSigners(t, []*mockSigner{signer})
	validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

	token := buildToken(t, "ec-p384", "ES256", validClaims(mock.server.URL), func(content []byte) ([]byte, error) {
		return signer.sign("ES384", content)
	})
	_, err := validator.Validate(context.Background(), token)
	if err == nil {
		t.Fatal("expected error for ES256 with P-384 key")
	}
	if !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("expected ErrInvalidToken, got %v", err)
	}
	if !strings.Contains(err.Error(), "does not match algorithm") {
		t.Fatalf("expected curve algorithm mismatch error, got %v", err)
	}
}

func TestOIDCValidator_RejectsWrongKeyTypeForAlgorithm(t *testing.T) {
	t.Run("RSA key with ES256", func(t *testing.T) {
		signer := newRSAKeySigner(t, "rsa-key", "")
		mock := newMockOIDCServerWithSigners(t, []*mockSigner{signer})
		validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

		token := buildToken(t, "rsa-key", "ES256", validClaims(mock.server.URL), func(content []byte) ([]byte, error) {
			return signer.sign("RS256", content)
		})
		_, err := validator.Validate(context.Background(), token)
		if err == nil {
			t.Fatal("expected error for ES256 with RSA key")
		}
		if !errors.Is(err, auth.ErrInvalidToken) {
			t.Fatalf("expected ErrInvalidToken, got %v", err)
		}
		if !strings.Contains(err.Error(), "not compatible with RSA key") {
			t.Fatalf("expected RSA key incompatibility error, got %v", err)
		}
	})

	t.Run("EC key with RS256", func(t *testing.T) {
		signer := newECKeySigner(t, "ec-key", "P-256", "")
		mock := newMockOIDCServerWithSigners(t, []*mockSigner{signer})
		validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

		token := buildToken(t, "ec-key", "RS256", validClaims(mock.server.URL), func(content []byte) ([]byte, error) {
			return signer.sign("ES256", content)
		})
		_, err := validator.Validate(context.Background(), token)
		if err == nil {
			t.Fatal("expected error for RS256 with EC key")
		}
		if !errors.Is(err, auth.ErrInvalidToken) {
			t.Fatalf("expected ErrInvalidToken, got %v", err)
		}
		if !strings.Contains(err.Error(), "not compatible with EC key") {
			t.Fatalf("expected EC key incompatibility error, got %v", err)
		}
	})
}

func TestOIDCValidator_RejectsTamperedECDSASignature(t *testing.T) {
	signer := newECKeySigner(t, "ec-key", "P-256", "ES256")
	mock := newMockOIDCServerWithSigners(t, []*mockSigner{signer})
	validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

	token := mock.mintTokenWith(t, "ec-key", "ES256", validClaims(mock.server.URL))
	dot := strings.LastIndex(token, ".")
	sigBytes, err := base64.RawURLEncoding.DecodeString(token[dot+1:])
	if err != nil {
		t.Fatalf("decode signature: %v", err)
	}
	sigBytes[0] ^= 0x01
	tampered := token[:dot+1] + base64.RawURLEncoding.EncodeToString(sigBytes)

	_, err = validator.Validate(context.Background(), tampered)
	if err == nil {
		t.Fatal("expected error on tampered ECDSA signature")
	}
	if !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("expected ErrInvalidToken, got %v", err)
	}
}

func TestOIDCValidator_RejectsMalformedECCoordinates(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	validJWK := ecJWK("ec-key", &priv.PublicKey, "P-256", "ES256")

	cases := map[string]func(map[string]any){
		"invalid base64": func(jwk map[string]any) {
			jwk["x"] = "not-base64!"
		},
		"short coordinate": func(jwk map[string]any) {
			jwk["x"] = base64.RawURLEncoding.EncodeToString([]byte{1, 2, 3})
		},
		"point off curve": func(jwk map[string]any) {
			jwk["x"] = base64.RawURLEncoding.EncodeToString(make([]byte, 32))
			jwk["y"] = base64.RawURLEncoding.EncodeToString(make([]byte, 32))
		},
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			jwk := cloneJWK(validJWK)
			mutate(jwk)
			mock := newMockOIDCServerWithSigners(t, nil, jwk)
			validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

			_, err := validator.Validate(context.Background(), "eyJhbGciOiJFUzI1NiIsImtpZCI6ImVjLWtleSJ9.eyJzdWIiOiIxIn0.c2ln")
			if !errors.Is(err, auth.ErrKeySetUnavailable) {
				t.Fatalf("expected ErrKeySetUnavailable, got %v", err)
			}
		})
	}
}

func TestOIDCValidator_RejectsUnsupportedECCurve(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	jwk := ecJWK("ec-key", &priv.PublicKey, "P-256", "ES256")
	jwk["crv"] = "secp256k1"

	mock := newMockOIDCServerWithSigners(t, nil, jwk)
	validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

	_, err = validator.Validate(context.Background(), "eyJhbGciOiJFUzI1NiIsImtpZCI6ImVjLWtleSJ9.eyJzdWIiOiIxIn0.c2ln")
	if !errors.Is(err, auth.ErrKeySetUnavailable) {
		t.Fatalf("expected ErrKeySetUnavailable, got %v", err)
	}
}

func TestOIDCValidator_RejectsDisallowedAlgorithms(t *testing.T) {
	rsaSigner := newRSAKeySigner(t, "rsa-key", "RS256")
	rsaNoAlgSigner := newRSAKeySigner(t, "rsa-noalg-key", "")
	mock := newMockOIDCServerWithSigners(t, []*mockSigner{rsaSigner, rsaNoAlgSigner})
	validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())
	claims := validClaims(mock.server.URL)

	t.Run("none", func(t *testing.T) {
		token := buildToken(t, "rsa-key", "none", claims, func(content []byte) ([]byte, error) {
			return nil, nil
		})
		_, err := validator.Validate(context.Background(), token)
		if !errors.Is(err, auth.ErrInvalidToken) {
			t.Fatalf("expected ErrInvalidToken, got %v", err)
		}
	})

	t.Run("unknown", func(t *testing.T) {
		token := buildToken(t, "rsa-noalg-key", "HS256", claims, func(content []byte) ([]byte, error) {
			return []byte("sig"), nil
		})
		_, err := validator.Validate(context.Background(), token)
		if !errors.Is(err, auth.ErrInvalidToken) {
			t.Fatalf("expected ErrInvalidToken, got %v", err)
		}
		if !strings.Contains(err.Error(), "unsupported algorithm") {
			t.Fatalf("expected unsupported algorithm error, got %v", err)
		}
	})

	t.Run("mismatched token alg", func(t *testing.T) {
		token := mock.mintTokenWith(t, "rsa-key", "PS256", claims)
		_, err := validator.Validate(context.Background(), token)
		if !errors.Is(err, auth.ErrInvalidToken) {
			t.Fatalf("expected ErrInvalidToken, got %v", err)
		}
		if !strings.Contains(err.Error(), "does not match key alg") {
			t.Fatalf("expected key alg mismatch error, got %v", err)
		}
	})
}

func TestOIDCValidator_SkipsMismatchedJWKAlgMetadata(t *testing.T) {
	rsaSigner := newRSAKeySigner(t, "rsa-key", "RS256")
	ecSigner := newECKeySigner(t, "ec-key", "P-256", "ES256")

	rsaBadJWK := cloneJWK(rsaSigner.jwk)
	rsaBadJWK["alg"] = "ES256"
	ecBadJWK := cloneJWK(ecSigner.jwk)
	ecBadJWK["alg"] = "ES384"

	cases := map[string]map[string]any{
		"RSA key with EC alg":         rsaBadJWK,
		"EC key with wrong curve alg": ecBadJWK,
	}
	for name, jwk := range cases {
		t.Run(name, func(t *testing.T) {
			mock := newMockOIDCServerWithSigners(t, nil, jwk)
			validator := auth.NewOIDCValidator(mock.server.URL, "test-audience", mock.server.Client())

			_, err := validator.Validate(context.Background(), "eyJhbGciOiJSUzI1NiIsImtpZCI6InJzYS1rZXkifQ.eyJzdWIiOiIxIn0.c2ln")
			if !errors.Is(err, auth.ErrKeySetUnavailable) {
				t.Fatalf("expected ErrKeySetUnavailable, got %v", err)
			}
		})
	}
}
