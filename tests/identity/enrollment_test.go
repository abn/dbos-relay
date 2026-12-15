package identity_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	apigen "github.com/abn/relay/internal/api/gen"
	"github.com/abn/relay/internal/auth"
	storegen "github.com/abn/relay/internal/store/gen"
)

func getCurrentUserProfile(t *testing.T, baseURL, token string) apigen.UserProfile {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, baseURL+"/v2/users/me", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /v2/users/me: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("GET /v2/users/me status = %d: %s", resp.StatusCode, string(body))
	}
	var profile apigen.UserProfile
	if err := json.NewDecoder(resp.Body).Decode(&profile); err != nil {
		t.Fatalf("decode user profile: %v", err)
	}
	return profile
}

func TestEnrollment_NewUserVerifiedClaimedDomain(t *testing.T) {
	idp := newMockIdP(t)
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

	validator := auth.NewOIDCValidator(idp.server.URL, "relay-client", idp.server.Client())
	ts := setupServer(store, true, validator)
	defer ts.Close()

	token := idp.mintToken(t, map[string]any{
		"sub":                "new-user-sub",
		"email":              "new.user@example.org",
		"email_verified":     true,
		"preferred_username": "newuser",
		"iss":                idp.server.URL,
		"aud":                "relay-client",
		"exp":                time.Now().Add(time.Hour).Unix(),
	})

	profile := getCurrentUserProfile(t, ts.URL, token)
	if profile.OrgName != "example" {
		t.Errorf("OrgName = %q, want example", profile.OrgName)
	}
	if profile.Role == nil || profile.Role.Name != auth.RoleViewer {
		t.Errorf("Role = %+v, want viewer", profile.Role)
	}

	user, err := store.GetUserBySubject(ctx, "new-user-sub")
	if err != nil {
		t.Fatalf("GetUserBySubject: %v", err)
	}
	member, err := store.GetMember(ctx, storegen.GetMemberParams{
		OrganisationID: org.ID,
		Username:       user.Username,
	})
	if err != nil {
		t.Fatalf("GetMember: %v", err)
	}
	if member.RoleName != auth.RoleViewer {
		t.Errorf("member role = %q, want viewer", member.RoleName)
	}
	orgs, err := store.ListAllOrganisations(ctx)
	if err != nil {
		t.Fatalf("ListAllOrganisations: %v", err)
	}
	if len(orgs) != 1 {
		t.Errorf("organisations = %d (%+v), want only the claimed organisation", len(orgs), orgs)
	}
}

func TestEnrollment_ExistingUserJoinsClaimedOrganisation(t *testing.T) {
	idp := newMockIdP(t)
	store := newMemoryStore()
	ctx := context.Background()

	validator := auth.NewOIDCValidator(idp.server.URL, "relay-client", idp.server.Client())
	ts := setupServer(store, true, validator)
	defer ts.Close()

	token := idp.mintToken(t, map[string]any{
		"sub":                "existing-alice-sub",
		"email":              "alice@example.org",
		"email_verified":     true,
		"preferred_username": "alice",
		"iss":                idp.server.URL,
		"aud":                "relay-client",
		"exp":                time.Now().Add(time.Hour).Unix(),
	})

	before := getCurrentUserProfile(t, ts.URL, token)
	if before.OrgName != "alice" {
		t.Fatalf("initial OrgName = %q, want personal org alice", before.OrgName)
	}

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

	after := getCurrentUserProfile(t, ts.URL, token)
	if after.OrgName != "example" {
		t.Errorf("OrgName after claim = %q, want example", after.OrgName)
	}
	if after.Role == nil || after.Role.Name != auth.RoleViewer {
		t.Errorf("Role after claim = %+v, want viewer", after.Role)
	}

	user, err := store.GetUserBySubject(ctx, "existing-alice-sub")
	if err != nil {
		t.Fatalf("GetUserBySubject: %v", err)
	}
	member, err := store.GetMember(ctx, storegen.GetMemberParams{
		OrganisationID: org.ID,
		Username:       user.Username,
	})
	if err != nil {
		t.Fatalf("GetMember: %v", err)
	}
	if member.RoleName != auth.RoleViewer {
		t.Errorf("member role = %q, want viewer", member.RoleName)
	}
}

