package identity_test

import (
	"bytes"
	"context"
	"crypto"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/abn/relay/internal/api"
	apigen "github.com/abn/relay/internal/api/gen"
	"github.com/abn/relay/internal/auth"
	storegen "github.com/abn/relay/internal/store/gen"
)

// browserMockIdP is an in-test stand-in for an external OIDC provider. It
// serves discovery, JWKS, authorization, token, and logout metadata for the
// browser authorization-code + PKCE flow; it is not a real provider.
type browserMockIdP struct {
	privKey *rsa.PrivateKey
	kid     string
	server  *httptest.Server

	mu                   sync.Mutex
	expectedCode         string
	expectedChallenge    string
	expectedNonce        string
	expectedRedirectURI  string
	expectedClientID     string
	expectedClientSecret string
	tokenOverride        map[string]any
	tokenRedirectTo      string
	tokenRedirectStatus  int
	tokenCalls           int
	redirectTargetCalls  int
	lastTokenForm        url.Values
}

func newBrowserMockIdP(t *testing.T) *browserMockIdP {
	t.Helper()
	t.Logf("identity provider: in-test browserMockIdP stand-in (not a real external OIDC provider)")

	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	m := &browserMockIdP{privKey: priv, kid: "browser-test-key"}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer":                 base,
			"jwks_uri":               base + "/jwks.json",
			"authorization_endpoint": base + "/oauth/authorize",
			"token_endpoint":         base + "/oauth/token",
			"end_session_endpoint":   base + "/oauth/logout",
		})
	})
	mux.HandleFunc("/jwks.json", func(w http.ResponseWriter, _ *http.Request) {
		nStr := base64.RawURLEncoding.EncodeToString(priv.N.Bytes())
		eStr := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(priv.E)).Bytes())
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{
				{
					"kty": "RSA",
					"kid": m.kid,
					"n":   nStr,
					"e":   eStr,
					"alg": "RS256",
					"use": "sig",
				},
			},
		})
	})
	mux.HandleFunc("/oauth/authorize", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("browser mock authorization endpoint"))
	})
	mux.HandleFunc("/oauth/logout", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/oauth/token-target", func(w http.ResponseWriter, _ *http.Request) {
		m.mu.Lock()
		m.redirectTargetCalls++
		m.mu.Unlock()
		w.WriteHeader(http.StatusInternalServerError)
	})
	mux.HandleFunc("/oauth/token", m.handleToken)

	m.server = httptest.NewServer(mux)
	t.Cleanup(m.server.Close)
	return m
}

func (m *browserMockIdP) expectAuthorization(t *testing.T, code, challenge, nonce, redirectURI, clientID, clientSecret string) {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expectedCode = code
	m.expectedChallenge = challenge
	m.expectedNonce = nonce
	m.expectedRedirectURI = redirectURI
	m.expectedClientID = clientID
	m.expectedClientSecret = clientSecret
}

func (m *browserMockIdP) setTokenOverride(overrides map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokenOverride = overrides
}

func (m *browserMockIdP) setTokenRedirect(status int, target string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tokenRedirectStatus = status
	m.tokenRedirectTo = target
}

func (m *browserMockIdP) redirectTargetCallsCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.redirectTargetCalls
}

func (m *browserMockIdP) tokenCallsCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.tokenCalls
}

func (m *browserMockIdP) recordedTokenForm() url.Values {
	m.mu.Lock()
	defer m.mu.Unlock()
	copied := url.Values{}
	for k, v := range m.lastTokenForm {
		copied[k] = append([]string(nil), v...)
	}
	return copied
}

