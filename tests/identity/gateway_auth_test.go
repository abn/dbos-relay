package identity_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/abn/relay/internal/api"
	apigen "github.com/abn/relay/internal/api/gen"
	"github.com/abn/relay/internal/auth"
	storegen "github.com/abn/relay/internal/store/gen"
)

func setupGatewayHandler(store *memoryStore, validator any, proxy *auth.ProxyAuthenticator) http.Handler {
	srv := api.NewServer(&dummyRouter{}, store, slog.Default())
	srv.WithAuth(true, validator)
	if proxy != nil {
		srv.WithProxyAuth(proxy)
	}
	return api.NewHandler(store, srv)
}

func gatewayRequest(handler http.Handler, method, path, remoteAddr string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	req.RemoteAddr = remoteAddr
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func decodeGatewayProfile(t *testing.T, rec *httptest.ResponseRecorder) apigen.UserProfile {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var profile apigen.UserProfile
	if err := json.Unmarshal(rec.Body.Bytes(), &profile); err != nil {
		t.Fatalf("decode user profile: %v", err)
	}
	return profile
}

func TestGatewayAuth_TrustedHeadersProvisionUser(t *testing.T) {
	store := newMemoryStore()
	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, "")
	handler := setupGatewayHandler(store, nil, proxy)

	rec := gatewayRequest(handler, http.MethodGet, "/v2/users/me", "10.1.2.3:54321", map[string]string{
		auth.HeaderProxyUser:              "proxy-alice-sub",
		auth.HeaderProxyEmail:             "alice@example.org",
		auth.HeaderProxyPreferredUsername: "alice",
	})
	profile := decodeGatewayProfile(t, rec)
	if profile.Name != "alice" {
		t.Errorf("Name = %q, want alice", profile.Name)
	}
	if profile.Email != "alice@example.org" {
		t.Errorf("Email = %q, want alice@example.org", profile.Email)
	}
	if profile.OrgName != "alice" {
		t.Errorf("OrgName = %q, want personal org alice", profile.OrgName)
	}
	if profile.Role == nil || profile.Role.Name != auth.RoleAdmin {
		t.Errorf("Role = %+v, want admin", profile.Role)
	}

	ctx := context.Background()
	user, err := store.GetUserBySubject(ctx, "proxy-alice-sub")
	if err != nil {
		t.Fatalf("GetUserBySubject: %v", err)
	}
	if user.Username != "alice" || user.Email != "alice@example.org" {
		t.Errorf("stored user = %+v, want username alice and email alice@example.org", user)
	}
	if _, err := store.GetOrganisationByName(ctx, "alice"); err != nil {
		t.Fatalf("GetOrganisationByName: %v", err)
	}
}

func TestGatewayAuth_UntrustedRemoteRejected(t *testing.T) {
	store := newMemoryStore()
	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, "")
	handler := setupGatewayHandler(store, nil, proxy)

	rec := gatewayRequest(handler, http.MethodGet, "/v2/users/me", "203.0.113.5:41000", map[string]string{
		"X-Forwarded-For":                 "10.1.2.3",
		auth.HeaderProxyUser:              "spoofed-sub",
		auth.HeaderProxyEmail:             "spoofed@example.org",
		auth.HeaderProxyPreferredUsername: "spoofed",
	})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if _, err := store.GetUserBySubject(context.Background(), "spoofed-sub"); err == nil {
		t.Fatal("untrusted proxy headers provisioned a user")
	}
}

