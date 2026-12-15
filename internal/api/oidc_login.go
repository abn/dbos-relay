package api

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/abn/relay/internal/auth"
	"github.com/abn/relay/internal/problem"
)

const (
	sessionCookieName    = "relay_session"
	stateCookieName      = "relay_oidc_state"
	defaultSessionTTL    = 12 * time.Hour
	stateCookieTTL       = 10 * time.Minute
	defaultOIDCHTTPTime  = 10 * time.Second
	stateCookiePath      = "/auth"
	sessionCookiePath    = "/"
	authorizationScope   = "openid profile email"
	authorizationCodeTyp = "authorization_code"
)

// BrowserLoginConfig configures Relay-native OIDC authorization-code login.
// Provider must be an OIDC validator initialized for the login client ID so
// discovery endpoints are available and ID tokens validate against that client.
type BrowserLoginConfig struct {
	Provider       *auth.OIDCValidator
	ClientID       string
	ClientSecret   string
	PublicURL      string
	InternalSecret string
	HTTPClient     *http.Client
}

type sessionPayload struct {
	Subject   string `json:"sub"`
	ExpiresAt int64  `json:"exp"`
}

type statePayload struct {
	State        string `json:"state"`
	Nonce        string `json:"nonce"`
	CodeVerifier string `json:"verifier"`
	ReturnTo     string `json:"return_to"`
	ExpiresAt    int64  `json:"exp"`
}

func (s *Server) browserLoginConfigured() bool {
	return s != nil &&
		s.browserLogin != nil &&
		s.browserLogin.Provider != nil &&
		s.browserLogin.ClientID != "" &&
		s.browserLogin.PublicURL != "" &&
		s.browserLogin.InternalSecret != ""
}

func (s *Server) loginEnabled() bool {
	return s.browserLoginConfigured() && s.allowsAuthMethod(auth.AuthMethodSession)
}

// hasValidSessionCookie reports whether r carries a valid signed session
// cookie without a database lookup, matching /auth/status.
func (s *Server) hasValidSessionCookie(r *http.Request) bool {
	if !s.browserLoginConfigured() {
		return false
	}
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return false
	}
	_, ok := parseSessionCookieValue(cookie.Value, s.browserLogin.InternalSecret, time.Now())
	return ok
}

func setAuthResponseHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	setAuthResponseHeaders(w)
	resp := struct {
		LoginEnabled   bool            `json:"loginEnabled"`
		Authenticated  bool            `json:"authenticated"`
		Method         auth.AuthMethod `json:"method"`
		ProxyLogoutURL string          `json:"proxyLogoutUrl,omitempty"`
	}{
		LoginEnabled: s.loginEnabled(),
		Method:       auth.AuthMethodNone,
	}

	if s.trustedProxyRequest(r) {
		if s.allowsAuthMethod(auth.AuthMethodProxy) {
			if _, err := s.proxy.Authenticate(r); err == nil {
				resp.Authenticated = true
				resp.Method = auth.AuthMethodProxy
				if s.proxyLogoutURL != "" {
					resp.ProxyLogoutURL = s.proxyLogoutURL
				}
			}
		}
	} else if s.loginEnabled() {
		if c, err := r.Cookie(sessionCookieName); err == nil {
			if _, ok := parseSessionCookieValue(c.Value, s.browserLogin.InternalSecret, time.Now()); ok {
				resp.Authenticated = true
				resp.Method = auth.AuthMethodSession
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	setAuthResponseHeaders(w)
	if !s.loginEnabled() {
		problem.Write(w, &problem.Problem{
			Type:   "about:blank",
			Title:  "Not Found",
			Status: http.StatusNotFound,
			Detail: "Browser login is not enabled",
		})
		return
	}

	authorizationEndpoint := s.browserLogin.Provider.AuthorizationEndpoint()
	tokenEndpoint := s.browserLogin.Provider.TokenEndpoint()
	issuer := s.browserLogin.Provider.Issuer()
	if !providerEndpointAllowed(authorizationEndpoint, issuer) ||
		!providerEndpointAllowed(tokenEndpoint, issuer) {
		problem.Write(w, &problem.Problem{
			Type:   "about:blank",
			Title:  "Service Unavailable",
			Status: http.StatusServiceUnavailable,
			Detail: "OIDC discovery endpoints are unavailable",
		})
		return
	}

	state, err := randomURLToken(32)
	if err != nil {
		writeLoginInternalError(w)
		return
	}
	nonce, err := randomURLToken(32)
	if err != nil {
		writeLoginInternalError(w)
		return
	}
	verifier, err := randomURLToken(32)
	if err != nil {
		writeLoginInternalError(w)
		return
	}

	now := time.Now()
	expiresAt := now.Add(stateCookieTTL)
	returnTo := safeReturnTo(r.URL.Query().Get("return_to"))
	stateValue, err := signPayload(s.browserLogin.InternalSecret, statePayload{
		State:        state,
		Nonce:        nonce,
		CodeVerifier: verifier,
		ReturnTo:     returnTo,
		ExpiresAt:    expiresAt.Unix(),
	})
	if err != nil {
		writeLoginInternalError(w)
		return
	}
	http.SetCookie(w, s.stateCookie(stateValue, expiresAt, int(stateCookieTTL/time.Second)))

	u, err := url.Parse(authorizationEndpoint)
	if err != nil {
		writeLoginInternalError(w)
		return
	}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", s.browserLogin.ClientID)
	q.Set("redirect_uri", s.redirectURI())
	q.Set("scope", authorizationScope)
	q.Set("state", state)
	q.Set("nonce", nonce)
	q.Set("code_challenge", pkceChallenge(verifier))
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()

	http.Redirect(w, r, u.String(), http.StatusFound)
}

func (s *Server) handleAuthCallback(w http.ResponseWriter, r *http.Request) {
	setAuthResponseHeaders(w)
	// The state cookie is single-use and must be cleared on every callback
	// outcome, including errors and invalid state.
	s.clearStateCookie(w)

	if !s.loginEnabled() {
		problem.Write(w, &problem.Problem{
			Type:   "about:blank",
			Title:  "Not Found",
			Status: http.StatusNotFound,
			Detail: "Browser login is not enabled",
		})
		return
	}

	cookie, err := r.Cookie(stateCookieName)
	if err != nil || cookie.Value == "" {
		writeBadOIDCState(w)
		return
	}
	state, ok := parseStateCookieValue(cookie.Value, s.browserLogin.InternalSecret, time.Now())
	if !ok {
		writeBadOIDCState(w)
		return
	}

	q := r.URL.Query()
	queryState := q.Get("state")
	if queryState == "" || subtle.ConstantTimeCompare([]byte(queryState), []byte(state.State)) != 1 {
		writeBadOIDCState(w)
		return
	}

	if q.Get("error") != "" {
		problem.Write(w, &problem.Problem{
			Type:   "about:blank",
			Title:  "Bad Request",
			Status: http.StatusBadRequest,
			Detail: "OIDC provider returned an error",
		})
		return
	}

	code := q.Get("code")
	if code == "" {
		problem.Write(w, &problem.Problem{
			Type:   "about:blank",
			Title:  "Bad Request",
			Status: http.StatusBadRequest,
			Detail: "Missing authorization code",
		})
		return
	}

	idToken, err := s.exchangeAuthorizationCode(r.Context(), code, state.CodeVerifier)
	if err != nil {
		problem.Write(w, &problem.Problem{
			Type:   "about:blank",
			Title:  "Bad Gateway",
			Status: http.StatusBadGateway,
			Detail: "Failed to exchange authorization code",
		})
		return
	}

	claims, err := s.browserLogin.Provider.Validate(r.Context(), idToken)
	if err != nil || claims.ExpiresAt <= 0 || strings.TrimSpace(claims.Subject) == "" {
		problem.Write(w, &problem.Problem{
			Type:   "about:blank",
			Title:  "Bad Request",
			Status: http.StatusBadRequest,
			Detail: "Invalid ID token",
		})
		return
	}
	if subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(state.Nonce)) != 1 {
		problem.Write(w, &problem.Problem{
			Type:   "about:blank",
			Title:  "Bad Request",
			Status: http.StatusBadRequest,
			Detail: "Invalid ID token",
		})
		return
	}

	if s.store == nil {
		problem.Write(w, &problem.Problem{
			Type:   "about:blank",
			Title:  "Service Unavailable",
			Status: http.StatusServiceUnavailable,
			Detail: "Database store is unavailable",
		})
		return
	}
	identity, err := provisionIdentity(r.Context(), s.store, claims, "", false)
	if err != nil {
		writeLoginInternalError(w)
		return
	}

	expiresAt := time.Now().Add(defaultSessionTTL)
	sessionValue, err := signPayload(s.browserLogin.InternalSecret, sessionPayload{
		Subject:   identity.Subject,
		ExpiresAt: expiresAt.Unix(),
	})
	if err != nil {
		writeLoginInternalError(w)
		return
	}
	http.SetCookie(w, s.sessionCookie(sessionValue, expiresAt, int(defaultSessionTTL/time.Second)))
	http.Redirect(w, r, safeReturnTo(state.ReturnTo), http.StatusFound)
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	setAuthResponseHeaders(w)
	if !s.loginEnabled() {
		http.SetCookie(w, s.clearSessionCookie())
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if !originMatchesPublicURL(r.Header.Get("Origin"), s.browserLogin.PublicURL) {
		problem.Write(w, &problem.Problem{
			Type:   "about:blank",
			Title:  "Forbidden",
			Status: http.StatusForbidden,
			Detail: "Origin header does not match configured public URL",
		})
		return
	}
	http.SetCookie(w, s.clearSessionCookie())
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) exchangeAuthorizationCode(ctx context.Context, code, verifier string) (string, error) {
	tokenEndpoint := s.browserLogin.Provider.TokenEndpoint()
	if !providerEndpointAllowed(tokenEndpoint, s.browserLogin.Provider.Issuer()) {
		return "", errors.New("invalid token endpoint")
	}

	form := url.Values{}
	form.Set("grant_type", authorizationCodeTyp)
	form.Set("code", code)
	form.Set("redirect_uri", s.redirectURI())
	form.Set("client_id", s.browserLogin.ClientID)
	form.Set("code_verifier", verifier)
	if s.browserLogin.ClientSecret != "" {
		form.Set("client_secret", s.browserLogin.ClientSecret)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	baseClient := s.browserLogin.HTTPClient
	if baseClient == nil {
		baseClient = &http.Client{Timeout: defaultOIDCHTTPTime}
	}
	client := *baseClient
	client.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return "", fmt.Errorf("token endpoint returned %s", resp.Status)
	}

	var body struct {
		IDToken string `json:"id_token"`
		Error   string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return "", err
	}
	if body.Error != "" || body.IDToken == "" {
		return "", errors.New("token response missing id_token")
	}
	return body.IDToken, nil
}

func (s *Server) redirectURI() string {
	return strings.TrimRight(s.browserLogin.PublicURL, "/") + "/auth/callback"
}

func (s *Server) sessionCookie(value string, expires time.Time, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookieName,
		Value:    value,
		Path:     sessionCookiePath,
		HttpOnly: true,
		Secure:   securePublicURL(s.browserLogin.PublicURL),
		SameSite: http.SameSiteLaxMode,
		Expires:  expires,
		MaxAge:   maxAge,
	}
}

func (s *Server) clearSessionCookie() *http.Cookie {
	secure := false
	if s != nil && s.browserLogin != nil {
		secure = securePublicURL(s.browserLogin.PublicURL)
	}
	return &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     sessionCookiePath,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
	}
}