func (m *browserMockIdP) handleToken(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	form := r.PostForm

	m.mu.Lock()
	m.tokenCalls++
	m.lastTokenForm = form
	expectedCode := m.expectedCode
	expectedChallenge := m.expectedChallenge
	expectedNonce := m.expectedNonce
	expectedRedirectURI := m.expectedRedirectURI
	expectedClientID := m.expectedClientID
	expectedClientSecret := m.expectedClientSecret
	overrides := m.tokenOverride
	redirectTo := m.tokenRedirectTo
	redirectStatus := m.tokenRedirectStatus
	m.mu.Unlock()

	verifier := form.Get("code_verifier")
	computedChallenge := ""
	if verifier != "" {
		sum := sha256.Sum256([]byte(verifier))
		computedChallenge = base64.RawURLEncoding.EncodeToString(sum[:])
	}
	if form.Get("grant_type") != "authorization_code" ||
		form.Get("code") != expectedCode ||
		form.Get("redirect_uri") != expectedRedirectURI ||
		form.Get("client_id") != expectedClientID ||
		expectedChallenge == "" ||
		computedChallenge != expectedChallenge ||
		form.Get("client_secret") != expectedClientSecret {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"error":             "invalid_grant",
			"error_description": "browser mock token request did not match expectations",
		})
		return
	}

	if redirectTo != "" {
		if redirectStatus == 0 {
			redirectStatus = http.StatusTemporaryRedirect
		}
		w.Header().Set("Location", redirectTo)
		w.WriteHeader(redirectStatus)
		return
	}

	claims := map[string]any{
		"sub":                "browser-alice-sub",
		"email":              "alice@example.org",
		"email_verified":     true,
		"preferred_username": "alice",
		"iss":                m.server.URL,
		"aud":                expectedClientID,
		"nonce":              expectedNonce,
		"exp":                time.Now().Add(time.Hour).Unix(),
	}
	for k, v := range overrides {
		if v == nil {
			delete(claims, k)
			continue
		}
		claims[k] = v
	}
	idToken, err := m.signToken(claims)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"id_token":     idToken,
		"access_token": "access-token-should-not-be-stored",
		"token_type":   "Bearer",
		"expires_in":   3600,
	})
}

func (m *browserMockIdP) mintToken(t *testing.T, claims map[string]any) string {
	t.Helper()
	token, err := m.signToken(claims)
	if err != nil {
		t.Fatalf("SignPKCS1v15: %v", err)
	}
	return token
}

func (m *browserMockIdP) signToken(claims map[string]any) (string, error) {
	header := map[string]string{"alg": "RS256", "kid": m.kid, "typ": "JWT"}
	hBytes, _ := json.Marshal(header)
	pBytes, _ := json.Marshal(claims)
	content := base64.RawURLEncoding.EncodeToString(hBytes) + "." + base64.RawURLEncoding.EncodeToString(pBytes)
	hashed := sha256.Sum256([]byte(content))
	sig, err := rsa.SignPKCS1v15(rand.Reader, m.privKey, crypto.SHA256, hashed[:])
	if err != nil {
		return "", err
	}
	return content + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}

type browserLoginEnv struct {
	idp            *browserMockIdP
	store          *memoryStore
	ts             *httptest.Server
	client         *http.Client
	secret         string
	publicURL      string
	clientID       string
	clientSecret   string
	bearerAudience string
}

func newBrowserLoginEnv(t *testing.T, seedDomainClaim bool) *browserLoginEnv {
	t.Helper()
	idp := newBrowserMockIdP(t)
	store := newMemoryStore()
	if seedDomainClaim {
		ctx := context.Background()
		org, err := store.UpsertOrganisation(ctx, "example")
		if err != nil {
			t.Fatalf("UpsertOrganisation: %v", err)
		}
		if _, err := store.CreateDomainClaim(ctx, storegen.CreateDomainClaimParams{
			OrganisationID: org.ID,
			Domain:         "example.org",
		}); err != nil {
			t.Fatalf("CreateDomainClaim: %v", err)
		}
	}

	env := &browserLoginEnv{
		idp:            idp,
		store:          store,
		secret:         "internal-browser-secret",
		publicURL:      "http://relay.example.org",
		clientID:       "relay-browser",
		clientSecret:   "relay-browser-secret",
		bearerAudience: "relay-api",
		client: &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}

	bearerValidator := auth.NewOIDCValidator(idp.server.URL, env.bearerAudience, idp.server.Client())
	loginValidator := auth.NewOIDCValidator(idp.server.URL, env.clientID, idp.server.Client())
	if err := loginValidator.Init(context.Background()); err != nil {
		t.Fatalf("login validator Init: %v", err)
	}

	srv := api.NewServer(&dummyRouter{}, store, slog.Default())
	srv.WithAuth(true, bearerValidator)
	srv.WithBrowserLogin(api.BrowserLoginConfig{
		Provider:       loginValidator,
		ClientID:       env.clientID,
		ClientSecret:   env.clientSecret,
		PublicURL:      env.publicURL,
		InternalSecret: env.secret,
	})
	env.ts = httptest.NewServer(api.NewHandler(store, srv))
	t.Cleanup(env.ts.Close)
	return env
}