func TestEnrollment_ExistingAdminMemberNotDowngraded(t *testing.T) {
	idp := newMockIdP(t)
	store := newMemoryStore()
	ctx := context.Background()

	personal, err := store.UpsertOrganisation(ctx, "admin-personal")
	if err != nil {
		t.Fatalf("UpsertOrganisation personal: %v", err)
	}
	org, err := store.UpsertOrganisation(ctx, "example")
	if err != nil {
		t.Fatalf("UpsertOrganisation example: %v", err)
	}
	user, err := store.UpsertUser(ctx, storegen.UpsertUserParams{
		Subject:  "existing-admin-sub",
		Username: "adminuser",
		Email:    "admin@example.org",
	})
	if err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	if _, err := store.UpsertMemberRole(ctx, storegen.UpsertMemberRoleParams{
		OrganisationID: personal.ID,
		UserID:         user.ID,
		RoleName:       auth.RoleAdmin,
	}); err != nil {
		t.Fatalf("grant personal admin: %v", err)
	}
	if _, err := store.UpsertMemberRole(ctx, storegen.UpsertMemberRoleParams{
		OrganisationID: org.ID,
		UserID:         user.ID,
		RoleName:       auth.RoleAdmin,
	}); err != nil {
		t.Fatalf("grant claimed org admin: %v", err)
	}
	if _, err := store.CreateDomainClaim(ctx, storegen.CreateDomainClaimParams{
		OrganisationID: org.ID,
		Domain:         "example.org",
	}); err != nil {
		t.Fatalf("CreateDomainClaim: %v", err)
	}

	validator := auth.NewOIDCValidator(idp.server.URL, "relay-client", idp.server.Client())
	ts := setupServer(store, true, validator)
	defer ts.Close()

	token := idp.mintToken(t, map[string]any{
		"sub":                "existing-admin-sub",
		"email":              "admin@example.org",
		"email_verified":     true,
		"preferred_username": "adminuser",
		"iss":                idp.server.URL,
		"aud":                "relay-client",
		"exp":                time.Now().Add(time.Hour).Unix(),
	})

	profile := getCurrentUserProfile(t, ts.URL, token)
	if profile.OrgName != "example" {
		t.Errorf("OrgName = %q, want example", profile.OrgName)
	}
	if profile.Role == nil || profile.Role.Name != auth.RoleAdmin {
		t.Errorf("Role = %+v, want admin", profile.Role)
	}

	member, err := store.GetMember(ctx, storegen.GetMemberParams{
		OrganisationID: org.ID,
		Username:       "adminuser",
	})
	if err != nil {
		t.Fatalf("GetMember: %v", err)
	}
	if member.RoleName != auth.RoleAdmin {
		t.Errorf("member role = %q, want admin", member.RoleName)
	}
}

func TestEnrollment_RequiresVerifiedEmail(t *testing.T) {
	idp := newMockIdP(t)
	ctx := context.Background()

	cases := []struct {
		name     string
		email    string
		verified *bool
	}{
		{name: "absent", email: "bob@example.org"},
		{name: "false", email: "bob@example.org", verified: boolPtr(false)},
		{name: "malformed", email: "@example.org", verified: boolPtr(true)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newMemoryStore()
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

			validator := auth.NewOIDCValidator(idp.server.URL, "relay-client", idp.server.Client())
			ts := setupServer(store, true, validator)
			defer ts.Close()

			claims := map[string]any{
				"sub":                "unverified-sub",
				"email":              tc.email,
				"preferred_username": "bob",
				"iss":                idp.server.URL,
				"aud":                "relay-client",
				"exp":                time.Now().Add(time.Hour).Unix(),
			}
			if tc.verified != nil {
				claims["email_verified"] = *tc.verified
			}
			token := idp.mintToken(t, claims)

			profile := getCurrentUserProfile(t, ts.URL, token)
			if profile.OrgName != "bob" {
				t.Errorf("OrgName = %q, want personal org bob", profile.OrgName)
			}
			if profile.Role == nil || profile.Role.Name != auth.RoleAdmin {
				t.Errorf("Role = %+v, want admin", profile.Role)
			}
			if _, err := store.GetMember(ctx, storegen.GetMemberParams{
				OrganisationID: org.ID,
				Username:       "bob",
			}); err == nil {
				t.Error("unverified or malformed email enrolled the user in the claimed organisation")
			}
		})
	}
}

