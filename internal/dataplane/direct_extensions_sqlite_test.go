package dataplane_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/dbos-inc/dbos-transact-golang/dbos"

	"github.com/abn/relay/internal/dataplane"
	"github.com/abn/relay/internal/protocol"
)

// TestDirectSQLiteWorkflowAttributes exercises the real MIT Go client against
// an embedded SQLite system database. It proves replace, merge, and clear
// semantics land on the workflow row and are visible through a read.
func TestDirectSQLiteWorkflowAttributes(t *testing.T) {
	dbURL := "sqlite:" + t.TempDir() + "/sys.db"
	appName := "direct-attributes"
	appVersion := "v1"

	appCtx, err := dbos.NewContext(context.Background(), dbos.Config{
		AppName:            appName,
		DatabaseURL:        dbURL,
		ApplicationVersion: appVersion,
		ExecutorID:         "exec-attributes",
	})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	workflow := func(ctx dbos.Context, input string) (string, error) {
		return "ok", nil
	}
	dbos.RegisterWorkflow(appCtx, workflow)
	if err := dbos.Launch(appCtx); err != nil {
		t.Fatalf("Launch: %v", err)
	}
	t.Cleanup(func() { _ = dbos.Shutdown(appCtx, 5*time.Second) })

	handle, err := dbos.RunWorkflow(appCtx, workflow, "input")
	if err != nil {
		t.Fatalf("RunWorkflow: %v", err)
	}
	if _, err := handle.GetResult(); err != nil {
		t.Fatalf("workflow result: %v", err)
	}
	workflowID := handle.GetWorkflowID()

	client, err := dataplane.NewSDKClient(dataplane.AppConfig{
		ApplicationName:  appName,
		DatabaseURL:      dbURL,
		Mode:             dataplane.ModeReadWrite,
		Integration:      dataplane.IntegrationDirect,
		MaxConnections:   2,
		StatementTimeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	defer func() { _ = client.Close() }()

	ctx := context.Background()
	readAttributes := func() map[string]any {
		t.Helper()
		respMsg, err := client.Dispatch(ctx, &protocol.ListWorkflowsRequest{
			Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "list"},
			Body:     protocol.ListWorkflowsRequestBody{WorkflowUUIDs: []string{workflowID}},
		})
		if err != nil {
			t.Fatalf("ListWorkflows: %v", err)
		}
		list, ok := respMsg.(*protocol.ListWorkflowsResponse)
		if !ok || len(list.Output) != 1 {
			t.Fatalf("unexpected list response: %#v", respMsg)
		}
		if list.Output[0].Attributes == nil {
			return nil
		}
		var attributes map[string]any
		if err := json.Unmarshal([]byte(*list.Output[0].Attributes), &attributes); err != nil {
			t.Fatalf("decode attributes: %v", err)
		}
		return attributes
	}

	if err := client.SetWorkflowAttributes(ctx, dataplane.SetWorkflowAttributesInput{
		WorkflowID: workflowID,
		Attributes: map[string]any{"team": "payments", "tier": 1},
	}); err != nil {
		t.Fatalf("replace attributes: %v", err)
	}
	attributes := readAttributes()
	if attributes["team"] != "payments" || attributes["tier"] != float64(1) {
		t.Fatalf("unexpected attributes after replace: %v", attributes)
	}

	if err := client.SetWorkflowAttributes(ctx, dataplane.SetWorkflowAttributesInput{
		WorkflowID: workflowID,
		Attributes: map[string]any{"tier": 2, "region": "eu"},
		Merge:      true,
	}); err != nil {
		t.Fatalf("merge attributes: %v", err)
	}
	attributes = readAttributes()
	if attributes["team"] != "payments" || attributes["tier"] != float64(2) || attributes["region"] != "eu" {
		t.Fatalf("unexpected attributes after merge: %v", attributes)
	}

	if err := client.SetWorkflowAttributes(ctx, dataplane.SetWorkflowAttributesInput{
		WorkflowID: workflowID,
		Attributes: map[string]any{"temporary": "value"},
	}); err != nil {
		t.Fatalf("reset attributes: %v", err)
	}
	if err := client.SetWorkflowAttributes(ctx, dataplane.SetWorkflowAttributesInput{
		WorkflowID: workflowID,
		Attributes: map[string]any{},
	}); err != nil {
		t.Fatalf("clear attributes with an empty object: %v", err)
	}
	if attributes := readAttributes(); attributes != nil {
		t.Fatalf("expected attributes to be cleared, got %v", attributes)
	}
	if err := client.SetWorkflowAttributes(ctx, dataplane.SetWorkflowAttributesInput{
		WorkflowID: workflowID,
	}); err != nil {
		t.Fatalf("clear attributes with null: %v", err)
	}
	if attributes := readAttributes(); attributes != nil {
		t.Fatalf("expected attributes to stay cleared, got %v", attributes)
	}

	if err := client.SetWorkflowAttributes(ctx, dataplane.SetWorkflowAttributesInput{
		WorkflowID: "missing-workflow",
		Attributes: map[string]any{"team": "payments"},
	}); !errors.Is(err, dataplane.ErrWorkflowNotFound) {
		t.Fatalf("expected ErrWorkflowNotFound for a missing workflow, got %v", err)
	}
}

// TestDirectSQLiteBulkRewind exercises the real MIT Go client against an
// embedded SQLite system database. It proves an all-or-nothing refusal leaves
// the batch untouched, and that a successful rewind re-enqueues every workflow
// with the supplied version, queue, and partition overrides.
func TestDirectSQLiteBulkRewind(t *testing.T) {
	dbURL := "sqlite:" + t.TempDir() + "/sys.db"
	appName := "direct-bulk-rewind"
	appVersion := "v1"

	appCtx, err := dbos.NewContext(context.Background(), dbos.Config{
		AppName:            appName,
		DatabaseURL:        dbURL,
		ApplicationVersion: appVersion,
		ExecutorID:         "exec-bulk-rewind",
	})
	if err != nil {
		t.Fatalf("NewContext: %v", err)
	}
	workflow := func(ctx dbos.Context, input string) (string, error) {
		if _, err := dbos.RunAsStep(ctx, func(stepCtx context.Context) (string, error) {
			return "step", nil
		}); err != nil {
			return "", err
		}
		return "done", nil
	}
	dbos.RegisterWorkflow(appCtx, workflow)
	if _, err := dbos.RegisterQueue(appCtx, "rewind-queue"); err != nil {
		t.Fatalf("RegisterQueue: %v", err)
	}
	if err := dbos.Launch(appCtx); err != nil {
		t.Fatalf("Launch: %v", err)
	}
	var shutdownOnce sync.Once
	shutdown := func() {
		shutdownOnce.Do(func() { _ = dbos.Shutdown(appCtx, 5*time.Second) })
	}
	t.Cleanup(shutdown)

	workflowIDs := make([]string, 0, 2)
	for i := 0; i < 2; i++ {
		handle, err := dbos.RunWorkflow(appCtx, workflow, "input")
		if err != nil {
			t.Fatalf("RunWorkflow: %v", err)
		}
		if _, err := handle.GetResult(); err != nil {
			t.Fatalf("workflow result: %v", err)
		}
		workflowIDs = append(workflowIDs, handle.GetWorkflowID())
	}

	client, err := dataplane.NewSDKClient(dataplane.AppConfig{
		ApplicationName:  appName,
		DatabaseURL:      dbURL,
		Mode:             dataplane.ModeReadWrite,
		Integration:      dataplane.IntegrationDirect,
		MaxConnections:   2,
		StatementTimeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewSDKClient: %v", err)
	}
	defer func() { _ = client.Close() }()

	ctx := context.Background()
	readRow := func(workflowID string) protocol.ListWorkflowsResponseBody {
		t.Helper()
		respMsg, err := client.Dispatch(ctx, &protocol.ListWorkflowsRequest{
			Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "list"},
			Body:     protocol.ListWorkflowsRequestBody{WorkflowUUIDs: []string{workflowID}},
		})
		if err != nil {
			t.Fatalf("ListWorkflows: %v", err)
		}
		list, ok := respMsg.(*protocol.ListWorkflowsResponse)
		if !ok || len(list.Output) != 1 {
			t.Fatalf("unexpected list response: %#v", respMsg)
		}
		return list.Output[0]
	}
	statusOf := func(workflowID string) string {
		t.Helper()
		row := readRow(workflowID)
		if row.Status == nil {
			return ""
		}
		return *row.Status
	}
	if got := statusOf(workflowIDs[0]); got != string(dbos.WorkflowStatusSuccess) {
		t.Fatalf("expected SUCCESS before rewind, got %q", got)
	}

	// A missing workflow refuses the whole batch before any row changes.
	err = client.RewindWorkflows(ctx, dataplane.RewindWorkflowsInput{
		WorkflowIDs: []string{workflowIDs[0], "missing-workflow"},
		StartSteps:  []int{0, 0},
	})
	if err == nil {
		t.Fatal("expected a missing workflow to refuse the batch")
	}
	if !errors.Is(err, dataplane.ErrWorkflowNotFound) {
		t.Fatalf("expected ErrWorkflowNotFound, got %v", err)
	}
	if got := statusOf(workflowIDs[0]); got != string(dbos.WorkflowStatusSuccess) {
		t.Fatalf("expected the refused batch to leave SUCCESS, got %q", got)
	}

	// Stop the queue runner so the rewound workflows stay ENQUEUED and their
	// re-enqueue fields can be read back.
	shutdown()

	// A nonzero start step applies to every workflow in the batch.
	if err := client.RewindWorkflows(ctx, dataplane.RewindWorkflowsInput{
		WorkflowIDs:        workflowIDs,
		StartSteps:         []int{1, 1},
		ApplicationVersion: "v2",
		QueueName:          "rewind-queue",
		QueuePartitionKey:  "tenant-a",
	}); err != nil {
		t.Fatalf("bulk rewind: %v", err)
	}
	for _, workflowID := range workflowIDs {
		row := readRow(workflowID)
		if row.Status == nil || *row.Status != string(dbos.WorkflowStatusEnqueued) {
			t.Fatalf("expected ENQUEUED after rewind, got %v", row.Status)
		}
		if row.ApplicationVersion == nil || *row.ApplicationVersion != "v2" {
			t.Fatalf("expected version v2, got %v", row.ApplicationVersion)
		}
		if row.QueueName == nil || *row.QueueName != "rewind-queue" {
			t.Fatalf("expected queue rewind-queue, got %v", row.QueueName)
		}
		if row.QueuePartitionKey == nil || *row.QueuePartitionKey != "tenant-a" {
			t.Fatalf("expected partition tenant-a, got %v", row.QueuePartitionKey)
		}
	}

	// An ENQUEUED workflow is active, and the SDK refuses to rewind it with a
	// plain error rather than a typed code.
	err = client.RewindWorkflows(ctx, dataplane.RewindWorkflowsInput{
		WorkflowIDs: []string{workflowIDs[0]},
		StartSteps:  []int{0},
	})
	if !errors.Is(err, dataplane.ErrWorkflowConflict) {
		t.Fatalf("expected ErrWorkflowConflict for an active workflow, got %v", err)
	}
	if got := statusOf(workflowIDs[0]); got != string(dbos.WorkflowStatusEnqueued) {
		t.Fatalf("expected the refused rewind to leave ENQUEUED, got %q", got)
	}
}
