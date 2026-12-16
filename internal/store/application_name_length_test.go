package store

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/abn/relay/internal/store/gen"
	"github.com/abn/relay/internal/testdb"
)

func sqliteDB(t *testing.T, s *Store) *sql.DB {
	t.Helper()
	b, ok := s.b.(*sqliteBackend)
	if !ok {
		t.Fatalf("store backend is not sqlite, got %T", s.b)
	}
	return b.db
}

func indexExists(t *testing.T, db *sql.DB, indexName string) bool {
	t.Helper()
	var name string
	err := db.QueryRow(
		"SELECT name FROM sqlite_master WHERE type='index' AND name=?",
		indexName,
	).Scan(&name)
	if err == sql.ErrNoRows {
		return false
	}
	if err != nil {
		t.Fatalf("checking index %q: %v", indexName, err)
	}
	return true
}

func foreignKeyCheck(t *testing.T, db *sql.DB) []map[string]any {
	t.Helper()
	rows, err := db.Query("PRAGMA foreign_key_check")
	if err != nil {
		t.Fatalf("foreign_key_check: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var results []map[string]any
	cols, err := rows.Columns()
	if err != nil {
		t.Fatalf("reading columns: %v", err)
	}
	for rows.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatalf("scanning foreign_key_check row: %v", err)
		}
		row := make(map[string]any, len(cols))
		for i, c := range cols {
			row[c] = values[i]
		}
		results = append(results, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterating foreign_key_check rows: %v", err)
	}
	return results
}

func TestApplicationNameLength_MigrationBoundaries(t *testing.T) {
	ctx := context.Background()

	// Test with SQLite: up migration widens to 256, down restores 255.
	t.Run("sqlite_up_widens_to_256", func(t *testing.T) {
		s := newTestSQLiteStoreWithContext(t, ctx)

		// Create an org and two apps with 255-char names
		org, err := s.Queries().CreateOrganisation(ctx, "name_len_org")
		if err != nil {
			t.Fatalf("create org: %v", err)
		}

		name255 := make([]byte, 255)
		for i := range name255 {
			name255[i] = 'a'
		}
		name255Str := string(name255)

		app, err := s.Queries().CreateApplication(ctx, gen.CreateApplicationParams{
			OrganisationID: org.ID,
			Name:           name255Str,
			Settings:       []byte(`{"description":"app1"}`),
		})
		if err != nil {
			t.Fatalf("create app with 255-char name: %v", err)
		}

		name255B := make([]byte, 255)
		for i := range name255B {
			name255B[i] = 'b'
		}
		name255BStr := string(name255B)

		app2, err := s.Queries().CreateApplication(ctx, gen.CreateApplicationParams{
			OrganisationID: org.ID,
			Name:           name255BStr,
			Settings:       []byte(`{"description":"app2"}`),
		})
		if err != nil {
			t.Fatalf("create second app with 255-char name: %v", err)
		}

		// Create a child executor row referencing this app
		_, err = s.Queries().UpsertExecutor(ctx, gen.UpsertExecutorParams{
			ApplicationID:      app.ID,
			ExecutorID:         "exec-length-test",
			ApplicationVersion: "v1",
			Hostname:           "host-1",
			Metadata:           []byte(`{"language":"go"}`),
		})
		if err != nil {
			t.Fatalf("create executor referencing app: %v", err)
		}

		// Create an alerting rule referencing app -> app2 (both 255-char names)
		_, err = s.Queries().CreateAlertingRule(ctx, gen.CreateAlertingRuleParams{
			ApplicationID:          app.ID,
			ReceivingApplicationID: app2.ID,
			RuleType:               "UnresponsiveApplication",
			RuleMetadata:           []byte(`{"threshold":1}`),
			MinIntervalSecs:        int32Ptr(60),
		})
		if err != nil {
			t.Fatalf("create alerting rule: %v", err)
		}

		// Create a recovery dispatch referencing this app
		dispatchedAt := time.Now().UTC()
		createdDispatch, err := s.Queries().RecordRecoveryDispatch(ctx, gen.RecordRecoveryDispatchParams{
			ApplicationID:    app.ID,
			DeadExecutorID:   "exec-dead",
			TargetExecutorID: "exec-length-test",
			DispatchedAt:     pgtype.Timestamptz{Time: dispatchedAt, Valid: true},
			Success:          true,
		})
		if err != nil {
			t.Fatalf("create recovery dispatch: %v", err)
		}
		if createdDispatch.ApplicationID != app.ID || createdDispatch.DeadExecutorID != "exec-dead" || createdDispatch.TargetExecutorID != "exec-length-test" || !createdDispatch.Success {
			t.Fatalf("unexpected dispatch fields: %+v", createdDispatch)
		}

		listDispatches := func() []gen.RecoveryDispatch {
			t.Helper()
			entries, err := s.Queries().ListRecentRecoveryDispatches(ctx, gen.ListRecentRecoveryDispatchesParams{
				ApplicationID: app.ID,
				DispatchedAt:  pgtype.Timestamptz{Time: dispatchedAt.Add(-time.Minute), Valid: true},
				Limit:         10,
			})
			if err != nil {
				t.Fatalf("list recovery dispatches: %v", err)
			}
			return entries
		}

		assertDispatches := func(stage string) {
			t.Helper()
			entries := listDispatches()
			if len(entries) != 1 {
				t.Fatalf("expected 1 recovery dispatch after %s, got %d", stage, len(entries))
			}
			d := entries[0]
			if d.ApplicationID != app.ID {
				t.Fatalf("expected application id %v after %s, got %v", app.ID, stage, d.ApplicationID)
			}
			if d.DeadExecutorID != "exec-dead" {
				t.Fatalf("expected dead executor exec-dead after %s, got %q", stage, d.DeadExecutorID)
			}
			if d.TargetExecutorID != "exec-length-test" {
				t.Fatalf("expected target executor exec-length-test after %s, got %q", stage, d.TargetExecutorID)
			}
			if !d.Success {
				t.Fatalf("expected success after %s", stage)
			}
		}

		// Create an autoscaling policy referencing this app
		maxOld := int64(2)
		_, err = s.Queries().UpsertAutoscalingPolicy(ctx, gen.UpsertAutoscalingPolicyParams{
			ApplicationID:  app.ID,
			Queue:          "orders",
			MaxOldVersions: &maxOld,
		})
		if err != nil {
			t.Fatalf("create autoscaling policy: %v", err)
		}

		// Verify all child rows exist before migration
		execs, err := s.Queries().ListExecutorsByApplication(ctx, app.ID)
		if err != nil || len(execs) != 1 {
			t.Fatalf("expected 1 executor before migration, got %d (err: %v)", len(execs), err)
		}
		rules, err := s.Queries().ListAlertingRulesByApplication(ctx, app.ID)
		if err != nil || len(rules) != 1 {
			t.Fatalf("expected 1 alerting rule before migration, got %d (err: %v)", len(rules), err)
		}
		if rules[0].ReceivingApplicationID != app2.ID {
			t.Fatalf("expected receiving app %v, got %v", app2.ID, rules[0].ReceivingApplicationID)
		}
		policy, err := s.Queries().GetAutoscalingPolicy(ctx, app.ID)
		if err != nil || policy.Queue != "orders" {
			t.Fatalf("expected autoscaling policy before migration: %v", err)
		}
		assertDispatches("before migration")

		// Verify the receiving_app index exists before migration
		db := sqliteDB(t, s)
		if !indexExists(t, db, "alerting_rules_receiving_app_idx") {
			t.Fatal("expected alerting_rules_receiving_app_idx to exist before migration")
		}
		if !indexExists(t, db, "alerting_rules_app_idx") {
			t.Fatal("expected alerting_rules_app_idx to exist before migration")
		}

		// Migrate down to version 9 (before 0010)
		if err := s.MigrateDown(ctx, 1); err != nil {
			t.Fatalf("migrate down: %v", err)
		}

		v, dirty, err := s.MigrateVersion(ctx)
		if err != nil {
			t.Fatalf("get version after down: %v", err)
		}
		if v != 9 || dirty {
			t.Fatalf("expected version 9 clean after down, got %d dirty=%v", v, dirty)
		}

		// Verify child rows survive the down migration
		execs, err = s.Queries().ListExecutorsByApplication(ctx, app.ID)
		if err != nil || len(execs) != 1 {
			t.Fatalf("expected 1 executor after down, got %d (err: %v)", len(execs), err)
		}
		rules, err = s.Queries().ListAlertingRulesByApplication(ctx, app.ID)
		if err != nil || len(rules) != 1 {
			t.Fatalf("expected 1 alerting rule after down, got %d (err: %v)", len(rules), err)
		}
		if rules[0].ReceivingApplicationID != app2.ID {
			t.Fatalf("expected receiving app %v after down, got %v", app2.ID, rules[0].ReceivingApplicationID)
		}
		policy, err = s.Queries().GetAutoscalingPolicy(ctx, app.ID)
		if err != nil || policy.Queue != "orders" {
			t.Fatalf("expected autoscaling policy after down: %v", err)
		}
		assertDispatches("after down")

		// Verify no broken foreign keys after down
		if violations := foreignKeyCheck(t, db); len(violations) > 0 {
			t.Fatalf("foreign key violations after down: %v", violations)
		}

		// Migrate back up to 10 (with 0010)
		if err := s.Migrate(ctx); err != nil {
			t.Fatalf("migrate up: %v", err)
		}

		v, _, err = s.MigrateVersion(ctx)
		if err != nil {
			t.Fatalf("get version after up: %v", err)
		}
		if v != 10 {
			t.Fatalf("expected version 10 after up, got %d", v)
		}

		// Verify the 255-char apps still exist after migration round-trip
		fetchedApp, err := s.Queries().GetApplicationByName(ctx, gen.GetApplicationByNameParams{
			OrganisationID: org.ID,
			Name:           name255Str,
		})
		if err != nil || fetchedApp.ID != app.ID {
			t.Fatalf("app not found after migration round-trip: %v", err)
		}
		fetchedApp2, err := s.Queries().GetApplicationByName(ctx, gen.GetApplicationByNameParams{
			OrganisationID: org.ID,
			Name:           name255BStr,
		})
		if err != nil || fetchedApp2.ID != app2.ID {
			t.Fatalf("second app not found after migration round-trip: %v", err)
		}

		// Verify all child rows still exist after round-trip
		execs, err = s.Queries().ListExecutorsByApplication(ctx, app.ID)
		if err != nil || len(execs) != 1 {
			t.Fatalf("expected 1 executor after round-trip, got %d (err: %v)", len(execs), err)
		}
		if execs[0].ExecutorID != "exec-length-test" || execs[0].ApplicationVersion != "v1" || execs[0].Hostname != "host-1" {
			t.Fatalf("unexpected executor after round-trip: %+v", execs[0])
		}

		rules, err = s.Queries().ListAlertingRulesByApplication(ctx, app.ID)
		if err != nil || len(rules) != 1 {
			t.Fatalf("expected 1 alerting rule after round-trip, got %d (err: %v)", len(rules), err)
		}
		if rules[0].ReceivingApplicationID != app2.ID {
			t.Fatalf("expected receiving app %v after round-trip, got %v", app2.ID, rules[0].ReceivingApplicationID)
		}
		if rules[0].RuleType != "UnresponsiveApplication" {
			t.Fatalf("unexpected rule type: %s", rules[0].RuleType)
		}

		policy, err = s.Queries().GetAutoscalingPolicy(ctx, app.ID)
		if err != nil || policy.Queue != "orders" {
			t.Fatalf("expected autoscaling policy after round-trip: %v", err)
		}
		if policy.MaxOldVersions == nil || *policy.MaxOldVersions != 2 {
			t.Fatalf("expected max old versions 2, got %v", policy.MaxOldVersions)
		}
		assertDispatches("after round-trip")

		// Verify no broken foreign keys after round-trip
		if violations := foreignKeyCheck(t, db); len(violations) > 0 {
			t.Fatalf("foreign key violations after round-trip: %v", violations)
		}

		// Verify both alerting_rules indexes exist after the round-trip
		if !indexExists(t, db, "alerting_rules_receiving_app_idx") {
			t.Fatal("expected alerting_rules_receiving_app_idx to exist after round-trip")
		}
		if !indexExists(t, db, "alerting_rules_app_idx") {
			t.Fatal("expected alerting_rules_app_idx to exist after round-trip")
		}
		if !indexExists(t, db, "executors_status_lease_idx") {
			t.Fatal("expected executors_status_lease_idx to exist after round-trip")
		}
		if !indexExists(t, db, "executors_status_disconnected_idx") {
			t.Fatal("expected executors_status_disconnected_idx to exist after round-trip")
		}
		if !indexExists(t, db, "executors_owner_idx") {
			t.Fatal("expected executors_owner_idx to exist after round-trip")
		}
		if !indexExists(t, db, "recovery_dispatches_app_dead_idx") {
			t.Fatal("expected recovery_dispatches_app_dead_idx to exist after round-trip")
		}
	})

	t.Run("sqlite_256_char_name_succeeds", func(t *testing.T) {
		s := newTestSQLiteStoreWithContext(t, ctx)

		org, err := s.Queries().CreateOrganisation(ctx, "name_len_256_org")
		if err != nil {
			t.Fatalf("create org: %v", err)
		}

		name256 := make([]byte, 256)
		for i := range name256 {
			name256[i] = 'a'
		}
		name256Str := string(name256)

		app, err := s.Queries().CreateApplication(ctx, gen.CreateApplicationParams{
			OrganisationID: org.ID,
			Name:           name256Str,
			Settings:       []byte(`{}`),
		})
		if err != nil {
			t.Fatalf("create app with 256-char name: %v", err)
		}
		if app.Name != name256Str {
			t.Fatalf("expected name length 256, got %d", len(app.Name))
		}
	})

	t.Run("sqlite_257_char_name_fails", func(t *testing.T) {
		s := newTestSQLiteStoreWithContext(t, ctx)

		org, err := s.Queries().CreateOrganisation(ctx, "name_len_257_org")
		if err != nil {
			t.Fatalf("create org: %v", err)
		}

		name257 := make([]byte, 257)
		for i := range name257 {
			name257[i] = 'a'
		}
		name257Str := string(name257)

		_, err = s.Queries().CreateApplication(ctx, gen.CreateApplicationParams{
			OrganisationID: org.ID,
			Name:           name257Str,
			Settings:       []byte(`{}`),
		})
		if err == nil {
			t.Fatal("expected error for 257-char name, got nil")
		}
	})

	t.Run("sqlite_2_char_name_fails", func(t *testing.T) {
		s := newTestSQLiteStoreWithContext(t, ctx)

		org, err := s.Queries().CreateOrganisation(ctx, "name_len_2_org")
		if err != nil {
			t.Fatalf("create org: %v", err)
		}

		_, err = s.Queries().CreateApplication(ctx, gen.CreateApplicationParams{
			OrganisationID: org.ID,
			Name:           "ab",
			Settings:       []byte(`{}`),
		})
		if err == nil {
			t.Fatal("expected error for 2-char name, got nil")
		}
	})

	t.Run("sqlite_down_migration_refuses_256_char", func(t *testing.T) {
		s := newTestSQLiteStoreWithContext(t, ctx)

		org, err := s.Queries().CreateOrganisation(ctx, "name_len_down_org")
		if err != nil {
			t.Fatalf("create org: %v", err)
		}

		// Create an app with a 256-char name (valid under current constraint)
		name256 := make([]byte, 256)
		for i := range name256 {
			name256[i] = 'a'
		}
		name256Str := string(name256)

		_, err = s.Queries().CreateApplication(ctx, gen.CreateApplicationParams{
			OrganisationID: org.ID,
			Name:           name256Str,
			Settings:       []byte(`{}`),
		})
		if err != nil {
			t.Fatalf("create app with 256-char name: %v", err)
		}

		// Migrate down: should fail because the 256-char name violates <=255
		err = s.MigrateDown(ctx, 1)
		if err == nil {
			t.Fatal("expected down migration to fail with 256-char name present, got nil")
		}

		// Verify the down migration to 9 reported the rollback cleanly.
		v, dirty, err := s.MigrateVersion(ctx)
		if err != nil {
			t.Fatalf("get version after refused down migration: %v", err)
		}
		if v != 10 || dirty {
			t.Fatalf("expected version 10 clean after refused down migration, got version %d dirty=%v", v, dirty)
		}

		// Verify the app still exists (migration didn't corrupt data)
		fetchedApp, err := s.Queries().GetApplicationByName(ctx, gen.GetApplicationByNameParams{
			OrganisationID: org.ID,
			Name:           name256Str,
		})
		if err != nil || fetchedApp.Name != name256Str {
			t.Fatalf("app should still exist after failed down migration: %v", err)
		}

		// A refused rollback leaves the schema usable for a normal startup migrate.
		if err := s.Migrate(ctx); err != nil {
			t.Fatalf("migrate after refused down migration: %v", err)
		}
	})
}

func TestApplicationNameLength_PostgresConstraint(t *testing.T) {
	url := testdb.OpenStore(t, "application_name_length")
	ctx := context.Background()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatalf("failed to open test store: %v", err)
	}
	defer s.Close()

	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("failed to migrate test store: %v", err)
	}
	defer func() {
		_ = s.Truncate(context.Background())
	}()

	org, err := s.Queries().CreateOrganisation(ctx, "pg_name_len_org")
	if err != nil {
		t.Fatalf("create org: %v", err)
	}

	name256 := make([]byte, 256)
	for i := range name256 {
		name256[i] = 'a'
	}
	name256Str := string(name256)

	// 256-character name should succeed (proves the old <=255 constraint was replaced)
	app, err := s.Queries().CreateApplication(ctx, gen.CreateApplicationParams{
		OrganisationID: org.ID,
		Name:           name256Str,
		Settings:       []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("create app with 256-char name: %v", err)
	}
	if app.Name != name256Str {
		t.Fatalf("expected name length 256, got %d", len(app.Name))
	}

	// 257-character name should fail
	name257 := make([]byte, 257)
	for i := range name257 {
		name257[i] = 'a'
	}
	name257Str := string(name257)
	_, err = s.Queries().CreateApplication(ctx, gen.CreateApplicationParams{
		OrganisationID: org.ID,
		Name:           name257Str,
		Settings:       []byte(`{}`),
	})
	if err == nil {
		t.Fatal("expected error for 257-char name, got nil")
	}

	// Verify the old constraint is gone by checking the constraint definition
	// via the migrate version. The constraint should allow 256 chars now.
	v, _, err := s.MigrateVersion(ctx)
	if err != nil {
		t.Fatalf("get migrate version: %v", err)
	}
	if v < 10 {
		t.Fatalf("expected migration version >= 10 after migrate, got %d", v)
	}

	// Verify the 256-char app still exists
	fetchedApp, err := s.Queries().GetApplicationByName(ctx, gen.GetApplicationByNameParams{
		OrganisationID: org.ID,
		Name:           name256Str,
	})
	if err != nil || fetchedApp.ID != app.ID {
		t.Fatalf("app not found after creation: %v", err)
	}

	// Prove the old 3-255 constraint was actually replaced by querying the
	// live constraint definition on applications.name.
	rawDB, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatalf("connecting to live database for constraint check: %v", err)
	}
	defer func() { _ = rawDB.Close(context.Background()) }()

	var def string
	err = rawDB.QueryRow(ctx, `
		SELECT pg_get_constraintdef(oid) FROM pg_constraint
		WHERE conrelid = 'applications'::regclass
		  AND contype = 'c'
		  AND pg_get_constraintdef(oid) LIKE '%name%'`).Scan(&def)
	if err != nil {
		t.Fatalf("reading applications constraint definition: %v", err)
	}
	if !strings.Contains(def, "char_length") || !strings.Contains(def, "256") {
		t.Fatalf("expected new character-set + length constraint, got: %s", def)
	}
	if strings.Contains(def, "{3,255}") || strings.Contains(def, "{3,256}") {
		t.Fatalf("expected character-set + length constraint, not a regex repetition quantifier: %s", def)
	}
}