func (s *Server) stateCookie(value string, expires time.Time, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     stateCookieName,
		Value:    value,
		Path:     stateCookiePath,
		HttpOnly: true,
		Secure:   securePublicURL(s.browserLogin.PublicURL),
		SameSite: http.SameSiteLaxMode,
		Expires:  expires,
		MaxAge:   maxAge,
	}
}

func (s *Server) clearStateCookie(w http.ResponseWriter) {
	secure := false
	if s != nil && s.browserLogin != nil {
		secure = securePublicURL(s.browserLogin.PublicURL)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     stateCookieName,
		Value:    "",
		Path:     stateCookiePath,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
	})
}

func (s *Server) authenticateSession(r *http.Request) (*auth.UserIdentity, bool) {
	if !s.loginEnabled() || s.store == nil {
		return nil, false
	}
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return nil, false
	}
	payload, ok := parseSessionCookieValue(cookie.Value, s.browserLogin.InternalSecret, time.Now())
	if !ok {
		return nil, false
	}
	user, err := s.store.GetUserBySubject(r.Context(), payload.Subject)
	if err != nil {
		return nil, false
	}
	orgName, roleName := resolveIdentityOrgRole(r.Context(), s.store, user)
	return &auth.UserIdentity{
		Subject:  user.Subject,
		Username: user.Username,
		Email:    user.Email,
		IsAdmin:  user.IsAdmin,
		OrgName:  orgName,
		Role:     roleName,
	}, true
}