func TestGatewayAuth_ProxySecretRequired(t *testing.T) {
	store := newMemoryStore()
	proxy := auth.NewProxyAuthenticator(
		[]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
		"expected-proxy-secret",
	)
	handler := setupGatewayHandler(store, nil, proxy)

	for _, tc := range []struct {
		name   string
		secret string
	}{
		{name: "missing secret"},
		{name: "wrong secret", secret: "wrong-proxy-secret"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers := map[string]string{
				auth.HeaderProxyUser:              "proxy-alice-sub",
				auth.HeaderProxyEmail:             "alice@example.org",
				auth.HeaderProxyPreferredUsername: "alice",
			}
			if tc.secret != "" {
				headers[auth.HeaderProxySecret] = tc.secret
			}
			rec := gatewayRequest(handler, http.MethodGet, "/v2/users/me", "10.1.2.3:54321", headers)
			if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 401 or 403: %s", rec.Code, rec.Body.String())
			}
		})
	}

	rec := gatewayRequest(handler, http.MethodGet, "/v2/users/me", "10.1.2.3:54321", map[string]string{
		auth.HeaderProxySecret:            "expected-proxy-secret",
		auth.HeaderProxyUser:              "proxy-alice-sub",
		auth.HeaderProxyEmail:             "alice@example.org",
		auth.HeaderProxyPreferredUsername: "alice",
	})
	decodeGatewayProfile(t, rec)
}

func TestGatewayAuth_BearerTokenWinsOverProxyHeaders(t *testing.T) {
	idp := newMockIdP(t)
	store := newMemoryStore()
	validator := auth.NewOIDCValidator(idp.server.URL, "relay-client", idp.server.Client())
	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, "")
	handler := setupGatewayHandler(store, validator, proxy)

	token := idp.mintToken(t, map[string]any{
		"sub":                "bearer-sub",
		"email":              "bearer@example.org",
		"email_verified":     true,
		"preferred_username": "beareruser",
		"iss":                idp.server.URL,
		"aud":                "relay-client",
		"exp":                time.Now().Add(time.Hour).Unix(),
	})

	rec := gatewayRequest(handler, http.MethodGet, "/v2/users/me", "10.1.2.3:54321", map[string]string{
		"Authorization":                   "Bearer " + token,
		auth.HeaderProxyUser:              "proxy-spoof-sub",
		auth.HeaderProxyEmail:             "spoof@example.org",
		auth.HeaderProxyPreferredUsername: "spoof",
	})
	profile := decodeGatewayProfile(t, rec)
	if profile.Name != "beareruser" {
		t.Errorf("Name = %q, want beareruser", profile.Name)
	}
	if profile.Email != "bearer@example.org" {
		t.Errorf("Email = %q, want bearer@example.org", profile.Email)
	}
	ctx := context.Background()
	if _, err := store.GetUserBySubject(ctx, "bearer-sub"); err != nil {
		t.Fatalf("bearer user not provisioned: %v", err)
	}
	if _, err := store.GetUserBySubject(ctx, "proxy-spoof-sub"); err == nil {
		t.Fatal("proxy headers provisioned a user even though a bearer token was present")
	}
}

func TestGatewayAuth_ProxyOnlyExplicitCredentialsRejectedWithoutValidator(t *testing.T) {
	store := newMemoryStore()
	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, "")
	handler := setupGatewayHandler(store, nil, proxy)

	cases := []struct {
		name    string
		path    string
		headers map[string]string
	}{
		{
			name: "authorization header",
			path: "/v2/users/me",
			headers: map[string]string{
				"Authorization":                   "Bearer anything",
				auth.HeaderProxyUser:              "proxy-credential-sub",
				auth.HeaderProxyEmail:             "credential@example.org",
				auth.HeaderProxyPreferredUsername: "credential",
			},
		},
		{
			name: "query token",
			path: "/v2/users/me?token=anything",
			headers: map[string]string{
				auth.HeaderProxyUser:              "proxy-credential-sub",
				auth.HeaderProxyEmail:             "credential@example.org",
				auth.HeaderProxyPreferredUsername: "credential",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := gatewayRequest(handler, http.MethodGet, tc.path, "10.1.2.3:54321", tc.headers)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), "OIDC validator not configured") {
				t.Fatalf("body = %s, want OIDC validator not configured detail", rec.Body.String())
			}
			if _, err := store.GetUserBySubject(context.Background(), "proxy-credential-sub"); err == nil {
				t.Fatal("explicit credential fell back to proxy identity provisioning")
			}
		})
	}
}

