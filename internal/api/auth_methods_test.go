package api_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/abn/relay/internal/api"
	"github.com/abn/relay/internal/auth"
	storegen "github.com/abn/relay/internal/store/gen"
)

type recordedValidator struct {
	claims *auth.Claims
	called bool
}

func (v *recordedValidator) Validate(context.Context, string) (*auth.Claims, error) {
	v.called = true
	if v.claims == nil {
		return nil, errors.New("no claims")
	}
	return v.claims, nil
}

func allAuthMethodsExcept(excluded auth.AuthMethod) []auth.AuthMethod {
	all := []auth.AuthMethod{
		auth.AuthMethodBearer,
		auth.AuthMethodAPIKey,
		auth.AuthMethodProxy,
		auth.AuthMethodSession,
	}
	var methods []auth.AuthMethod
	for _, method := range all {
		if method != excluded {
			methods = append(methods, method)
		}
	}
	return methods
}

func TestAuthMiddlewareAllowlistEachMethod(t *testing.T) {
	const sessionSecret = "test-internal-secret"
	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, "")

	plainKey, mintedKey, err := auth.Mint()
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}

	newBearerRequest := func() *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/v2/users/me", nil)
		req.RemoteAddr = "198.51.100.20:4000"
		req.Header.Set("Authorization", "Bearer valid-token")
		return req
	}
	newAPIKeyRequest := func() *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/v2/users/me", nil)
		req.RemoteAddr = "198.51.100.21:4001"
		req.Header.Set("Authorization", "Bearer "+plainKey)
		return req
	}
	newProxyRequest := func() *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/v2/users/me", nil)
		req.RemoteAddr = "10.1.2.3:54321"
		req.Header.Set(auth.HeaderProxyUser, "proxy-alice-sub")
		req.Header.Set(auth.HeaderProxyEmail, "alice@example.org")
		req.Header.Set(auth.HeaderProxyPreferredUsername, "alice")
		return req
	}
	newSessionRequest := func() *http.Request {
		req := httptest.NewRequest(http.MethodGet, "/v2/users/me", nil)
		req.RemoteAddr = "192.0.2.55:5000"
		req.AddCookie(&http.Cookie{
			Name:  "relay_session",
			Value: signedTestSessionCookie(t, sessionSecret, "session-sub", time.Now().Add(time.Hour)),
		})
		return req
	}

	cases := []struct {
		name       string
		method     auth.AuthMethod
		subject    string
		newRequest func() *http.Request
		newServer  func(methods []auth.AuthMethod) *api.Server
	}{
		{
			name:       "bearer",
			method:     auth.AuthMethodBearer,
			subject:    "bearer-sub",
			newRequest: newBearerRequest,
			newServer: func(methods []auth.AuthMethod) *api.Server {
				validator := &recordedValidator{claims: &auth.Claims{
					Subject:           "bearer-sub",
					PreferredUsername: "beareruser",
				}}
				return api.NewServer(nil, &mockStoreReader{}, nil).
					WithAuth(true, validator).
					WithAllowedAuthMethods(methods)
			},
		},
		{
			name:       "api key",
			method:     auth.AuthMethodAPIKey,
			subject:    mintedKey.Lookup,
			newRequest: newAPIKeyRequest,
			newServer: func(methods []auth.AuthMethod) *api.Server {
				store := &mockStoreReader{
					getAPIKeyByLookupFunc: func(_ context.Context, lookup string) (storegen.ApiKey, error) {
						if lookup != mintedKey.Lookup {
							return storegen.ApiKey{}, errors.New("not found")
						}
						return storegen.ApiKey{
							ID:             makeUUID(1),
							OrganisationID: makeUUID(2),
							Name:           "ci-key",
							Lookup:         mintedKey.Lookup,
							KeyHash:        mintedKey.Hash,
						}, nil
					},
				}
				return api.NewServer(nil, store, nil).
					WithAuth(true, nil).
					WithAllowedAuthMethods(methods)
			},
		},
		{
			name:       "proxy",
			method:     auth.AuthMethodProxy,
			subject:    "proxy-alice-sub",
			newRequest: newProxyRequest,
			newServer: func(methods []auth.AuthMethod) *api.Server {
				return api.NewServer(nil, &mockStoreReader{}, nil).
					WithAuth(true, nil).
					WithProxyAuth(proxy).
					WithAllowedAuthMethods(methods)
			},
		},
		{
			name:       "session",
			method:     auth.AuthMethodSession,
			subject:    "session-sub",
			newRequest: newSessionRequest,
			newServer: func(methods []auth.AuthMethod) *api.Server {
				store := &sessionTestStore{
					mockStoreReader: &mockStoreReader{},
					user: storegen.User{
						ID:       makeUUID(5),
						Subject:  "session-sub",
						Username: "sessionuser",
						Email:    "session@example.org",
					},
				}
				return api.NewServer(nil, store, nil).
					WithAuth(true, nil).
					WithBrowserLogin(api.BrowserLoginConfig{
						Provider:       &auth.OIDCValidator{},
						ClientID:       "relay-browser",
						PublicURL:      "http://localhost:8090",
						InternalSecret: sessionSecret,
					}).
					WithAllowedAuthMethods(methods)
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Run("allowed", func(t *testing.T) {
				recorder, rec := runAuthClassification(t, tc.newServer([]auth.AuthMethod{tc.method}), tc.newRequest())
				if rec.Code != http.StatusNoContent {
					t.Fatalf("status = %d, want 204: %s", rec.Code, rec.Body.String())
				}
				if recorder.Method != tc.method {
					t.Errorf("method = %q, want %q", recorder.Method, tc.method)
				}
				if recorder.Subject != tc.subject {
					t.Errorf("subject = %q, want %q", recorder.Subject, tc.subject)
				}
			})

			t.Run("disallowed", func(t *testing.T) {
				recorder, rec := runAuthClassification(t, tc.newServer(allAuthMethodsExcept(tc.method)), tc.newRequest())
				if rec.Code != http.StatusUnauthorized {
					t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
				}
				if !strings.Contains(rec.Body.String(), "Authentication method not allowed") {
					t.Fatalf("body = %s, want Authentication method not allowed", rec.Body.String())
				}
				if recorder.Method != auth.AuthMethodNone || recorder.Subject != "" {
					t.Errorf("recorder = %+v, want none with empty subject", recorder)
				}
			})
		})
	}
}