func findCookie(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func decodeSignedPayload(t *testing.T, value string) map[string]any {
	t.Helper()
	parts := strings.Split(value, ".")
	if len(parts) != 2 {
		t.Fatalf("signed cookie has %d parts, want 2", len(parts))
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode cookie payload: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("decode cookie payload JSON: %v", err)
	}
	return payload
}

type browserLoginStart struct {
	authorizationURL *url.URL
	stateCookie      *http.Cookie
	state            string
	nonce            string
	challenge        string
}

func (e *browserLoginEnv) startLogin(t *testing.T, returnTo string) browserLoginStart {
	t.Helper()
	loginPath := "/auth/login"
	if returnTo != "" {
		loginPath += "?return_to=" + url.QueryEscape(returnTo)
	}
	resp, err := e.client.Get(e.ts.URL + loginPath)
	if err != nil {
		t.Fatalf("GET /auth/login: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	requireAuthHeaders(t, resp)
	if resp.StatusCode != http.StatusFound {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("GET /auth/login status = %d, want 302: %s", resp.StatusCode, string(body))
	}
	location := resp.Header.Get("Location")
	u, err := url.Parse(location)
	if err != nil {
		t.Fatalf("parse authorization redirect %q: %v", location, err)
	}
	if !strings.HasPrefix(location, e.idp.server.URL+"/oauth/authorize?") {
		t.Fatalf("authorization redirect = %q, want provider authorization endpoint", location)
	}
	stateCookie := findCookie(resp.Cookies(), "relay_oidc_state")
	if stateCookie == nil {
		t.Fatalf("login response did not set state cookie: %v", resp.Cookies())
	}
	q := u.Query()
	if q.Get("response_type") != "code" {
		t.Errorf("response_type = %q, want code", q.Get("response_type"))
	}
	if q.Get("client_id") != e.clientID {
		t.Errorf("client_id = %q, want %q", q.Get("client_id"), e.clientID)
	}
	if q.Get("redirect_uri") != e.publicURL+"/auth/callback" {
		t.Errorf("redirect_uri = %q, want %q", q.Get("redirect_uri"), e.publicURL+"/auth/callback")
	}
	if q.Get("scope") != "openid profile email" {
		t.Errorf("scope = %q, want openid profile email", q.Get("scope"))
	}
	if q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256" {
		t.Errorf("PKCE params = challenge %q method %q", q.Get("code_challenge"), q.Get("code_challenge_method"))
	}
	if stateCookie.HttpOnly != true || stateCookie.Path != "/auth" || stateCookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("state cookie attributes = %+v", stateCookie)
	}
	if stateCookie.Secure {
		t.Errorf("state cookie Secure = true, want false for http public URL")
	}
	if stateCookie.MaxAge < 500 || stateCookie.MaxAge > 700 {
		t.Errorf("state cookie MaxAge = %d, want about 600", stateCookie.MaxAge)
	}
	payload := decodeSignedPayload(t, stateCookie.Value)
	if payload["state"] != q.Get("state") || payload["nonce"] != q.Get("nonce") {
		t.Errorf("state cookie payload does not match authorization params: %v", payload)
	}
	if payload["verifier"] == nil || payload["verifier"] == "" {
		t.Error("state cookie payload missing PKCE verifier")
	}
	if payload["return_to"] == nil {
		t.Error("state cookie payload missing return_to")
	}
	return browserLoginStart{
		authorizationURL: u,
		stateCookie:      stateCookie,
		state:            q.Get("state"),
		nonce:            q.Get("nonce"),
		challenge:        q.Get("code_challenge"),
	}
}

func (e *browserLoginEnv) prepareIdP(t *testing.T, start browserLoginStart, code string) {
	t.Helper()
	e.idp.expectAuthorization(t, code, start.challenge, start.nonce, e.publicURL+"/auth/callback", e.clientID, e.clientSecret)
}

func (e *browserLoginEnv) callCallback(t *testing.T, query url.Values, cookies ...*http.Cookie) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, e.ts.URL+"/auth/callback?"+query.Encode(), nil)
	if err != nil {
		t.Fatalf("new callback request: %v", err)
	}
	for _, c := range cookies {
		if c != nil {
			req.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		}
	}
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatalf("GET /auth/callback: %v", err)
	}
	return resp
}

func requireAuthHeaders(t *testing.T, resp *http.Response) {
	t.Helper()
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	if got := resp.Header.Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q, want no-referrer", got)
	}
}

