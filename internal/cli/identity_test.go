package cli

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/abn/relay/internal/store"
	"github.com/abn/relay/internal/store/gen"
)

func newIdentityTestDB(t *testing.T) (string, *store.Store) {
	t.Helper()
	ctx := context.Background()
	dbURL := "sqlite://" + filepath.Join(t.TempDir(), "relay.db")
	s, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(s.Close)
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("migrate store: %v", err)
	}
	return dbURL, s
}

func executeIdentityCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := newRootCommand()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return buf.String(), err
}

func TestDomainClaimCLIAddListRemove(t *testing.T) {
	ctx := context.Background()
	dbURL, s := newIdentityTestDB(t)

	out, err := executeIdentityCLI(t, "domain-claim", "add", "--database-url", dbURL, "--org", "example", "--domain", "  Example.ORG  ")
	if err != nil {
		t.Fatalf("domain-claim add failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "example.org") {
		t.Fatalf("expected normalized domain in output, got: %s", out)
	}

	claim, err := s.Queries().GetDomainClaim(ctx, "example.org")
	if err != nil {
		t.Fatalf("GetDomainClaim: %v", err)
	}
	org, err := s.Queries().GetOrganisationByName(ctx, "example")
	if err != nil {
		t.Fatalf("GetOrganisationByName: %v", err)
	}
	if claim.OrganisationID != org.ID {
		t.Fatalf("expected claim to belong to organisation example")
	}

	out, err = executeIdentityCLI(t, "domain-claim", "list", "--database-url", dbURL, "--org", "example")
	if err != nil {
		t.Fatalf("domain-claim list failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "example.org") {
		t.Fatalf("expected list output to include example.org, got: %s", out)
	}

	out, err = executeIdentityCLI(t, "domain-claim", "add", "--database-url", dbURL, "--org", "example", "--domain", "EXAMPLE.org")
	if err != nil {
		t.Fatalf("repeated domain-claim add failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "already claimed") {
		t.Fatalf("expected already-claimed message, got: %s", out)
	}

	out, err = executeIdentityCLI(t, "domain-claim", "remove", "--database-url", dbURL, "--org", "example", "--domain", "EXAMPLE.org")
	if err != nil {
		t.Fatalf("domain-claim remove failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "example.org") {
		t.Fatalf("expected removed domain in output, got: %s", out)
	}
	if _, err := s.Queries().GetDomainClaim(ctx, "example.org"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("expected claim to be removed, got err: %v", err)
	}

	out, err = executeIdentityCLI(t, "domain-claim", "list", "--database-url", dbURL, "--org", "example")
	if err != nil {
		t.Fatalf("domain-claim list after remove failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "No domain claims") {
		t.Fatalf("expected empty list message, got: %s", out)
	}
}

func TestDomainClaimCLIErrors(t *testing.T) {
	ctx := context.Background()
	dbURL, s := newIdentityTestDB(t)

	org, err := s.Queries().CreateOrganisation(ctx, "owner")
	if err != nil {
		t.Fatalf("CreateOrganisation: %v", err)
	}
	if _, err := s.Queries().CreateDomainClaim(ctx, gen.CreateDomainClaimParams{
		OrganisationID: org.ID,
		Domain:         "example.org",
	}); err != nil {
		t.Fatalf("CreateDomainClaim: %v", err)
	}

	if _, err := executeIdentityCLI(t, "domain-claim", "add", "--database-url", dbURL, "--org", "other", "--domain", "https://example.org"); err == nil || !strings.Contains(err.Error(), "scheme") {
		t.Fatalf("expected invalid domain error, got %v", err)
	}
	if _, err := executeIdentityCLI(t, "domain-claim", "add", "--database-url", dbURL, "--org", "other", "--domain", "example.org"); err == nil || !strings.Contains(err.Error(), "another organisation") {
		t.Fatalf("expected cross-organisation conflict error, got %v", err)
	}
	if _, err := s.Queries().GetOrganisationByName(ctx, "other"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("expected conflicting add to roll back organisation creation, got err: %v", err)
	}
	claim, err := s.Queries().GetDomainClaim(ctx, "example.org")
	if err != nil {
		t.Fatalf("GetDomainClaim: %v", err)
	}
	if claim.OrganisationID != org.ID {
		t.Fatalf("expected original owner to keep the claim")
	}

	if _, err := executeIdentityCLI(t, "domain-claim", "remove", "--database-url", dbURL, "--org", "owner", "--domain", "missing.example.org"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected missing claim error, got %v", err)
	}
	if _, err := executeIdentityCLI(t, "domain-claim", "remove", "--database-url", dbURL, "--org", "missing", "--domain", "example.org"); err == nil || !strings.Contains(err.Error(), "organisation") {
		t.Fatalf("expected missing organisation error, got %v", err)
	}
	if _, err := executeIdentityCLI(t, "domain-claim", "list", "--database-url", dbURL, "--org", "missing"); err == nil || !strings.Contains(err.Error(), "organisation") {
		t.Fatalf("expected missing organisation list error, got %v", err)
	}
}

func TestDomainClaimCLITenantScoping(t *testing.T) {
	ctx := context.Background()
	dbURL, s := newIdentityTestDB(t)

	owner, err := s.Queries().CreateOrganisation(ctx, "owner")
	if err != nil {
		t.Fatalf("CreateOrganisation owner: %v", err)
	}
	if _, err := s.Queries().CreateOrganisation(ctx, "other"); err != nil {
		t.Fatalf("CreateOrganisation other: %v", err)
	}
	if _, err := s.Queries().CreateDomainClaim(ctx, gen.CreateDomainClaimParams{
		OrganisationID: owner.ID,
		Domain:         "example.org",
	}); err != nil {
		t.Fatalf("CreateDomainClaim: %v", err)
	}

	out, err := executeIdentityCLI(t, "domain-claim", "list", "--database-url", dbURL, "--org", "other")
	if err != nil {
		t.Fatalf("domain-claim list for other org failed: %v\n%s", err, out)
	}
	if strings.Contains(out, "example.org") {
		t.Fatalf("expected other org list not to include owner claim, got: %s", out)
	}
	if !strings.Contains(out, "No domain claims") {
		t.Fatalf("expected empty list message for other org, got: %s", out)
	}

	if _, err := executeIdentityCLI(t, "domain-claim", "remove", "--database-url", dbURL, "--org", "other", "--domain", "example.org"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected other org remove to fail, got %v", err)
	}
	claim, err := s.Queries().GetDomainClaim(ctx, "example.org")
	if err != nil {
		t.Fatalf("GetDomainClaim after foreign remove attempt: %v", err)
	}
	if claim.OrganisationID != owner.ID {
		t.Fatalf("expected owner claim to remain owned by owner organisation")
	}
}

func TestMemberGrantCLITenantScoping(t *testing.T) {
	ctx := context.Background()
	dbURL, s := newIdentityTestDB(t)

	owner, err := s.Queries().CreateOrganisation(ctx, "owner")
	if err != nil {
		t.Fatalf("CreateOrganisation owner: %v", err)
	}
	other, err := s.Queries().CreateOrganisation(ctx, "other")
	if err != nil {
		t.Fatalf("CreateOrganisation other: %v", err)
	}
	if _, err := s.Queries().CreateUser(ctx, gen.CreateUserParams{
		Subject:  "subject-alice",
		Username: "alice",
		Email:    "alice@example.org",
	}); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if _, err := s.Queries().CreateRole(ctx, gen.CreateRoleParams{
		OrganisationID: owner.ID,
		Name:           "auditor",
		Permissions:    []string{"application.read"},
	}); err != nil {
		t.Fatalf("CreateRole: %v", err)
	}

	if _, err := executeIdentityCLI(t, "member", "grant", "--database-url", dbURL, "--org", "other", "--user", "alice", "--role", "auditor"); err == nil || !strings.Contains(err.Error(), "role") {
		t.Fatalf("expected cross-organisation custom role to be rejected, got %v", err)
	}
	if _, err := s.Queries().GetMember(ctx, gen.GetMemberParams{
		OrganisationID: other.ID,
		Username:       "alice",
	}); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("expected no membership created in other organisation, got err: %v", err)
	}
}

func TestMemberGrantCLI(t *testing.T) {
	ctx := context.Background()
	dbURL, s := newIdentityTestDB(t)

	org, err := s.Queries().CreateOrganisation(ctx, "example")
	if err != nil {
		t.Fatalf("CreateOrganisation: %v", err)
	}
	user, err := s.Queries().CreateUser(ctx, gen.CreateUserParams{
		Subject:  "subject-alice",
		Username: "alice",
		Email:    "alice@example.org",
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	out, err := executeIdentityCLI(t, "member", "grant", "--database-url", dbURL, "--org", "example", "--user", "alice", "--role", "admin")
	if err != nil {
		t.Fatalf("member grant failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "admin") || !strings.Contains(out, "alice") {
		t.Fatalf("expected grant output to name role and user, got: %s", out)
	}
	member, err := s.Queries().GetMember(ctx, gen.GetMemberParams{
		OrganisationID: org.ID,
		Username:       "alice",
	})
	if err != nil || member.RoleName != "admin" {
		t.Fatalf("expected alice role admin, got %q (err: %v)", member.RoleName, err)
	}

	customRole, err := s.Queries().CreateRole(ctx, gen.CreateRoleParams{
		OrganisationID: org.ID,
		Name:           "auditor",
		Permissions:    []string{"application.read"},
	})
	if err != nil {
		t.Fatalf("CreateRole: %v", err)
	}
	if _, err := executeIdentityCLI(t, "member", "grant", "--database-url", dbURL, "--org", "example", "--user", "alice", "--role", customRole.Name); err != nil {
		t.Fatalf("member grant custom role failed: %v", err)
	}
	member, err = s.Queries().GetMember(ctx, gen.GetMemberParams{
		OrganisationID: org.ID,
		Username:       "alice",
	})
	if err != nil || member.RoleName != "auditor" {
		t.Fatalf("expected alice role auditor, got %q (err: %v)", member.RoleName, err)
	}

	if _, err := executeIdentityCLI(t, "member", "grant", "--database-url", dbURL, "--org", "example", "--user", "alice", "--role", "missing-role"); err == nil || !strings.Contains(err.Error(), "role") {
		t.Fatalf("expected unknown role error, got %v", err)
	}
	member, err = s.Queries().GetMember(ctx, gen.GetMemberParams{
		OrganisationID: org.ID,
		Username:       "alice",
	})
	if err != nil || member.RoleName != "auditor" {
		t.Fatalf("expected failed grant to leave role unchanged, got %q (err: %v)", member.RoleName, err)
	}

	if _, err := executeIdentityCLI(t, "member", "grant", "--database-url", dbURL, "--org", "example", "--user", "nobody", "--role", "viewer"); err == nil || !strings.Contains(err.Error(), "user") {
		t.Fatalf("expected missing user error, got %v", err)
	}
	if _, err := executeIdentityCLI(t, "member", "grant", "--database-url", dbURL, "--org", "missing", "--user", "alice", "--role", "viewer"); err == nil || !strings.Contains(err.Error(), "organisation") {
		t.Fatalf("expected missing organisation error, got %v", err)
	}

	members, err := s.Queries().ListMembersByOrganisation(ctx, org.ID)
	if err != nil {
		t.Fatalf("ListMembersByOrganisation: %v", err)
	}
	if len(members) != 1 || members[0].UserID != user.ID || members[0].RoleName != "auditor" {
		t.Fatalf("unexpected members: %+v", members)
	}
}
