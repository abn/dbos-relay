// Package schema_integrity_test proves that Relay's Direct client leaves a
// real DBOS application schema intact. Relay may read the application system
// database, but it must never create, alter, or drop schema objects, change
// the migration version, or leave the database unusable by DBOS after it is
// closed.
package schema_integrity_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/dbos-inc/dbos-transact-golang/dbos"
	_ "github.com/dbos-inc/dbos-transact-golang/dbos/driver/sqlite"
	_ "modernc.org/sqlite"

	"github.com/abn/relay/internal/dataplane"
	"github.com/abn/relay/internal/protocol"
)

const (
	appName      = "schema-integrity"
	appVersion   = "v1"
	workflowName = "schema-integrity-workflow"
	scheduleName = "schema-integrity-schedule"
)

// TestDirectClientDoesNotMutateApplicationSchema builds a real DBOS SQLite
// schema, records it, runs Relay Direct reads through the official SDK client,
// and requires the schema to be identical afterwards. A second DBOS client
// then reads the same database to prove Relay left no coupling behind.
func TestDirectClientDoesNotMutateApplicationSchema(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "sys.db")
	dbURL := "sqlite:" + dbPath

	appCtx, err := dbos.NewContext(context.Background(), dbos.Config{
		AppName:            appName,
		DatabaseURL:        dbURL,
		ApplicationVersion: appVersion,
		ExecutorID:         "schema-integrity-executor",
	})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	workflow := func(ctx dbos.Context, input string) (string, error) {
		return dbos.RunAsStep(ctx, func(context.Context) (string, error) {
			return "step:" + input, nil
		})
	}
	dbos.RegisterWorkflow(appCtx, workflow, dbos.WithWorkflowName(workflowName))
	if err := dbos.Launch(appCtx); err != nil {
		t.Fatalf("Launch: %v", err)
	}
	appShutdown := false
	t.Cleanup(func() {
		if !appShutdown {
			_ = dbos.Shutdown(appCtx, 10*time.Second)
		}
	})

	handle, err := dbos.RunWorkflow(appCtx, workflow, "input")
	if err != nil {
		t.Fatalf("RunWorkflow: %v", err)
	}
	if _, err := handle.GetResult(); err != nil {
		t.Fatalf("GetResult: %v", err)
	}
	workflowID := handle.GetWorkflowID()

	if err := appCtx.CreateSchedule(appCtx, dbos.ScheduleSpec{
		ScheduleName: scheduleName,
		Schedule:     "0 0 0 1 1 *",
		WorkflowName: workflowName,
	}); err != nil {
		t.Fatalf("CreateSchedule: %v", err)
	}

	if err := dbos.Shutdown(appCtx, 10*time.Second); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	appShutdown = true

	before := snapshotSchema(t, dbPath)
	requireMigratedSchema(t, before)
	requireNoRelayObjects(t, before)

	exerciseDirectReads(t, dbURL, workflowID)

	after := snapshotSchema(t, dbPath)
	requireSameSchema(t, "after Direct client reads", before, after)

	// The application database must remain usable by DBOS itself once Relay
	// is gone, so the file is read through a second, independent SDK client.
	second, err := dbos.NewClient(context.Background(), dbos.ClientConfig{
		DatabaseURL: dbURL,
		AppName:     appName,
	})
	if err != nil {
		t.Fatalf("second DBOS client: %v", err)
	}
	statuses, err := second.ListWorkflows(second, dbos.WithFilterWorkflowIDs(workflowID))
	if err != nil {
		_ = second.Shutdown(second, 5*time.Second)
		t.Fatalf("second DBOS ListWorkflows: %v", err)
	}
	if len(statuses) != 1 || statuses[0].ID != workflowID {
		_ = second.Shutdown(second, 5*time.Second)
		t.Fatalf("second DBOS client saw %d workflows, want the workflow %s", len(statuses), workflowID)
	}
	if err := second.Shutdown(second, 5*time.Second); err != nil {
		t.Fatalf("second DBOS Shutdown: %v", err)
	}

	afterDBOS := snapshotSchema(t, dbPath)
	requireSameSchema(t, "after a second DBOS client", before, afterDBOS)
}

