package api_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/abn/relay/internal/api"
	"github.com/abn/relay/internal/auth"
	storegen "github.com/abn/relay/internal/store/gen"
)

type stubValidator struct {
	claims *auth.Claims
	err    error
}

func (v *stubValidator) Validate(context.Context, string) (*auth.Claims, error) {
	if v.err != nil {
		return nil, v.err
	}
	if v.claims == nil {
		return nil, errors.New("no claims")
	}
	return v.claims, nil
}

type sessionTestStore struct {
	*mockStoreReader
	user storegen.User
}

func (s *sessionTestStore) GetUserBySubject(_ context.Context, subject string) (storegen.User, error) {
	if s.user.Subject == subject {
		return s.user, nil
	}
	return storegen.User{}, errors.New("user not found")
}

func runAuthClassification(t *testing.T, srv *api.Server, req *http.Request) (*auth.RequestAuth, *httptest.ResponseRecorder) {
	t.Helper()
	ctx, recorder := auth.WithRequestAuth(req.Context())
	req = req.WithContext(ctx)
	handler := api.AuthMiddleware(srv)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return recorder, rec
}

func signedTestSessionCookie(t *testing.T, secret, subject string, expires time.Time) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"sub": subject,
		"exp": expires.Unix(),
	})
	if err != nil {
		t.Fatalf("marshal session payload: %v", err)
	}
	encoded := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(encoded))
	signature := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return encoded + "." + signature
}