func TestAuthMiddlewareAllowlistProxyOnlyDoesNotFallBack(t *testing.T) {
	const proxySecret = "expected-proxy-secret"
	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, proxySecret)
	plainKey, mintedKey, err := auth.Mint()
	if err != nil {
		t.Fatalf("Mint: %v", err)
	}
	store := &mockStoreReader{
		getAPIKeyByLookupFunc: func(_ context.Context, lookup string) (storegen.ApiKey, error) {
			if lookup != mintedKey.Lookup {
				return storegen.ApiKey{}, errors.New("not found")
			}
			return storegen.ApiKey{
				ID:             makeUUID(1),
				OrganisationID: makeUUID(2),
				Name:           "ci-key",
				Lookup:         mintedKey.Lookup,
				KeyHash:        mintedKey.Hash,
			}, nil
		},
	}
	validator := &recordedValidator{claims: &auth.Claims{
		Subject:           "bearer-sub",
		PreferredUsername: "beareruser",
	}}
	srv := api.NewServer(nil, store, nil).
		WithAuth(true, validator).
		WithProxyAuth(proxy).
		WithAllowedAuthMethods([]auth.AuthMethod{auth.AuthMethodProxy})

	t.Run("valid proxy succeeds", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/v2/users/me", nil)
		req.RemoteAddr = "10.1.2.3:54321"
		req.Header.Set(auth.HeaderProxySecret, proxySecret)
		req.Header.Set(auth.HeaderProxyUser, "proxy-alice-sub")
		req.Header.Set(auth.HeaderProxyPreferredUsername, "alice")
		recorder, rec := runAuthClassification(t, srv, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204: %s", rec.Code, rec.Body.String())
		}
		if recorder.Method != auth.AuthMethodProxy || recorder.Subject != "proxy-alice-sub" {
			t.Errorf("recorder = %+v, want proxy identity", recorder)
		}
	})

	cases := []struct {
		name  string
		path  string
		authz string
	}{
		{
			name:  "authorization api key",
			path:  "/v2/users/me",
			authz: "Bearer " + plainKey,
		},
		{
			name:  "authorization bearer token",
			path:  "/v2/users/me",
			authz: "Bearer valid-token",
		},
		{
			name: "query token",
			path: "/v2/users/me?token=valid-token",
		},
		{
			name:  "query api key",
			path:  "/v2/users/me?token=" + plainKey,
			authz: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			validator.called = false
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.RemoteAddr = "10.1.2.3:54321"
			req.Header.Set(auth.HeaderProxySecret, proxySecret)
			req.Header.Set(auth.HeaderProxyUser, "proxy-spoof-sub")
			req.Header.Set(auth.HeaderProxyPreferredUsername, "spoof")
			if tc.authz != "" {
				req.Header.Set("Authorization", tc.authz)
			}
			recorder, rec := runAuthClassification(t, srv, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), "Authentication method not allowed") {
				t.Fatalf("body = %s, want Authentication method not allowed", rec.Body.String())
			}
			if recorder.Method != auth.AuthMethodNone || recorder.Subject != "" {
				t.Errorf("recorder = %+v, want none with empty subject", recorder)
			}
			if validator.called {
				t.Fatal("validator called for disallowed bearer credential")
			}
		})
	}
}