func TestApplicationNameLength_PostgresRollbackRefusal(t *testing.T) {
	url := testdb.OpenStore(t, "application_name_length")
	ctx := context.Background()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatalf("failed to open test store: %v", err)
	}
	t.Cleanup(func() {
		_ = s.Migrate(context.Background())
		_ = s.Truncate(context.Background())
		s.Close()
	})
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("failed to migrate test store: %v", err)
	}
	if err := s.Truncate(ctx); err != nil {
		t.Fatalf("failed to reset test store: %v", err)
	}

	org, err := s.Queries().CreateOrganisation(ctx, "pg_name_len_down_refusal_org")
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	name256 := strings.Repeat("a", 256)
	if _, err := s.Queries().CreateApplication(ctx, gen.CreateApplicationParams{
		OrganisationID: org.ID,
		Name:           name256,
		Settings:       []byte(`{}`),
	}); err != nil {
		t.Fatalf("create app with 256-char name: %v", err)
	}

	// Rolling back across migration 0010 must be refused before golang-migrate
	// runs the SQL down migration, so the schema stays clean at version 10.
	if err := s.MigrateDown(ctx, 1); err == nil {
		t.Fatal("expected down migration to refuse with 256-char name present, got nil")
	}

	v, dirty, err := s.MigrateVersion(ctx)
	if err != nil {
		t.Fatalf("get version after refused down migration: %v", err)
	}
	if v != 10 || dirty {
		t.Fatalf("expected version 10 clean after refused down migration, got version %d dirty=%v", v, dirty)
	}

	fetchedApp, err := s.Queries().GetApplicationByName(ctx, gen.GetApplicationByNameParams{
		OrganisationID: org.ID,
		Name:           name256,
	})
	if err != nil || fetchedApp.Name != name256 {
		t.Fatalf("app should still exist after refused down migration: %v", err)
	}
}