func TestEnrollment_MixedCaseEmailAndDomainNormalization(t *testing.T) {
	idp := newMockIdP(t)
	store := newMemoryStore()
	ctx := context.Background()

	org, err := store.UpsertOrganisation(ctx, "example")
	if err != nil {
		t.Fatalf("UpsertOrganisation: %v", err)
	}
	admin, err := store.UpsertUser(ctx, storegen.UpsertUserParams{
		Subject:  "mixed-admin-sub",
		Username: "adminuser",
		Email:    "admin@example.org",
	})
	if err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	if _, err := store.UpsertMemberRole(ctx, storegen.UpsertMemberRoleParams{
		OrganisationID: org.ID,
		UserID:         admin.ID,
		RoleName:       auth.RoleAdmin,
	}); err != nil {
		t.Fatalf("grant admin: %v", err)
	}

	validator := auth.NewOIDCValidator(idp.server.URL, "relay-client", idp.server.Client())
	ts := setupServer(store, true, validator)
	defer ts.Close()

	adminToken := idp.mintToken(t, map[string]any{
		"sub":                "mixed-admin-sub",
		"email":              "admin@example.org",
		"email_verified":     true,
		"preferred_username": "adminuser",
		"iss":                idp.server.URL,
		"aud":                "relay-client",
		"exp":                time.Now().Add(time.Hour).Unix(),
	})
	req, err := http.NewRequest(
		http.MethodPost,
		ts.URL+"/v2/orgs/example/domain-claims",
		strings.NewReader(`{"domain":" Mixed.Example.ORG "}`),
	)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+adminToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST domain claim: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("POST domain claim status = %d: %s", resp.StatusCode, string(body))
	}
	var claim apigen.DomainClaim
	if err := json.NewDecoder(resp.Body).Decode(&claim); err != nil {
		t.Fatalf("decode domain claim: %v", err)
	}
	if claim.Domain != "mixed.example.org" {
		t.Errorf("stored claim domain = %q, want mixed.example.org", claim.Domain)
	}

	token := idp.mintToken(t, map[string]any{
		"sub":                "mixed-user-sub",
		"email":              "New.User@MIXED.EXAMPLE.ORG",
		"email_verified":     true,
		"preferred_username": "newuser",
		"iss":                idp.server.URL,
		"aud":                "relay-client",
		"exp":                time.Now().Add(time.Hour).Unix(),
	})
	profile := getCurrentUserProfile(t, ts.URL, token)
	if profile.OrgName != "example" {
		t.Errorf("OrgName = %q, want example", profile.OrgName)
	}
	if profile.Role == nil || profile.Role.Name != auth.RoleViewer {
		t.Errorf("Role = %+v, want viewer", profile.Role)
	}
	member, err := store.GetMember(ctx, storegen.GetMemberParams{
		OrganisationID: org.ID,
		Username:       "newuser",
	})
	if err != nil {
		t.Fatalf("GetMember: %v", err)
	}
	if member.RoleName != auth.RoleViewer {
		t.Errorf("member role = %q, want viewer", member.RoleName)
	}
}

func TestEnrollment_UsersMeReportsClaimedOrganisation(t *testing.T) {
	idp := newMockIdP(t)
	store := newMemoryStore()
	ctx := context.Background()

	personal, err := store.UpsertOrganisation(ctx, "viewer-personal")
	if err != nil {
		t.Fatalf("UpsertOrganisation personal: %v", err)
	}
	org, err := store.UpsertOrganisation(ctx, "example")
	if err != nil {
		t.Fatalf("UpsertOrganisation example: %v", err)
	}
	if _, err := store.CreateDomainClaim(ctx, storegen.CreateDomainClaimParams{
		OrganisationID: org.ID,
		Domain:         "example.org",
	}); err != nil {
		t.Fatalf("CreateDomainClaim: %v", err)
	}
	user, err := store.UpsertUser(ctx, storegen.UpsertUserParams{
		Subject:  "viewer-sub",
		Username: "vieweruser",
		Email:    "viewer@example.org",
	})
	if err != nil {
		t.Fatalf("UpsertUser: %v", err)
	}
	if _, err := store.UpsertMemberRole(ctx, storegen.UpsertMemberRoleParams{
		OrganisationID: personal.ID,
		UserID:         user.ID,
		RoleName:       auth.RoleAdmin,
	}); err != nil {
		t.Fatalf("grant personal admin: %v", err)
	}
	if _, err := store.UpsertMemberRole(ctx, storegen.UpsertMemberRoleParams{
		OrganisationID: org.ID,
		UserID:         user.ID,
		RoleName:       auth.RoleViewer,
	}); err != nil {
		t.Fatalf("grant claimed viewer: %v", err)
	}

	validator := auth.NewOIDCValidator(idp.server.URL, "relay-client", idp.server.Client())
	ts := setupServer(store, true, validator)
	defer ts.Close()

	token := idp.mintToken(t, map[string]any{
		"sub":                "viewer-sub",
		"email":              "viewer@example.org",
		"email_verified":     true,
		"preferred_username": "vieweruser",
		"iss":                idp.server.URL,
		"aud":                "relay-client",
		"exp":                time.Now().Add(time.Hour).Unix(),
	})

	profile := getCurrentUserProfile(t, ts.URL, token)
	if profile.OrgName != "example" {
		t.Errorf("OrgName = %q, want example", profile.OrgName)
	}
	if profile.OrgId != formatUUID(org.ID) {
		t.Errorf("OrgId = %q, want %q", profile.OrgId, formatUUID(org.ID))
	}
	if profile.Role == nil || profile.Role.Name != auth.RoleViewer {
		t.Errorf("Role = %+v, want viewer", profile.Role)
	}
}

func boolPtr(v bool) *bool {
	return &v
}