func TestAuthStatusAllowlistProxyDisallowedDoesNotFallBack(t *testing.T) {
	const sessionSecret = "internal-secret"
	const proxySecret = "expected-proxy-secret"
	const logoutURL = "https://gateway.example.org/logout"
	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, proxySecret)
	srv := api.NewServer(nil, nil, nil).
		WithAuth(true, nil).
		WithProxyAuth(proxy).
		WithProxyLogoutURL(logoutURL).
		WithBrowserLogin(browserLoginTestConfig(sessionSecret)).
		WithAllowedAuthMethods([]auth.AuthMethod{
			auth.AuthMethodBearer,
			auth.AuthMethodAPIKey,
			auth.AuthMethodSession,
		})
	handler := api.NewHandler(nil, srv)

	req := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
	req.RemoteAddr = "10.1.2.3:54321"
	req.Header.Set(auth.HeaderProxySecret, proxySecret)
	req.Header.Set(auth.HeaderProxyUser, "proxy-alice-sub")
	req.Header.Set(auth.HeaderProxyPreferredUsername, "alice")
	req.AddCookie(&http.Cookie{
		Name:  "relay_session",
		Value: signedTestSessionCookie(t, sessionSecret, "session-sub", time.Now().Add(time.Hour)),
	})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	status, raw := decodeAuthStatus(t, w)
	if !status.LoginEnabled || status.Authenticated || status.Method != "none" {
		t.Fatalf("status = %+v, want loginEnabled true authenticated false method none", status)
	}
	if _, ok := raw["proxyLogoutUrl"]; ok {
		t.Fatalf("proxyLogoutUrl present for disallowed proxy: %v", raw)
	}
}

func TestAuthStatusAllowlistSessionDisallowedDisablesBrowserLogin(t *testing.T) {
	const sessionSecret = "internal-secret"
	srv := api.NewServer(nil, nil, nil).
		WithAuth(true, nil).
		WithBrowserLogin(browserLoginTestConfig(sessionSecret)).
		WithAllowedAuthMethods([]auth.AuthMethod{
			auth.AuthMethodBearer,
			auth.AuthMethodAPIKey,
			auth.AuthMethodProxy,
		})
	handler := api.NewHandler(nil, srv)

	t.Run("status reports no session", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/auth/status", nil)
		req.AddCookie(&http.Cookie{
			Name:  "relay_session",
			Value: signedTestSessionCookie(t, sessionSecret, "session-sub", time.Now().Add(time.Hour)),
		})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		status, raw := decodeAuthStatus(t, w)
		if status.LoginEnabled || status.Authenticated || status.Method != "none" {
			t.Fatalf("status = %+v, want loginEnabled false authenticated false method none", status)
		}
		if _, ok := raw["proxyLogoutUrl"]; ok {
			t.Fatalf("proxyLogoutUrl present for disabled session: %v", raw)
		}
	})

	t.Run("login and callback disabled", func(t *testing.T) {
		for _, path := range []string{"/auth/login", "/auth/callback"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != http.StatusNotFound {
				t.Fatalf("%s status = %d, want 404: %s", path, w.Code, w.Body.String())
			}
			if !strings.Contains(w.Body.String(), "Browser login is not enabled") {
				t.Fatalf("%s body = %s, want Browser login is not enabled", path, w.Body.String())
			}
		}
	})

	t.Run("logout clears session cookie", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204: %s", w.Code, w.Body.String())
		}
		found := false
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == "relay_session" && cookie.MaxAge < 0 {
				found = true
			}
		}
		if !found {
			t.Fatal("logout did not clear relay_session cookie")
		}
	})
}