func requireProblem(t *testing.T, resp *http.Response, wantStatus int) string {
	t.Helper()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		t.Fatalf("status = %d, want %d: %s", resp.StatusCode, wantStatus, string(body))
	}
	if !strings.Contains(resp.Header.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("Content-Type = %q, want application/problem+json", resp.Header.Get("Content-Type"))
	}
	if resp.Header.Get("Location") != "" {
		t.Fatalf("problem response unexpectedly redirected to %q", resp.Header.Get("Location"))
	}
	return string(body)
}

func requireStateCleared(t *testing.T, resp *http.Response) {
	t.Helper()
	cleared := findCookie(resp.Cookies(), "relay_oidc_state")
	if cleared == nil {
		t.Fatalf("state cookie was not cleared: %v", resp.Cookies())
	}
	if cleared.MaxAge >= 0 && !cleared.Expires.Before(time.Now()) {
		t.Fatalf("state cookie not expired: %+v", cleared)
	}
}

func requireNoSessionSet(t *testing.T, resp *http.Response) {
	t.Helper()
	if c := findCookie(resp.Cookies(), "relay_session"); c != nil {
		t.Fatalf("unexpected session cookie set: %+v", c)
	}
}

func (e *browserLoginEnv) completeLogin(t *testing.T, code string) *http.Cookie {
	t.Helper()
	start := e.startLogin(t, "/")
	e.prepareIdP(t, start, code)
	q := url.Values{"code": {code}, "state": {start.state}}
	resp := e.callCallback(t, q, start.stateCookie)
	defer func() { _ = resp.Body.Close() }()
	requireAuthHeaders(t, resp)
	if resp.StatusCode != http.StatusFound {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("callback status = %d, want 302: %s", resp.StatusCode, string(body))
	}
	session := findCookie(resp.Cookies(), "relay_session")
	if session == nil {
		t.Fatalf("callback did not set session cookie: %v", resp.Cookies())
	}
	return session
}