func TestApplicationNameLength_PostgresRollbackWithLegacyNames(t *testing.T) {
	url := testdb.OpenStore(t, "application_name_length")
	ctx := context.Background()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatalf("failed to open test store: %v", err)
	}
	t.Cleanup(func() {
		_ = s.Migrate(context.Background())
		_ = s.Truncate(context.Background())
		s.Close()
	})
	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("failed to migrate test store: %v", err)
	}
	if err := s.Truncate(ctx); err != nil {
		t.Fatalf("failed to reset test store: %v", err)
	}

	org, err := s.Queries().CreateOrganisation(ctx, "pg_name_len_down_legacy_org")
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	name255 := strings.Repeat("b", 255)
	if _, err := s.Queries().CreateApplication(ctx, gen.CreateApplicationParams{
		OrganisationID: org.ID,
		Name:           name255,
		Settings:       []byte(`{}`),
	}); err != nil {
		t.Fatalf("create app with 255-char name: %v", err)
	}

	if err := s.MigrateDown(ctx, 1); err != nil {
		t.Fatalf("migrate down with names <=255: %v", err)
	}
	v, dirty, err := s.MigrateVersion(ctx)
	if err != nil {
		t.Fatalf("get version after down: %v", err)
	}
	if v != 9 || dirty {
		t.Fatalf("expected version 9 clean after down, got version %d dirty=%v", v, dirty)
	}

	if err := s.Migrate(ctx); err != nil {
		t.Fatalf("migrate back up: %v", err)
	}
	v, dirty, err = s.MigrateVersion(ctx)
	if err != nil {
		t.Fatalf("get version after up: %v", err)
	}
	if v != 10 || dirty {
		t.Fatalf("expected version 10 clean after up, got version %d dirty=%v", v, dirty)
	}

	fetchedApp, err := s.Queries().GetApplicationByName(ctx, gen.GetApplicationByNameParams{
		OrganisationID: org.ID,
		Name:           name255,
	})
	if err != nil || fetchedApp.Name != name255 {
		t.Fatalf("app should survive migration round-trip: %v", err)
	}
}
