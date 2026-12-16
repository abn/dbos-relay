package declarative_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/abn/relay/internal/declarative"
	"github.com/abn/relay/internal/store"
	storegen "github.com/abn/relay/internal/store/gen"
	"github.com/abn/relay/internal/testdb"
)

const sampleValidYAML = `version: "1"
organisation: "testorg"
applications:
  - name: "order-service"
    description: "Processes customer orders"
  - name: "payment-service"

alert_rules:
  - app: "order-service"
    rule_type: "UnresponsiveApplication"
    receiving_app: "payment-service"
    min_interval_secs: 60
    metadata:
      threshold: 1
  - app: "order-service"
    rule_type: "SlowQueue"
    min_interval_secs: 300
    metadata:
      threshold: 3

data_plane:
  order-service:
    connection_url: "postgres://user:pass@localhost:5432/orders"
    mode: "read"
    statement_timeout_secs: 15
    max_connections: 5
    allow_unverified_delete: true
`

func TestParse_Valid(t *testing.T) {
	cfg, err := declarative.Parse([]byte(sampleValidYAML))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}

	if err := declarative.Validate(cfg); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}

	if cfg.Version != "1" {
		t.Errorf("expected version 1, got %s", cfg.Version)
	}
	if cfg.Organisation != "testorg" {
		t.Errorf("expected org testorg, got %s", cfg.Organisation)
	}
	if len(cfg.Applications) != 2 {
		t.Errorf("expected 2 applications, got %d", len(cfg.Applications))
	}
	if len(cfg.AlertRules) != 2 {
		t.Errorf("expected 2 alert rules, got %d", len(cfg.AlertRules))
	}
	if len(cfg.DataPlanes) != 1 {
		t.Errorf("expected 1 data_plane, got %d", len(cfg.DataPlanes))
	}
	if dp := cfg.DataPlanes["order-service"]; !dp.AllowUnverifiedDelete {
		t.Error("expected allow_unverified_delete to parse as true")
	}
}