func TestBrowserLogin_AuthorizationCodeFlowSessionAndLogout(t *testing.T) {
	env := newBrowserLoginEnv(t, true)

	statusResp, err := env.client.Get(env.ts.URL + "/auth/status")
	if err != nil {
		t.Fatalf("GET /auth/status: %v", err)
	}
	var status struct {
		LoginEnabled  bool `json:"loginEnabled"`
		Authenticated bool `json:"authenticated"`
	}
	requireAuthHeaders(t, statusResp)
	if err := json.NewDecoder(statusResp.Body).Decode(&status); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	_ = statusResp.Body.Close()
	if !status.LoginEnabled || status.Authenticated {
		t.Fatalf("initial status = %+v, want loginEnabled true authenticated false", status)
	}

	start := env.startLogin(t, "/workflows?view=active")
	env.prepareIdP(t, start, "browser-code-1")

	callbackResp := env.callCallback(t, url.Values{
		"code":  {"browser-code-1"},
		"state": {start.state},
	}, start.stateCookie)
	callbackBody, _ := io.ReadAll(callbackResp.Body)
	_ = callbackResp.Body.Close()
	requireAuthHeaders(t, callbackResp)
	if callbackResp.StatusCode != http.StatusFound {
		t.Fatalf("callback status = %d, want 302: %s", callbackResp.StatusCode, string(callbackBody))
	}
	if got := callbackResp.Header.Get("Location"); got != "/workflows?view=active" {
		t.Errorf("callback redirect = %q, want /workflows?view=active", got)
	}
	requireStateCleared(t, callbackResp)
	session := findCookie(callbackResp.Cookies(), "relay_session")
	if session == nil {
		t.Fatalf("callback did not set session cookie: %v", callbackResp.Cookies())
	}
	if session.Path != "/" || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode || session.Secure {
		t.Errorf("session cookie attributes = %+v", session)
	}
	if session.MaxAge < 12*3600-60 || session.MaxAge > 12*3600+60 {
		t.Errorf("session cookie MaxAge = %d, want about 12 hours", session.MaxAge)
	}

	tokenForm := env.idp.recordedTokenForm()
	if tokenForm.Get("code") != "browser-code-1" {
		t.Errorf("token exchange code = %q, want browser-code-1", tokenForm.Get("code"))
	}
	if tokenForm.Get("code_verifier") == "" {
		t.Error("token exchange missing PKCE code_verifier")
	}
	if tokenForm.Get("redirect_uri") != env.publicURL+"/auth/callback" {
		t.Errorf("token exchange redirect_uri = %q", tokenForm.Get("redirect_uri"))
	}
	if tokenForm.Get("client_id") != env.clientID || tokenForm.Get("client_secret") != env.clientSecret {
		t.Errorf("token exchange client credentials = (%q, %q)", tokenForm.Get("client_id"), tokenForm.Get("client_secret"))
	}
	if env.idp.tokenCallsCount() != 1 {
		t.Errorf("token endpoint calls = %d, want 1", env.idp.tokenCallsCount())
	}

	payload := decodeSignedPayload(t, session.Value)
	if payload["sub"] != "browser-alice-sub" || payload["exp"] == nil {
		t.Errorf("session payload = %v, want subject and expiry", payload)
	}
	if len(payload) != 2 {
		t.Errorf("session payload has fields %v, want only sub and exp", payload)
	}
	if strings.Contains(session.Value, "access-token-should-not-be-stored") || strings.Contains(session.Value, "id_token") {
		t.Error("session cookie contains provider tokens")
	}

	// Status reports the signed session without a database lookup.
	authStatusReq, _ := http.NewRequest(http.MethodGet, env.ts.URL+"/auth/status", nil)
	authStatusReq.AddCookie(&http.Cookie{Name: session.Name, Value: session.Value})
	authStatusResp, err := env.client.Do(authStatusReq)
	if err != nil {
		t.Fatalf("GET /auth/status with session: %v", err)
	}
	requireAuthHeaders(t, authStatusResp)
	_ = json.NewDecoder(authStatusResp.Body).Decode(&status)
	_ = authStatusResp.Body.Close()
	if !status.LoginEnabled || !status.Authenticated {
		t.Fatalf("authenticated status = %+v, want loginEnabled true authenticated true", status)
	}

	// The session cookie authenticates API requests and uses shared OIDC
	// provisioning rules, including domain-claim enrollment.
	req, _ := http.NewRequest(http.MethodGet, env.ts.URL+"/v2/users/me", nil)
	req.AddCookie(&http.Cookie{Name: session.Name, Value: session.Value})
	meResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /v2/users/me with session: %v", err)
	}
	if meResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(meResp.Body)
		_ = meResp.Body.Close()
		t.Fatalf("GET /v2/users/me status = %d: %s", meResp.StatusCode, string(body))
	}
	var profile apigen.UserProfile
	if err := json.NewDecoder(meResp.Body).Decode(&profile); err != nil {
		t.Fatalf("decode profile: %v", err)
	}
	_ = meResp.Body.Close()
	if profile.Name != "alice" || profile.Email != "alice@example.org" {
		t.Errorf("profile = %+v, want alice/alice@example.org", profile)
	}
	if profile.OrgName != "example" {
		t.Errorf("profile.OrgName = %q, want claimed org example", profile.OrgName)
	}
	if profile.Role == nil || profile.Role.Name != auth.RoleViewer {
		t.Errorf("profile.Role = %+v, want viewer", profile.Role)
	}

	// Bearer validation still uses RELAY_OIDC_AUDIENCE, which differs from the
	// browser login client ID.
	bearerToken := env.idp.mintToken(t, map[string]any{
		"sub":                "bearer-bob-sub",
		"email":              "bob@example.org",
		"preferred_username": "bob",
		"iss":                env.idp.server.URL,
		"aud":                env.bearerAudience,
		"exp":                time.Now().Add(time.Hour).Unix(),
	})
	bearerReq, _ := http.NewRequest(http.MethodGet, env.ts.URL+"/v2/users/me", nil)
	bearerReq.Header.Set("Authorization", "Bearer "+bearerToken)
	bearerReq.AddCookie(&http.Cookie{Name: session.Name, Value: session.Value})
	bearerResp, err := http.DefaultClient.Do(bearerReq)
	if err != nil {
		t.Fatalf("GET /v2/users/me with bearer: %v", err)
	}
	if bearerResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(bearerResp.Body)
		_ = bearerResp.Body.Close()
		t.Fatalf("bearer GET status = %d: %s", bearerResp.StatusCode, string(body))
	}
	var bearerProfile apigen.UserProfile
	if err := json.NewDecoder(bearerResp.Body).Decode(&bearerProfile); err != nil {
		t.Fatalf("decode bearer profile: %v", err)
	}
	_ = bearerResp.Body.Close()
	if bearerProfile.Name != "bob" {
		t.Errorf("bearer profile.Name = %q, want bob (bearer precedence over session cookie)", bearerProfile.Name)
	}

	// Logout with a matching Origin clears the session cookie and returns 204.
	logoutReq, _ := http.NewRequest(http.MethodPost, env.ts.URL+"/auth/logout", nil)
	logoutReq.Header.Set("Origin", env.publicURL)
	logoutResp, err := env.client.Do(logoutReq)
	if err != nil {
		t.Fatalf("POST /auth/logout: %v", err)
	}
	requireAuthHeaders(t, logoutResp)
	_ = logoutResp.Body.Close()
	if logoutResp.StatusCode != http.StatusNoContent {
		t.Fatalf("logout status = %d, want 204", logoutResp.StatusCode)
	}
	clearedSession := findCookie(logoutResp.Cookies(), "relay_session")
	if clearedSession == nil || clearedSession.MaxAge >= 0 {
		t.Fatalf("logout did not clear session cookie: %+v", logoutResp.Cookies())
	}
}