// exerciseDirectReads creates a Relay Direct client in read mode, performs one
// representative read of each kind, and closes it.
func exerciseDirectReads(t *testing.T, dbURL, workflowID string) {
	t.Helper()
	client, err := dataplane.NewSDKClient(dataplane.AppConfig{
		ApplicationName:  appName,
		DatabaseURL:      dbURL,
		Mode:             dataplane.ModeRead,
		Integration:      dataplane.IntegrationDirect,
		MaxConnections:   2,
		StatementTimeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = client.Close()
		}
	}()

	ctx := context.Background()

	listMsg, err := client.Dispatch(ctx, &protocol.ListWorkflowsRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "list"},
		Body:     protocol.ListWorkflowsRequestBody{WorkflowUUIDs: []string{workflowID}},
	})
	if err != nil {
		t.Fatalf("ListWorkflows: %v", err)
	}
	list, ok := listMsg.(*protocol.ListWorkflowsResponse)
	if !ok || len(list.Output) != 1 || list.Output[0].WorkflowUUID != workflowID {
		t.Fatalf("unexpected ListWorkflows response: %#v", listMsg)
	}

	getMsg, err := client.Dispatch(ctx, &protocol.GetWorkflowRequest{
		Envelope:   protocol.Envelope{Type: protocol.MessageTypeGetWorkflow, RequestID: "get"},
		WorkflowID: workflowID,
		LoadInput:  true,
		LoadOutput: true,
	})
	if err != nil {
		t.Fatalf("GetWorkflow: %v", err)
	}
	get, ok := getMsg.(*protocol.GetWorkflowResponse)
	if !ok || get.Output == nil || get.Output.WorkflowUUID != workflowID {
		t.Fatalf("unexpected GetWorkflow response: %#v", getMsg)
	}

	stepsMsg, err := client.Dispatch(ctx, &protocol.ListStepsRequest{
		Envelope:   protocol.Envelope{Type: protocol.MessageTypeListSteps, RequestID: "steps"},
		WorkflowID: workflowID,
	})
	if err != nil {
		t.Fatalf("ListSteps: %v", err)
	}
	steps, ok := stepsMsg.(*protocol.ListStepsResponse)
	if !ok || steps.Output == nil || len(*steps.Output) == 0 {
		t.Fatalf("unexpected ListSteps response: %#v", stepsMsg)
	}

	schedulesMsg, err := client.Dispatch(ctx, &protocol.ListSchedulesRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeListSchedules, RequestID: "schedules"},
	})
	if err != nil {
		t.Fatalf("ListSchedules: %v", err)
	}
	schedules, ok := schedulesMsg.(*protocol.ListSchedulesResponse)
	if !ok {
		t.Fatalf("unexpected ListSchedules response: %#v", schedulesMsg)
	}
	foundSchedule := false
	for _, schedule := range schedules.Output {
		if schedule.ScheduleName == scheduleName {
			foundSchedule = true
			break
		}
	}
	if !foundSchedule {
		t.Fatalf("ListSchedules did not return %q: %#v", scheduleName, schedules.Output)
	}

	if err := client.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	closed = true
}

// schemaObject is one row of sqlite_master, with SQL exactly as SQLite stored
// it so any text change, including inside a string literal, is visible.
type schemaObject struct {
	Type  string
	Name  string
	Table string
	SQL   string
}

func (o schemaObject) String() string {
	return fmt.Sprintf("%s %q on %q: %s", o.Type, o.Name, o.Table, o.SQL)
}

// schemaSnapshot is the complete schema state a Relay client must preserve.
type schemaSnapshot struct {
	migrationVersions []int64
	objects           []schemaObject
	integrity         string
}