func TestGatewayAuth_MissingSubjectAndInvalidUsername(t *testing.T) {
	store := newMemoryStore()
	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, "")
	handler := setupGatewayHandler(store, nil, proxy)

	cases := []struct {
		name    string
		headers map[string]string
	}{
		{
			name: "missing subject",
			headers: map[string]string{
				auth.HeaderProxyEmail:             "alice@example.org",
				auth.HeaderProxyPreferredUsername: "alice",
			},
		},
		{
			name: "whitespace subject",
			headers: map[string]string{
				auth.HeaderProxyUser:              "   ",
				auth.HeaderProxyPreferredUsername: "alice",
			},
		},
		{
			name: "invalid username",
			headers: map[string]string{
				auth.HeaderProxyUser:              "proxy-sub",
				auth.HeaderProxyPreferredUsername: "invalid user!",
			},
		},
		{
			name: "username too long",
			headers: map[string]string{
				auth.HeaderProxyUser:              "proxy-sub",
				auth.HeaderProxyPreferredUsername: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := gatewayRequest(handler, http.MethodGet, "/v2/users/me", "10.1.2.3:54321", tc.headers)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestGatewayAuth_ForwardedEmailEnrollsClaimedDomain(t *testing.T) {
	store := newMemoryStore()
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

	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, "")
	handler := setupGatewayHandler(store, nil, proxy)
	rec := gatewayRequest(handler, http.MethodGet, "/v2/users/me", "10.1.2.3:54321", map[string]string{
		auth.HeaderProxyUser:              "proxy-bob-sub",
		auth.HeaderProxyEmail:             "Bob@Example.ORG",
		auth.HeaderProxyPreferredUsername: "bob",
	})
	profile := decodeGatewayProfile(t, rec)
	if profile.OrgName != "example" {
		t.Errorf("OrgName = %q, want example", profile.OrgName)
	}
	if profile.Role == nil || profile.Role.Name != auth.RoleViewer {
		t.Errorf("Role = %+v, want viewer", profile.Role)
	}

	member, err := store.GetMember(ctx, storegen.GetMemberParams{
		OrganisationID: org.ID,
		Username:       "bob",
	})
	if err != nil {
		t.Fatalf("GetMember: %v", err)
	}
	if member.RoleName != auth.RoleViewer {
		t.Errorf("member role = %q, want viewer", member.RoleName)
	}
}

func TestGatewayAuth_PartialHeadersPreserveStoredIdentity(t *testing.T) {
	store := newMemoryStore()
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

	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, "")
	handler := setupGatewayHandler(store, nil, proxy)
	first := gatewayRequest(handler, http.MethodGet, "/v2/users/me", "10.1.2.3:54321", map[string]string{
		auth.HeaderProxyUser:              "auth0|carol",
		auth.HeaderProxyEmail:             "carol+tag@example.org",
		auth.HeaderProxyPreferredUsername: "carol",
	})
	firstProfile := decodeGatewayProfile(t, first)
	if firstProfile.OrgName != "example" {
		t.Fatalf("first OrgName = %q, want example", firstProfile.OrgName)
	}

	partialRequests := []struct {
		name    string
		headers map[string]string
	}{
		{
			name: "subject only",
			headers: map[string]string{
				auth.HeaderProxyUser: "auth0|carol",
			},
		},
		{
			name: "tagged email without preferred username",
			headers: map[string]string{
				auth.HeaderProxyUser:  "auth0|carol",
				auth.HeaderProxyEmail: "carol+tag@example.org",
			},
		},
	}
	for _, tc := range partialRequests {
		t.Run(tc.name, func(t *testing.T) {
			rec := gatewayRequest(handler, http.MethodGet, "/v2/users/me", "10.1.2.3:54321", tc.headers)
			profile := decodeGatewayProfile(t, rec)
			if profile.Name != "carol" {
				t.Errorf("Name = %q, want carol", profile.Name)
			}
			if profile.Email != "carol+tag@example.org" {
				t.Errorf("Email = %q, want carol+tag@example.org", profile.Email)
			}
			if profile.OrgName != "example" {
				t.Errorf("OrgName = %q, want example", profile.OrgName)
			}
			if profile.Role == nil || profile.Role.Name != auth.RoleViewer {
				t.Errorf("Role = %+v, want viewer", profile.Role)
			}

			user, err := store.GetUserBySubject(ctx, "auth0|carol")
			if err != nil {
				t.Fatalf("GetUserBySubject: %v", err)
			}
			if user.Username != "carol" {
				t.Errorf("stored username = %q, want carol", user.Username)
			}
			if user.Email != "carol+tag@example.org" {
				t.Errorf("stored email = %q, want carol+tag@example.org", user.Email)
			}
			member, err := store.GetMember(ctx, storegen.GetMemberParams{
				OrganisationID: org.ID,
				Username:       "carol",
			})
			if err != nil {
				t.Fatalf("GetMember: %v", err)
			}
			if member.RoleName != auth.RoleViewer {
				t.Errorf("member role = %q, want viewer", member.RoleName)
			}
		})
	}
}

func TestGatewayAuth_NewUserInvalidUsernameRejected(t *testing.T) {
	store := newMemoryStore()
	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, "")
	handler := setupGatewayHandler(store, nil, proxy)

	cases := []struct {
		name    string
		subject string
		headers map[string]string
	}{
		{
			name:    "pipe subject",
			subject: "auth0|newuser",
			headers: map[string]string{
				auth.HeaderProxyUser: "auth0|newuser",
			},
		},
		{
			name:    "plus tag email local",
			subject: "newuser-sub",
			headers: map[string]string{
				auth.HeaderProxyUser:  "newuser-sub",
				auth.HeaderProxyEmail: "new+tag@example.org",
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := gatewayRequest(handler, http.MethodGet, "/v2/users/me", "10.1.2.3:54321", tc.headers)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), "Proxy identity cannot produce a valid username") {
				t.Fatalf("body = %s, want username validation detail", rec.Body.String())
			}
			if _, err := store.GetUserBySubject(context.Background(), tc.subject); err == nil {
				t.Fatal("invalid proxy username provisioned a user")
			}
		})
	}
}