func TestBrowserLogin_StateValidationClearsStateCookie(t *testing.T) {
	env := newBrowserLoginEnv(t, false)

	t.Run("missing state cookie", func(t *testing.T) {
		start := env.startLogin(t, "/")
		env.prepareIdP(t, start, "code-missing-cookie")
		resp := env.callCallback(t, url.Values{"code": {"code-missing-cookie"}, "state": {start.state}})
		defer func() { _ = resp.Body.Close() }()
		requireAuthHeaders(t, resp)
		requireProblem(t, resp, http.StatusBadRequest)
		requireStateCleared(t, resp)
		requireNoSessionSet(t, resp)
	})

	t.Run("mismatched state", func(t *testing.T) {
		start := env.startLogin(t, "/")
		env.prepareIdP(t, start, "code-wrong-state")
		resp := env.callCallback(t, url.Values{"code": {"code-wrong-state"}, "state": {"wrong-state"}}, start.stateCookie)
		defer func() { _ = resp.Body.Close() }()
		requireAuthHeaders(t, resp)
		requireProblem(t, resp, http.StatusBadRequest)
		requireStateCleared(t, resp)
		requireNoSessionSet(t, resp)
	})

	t.Run("missing state query", func(t *testing.T) {
		start := env.startLogin(t, "/")
		env.prepareIdP(t, start, "code-no-state")
		resp := env.callCallback(t, url.Values{"code": {"code-no-state"}}, start.stateCookie)
		defer func() { _ = resp.Body.Close() }()
		requireAuthHeaders(t, resp)
		requireProblem(t, resp, http.StatusBadRequest)
		requireStateCleared(t, resp)
		requireNoSessionSet(t, resp)
	})

	if calls := env.idp.tokenCallsCount(); calls != 0 {
		t.Errorf("token endpoint called %d times for invalid state, want 0", calls)
	}
}

func TestBrowserLogin_UnsafeReturnToDefaultsToRoot(t *testing.T) {
	env := newBrowserLoginEnv(t, false)
	unsafe := []string{
		"https://evil.example/steal",
		"//evil.example/steal",
		"/\\evil.example/steal",
		"javascript:alert(1)",
	}
	for i, target := range unsafe {
		t.Run(target, func(t *testing.T) {
			start := env.startLogin(t, target)
			code := fmt.Sprintf("code-unsafe-%d", i)
			env.prepareIdP(t, start, code)
			resp := env.callCallback(t, url.Values{"code": {code}, "state": {start.state}}, start.stateCookie)
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusFound {
				t.Fatalf("callback status = %d, want 302: %s", resp.StatusCode, string(body))
			}
			if got := resp.Header.Get("Location"); got != "/" {
				t.Errorf("unsafe return_to redirected to %q, want /", got)
			}
			if findCookie(resp.Cookies(), "relay_session") == nil {
				t.Fatal("successful callback did not set session cookie")
			}
		})
	}
}

func TestBrowserLogin_ProviderErrorReturnsProblem(t *testing.T) {
	env := newBrowserLoginEnv(t, false)
	start := env.startLogin(t, "/")
	resp := env.callCallback(t, url.Values{
		"error": {"access_denied"},
		"state": {start.state},
	}, start.stateCookie)
	defer func() { _ = resp.Body.Close() }()
	requireAuthHeaders(t, resp)
	problemBody := requireProblem(t, resp, http.StatusBadRequest)
	if !strings.Contains(problemBody, "OIDC provider returned an error") {
		t.Errorf("problem body = %s, want provider error detail", problemBody)
	}
	requireStateCleared(t, resp)
	requireNoSessionSet(t, resp)
	if calls := env.idp.tokenCallsCount(); calls != 0 {
		t.Errorf("token endpoint called %d times for provider error, want 0", calls)
	}
}