// snapshotSchema opens the application database read-only and records the
// migration rows, every sqlite_master object, and the integrity check result.
func snapshotSchema(t *testing.T, dbPath string) schemaSnapshot {
	t.Helper()
	db := openReadOnly(t, dbPath)

	rows, err := db.Query(`SELECT type, name, tbl_name, COALESCE(sql, '') FROM sqlite_master ORDER BY type, name, tbl_name`)
	if err != nil {
		t.Fatalf("query sqlite_master: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var objects []schemaObject
	for rows.Next() {
		var object schemaObject
		if err := rows.Scan(&object.Type, &object.Name, &object.Table, &object.SQL); err != nil {
			t.Fatalf("scan sqlite_master: %v", err)
		}
		objects = append(objects, object)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read sqlite_master: %v", err)
	}

	var versions []int64
	versionRows, err := db.Query(`SELECT version FROM dbos_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("query dbos_migrations (application schema not migrated): %v", err)
	}
	defer func() { _ = versionRows.Close() }()
	for versionRows.Next() {
		var version int64
		if err := versionRows.Scan(&version); err != nil {
			t.Fatalf("scan dbos_migrations: %v", err)
		}
		versions = append(versions, version)
	}
	if err := versionRows.Err(); err != nil {
		t.Fatalf("read dbos_migrations: %v", err)
	}

	return schemaSnapshot{
		migrationVersions: versions,
		objects:           objects,
		integrity:         integrityCheck(t, db),
	}
}

func openReadOnly(t *testing.T, dbPath string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro")
	if err != nil {
		t.Fatalf("open %s read-only: %v", dbPath, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Ping(); err != nil {
		t.Fatalf("ping %s read-only: %v", dbPath, err)
	}
	return db
}

func integrityCheck(t *testing.T, db *sql.DB) string {
	t.Helper()
	rows, err := db.Query(`PRAGMA integrity_check`)
	if err != nil {
		t.Fatalf("PRAGMA integrity_check: %v", err)
	}
	defer func() { _ = rows.Close() }()
	var messages []string
	for rows.Next() {
		var message string
		if err := rows.Scan(&message); err != nil {
			t.Fatalf("scan integrity_check: %v", err)
		}
		messages = append(messages, message)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read integrity_check: %v", err)
	}
	return strings.Join(messages, "; ")
}

// requireMigratedSchema proves the application created a real schema instead
// of pinning one SDK generation: the version must be positive and the core
// tables must exist.
func requireMigratedSchema(t *testing.T, snapshot schemaSnapshot) {
	t.Helper()
	if len(snapshot.migrationVersions) == 0 {
		t.Fatal("dbos_migrations has no version row")
	}
	latest := snapshot.migrationVersions[len(snapshot.migrationVersions)-1]
	if latest <= 0 {
		t.Fatalf("expected a positive DBOS schema version, got %d", latest)
	}
	tableNames := make(map[string]bool, len(snapshot.objects))
	for _, object := range snapshot.objects {
		if object.Type == "table" {
			tableNames[object.Name] = true
		}
	}
	for _, required := range []string{"dbos_migrations", "workflow_status", "operation_outputs"} {
		if !tableNames[required] {
			t.Fatalf("migrated schema is missing the %q table", required)
		}
	}
	if snapshot.integrity != "ok" {
		t.Fatalf("integrity_check before Relay = %q, want ok", snapshot.integrity)
	}
}

// requireNoRelayObjects names the ownership rule directly, in addition to the
// exact schema equality check.
func requireNoRelayObjects(t *testing.T, snapshot schemaSnapshot) {
	t.Helper()
	for _, object := range snapshot.objects {
		if strings.Contains(strings.ToLower(object.Name), "relay") {
			t.Errorf("application schema contains a Relay-owned object: %s", object)
		}
	}
}

// requireSameSchema compares two snapshots exactly and reports each difference.
func requireSameSchema(t *testing.T, stage string, before, after schemaSnapshot) {
	t.Helper()
	if !slices.Equal(before.migrationVersions, after.migrationVersions) {
		t.Errorf("%s: migration versions changed: before %v, after %v", stage, before.migrationVersions, after.migrationVersions)
	}
	if before.integrity != after.integrity {
		t.Errorf("%s: integrity_check changed: before %q, after %q", stage, before.integrity, after.integrity)
	}
	for _, diff := range diffSchemaObjects(before.objects, after.objects) {
		t.Errorf("%s: %s", stage, diff)
	}
	if after.integrity != "ok" {
		t.Errorf("%s: integrity_check = %q, want ok", stage, after.integrity)
	}
}

func diffSchemaObjects(before, after []schemaObject) []string {
	beforeByName := make(map[string]schemaObject, len(before))
	for _, object := range before {
		beforeByName[object.Type+" "+object.Name] = object
	}
	afterByName := make(map[string]schemaObject, len(after))
	for _, object := range after {
		afterByName[object.Type+" "+object.Name] = object
	}

	var diffs []string
	for key, want := range beforeByName {
		got, ok := afterByName[key]
		if !ok {
			diffs = append(diffs, fmt.Sprintf("schema object removed: %s", want))
			continue
		}
		if got != want {
			diffs = append(diffs, fmt.Sprintf("schema object changed: %s -> %s", want, got))
		}
	}
	for key, got := range afterByName {
		if _, ok := beforeByName[key]; !ok {
			diffs = append(diffs, fmt.Sprintf("schema object added: %s", got))
		}
	}
	sort.Strings(diffs)
	return diffs
}
