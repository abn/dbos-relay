package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/abn/relay/internal/api"
	"github.com/abn/relay/internal/auth"
)

type authStatusResponse struct {
	LoginEnabled   bool   `json:"loginEnabled"`
	Authenticated  bool   `json:"authenticated"`
	Method         string `json:"method"`
	ProxyLogoutURL string `json:"proxyLogoutUrl"`
}

func decodeAuthStatus(t *testing.T, w *httptest.ResponseRecorder) (authStatusResponse, map[string]any) {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	if w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("status headers = Cache-Control %q Referrer-Policy %q", w.Header().Get("Cache-Control"), w.Header().Get("Referrer-Policy"))
	}
	var typed authStatusResponse
	if err := json.Unmarshal(w.Body.Bytes(), &typed); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode raw status: %v", err)
	}
	return typed, raw
}

func browserLoginTestConfig(secret string) api.BrowserLoginConfig {
	return api.BrowserLoginConfig{
		Provider:       &auth.OIDCValidator{},
		ClientID:       "relay-browser",
		PublicURL:      "http://localhost:8090",
		InternalSecret: secret,
	}
}

func TestAuthStatusProxyAuthentication(t *testing.T) {
	const proxySecret = "expected-proxy-secret"
	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, proxySecret)
	handler := api.NewHandler(nil, api.NewServer(nil, nil, nil).WithAuth(true, nil).WithProxyAuth(proxy))
	validHeaders := map[string]string{
		auth.HeaderProxySecret:            proxySecret,
		auth.HeaderProxyUser:              "proxy-alice-sub",
		auth.HeaderProxyEmail:             "alice@example.org",
		auth.HeaderProxyPreferredUsername: "alice",
	}

	t.Run("valid trusted proxy request", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
		req.RemoteAddr = "10.1.2.3:54321"
		for key, value := range validHeaders {
			req.Header.Set(key, value)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		status, raw := decodeAuthStatus(t, w)
		if status.LoginEnabled || !status.Authenticated || status.Method != "proxy" {
			t.Fatalf("status = %+v, want loginEnabled false authenticated true method proxy", status)
		}
		if _, ok := raw["proxyLogoutUrl"]; ok {
			t.Fatalf("proxyLogoutUrl present without configured logout URL: %v", raw)
		}
	})

	failureCases := []struct {
		name       string
		remoteAddr string
		headers    map[string]string
	}{
		{
			name:       "wrong secret",
			remoteAddr: "10.1.2.3:54321",
			headers: map[string]string{
				auth.HeaderProxySecret: "wrong-proxy-secret",
				auth.HeaderProxyUser:   "proxy-alice-sub",
			},
		},
		{
			name:       "missing secret",
			remoteAddr: "10.1.2.3:54321",
			headers: map[string]string{
				auth.HeaderProxyUser: "proxy-alice-sub",
			},
		},
		{
			name:       "untrusted remote",
			remoteAddr: "203.0.113.5:41000",
			headers:    validHeaders,
		},
		{
			name:       "missing subject",
			remoteAddr: "10.1.2.3:54321",
			headers: map[string]string{
				auth.HeaderProxySecret:            proxySecret,
				auth.HeaderProxyEmail:             "alice@example.org",
				auth.HeaderProxyPreferredUsername: "alice",
			},
		},
		{
			name:       "invalid preferred username",
			remoteAddr: "10.1.2.3:54321",
			headers: map[string]string{
				auth.HeaderProxySecret:            proxySecret,
				auth.HeaderProxyUser:              "proxy-alice-sub",
				auth.HeaderProxyPreferredUsername: "invalid user!",
			},
		},
		{
			name:       "trusted remote without proxy headers",
			remoteAddr: "10.1.2.3:54321",
			headers:    nil,
		},
	}
	for _, tc := range failureCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
			req.RemoteAddr = tc.remoteAddr
			for key, value := range tc.headers {
				req.Header.Set(key, value)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			status, raw := decodeAuthStatus(t, w)
			if status.Authenticated || status.Method != "none" {
				t.Fatalf("status = %+v, want authenticated false method none", status)
			}
			if _, ok := raw["proxyLogoutUrl"]; ok {
				t.Fatalf("proxyLogoutUrl present for unauthenticated proxy request: %v", raw)
			}
		})
	}
}