func TestValidate_Errors(t *testing.T) {
	cases := []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{
			name: "unsupported version",
			yaml: `version: "2"
applications:
  - name: "valid-name"`,
			wantErr: "unsupported configuration version",
		},
		{
			name: "invalid app name uppercase",
			yaml: `version: "1"
applications:
  - name: "Invalid_Name"`,
			wantErr: "invalid application name",
		},
		{
			name: "duplicate app name",
			yaml: `version: "1"
applications:
  - name: "app-one"
  - name: "app-one"`,
			wantErr: "duplicate application name",
		},
		{
			name: "unknown alert rule type",
			yaml: `version: "1"
applications:
  - name: "app-one"
alert_rules:
  - app: "app-one"
    rule_type: "UnknownRule"`,
			wantErr: "unknown alert rule type",
		},
		{
			name: "data plane missing connection url",
			yaml: `version: "1"
data_plane:
  app-one:
    mode: "read"`,
			wantErr: "requires connection_url or connection_string_from",
		},
		{
			name: "data plane invalid mode",
			yaml: `version: "1"
data_plane:
  app-one:
    connection_url: "postgres://localhost/db"
    mode: "super-admin"`,
			wantErr: "invalid data_plane mode",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg, err := declarative.Parse([]byte(tc.yaml))
			if err != nil {
				t.Fatalf("Parse error: %v", err)
			}
			err = declarative.Validate(cfg)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestDataPlane_ResolveConnectionURL(t *testing.T) {
	t.Setenv("TEST_ORDER_DB", "postgres://user:secret@localhost:5432/orders")

	// 1. Env variable in connection_string_from
	dp1 := declarative.DataPlane{
		ConnectionStringFrom: &declarative.ConnectionSource{Env: "TEST_ORDER_DB"},
	}
	url1, err := dp1.ResolveConnectionURL()
	if err != nil || url1 != "postgres://user:secret@localhost:5432/orders" {
		t.Fatalf("expected resolved env DSN, got %s (err: %v)", url1, err)
	}

	// 2. ${ENV} expansion in connection_url
	dp2 := declarative.DataPlane{
		ConnectionURL: "${TEST_ORDER_DB}",
	}
	url2, err := dp2.ResolveConnectionURL()
	if err != nil || url2 != "postgres://user:secret@localhost:5432/orders" {
		t.Fatalf("expected expanded env DSN, got %s (err: %v)", url2, err)
	}
}

func TestPlan_SummaryAndString(t *testing.T) {
	plan := &declarative.Plan{
		Items: []declarative.DiffItem{
			{Action: declarative.ActionCreate, Kind: "Application", Name: "app-1"},
			{Action: declarative.ActionUnchanged, Kind: "Application", Name: "app-2"},
			{Action: declarative.ActionDelete, Kind: "AlertRule", Name: "app-2/SlowQueue"},
		},
	}

	summary := plan.Summary()
	if !strings.Contains(summary, "1 to create") || !strings.Contains(summary, "1 to delete") {
		t.Errorf("unexpected summary: %s", summary)
	}

	str := plan.String()
	if !strings.Contains(str, "+ [CREATE] Application (app-1)") {
		t.Errorf("unexpected plan string: %s", str)
	}
	if !strings.Contains(str, "- [DELETE] AlertRule (app-2/SlowQueue)") {
		t.Errorf("unexpected plan string: %s", str)
	}
}

func TestDiffAndApply_LiveDB(t *testing.T) {
	url, err := testdb.URL("declarative")
	if err != nil {
		t.Fatalf("deriving test database url: %v", err)
	}
	if url == "" {
		t.Skip("RELAY_TEST_DATABASE_URL is not set")
	}

	ctx := context.Background()
	s, err := store.Open(ctx, url)
	if err != nil {
		t.Fatalf("opening test store: %v", err)
	}
	defer s.Close()

	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("migrating store: %v", err)
	}
	defer func() {
		_ = s.Truncate(context.Background())
	}()

	cfg, err := declarative.Parse([]byte(sampleValidYAML))
	if err != nil {
		t.Fatalf("parsing config: %v", err)
	}

	// First diff: everything should be created
	diffPlan, err := declarative.Diff(ctx, s, cfg)
	if err != nil {
		t.Fatalf("Diff failed: %v", err)
	}
	if len(diffPlan.Items) == 0 {
		t.Fatal("expected diff items, got 0")
	}

	// Apply
	applyPlan, err := declarative.Apply(ctx, s, cfg)
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if len(applyPlan.Items) == 0 {
		t.Fatal("expected apply items, got 0")
	}

	// Second diff: everything should now be unchanged
	secondDiff, err := declarative.Diff(ctx, s, cfg)
	if err != nil {
		t.Fatalf("Second diff failed: %v", err)
	}
	for _, item := range secondDiff.Items {
		if item.Kind == "Application" && item.Action != declarative.ActionUnchanged {
			t.Errorf("expected application to be UNCHANGED, got %v", item)
		}
	}
}

func TestDomainClaims_ParseAndValidate(t *testing.T) {
	yaml := `version: "1"
organisation: "example"
domain_claims:
  - domain: "  Example.ORG  "
  - domain: "Sub.Example.org"`

	cfg, err := declarative.Parse([]byte(yaml))
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if err := declarative.Validate(cfg); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	if len(cfg.DomainClaims) != 2 {
		t.Fatalf("expected 2 domain claims, got %d", len(cfg.DomainClaims))
	}
	if cfg.DomainClaims[0].Domain != "example.org" {
		t.Errorf("expected normalized domain example.org, got %q", cfg.DomainClaims[0].Domain)
	}
	if cfg.DomainClaims[1].Domain != "sub.example.org" {
		t.Errorf("expected normalized domain sub.example.org, got %q", cfg.DomainClaims[1].Domain)
	}
}

func TestDomainClaims_ValidationErrors(t *testing.T) {
	cases := []struct {
		name    string
		domain  string
		second  string
		wantErr string
	}{
		{name: "empty", domain: "", wantErr: "domain is required"},
		{name: "whitespace", domain: "exa mple.org", wantErr: "whitespace"},
		{name: "scheme", domain: "https://example.org", wantErr: "scheme"},
		{name: "path", domain: "example.org/login", wantErr: "path"},
		{name: "at sign", domain: "user@example.org", wantErr: "@"},
		{name: "no dot", domain: "localhost", wantErr: "dot"},
		{name: "duplicate", domain: "example.org", second: "example.org", wantErr: "duplicate domain claim"},
		{name: "duplicate normalized", domain: "Example.org", second: " example.ORG ", wantErr: "duplicate domain claim"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &declarative.Config{
				Version:      "1",
				Organisation: "example",
				DomainClaims: []declarative.DomainClaim{{Domain: tc.domain}},
			}
			if tc.second != "" {
				cfg.DomainClaims = append(cfg.DomainClaims, declarative.DomainClaim{Domain: tc.second})
			}
			err := declarative.Validate(cfg)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func findDiffItem(items []declarative.DiffItem, kind, name string) (declarative.DiffItem, bool) {
	for _, item := range items {
		if item.Kind == kind && item.Name == name {
			return item, true
		}
	}
	return declarative.DiffItem{}, false
}

func TestDomainClaims_DiffAndApply_LiveDB(t *testing.T) {
	url, err := testdb.URL("declarative")
	if err != nil {
		t.Fatalf("deriving test database url: %v", err)
	}
	if url == "" {
		t.Skip("RELAY_TEST_DATABASE_URL is not set")
	}

	ctx := context.Background()
	s, err := store.Open(ctx, url)
	if err != nil {
		t.Fatalf("opening test store: %v", err)
	}
	defer s.Close()

	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("migrating store: %v", err)
	}
	defer func() {
		_ = s.Truncate(context.Background())
	}()

	cfg := &declarative.Config{
		Version:      "1",
		Organisation: "claimorg",
		DomainClaims: []declarative.DomainClaim{
			{Domain: "example.org"},
			{Domain: "  Second.Example.org  "},
		},
	}

	diffPlan, err := declarative.Diff(ctx, s, cfg)
	if err != nil {
		t.Fatalf("Diff failed: %v", err)
	}
	item, ok := findDiffItem(diffPlan.Items, "DomainClaim", "example.org")
	if !ok || item.Action != declarative.ActionCreate {
		t.Fatalf("expected CREATE DomainClaim example.org when org is missing, got %+v", diffPlan.Items)
	}
	if !strings.Contains(item.Details, "organisation not yet created") {
		t.Fatalf("expected missing-org detail, got %q", item.Details)
	}
	item, ok = findDiffItem(diffPlan.Items, "DomainClaim", "second.example.org")
	if !ok || item.Action != declarative.ActionCreate {
		t.Fatalf("expected normalized CREATE DomainClaim second.example.org, got %+v", diffPlan.Items)
	}

	applyPlan, err := declarative.Apply(ctx, s, cfg)
	if err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	for _, domain := range []string{"example.org", "second.example.org"} {
		item, ok = findDiffItem(applyPlan.Items, "DomainClaim", domain)
		if !ok || item.Action != declarative.ActionCreate {
			t.Fatalf("expected CREATE DomainClaim %s, got %+v", domain, applyPlan.Items)
		}
	}

	org, err := s.Queries().GetOrganisationByName(ctx, "claimorg")
	if err != nil {
		t.Fatalf("GetOrganisationByName: %v", err)
	}
	claims, err := s.Queries().ListDomainClaims(ctx, org.ID)
	if err != nil || len(claims) != 2 {
		t.Fatalf("expected 2 stored domain claims, got %d (err: %v)", len(claims), err)
	}

	unchangedDiff, err := declarative.Diff(ctx, s, cfg)
	if err != nil {
		t.Fatalf("second Diff failed: %v", err)
	}
	for _, domain := range []string{"example.org", "second.example.org"} {
		item, ok = findDiffItem(unchangedDiff.Items, "DomainClaim", domain)
		if !ok || item.Action != declarative.ActionUnchanged {
			t.Fatalf("expected UNCHANGED DomainClaim %s, got %+v", domain, unchangedDiff.Items)
		}
	}

	trimmed := &declarative.Config{
		Version:      "1",
		Organisation: "claimorg",
		DomainClaims: []declarative.DomainClaim{{Domain: "example.org"}},
	}
	deleteDiff, err := declarative.Diff(ctx, s, trimmed)
	if err != nil {
		t.Fatalf("delete Diff failed: %v", err)
	}
	item, ok = findDiffItem(deleteDiff.Items, "DomainClaim", "second.example.org")
	if !ok || item.Action != declarative.ActionDelete {
		t.Fatalf("expected DELETE DomainClaim second.example.org, got %+v", deleteDiff.Items)
	}
	item, ok = findDiffItem(deleteDiff.Items, "DomainClaim", "example.org")
	if !ok || item.Action != declarative.ActionUnchanged {
		t.Fatalf("expected UNCHANGED DomainClaim example.org, got %+v", deleteDiff.Items)
	}

	deletePlan, err := declarative.Apply(ctx, s, trimmed)
	if err != nil {
		t.Fatalf("delete Apply failed: %v", err)
	}
	item, ok = findDiffItem(deletePlan.Items, "DomainClaim", "second.example.org")
	if !ok || item.Action != declarative.ActionDelete {
		t.Fatalf("expected DELETE DomainClaim second.example.org from Apply, got %+v", deletePlan.Items)
	}
	claims, err = s.Queries().ListDomainClaims(ctx, org.ID)
	if err != nil || len(claims) != 1 || claims[0].Domain != "example.org" {
		t.Fatalf("expected only example.org to remain, got %+v (err: %v)", claims, err)
	}

	conflictCfg := &declarative.Config{
		Version:      "1",
		Organisation: "conflicttorg",
		DomainClaims: []declarative.DomainClaim{
			{Domain: "new.example.org"},
			{Domain: "example.org"},
		},
	}
	if _, err := declarative.Diff(ctx, s, conflictCfg); err == nil || !strings.Contains(err.Error(), "already claimed by another organisation") {
		t.Fatalf("expected conflict error from Diff, got %v", err)
	}
	if _, err := declarative.Apply(ctx, s, conflictCfg); err == nil || !strings.Contains(err.Error(), "already claimed by another organisation") {
		t.Fatalf("expected conflict error from Apply, got %v", err)
	}
	if _, err := s.Queries().GetOrganisationByName(ctx, "conflicttorg"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("expected failed Apply to roll back organisation creation, got err: %v", err)
	}
	if _, err := s.Queries().GetDomainClaim(ctx, "new.example.org"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("expected failed Apply to roll back earlier claim creation, got err: %v", err)
	}
	owner, err := s.Queries().GetDomainClaim(ctx, "example.org")
	if err != nil {
		t.Fatalf("GetDomainClaim example.org: %v", err)
	}
	if owner.OrganisationID != org.ID {
		t.Fatalf("expected example.org to remain owned by claimorg")
	}

	emptyCfg := &declarative.Config{
		Version:      "1",
		Organisation: "claimorg",
	}
	emptyDiff, err := declarative.Diff(ctx, s, emptyCfg)
	if err != nil {
		t.Fatalf("empty Diff failed: %v", err)
	}
	item, ok = findDiffItem(emptyDiff.Items, "DomainClaim", "example.org")
	if !ok || item.Action != declarative.ActionDelete {
		t.Fatalf("expected DELETE DomainClaim example.org for empty desired state, got %+v", emptyDiff.Items)
	}
	if _, err := declarative.Apply(ctx, s, emptyCfg); err != nil {
		t.Fatalf("empty Apply failed: %v", err)
	}
	claims, err = s.Queries().ListDomainClaims(ctx, org.ID)
	if err != nil || len(claims) != 0 {
		t.Fatalf("expected no domain claims after empty apply, got %d (err: %v)", len(claims), err)
	}
}

func TestValidate_AlertRuleTypes_OpenAPISpecParity(t *testing.T) {
	validTypes := []string{"WorkflowFailure", "SlowQueue", "UnresponsiveApplication"}
	for _, rt := range validTypes {
		t.Run("valid_"+rt, func(t *testing.T) {
			cfg := &declarative.Config{
				Version:      "1",
				Organisation: "testorg",
				Applications: []declarative.Application{{Name: "test-app"}},
				AlertRules: []declarative.AlertRule{
					{
						App:      "test-app",
						RuleType: rt,
					},
				},
			}
			if err := declarative.Validate(cfg); err != nil {
				t.Fatalf("expected rule type %q to be valid, got error: %v", rt, err)
			}
		})
	}

	invalidTypes := []string{"RecoveryFlapping", "StrandedVersion", "InvalidType", ""}
	for _, rt := range invalidTypes {
		t.Run("invalid_"+rt, func(t *testing.T) {
			cfg := &declarative.Config{
				Version:      "1",
				Organisation: "testorg",
				Applications: []declarative.Application{{Name: "test-app"}},
				AlertRules: []declarative.AlertRule{
					{
						App:      "test-app",
						RuleType: rt,
					},
				},
			}
			if err := declarative.Validate(cfg); err == nil {
				t.Fatalf("expected rule type %q to be rejected, but Validate succeeded", rt)
			}
		})
	}
}

func TestApply_TransactionalRollback_LiveDB(t *testing.T) {
	url, err := testdb.URL("declarative")
	if err != nil {
		t.Fatalf("deriving test database url: %v", err)
	}
	if url == "" {
		t.Skip("RELAY_TEST_DATABASE_URL is not set")
	}

	ctx := context.Background()
	s, err := store.Open(ctx, url)
	if err != nil {
		t.Fatalf("opening test store: %v", err)
	}
	defer s.Close()

	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("migrating store: %v", err)
	}
	defer func() {
		_ = s.Truncate(context.Background())
	}()

	orgName := "auditorg2"

	// Config with invalid second application name violating database check constraint
	failingCfg := &declarative.Config{
		Version:      "1",
		Organisation: orgName,
		Applications: []declarative.Application{
			{Name: "app_gamma"},
			{Name: "INVALID_UPPERCASE_NAME"},
		},
	}

	// Apply should fail mid-way when inserting the invalid application
	_, applyErr := declarative.Apply(ctx, s, failingCfg)
	if applyErr == nil {
		t.Fatal("expected Apply with invalid application name to fail, but it succeeded")
	}

	// Assert transactional rollback: organisation does not exist
	_, err = s.Queries().GetOrganisationByName(ctx, orgName)
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("expected organisation %q to not exist after rollback, got err: %v", orgName, err)
	}

	// Corrected config
	validCfg := &declarative.Config{
		Version:      "1",
		Organisation: orgName,
		Applications: []declarative.Application{
			{Name: "app_gamma"},
			{Name: "app_delta"},
		},
	}

	// Subsequent apply must succeed and generate usable API keys
	plan, err := declarative.Apply(ctx, s, validCfg)
	if err != nil {
		t.Fatalf("expected corrected Apply to succeed, got error: %v", err)
	}
	if len(plan.GeneratedKeys) == 0 {
		t.Fatal("expected plan.GeneratedKeys to be non-empty after fresh apply")
	}

	org, err := s.Queries().GetOrganisationByName(ctx, orgName)
	if err != nil {
		t.Fatalf("expected organisation %q to exist after successful apply: %v", orgName, err)
	}
	apps, err := s.Queries().ListApplicationsByOrganisation(ctx, org.ID)
	if err != nil || len(apps) != 2 {
		t.Fatalf("expected 2 applications, got %d (err: %v)", len(apps), err)
	}
}

func TestApplyDoesNotRemintAfterRevokedKey(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, "sqlite://:memory:")
	if err != nil {
		t.Fatalf("open sqlite store: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("migrate sqlite store: %v", err)
	}

	cfg := &declarative.Config{
		Version:      "1",
		Organisation: "revoked_key_org",
		Applications: []declarative.Application{{Name: "order-service"}},
	}
	plan, err := declarative.Apply(ctx, s, cfg)
	if err != nil {
		t.Fatalf("first apply: %v", err)
	}
	if len(plan.GeneratedKeys) == 0 {
		t.Fatal("expected fresh apply to create default API key")
	}

	org, err := s.Queries().GetOrganisationByName(ctx, cfg.Organisation)
	if err != nil {
		t.Fatalf("get org: %v", err)
	}
	keys, err := s.Queries().ListAPIKeys(ctx, org.ID)
	if err != nil || len(keys) != 1 {
		t.Fatalf("expected one active key, got %d (err: %v)", len(keys), err)
	}
	if _, err := s.Queries().RevokeAPIKey(ctx, storegen.RevokeAPIKeyParams{ID: keys[0].ID, OrganisationID: org.ID}); err != nil {
		t.Fatalf("revoke key: %v", err)
	}

	plan, err = declarative.Apply(ctx, s, cfg)
	if err != nil {
		t.Fatalf("second apply: %v", err)
	}
	if len(plan.GeneratedKeys) != 0 {
		t.Fatalf("expected no new key after revocation, generated %v", plan.GeneratedKeys)
	}
	keys, err = s.Queries().ListAPIKeys(ctx, org.ID)
	if err != nil {
		t.Fatalf("list keys: %v", err)
	}
	if len(keys) != 0 {
		t.Fatalf("expected no active keys, got %+v", keys)
	}
}