func TestGatewayAuth_StatusReportsProxyAuthenticationWithoutProvisioning(t *testing.T) {
	store := newMemoryStore()
	proxy := auth.NewProxyAuthenticator(
		[]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")},
		"expected-proxy-secret",
	)
	handler := setupGatewayHandler(store, nil, proxy)

	rec := gatewayRequest(handler, http.MethodGet, "/auth/status", "10.1.2.3:54321", map[string]string{
		auth.HeaderProxySecret:            "expected-proxy-secret",
		auth.HeaderProxyUser:              "proxy-status-sub",
		auth.HeaderProxyEmail:             "status@example.org",
		auth.HeaderProxyPreferredUsername: "statususer",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var status struct {
		LoginEnabled   bool   `json:"loginEnabled"`
		Authenticated  bool   `json:"authenticated"`
		Method         string `json:"method"`
		ProxyLogoutURL string `json:"proxyLogoutUrl"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatalf("decode auth status: %v", err)
	}
	if status.LoginEnabled || !status.Authenticated || status.Method != "proxy" {
		t.Fatalf("status = %+v, want loginEnabled false authenticated true method proxy", status)
	}
	if _, err := store.GetUserBySubject(context.Background(), "proxy-status-sub"); err == nil {
		t.Fatal("/auth/status provisioned a trusted proxy user")
	}
}

func TestGatewayAuth_HeadersCannotBypassOrgMembership(t *testing.T) {
	store := newMemoryStore()
	ctx := context.Background()
	if _, err := store.UpsertOrganisation(ctx, "other"); err != nil {
		t.Fatalf("UpsertOrganisation: %v", err)
	}
	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, "")
	handler := setupGatewayHandler(store, nil, proxy)

	rec := gatewayRequest(handler, http.MethodGet, "/v2/orgs/other/apps", "10.1.2.3:54321", map[string]string{
		auth.HeaderProxyUser:              "proxy-eve-sub",
		auth.HeaderProxyEmail:             "eve@example.org",
		auth.HeaderProxyPreferredUsername: "eve",
		"X-Auth-Request-Roles":            "admin",
		"X-Auth-Request-Groups":           "admins",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403: %s", rec.Code, rec.Body.String())
	}
}

func setupGatewayHandlerWithAllowlist(store *memoryStore, validator any, proxy *auth.ProxyAuthenticator, methods []auth.AuthMethod) http.Handler {
	srv := api.NewServer(&dummyRouter{}, store, slog.Default()).
		WithAllowedAuthMethods(methods)
	srv.WithAuth(true, validator)
	if proxy != nil {
		srv.WithProxyAuth(proxy)
	}
	return api.NewHandler(store, srv)
}

func TestGatewayAuth_AllowlistProxyRejectsExplicitCredentials(t *testing.T) {
	store := newMemoryStore()
	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, "")
	handler := setupGatewayHandlerWithAllowlist(store, nil, proxy, []auth.AuthMethod{auth.AuthMethodProxy})

	allowed := gatewayRequest(handler, http.MethodGet, "/v2/users/me", "10.1.2.3:54321", map[string]string{
		auth.HeaderProxyUser:              "proxy-allow-sub",
		auth.HeaderProxyEmail:             "allow@example.org",
		auth.HeaderProxyPreferredUsername: "allowed",
	})
	if profile := decodeGatewayProfile(t, allowed); profile.Name != "allowed" {
		t.Errorf("Name = %q, want allowed", profile.Name)
	}

	cases := []struct {
		name    string
		path    string
		headers map[string]string
	}{
		{
			name: "authorization api key",
			path: "/v2/users/me",
			headers: map[string]string{
				"Authorization": "Bearer dbos_invalid_api_key",
			},
		},
		{
			name: "authorization bearer token",
			path: "/v2/users/me",
			headers: map[string]string{
				"Authorization": "Bearer opaque-token",
			},
		},
		{
			name:    "query token",
			path:    "/v2/users/me?token=opaque-token",
			headers: map[string]string{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			headers := map[string]string{
				auth.HeaderProxyUser:              "proxy-spoof-sub",
				auth.HeaderProxyEmail:             "spoof@example.org",
				auth.HeaderProxyPreferredUsername: "spoof",
			}
			for key, value := range tc.headers {
				headers[key] = value
			}
			rec := gatewayRequest(handler, http.MethodGet, tc.path, "10.1.2.3:54321", headers)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), "Authentication method not allowed") {
				t.Fatalf("body = %s, want Authentication method not allowed", rec.Body.String())
			}
			if _, err := store.GetUserBySubject(context.Background(), "proxy-spoof-sub"); err == nil {
				t.Fatal("disallowed explicit credential fell back to proxy identity provisioning")
			}
		})
	}
}

func TestGatewayAuth_AllowlistDisallowedProxyRejectsWithoutProvisioning(t *testing.T) {
	store := newMemoryStore()
	proxy := auth.NewProxyAuthenticator([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, "")
	handler := setupGatewayHandlerWithAllowlist(store, nil, proxy, []auth.AuthMethod{auth.AuthMethodBearer})

	rec := gatewayRequest(handler, http.MethodGet, "/v2/users/me", "10.1.2.3:54321", map[string]string{
		auth.HeaderProxyUser:              "proxy-blocked-sub",
		auth.HeaderProxyEmail:             "blocked@example.org",
		auth.HeaderProxyPreferredUsername: "blocked",
	})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Authentication method not allowed") {
		t.Fatalf("body = %s, want Authentication method not allowed", rec.Body.String())
	}
	if _, err := store.GetUserBySubject(context.Background(), "proxy-blocked-sub"); err == nil {
		t.Fatal("disallowed proxy request provisioned a user")
	}
}