func TestAuthStatusExplicitCredentialPreventsProxyMethod(t *testing.T) {
	const proxySecret = "expected-proxy-secret"
	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, proxySecret)
	srv := api.NewServer(nil, nil, nil).
		WithAuth(true, nil).
		WithProxyAuth(proxy).
		WithProxyLogoutURL("https://gateway.example.org/logout")
	handler := api.NewHandler(nil, srv)

	cases := []struct {
		name  string
		path  string
		authz string
	}{
		{name: "authorization header", path: "/auth/status", authz: "Bearer explicit-token"},
		{name: "token query parameter", path: "/auth/status?token=explicit-token"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.RemoteAddr = "10.1.2.3:54321"
			req.Header.Set(auth.HeaderProxySecret, proxySecret)
			req.Header.Set(auth.HeaderProxyUser, "proxy-alice-sub")
			req.Header.Set(auth.HeaderProxyPreferredUsername, "alice")
			if tc.authz != "" {
				req.Header.Set("Authorization", tc.authz)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			status, raw := decodeAuthStatus(t, w)
			if status.Authenticated || status.Method != "none" {
				t.Fatalf("status = %+v, want authenticated false method none", status)
			}
			if _, ok := raw["proxyLogoutUrl"]; ok {
				t.Fatalf("proxyLogoutUrl present with explicit credential: %v", raw)
			}
		})
	}
}

func TestAuthStatusFailedProxyDoesNotFallBackToSession(t *testing.T) {
	const sessionSecret = "internal-secret"
	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, "expected-proxy-secret")
	srv := api.NewServer(nil, nil, nil).
		WithAuth(true, nil).
		WithProxyAuth(proxy).
		WithBrowserLogin(browserLoginTestConfig(sessionSecret))
	handler := api.NewHandler(nil, srv)
	cookie := signedTestSessionCookie(t, sessionSecret, "session-sub", time.Now().Add(time.Hour))

	t.Run("failed proxy headers reject session fallback", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
		req.RemoteAddr = "10.1.2.3:54321"
		req.Header.Set(auth.HeaderProxySecret, "wrong-proxy-secret")
		req.Header.Set(auth.HeaderProxyUser, "proxy-alice-sub")
		req.AddCookie(&http.Cookie{Name: "relay_session", Value: cookie})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		status, _ := decodeAuthStatus(t, w)
		if status.Authenticated || status.Method != "none" {
			t.Fatalf("status = %+v, want authenticated false method none", status)
		}
	})

	t.Run("trusted remote without proxy headers uses session", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
		req.RemoteAddr = "10.1.2.3:54321"
		req.AddCookie(&http.Cookie{Name: "relay_session", Value: cookie})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		status, _ := decodeAuthStatus(t, w)
		if !status.Authenticated || status.Method != "session" {
			t.Fatalf("status = %+v, want authenticated true method session", status)
		}
	})

	t.Run("untrusted remote with proxy headers uses session", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
		req.RemoteAddr = "203.0.113.5:41000"
		req.Header.Set(auth.HeaderProxyUser, "spoofed-sub")
		req.AddCookie(&http.Cookie{Name: "relay_session", Value: cookie})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		status, _ := decodeAuthStatus(t, w)
		if !status.Authenticated || status.Method != "session" {
			t.Fatalf("status = %+v, want authenticated true method session", status)
		}
	})
}