func TestBrowserLogin_RejectsInvalidIdToken(t *testing.T) {
	cases := []struct {
		name      string
		overrides map[string]any
	}{
		{name: "wrong audience", overrides: map[string]any{"aud": "someone-else"}},
		{name: "wrong nonce", overrides: map[string]any{"nonce": "different-nonce"}},
		{name: "missing expiry", overrides: map[string]any{"exp": nil}},
		{name: "missing subject", overrides: map[string]any{"sub": nil}},
		{name: "empty subject", overrides: map[string]any{"sub": ""}},
		{name: "whitespace subject", overrides: map[string]any{"sub": "   "}},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := newBrowserLoginEnv(t, false)
			env.idp.setTokenOverride(tc.overrides)
			start := env.startLogin(t, "/")
			code := fmt.Sprintf("code-invalid-token-%d", i)
			env.prepareIdP(t, start, code)
			resp := env.callCallback(t, url.Values{"code": {code}, "state": {start.state}}, start.stateCookie)
			defer func() { _ = resp.Body.Close() }()
			requireAuthHeaders(t, resp)
			requireProblem(t, resp, http.StatusBadRequest)
			requireStateCleared(t, resp)
			requireNoSessionSet(t, resp)
		})
	}
}

func TestBrowserLogin_SessionSignatureAndExpiry(t *testing.T) {
	env := newBrowserLoginEnv(t, false)
	session := env.completeLogin(t, "code-session-check")

	tampered := session.Value[:len(session.Value)-1] + "A"
	if tampered == session.Value {
		tampered = session.Value[:len(session.Value)-1] + "B"
	}
	parts := strings.Split(session.Value, ".")
	if len(parts) == 2 {
		sig := parts[1]
		replacement := "A"
		if sig[0] == 'A' {
			replacement = "B"
		}
		tampered = parts[0] + "." + replacement + sig[1:]
	}

	tests := []struct {
		name  string
		value string
	}{
		{name: "tampered signature", value: tampered},
		{name: "expired session", value: signTestSessionCookie(t, env.secret, "browser-alice-sub", time.Now().Add(-time.Minute).Unix())},
		{name: "missing user", value: signTestSessionCookie(t, env.secret, "deleted-user-sub", time.Now().Add(time.Hour).Unix())},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req, _ := http.NewRequest(http.MethodGet, env.ts.URL+"/v2/users/me", nil)
			req.AddCookie(&http.Cookie{Name: "relay_session", Value: tc.value})
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("GET /v2/users/me: %v", err)
			}
			defer func() { _ = resp.Body.Close() }()
			requireProblem(t, resp, http.StatusUnauthorized)
		})
	}
}