func TestAuthMiddlewareRecordsRequestAuth(t *testing.T) {
	t.Run("local no-auth identity", func(t *testing.T) {
		srv := api.NewServer(nil, nil, nil).WithAuth(false, nil)
		req := httptest.NewRequest(http.MethodGet, "/v2/users/me", nil)
		req.RemoteAddr = "192.0.2.10:9000"

		recorder, rec := runAuthClassification(t, srv, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204: %s", rec.Code, rec.Body.String())
		}
		if recorder.Method != auth.AuthMethodLocal {
			t.Errorf("method = %q, want local", recorder.Method)
		}
		if recorder.Subject != "local" {
			t.Errorf("subject = %q, want local", recorder.Subject)
		}
	})

	t.Run("bearer token", func(t *testing.T) {
		store := &mockStoreReader{}
		validator := &stubValidator{claims: &auth.Claims{
			Subject:           "bearer-sub",
			PreferredUsername: "beareruser",
		}}
		srv := api.NewServer(nil, store, nil).WithAuth(true, validator)
		req := httptest.NewRequest(http.MethodGet, "/v2/users/me", nil)
		req.RemoteAddr = "198.51.100.20:4000"
		req.Header.Set("Authorization", "Bearer valid-token")

		recorder, rec := runAuthClassification(t, srv, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204: %s", rec.Code, rec.Body.String())
		}
		if recorder.Method != auth.AuthMethodBearer {
			t.Errorf("method = %q, want bearer", recorder.Method)
		}
		if recorder.Subject != "bearer-sub" {
			t.Errorf("subject = %q, want bearer-sub", recorder.Subject)
		}
	})

	t.Run("api key", func(t *testing.T) {
		plain, minted, err := auth.Mint()
		if err != nil {
			t.Fatalf("Mint: %v", err)
		}
		store := &mockStoreReader{
			getAPIKeyByLookupFunc: func(_ context.Context, lookup string) (storegen.ApiKey, error) {
				if lookup != minted.Lookup {
					return storegen.ApiKey{}, errors.New("not found")
				}
				return storegen.ApiKey{
					ID:             makeUUID(1),
					OrganisationID: makeUUID(2),
					Name:           "ci-key",
					Lookup:         minted.Lookup,
					KeyHash:        minted.Hash,
				}, nil
			},
		}
		srv := api.NewServer(nil, store, nil).WithAuth(true, nil)
		req := httptest.NewRequest(http.MethodGet, "/v2/users/me", nil)
		req.RemoteAddr = "198.51.100.21:4001"
		req.Header.Set("Authorization", "Bearer "+plain)

		recorder, rec := runAuthClassification(t, srv, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204: %s", rec.Code, rec.Body.String())
		}
		if recorder.Method != auth.AuthMethodAPIKey {
			t.Errorf("method = %q, want api_key", recorder.Method)
		}
		if recorder.Subject != minted.Lookup {
			t.Errorf("subject = %q, want %q", recorder.Subject, minted.Lookup)
		}
	})

	t.Run("trusted proxy", func(t *testing.T) {
		store := &mockStoreReader{}
		proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, "")
		srv := api.NewServer(nil, store, nil).WithAuth(true, nil).WithProxyAuth(proxy)
		req := httptest.NewRequest(http.MethodGet, "/v2/users/me", nil)
		req.RemoteAddr = "10.1.2.3:54321"
		req.Header.Set(auth.HeaderProxyUser, "proxy-alice-sub")
		req.Header.Set(auth.HeaderProxyEmail, "alice@example.org")
		req.Header.Set(auth.HeaderProxyPreferredUsername, "alice")

		recorder, rec := runAuthClassification(t, srv, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204: %s", rec.Code, rec.Body.String())
		}
		if recorder.Method != auth.AuthMethodProxy {
			t.Errorf("method = %q, want proxy", recorder.Method)
		}
		if recorder.Subject != "proxy-alice-sub" {
			t.Errorf("subject = %q, want proxy-alice-sub", recorder.Subject)
		}
	})

	t.Run("browser session", func(t *testing.T) {
		const secret = "test-internal-secret"
		store := &sessionTestStore{
			mockStoreReader: &mockStoreReader{},
			user: storegen.User{
				ID:       makeUUID(5),
				Subject:  "session-sub",
				Username: "sessionuser",
				Email:    "session@example.org",
			},
		}
		srv := api.NewServer(nil, store, nil).
			WithAuth(true, nil).
			WithBrowserLogin(api.BrowserLoginConfig{
				Provider:       &auth.OIDCValidator{},
				ClientID:       "relay-browser",
				PublicURL:      "http://localhost:8090",
				InternalSecret: secret,
			})
		req := httptest.NewRequest(http.MethodGet, "/v2/users/me", nil)
		req.RemoteAddr = "192.0.2.55:5000"
		req.AddCookie(&http.Cookie{
			Name:  "relay_session",
			Value: signedTestSessionCookie(t, secret, "session-sub", time.Now().Add(time.Hour)),
		})

		recorder, rec := runAuthClassification(t, srv, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204: %s", rec.Code, rec.Body.String())
		}
		if recorder.Method != auth.AuthMethodSession {
			t.Errorf("method = %q, want session", recorder.Method)
		}
		if recorder.Subject != "session-sub" {
			t.Errorf("subject = %q, want session-sub", recorder.Subject)
		}
	})

	t.Run("public route", func(t *testing.T) {
		srv := api.NewServer(nil, nil, nil).WithAuth(true, nil)
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)

		recorder, rec := runAuthClassification(t, srv, req)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204: %s", rec.Code, rec.Body.String())
		}
		if recorder.Method != auth.AuthMethodNone {
			t.Errorf("method = %q, want none", recorder.Method)
		}
		if recorder.Subject != "" {
			t.Errorf("subject = %q, want empty", recorder.Subject)
		}
	})

	t.Run("unauthenticated and failed auth", func(t *testing.T) {
		srvNoCredential := api.NewServer(nil, nil, nil).WithAuth(true, nil)
		recorder, rec := runAuthClassification(t, srvNoCredential, httptest.NewRequest(http.MethodGet, "/v2/users/me", nil))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
		}
		if recorder.Method != auth.AuthMethodNone || recorder.Subject != "" {
			t.Errorf("unauthenticated recorder = %+v, want none with empty subject", recorder)
		}

		srvBadBearer := api.NewServer(nil, &mockStoreReader{}, nil).
			WithAuth(true, &stubValidator{err: errors.New("invalid token")})
		req := httptest.NewRequest(http.MethodGet, "/v2/users/me", nil)
		req.Header.Set("Authorization", "Bearer invalid-token")
		recorder, rec = runAuthClassification(t, srvBadBearer, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
		}
		if recorder.Method != auth.AuthMethodNone || recorder.Subject != "" {
			t.Errorf("failed auth recorder = %+v, want none with empty subject", recorder)
		}
	})
}