func signPayload(secret string, payload any) (string, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	encoded := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(encoded))
	sig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encoded + "." + sig, nil
}

func verifyPayload(secret, value string, dest any) error {
	parts := strings.Split(value, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return errors.New("malformed signed cookie")
	}
	gotSig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return errors.New("malformed cookie signature")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(parts[0]))
	wantSig := mac.Sum(nil)
	if subtle.ConstantTimeCompare(gotSig, wantSig) != 1 {
		return errors.New("invalid cookie signature")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return errors.New("malformed cookie payload")
	}
	if err := json.Unmarshal(raw, dest); err != nil {
		return errors.New("malformed cookie payload")
	}
	return nil
}

func newSessionCookieValue(secret, subject string, expiresAt time.Time) (string, error) {
	return signPayload(secret, sessionPayload{Subject: subject, ExpiresAt: expiresAt.Unix()})
}

func parseSessionCookieValue(value, secret string, now time.Time) (sessionPayload, bool) {
	var payload sessionPayload
	if err := verifyPayload(secret, value, &payload); err != nil {
		return payload, false
	}
	if strings.TrimSpace(payload.Subject) == "" || payload.ExpiresAt <= 0 || !now.Before(time.Unix(payload.ExpiresAt, 0)) {
		return payload, false
	}
	return payload, true
}

func parseStateCookieValue(value, secret string, now time.Time) (statePayload, bool) {
	var payload statePayload
	if err := verifyPayload(secret, value, &payload); err != nil {
		return payload, false
	}
	if payload.State == "" || payload.Nonce == "" || payload.CodeVerifier == "" ||
		payload.ExpiresAt <= 0 || !now.Before(time.Unix(payload.ExpiresAt, 0)) {
		return payload, false
	}
	payload.ReturnTo = safeReturnTo(payload.ReturnTo)
	return payload, true
}

func randomURLToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func safeReturnTo(raw string) string {
	if raw == "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") {
		return "/"
	}
	if strings.Contains(raw, "\\") || strings.ContainsAny(raw, "\r\n") {
		return "/"
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || strings.HasPrefix(u.Path, "//") {
		return "/"
	}
	return raw
}

func securePublicURL(publicURL string) bool {
	u, err := url.Parse(publicURL)
	return err == nil && strings.EqualFold(u.Scheme, "https")
}

func validProviderEndpoint(raw string) bool {
	if strings.ContainsAny(raw, "\r\n") || strings.Contains(raw, "#") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return (scheme == "http" || scheme == "https") && u.Host != "" && u.User == nil && u.Fragment == ""
}

func providerEndpointAllowed(raw, issuer string) bool {
	if !validProviderEndpoint(raw) {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	issuerURL, err := url.Parse(issuer)
	if err != nil {
		return false
	}
	switch strings.ToLower(issuerURL.Scheme) {
	case "https":
		return strings.EqualFold(u.Scheme, "https")
	case "http":
		return true
	default:
		return false
	}
}

func originMatchesPublicURL(origin, publicURL string) bool {
	origin = strings.TrimSpace(origin)
	if origin == "" || publicURL == "" || strings.Contains(origin, "#") {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme == "" || u.Host == "" || u.Path != "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.User != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	p, err := url.Parse(publicURL)
	if err != nil || p.Scheme == "" || p.Host == "" {
		return false
	}
	if scheme != strings.ToLower(p.Scheme) {
		return false
	}
	return auth.CanonicalURLHost(u) == auth.CanonicalURLHost(p)
}

func requiresOriginCheck(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

func writeBadOIDCState(w http.ResponseWriter) {
	problem.Write(w, &problem.Problem{
		Type:   "about:blank",
		Title:  "Bad Request",
		Status: http.StatusBadRequest,
		Detail: "Invalid or missing OIDC state",
	})
}

func writeLoginInternalError(w http.ResponseWriter) {
	problem.Write(w, &problem.Problem{
		Type:   "about:blank",
		Title:  "Internal Server Error",
		Status: http.StatusInternalServerError,
		Detail: "Failed to complete browser login",
	})
}