func signTestSessionCookie(t *testing.T, secret, subject string, exp int64) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"sub": subject, "exp": exp})
	if err != nil {
		t.Fatalf("marshal session payload: %v", err)
	}
	encoded := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(encoded))
	return encoded + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func TestBrowserLogin_LogoutWhenLoginDisabled(t *testing.T) {
	idp := newBrowserMockIdP(t)
	store := newMemoryStore()
	validator := auth.NewOIDCValidator(idp.server.URL, "relay-api", idp.server.Client())
	ts := setupServer(store, true, validator)
	defer ts.Close()

	req, err := http.NewRequest(http.MethodPost, ts.URL+"/auth/logout", nil)
	if err != nil {
		t.Fatalf("new logout request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /auth/logout: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	requireAuthHeaders(t, resp)
	if resp.StatusCode != http.StatusNoContent {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("logout status = %d, want 204: %s", resp.StatusCode, string(body))
	}
	cleared := findCookie(resp.Cookies(), "relay_session")
	if cleared == nil || cleared.MaxAge >= 0 {
		t.Fatalf("logout without browser login did not clear session cookie: %+v", resp.Cookies())
	}
}

func TestBrowserLogin_LogoutOriginGuard(t *testing.T) {
	env := newBrowserLoginEnv(t, false)
	session := env.completeLogin(t, "code-logout-csrf")

	postLogout := func(origin string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, env.ts.URL+"/auth/logout", nil)
		if err != nil {
			t.Fatalf("new logout request: %v", err)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		req.AddCookie(&http.Cookie{Name: session.Name, Value: session.Value})
		resp, err := env.client.Do(req)
		if err != nil {
			t.Fatalf("POST /auth/logout: %v", err)
		}
		return resp
	}

	t.Run("missing origin", func(t *testing.T) {
		resp := postLogout("")
		defer func() { _ = resp.Body.Close() }()
		requireAuthHeaders(t, resp)
		requireProblem(t, resp, http.StatusForbidden)
		if c := findCookie(resp.Cookies(), "relay_session"); c != nil {
			t.Fatalf("rejected logout must not clear the session cookie: %+v", c)
		}
	})
	t.Run("cross origin", func(t *testing.T) {
		resp := postLogout("https://evil.example")
		defer func() { _ = resp.Body.Close() }()
		requireAuthHeaders(t, resp)
		requireProblem(t, resp, http.StatusForbidden)
		if c := findCookie(resp.Cookies(), "relay_session"); c != nil {
			t.Fatalf("rejected logout must not clear the session cookie: %+v", c)
		}
	})
	t.Run("same origin", func(t *testing.T) {
		resp := postLogout(env.publicURL)
		defer func() { _ = resp.Body.Close() }()
		requireAuthHeaders(t, resp)
		if resp.StatusCode != http.StatusNoContent {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("same-origin logout status = %d, want 204: %s", resp.StatusCode, string(body))
		}
		cleared := findCookie(resp.Cookies(), "relay_session")
		if cleared == nil || cleared.MaxAge >= 0 {
			t.Fatalf("same-origin logout did not clear session cookie: %+v", resp.Cookies())
		}
	})
}

func TestBrowserLogin_TokenExchangeDoesNotFollowRedirects(t *testing.T) {
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		t.Run(fmt.Sprintf("status %d", status), func(t *testing.T) {
			env := newBrowserLoginEnv(t, false)
			env.idp.setTokenRedirect(status, env.idp.server.URL+"/oauth/token-target")
			start := env.startLogin(t, "/")
			env.prepareIdP(t, start, "code-token-redirect")
			resp := env.callCallback(t, url.Values{
				"code":  {"code-token-redirect"},
				"state": {start.state},
			}, start.stateCookie)
			defer func() { _ = resp.Body.Close() }()
			requireAuthHeaders(t, resp)
			requireProblem(t, resp, http.StatusBadGateway)
			requireStateCleared(t, resp)
			requireNoSessionSet(t, resp)
			if calls := env.idp.tokenCallsCount(); calls != 1 {
				t.Errorf("token endpoint calls = %d, want 1", calls)
			}
			if calls := env.idp.redirectTargetCallsCount(); calls != 0 {
				t.Errorf("redirect target calls = %d, want 0 (credentials must not be replayed)", calls)
			}
		})
	}
}

func TestBrowserLogin_CsrfOriginGuard(t *testing.T) {
	env := newBrowserLoginEnv(t, false)
	session := env.completeLogin(t, "code-csrf")

	putApp := func(origin string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(http.MethodPut, env.ts.URL+"/v2/orgs/alice/apps/demo", bytes.NewBufferString(`{}`))
		if err != nil {
			t.Fatalf("new PUT request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		req.AddCookie(&http.Cookie{Name: session.Name, Value: session.Value})
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("PUT app: %v", err)
		}
		return resp
	}

	t.Run("missing origin", func(t *testing.T) {
		resp := putApp("")
		defer func() { _ = resp.Body.Close() }()
		requireProblem(t, resp, http.StatusForbidden)
	})
	t.Run("cross origin", func(t *testing.T) {
		resp := putApp("https://evil.example")
		defer func() { _ = resp.Body.Close() }()
		requireProblem(t, resp, http.StatusForbidden)
	})
	t.Run("same origin", func(t *testing.T) {
		resp := putApp(env.publicURL)
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusNoContent {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("same-origin PUT status = %d, want 204: %s", resp.StatusCode, string(body))
		}
	})
	t.Run("bearer request unaffected", func(t *testing.T) {
		token := env.idp.mintToken(t, map[string]any{
			"sub":                "bearer-carol-sub",
			"email":              "carol@example.org",
			"preferred_username": "carol",
			"iss":                env.idp.server.URL,
			"aud":                env.bearerAudience,
			"exp":                time.Now().Add(time.Hour).Unix(),
		})
		req, _ := http.NewRequest(http.MethodPut, env.ts.URL+"/v2/orgs/carol/apps/demo", bytes.NewBufferString(`{}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("PUT with bearer: %v", err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusNoContent {
			body, _ := io.ReadAll(resp.Body)
			t.Fatalf("bearer PUT status = %d, want 204: %s", resp.StatusCode, string(body))
		}
	})
}