func TestAuthStatusProxyLogoutURL(t *testing.T) {
	const proxySecret = "expected-proxy-secret"
	const logoutURL = "https://gateway.example.org/logout?client_id=relay&post_logout_redirect_uri=https%3A%2F%2Frelay.example.org"
	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, proxySecret)
	srv := api.NewServer(nil, nil, nil).
		WithAuth(true, nil).
		WithProxyAuth(proxy).
		WithProxyLogoutURL(logoutURL)
	handler := api.NewHandler(nil, srv)

	req := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
	req.RemoteAddr = "10.1.2.3:54321"
	req.Header.Set(auth.HeaderProxySecret, proxySecret)
	req.Header.Set(auth.HeaderProxyUser, "proxy-alice-sub")
	req.Header.Set(auth.HeaderProxyPreferredUsername, "alice")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	status, raw := decodeAuthStatus(t, w)
	if !status.Authenticated || status.Method != "proxy" || status.ProxyLogoutURL != logoutURL {
		t.Fatalf("status = %+v, want authenticated proxy status with proxyLogoutUrl", status)
	}
	if raw["proxyLogoutUrl"] != logoutURL {
		t.Fatalf("raw proxyLogoutUrl = %v, want %q", raw["proxyLogoutUrl"], logoutURL)
	}

	badReq := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
	badReq.RemoteAddr = "10.1.2.3:54321"
	badReq.Header.Set(auth.HeaderProxySecret, "wrong-proxy-secret")
	badReq.Header.Set(auth.HeaderProxyUser, "proxy-alice-sub")
	badW := httptest.NewRecorder()
	handler.ServeHTTP(badW, badReq)
	badStatus, badRaw := decodeAuthStatus(t, badW)
	if badStatus.Authenticated || badStatus.Method != "none" {
		t.Fatalf("failed proxy status = %+v, want authenticated false method none", badStatus)
	}
	if _, ok := badRaw["proxyLogoutUrl"]; ok {
		t.Fatalf("proxyLogoutUrl present for failed proxy status: %v", badRaw)
	}

	const sessionSecret = "internal-secret"
	sessionSrv := api.NewServer(nil, nil, nil).
		WithAuth(true, nil).
		WithProxyAuth(proxy).
		WithProxyLogoutURL(logoutURL).
		WithBrowserLogin(browserLoginTestConfig(sessionSecret))
	sessionHandler := api.NewHandler(nil, sessionSrv)
	sessionReq := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
	sessionReq.RemoteAddr = "203.0.113.5:41000"
	sessionReq.AddCookie(&http.Cookie{
		Name:  "relay_session",
		Value: signedTestSessionCookie(t, sessionSecret, "session-sub", time.Now().Add(time.Hour)),
	})
	sessionW := httptest.NewRecorder()
	sessionHandler.ServeHTTP(sessionW, sessionReq)
	sessionStatus, sessionRaw := decodeAuthStatus(t, sessionW)
	if !sessionStatus.Authenticated || sessionStatus.Method != "session" {
		t.Fatalf("session status = %+v, want authenticated true method session", sessionStatus)
	}
	if _, ok := sessionRaw["proxyLogoutUrl"]; ok {
		t.Fatalf("proxyLogoutUrl present for session status: %v", sessionRaw)
	}
}

func TestAuthStatusSessionAuthentication(t *testing.T) {
	const secret = "internal-secret"
	srv := api.NewServer(nil, nil, nil).
		WithAuth(true, nil).
		WithBrowserLogin(browserLoginTestConfig(secret))
	handler := api.NewHandler(nil, srv)

	req := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
	req.AddCookie(&http.Cookie{
		Name:  "relay_session",
		Value: signedTestSessionCookie(t, secret, "session-sub", time.Now().Add(time.Hour)),
	})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	status, raw := decodeAuthStatus(t, w)
	if !status.LoginEnabled || !status.Authenticated || status.Method != "session" {
		t.Fatalf("status = %+v, want loginEnabled true authenticated true method session", status)
	}
	if _, ok := raw["proxyLogoutUrl"]; ok {
		t.Fatalf("proxyLogoutUrl present for session status: %v", raw)
	}

	badReq := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
	badReq.AddCookie(&http.Cookie{Name: "relay_session", Value: "not-a-valid-session"})
	badW := httptest.NewRecorder()
	handler.ServeHTTP(badW, badReq)
	badStatus, _ := decodeAuthStatus(t, badW)
	if badStatus.Authenticated || badStatus.Method != "none" {
		t.Fatalf("invalid session status = %+v, want authenticated false method none", badStatus)
	}
}
