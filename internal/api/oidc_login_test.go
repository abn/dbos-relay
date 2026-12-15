package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/abn/relay/internal/auth"
	"github.com/abn/relay/internal/problem"
)

func TestSafeReturnTo(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{raw: "", want: "/"},
		{raw: "/", want: "/"},
		{raw: "/workflows?view=active", want: "/workflows?view=active"},
		{raw: "https://evil.example/steal", want: "/"},
		{raw: "//evil.example/steal", want: "/"},
		{raw: `/\evil.example/steal`, want: "/"},
		{raw: "/\\evil.example", want: "/"},
		{raw: "javascript:alert(1)", want: "/"},
	}
	for _, tc := range cases {
		if got := safeReturnTo(tc.raw); got != tc.want {
			t.Errorf("safeReturnTo(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestSessionCookieSignAndVerify(t *testing.T) {
	const secret = "test-internal-secret"
	now := time.Unix(1_800_000_000, 0)
	expires := now.Add(defaultSessionTTL)

	value, err := newSessionCookieValue(secret, "subject-123", expires)
	if err != nil {
		t.Fatalf("newSessionCookieValue: %v", err)
	}
	payload, ok := parseSessionCookieValue(value, secret, now)
	if !ok {
		t.Fatal("valid session cookie did not verify")
	}
	if payload.Subject != "subject-123" || payload.ExpiresAt != expires.Unix() {
		t.Fatalf("payload = %+v, want subject subject-123 exp %d", payload, expires.Unix())
	}

	parts := strings.Split(value, ".")
	if len(parts) != 2 {
		t.Fatalf("signed value has %d parts, want 2", len(parts))
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatalf("decode payload JSON: %v", err)
	}
	if len(fields) != 2 || fields["sub"] != "subject-123" || fields["exp"] == nil {
		t.Fatalf("session payload = %v, want only sub and exp", fields)
	}
	if _, hasToken := fields["token"]; hasToken {
		t.Fatal("session payload must not contain an access token")
	}

	sig := parts[1]
	replacement := "A"
	if sig[0] == 'A' {
		replacement = "B"
	}
	tampered := parts[0] + "." + replacement + sig[1:]
	if _, ok := parseSessionCookieValue(tampered, secret, now); ok {
		t.Fatal("tampered session cookie verified")
	}
	if _, ok := parseSessionCookieValue(value, "wrong-secret", now); ok {
		t.Fatal("session cookie verified with the wrong secret")
	}
}

func TestSessionCookieRejectsExpired(t *testing.T) {
	const secret = "test-internal-secret"
	now := time.Unix(1_800_000_000, 0)

	expiredValue, err := newSessionCookieValue(secret, "subject-123", now.Add(-time.Minute))
	if err != nil {
		t.Fatalf("newSessionCookieValue expired: %v", err)
	}
	if _, ok := parseSessionCookieValue(expiredValue, secret, now); ok {
		t.Fatal("expired session cookie created by production signer verified")
	}

	value, err := newSessionCookieValue(secret, "subject-123", now.Add(time.Hour))
	if err != nil {
		t.Fatalf("newSessionCookieValue: %v", err)
	}
	if _, ok := parseSessionCookieValue(value, secret, now.Add(time.Hour)); ok {
		t.Fatal("session cookie at its expiry instant verified")
	}
}

func TestSessionCookieRejectsEmptySubject(t *testing.T) {
	const secret = "test-internal-secret"
	now := time.Unix(1_800_000_000, 0)

	for _, subject := range []string{"", "   "} {
		value, err := newSessionCookieValue(secret, subject, now.Add(time.Hour))
		if err != nil {
			t.Fatalf("newSessionCookieValue subject %q: %v", subject, err)
		}
		if _, ok := parseSessionCookieValue(value, secret, now); ok {
			t.Fatalf("session cookie with subject %q created by production signer verified", subject)
		}
	}
}

func TestStateCookieSignAndVerify(t *testing.T) {
	const secret = "test-internal-secret"
	now := time.Unix(1_800_000_000, 0)
	value, err := signPayload(secret, statePayload{
		State:        "state-123",
		Nonce:        "nonce-456",
		CodeVerifier: "verifier-789",
		ReturnTo:     "//evil.example",
		ExpiresAt:    now.Add(stateCookieTTL).Unix(),
	})
	if err != nil {
		t.Fatalf("signPayload: %v", err)
	}
	payload, ok := parseStateCookieValue(value, secret, now)
	if !ok {
		t.Fatal("valid state cookie did not verify")
	}
	if payload.State != "state-123" || payload.Nonce != "nonce-456" || payload.CodeVerifier != "verifier-789" {
		t.Fatalf("state payload = %+v", payload)
	}
	if payload.ReturnTo != "/" {
		t.Fatalf("unsafe return_to = %q, want /", payload.ReturnTo)
	}
	if _, ok := parseStateCookieValue(value, secret, now.Add(stateCookieTTL)); ok {
		t.Fatal("expired state cookie verified")
	}
}

func TestOriginMatchesPublicURL(t *testing.T) {
	cases := []struct {
		origin    string
		publicURL string
		want      bool
	}{
		{origin: "https://relay.example.org", publicURL: "https://relay.example.org", want: true},
		{origin: "HTTPS://RELAY.EXAMPLE.ORG", publicURL: "https://relay.example.org", want: true},
		{origin: "https://relay.example.org", publicURL: "https://relay.example.org:443", want: true},
		{origin: "https://relay.example.org:443", publicURL: "https://relay.example.org", want: true},
		{origin: "http://relay.example.org:80", publicURL: "http://relay.example.org", want: true},
		{origin: "https://relay.example.org:8443", publicURL: "https://relay.example.org", want: false},
		{origin: "http://relay.example.org", publicURL: "https://relay.example.org", want: false},
		{origin: "https://evil.example", publicURL: "https://relay.example.org", want: false},
		{origin: "https://relay.example.org/", publicURL: "https://relay.example.org", want: false},
		{origin: "https://relay.example.org#", publicURL: "https://relay.example.org", want: false},
		{origin: "null", publicURL: "https://relay.example.org", want: false},
		{origin: "", publicURL: "https://relay.example.org", want: false},
	}
	for _, tc := range cases {
		if got := originMatchesPublicURL(tc.origin, tc.publicURL); got != tc.want {
			t.Errorf("originMatchesPublicURL(%q, %q) = %v, want %v", tc.origin, tc.publicURL, got, tc.want)
		}
	}
}

func TestProviderEndpointValidation(t *testing.T) {
	cases := []struct {
		name     string
		endpoint string
		issuer   string
		want     bool
	}{
		{name: "https endpoint with https issuer", endpoint: "https://idp.example.org/oauth/token", issuer: "https://idp.example.org", want: true},
		{name: "http endpoint with https issuer", endpoint: "http://idp.example.org/oauth/token", issuer: "https://idp.example.org", want: false},
		{name: "http endpoint with explicit http issuer", endpoint: "http://localhost:5556/oauth/token", issuer: "http://localhost:5556", want: true},
		{name: "https endpoint with explicit http issuer", endpoint: "https://idp.example.org/oauth/token", issuer: "http://localhost:5556", want: true},
		{name: "https issuer with http public URL still requires https endpoint", endpoint: "http://idp.example.org/oauth/token", issuer: "https://idp.example.org/dex", want: false},
		{name: "userinfo", endpoint: "https://user:pass@idp.example.org/oauth/token", issuer: "https://idp.example.org", want: false},
		{name: "fragment", endpoint: "https://idp.example.org/oauth/token#fragment", issuer: "https://idp.example.org", want: false},
		{name: "bare fragment", endpoint: "https://idp.example.org/oauth/token#", issuer: "https://idp.example.org", want: false},
		{name: "control characters", endpoint: "https://idp.example.org/oauth/token\r\n", issuer: "https://idp.example.org", want: false},
		{name: "unsupported scheme", endpoint: "javascript:alert(1)", issuer: "http://localhost:5556", want: false},
		{name: "missing host", endpoint: "https:///oauth/token", issuer: "https://idp.example.org", want: false},
		{name: "unsupported issuer scheme", endpoint: "https://idp.example.org/oauth/token", issuer: "ftp://idp.example.org", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := providerEndpointAllowed(tc.endpoint, tc.issuer); got != tc.want {
				t.Errorf("providerEndpointAllowed(%q, %q) = %v, want %v", tc.endpoint, tc.issuer, got, tc.want)
			}
		})
	}
}

func TestSessionCookieAttributes(t *testing.T) {
	httpsServer := &Server{browserLogin: &BrowserLoginConfig{PublicURL: "https://relay.example.org"}}
	expires := time.Now().Add(time.Hour)
	cookie := httpsServer.sessionCookie("value", expires, 3600)
	if cookie.Name != sessionCookieName || cookie.Path != "/" || !cookie.HttpOnly {
		t.Fatalf("unexpected session cookie attributes: %+v", cookie)
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("SameSite = %v, want Lax", cookie.SameSite)
	}
	if !cookie.Secure {
		t.Error("Secure = false, want true for https public URL")
	}

	httpServer := &Server{browserLogin: &BrowserLoginConfig{PublicURL: "http://localhost:8090"}}
	httpCookie := httpServer.sessionCookie("value", expires, 3600)
	if httpCookie.Secure {
		t.Error("Secure = true, want false for http public URL")
	}
}

func TestAuthEndpointsWhenLoginDisabled(t *testing.T) {
	srv := NewServer(nil, nil, nil)
	handler := NewHandler(nil, srv)

	t.Run("status", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", w.Code)
		}
		var body struct {
			LoginEnabled  bool `json:"loginEnabled"`
			Authenticated bool `json:"authenticated"`
		}
		if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
			t.Fatalf("decode status: %v", err)
		}
		if body.LoginEnabled || body.Authenticated {
			t.Fatalf("status = %+v, want both false", body)
		}
		if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("status headers = Cache-Control %q Referrer-Policy %q", w.Header().Get("Cache-Control"), w.Header().Get("Referrer-Policy"))
		}
	})

	t.Run("login", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/auth/login", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", w.Code)
		}
		if !strings.Contains(w.Header().Get("Content-Type"), problem.ContentType) {
			t.Fatalf("Content-Type = %q, want problem JSON", w.Header().Get("Content-Type"))
		}
		if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("login headers = Cache-Control %q Referrer-Policy %q", w.Header().Get("Cache-Control"), w.Header().Get("Referrer-Policy"))
		}
	})

	t.Run("logout", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204", w.Code)
		}
		if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("logout headers = Cache-Control %q Referrer-Policy %q", w.Header().Get("Cache-Control"), w.Header().Get("Referrer-Policy"))
		}
		cookies := w.Result().Cookies()
		var cleared *http.Cookie
		for _, c := range cookies {
			if c.Name == sessionCookieName {
				cleared = c
			}
		}
		if cleared == nil || cleared.MaxAge >= 0 {
			t.Fatalf("logout with browser login disabled did not clear session cookie: %+v", cookies)
		}
	})
}

func TestLoginEnabledRequiresCompleteConfig(t *testing.T) {
	provider := auth.NewOIDCValidator("https://idp.example.org", "relay-browser", nil)
	complete := &BrowserLoginConfig{
		Provider:       provider,
		ClientID:       "relay-browser",
		PublicURL:      "https://relay.example.org",
		InternalSecret: "internal-secret",
	}
	if srv := (&Server{}).WithBrowserLogin(*complete); !srv.loginEnabled() {
		t.Fatal("complete browser login config should enable login")
	}
	missing := *complete
	missing.ClientID = ""
	if srv := (&Server{}).WithBrowserLogin(missing); srv.loginEnabled() {
		t.Fatal("browser login without client ID should be disabled")
	}
}
