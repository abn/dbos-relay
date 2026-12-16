package dataplane

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/abn/relay/internal/protocol"
)

// TestSchemaGuard_BoundaryVersions proves the window comparison works at
// every boundary: 122 (below floor), 123 (floor), 125 (ceiling), 126 (above).
func TestSchemaGuard_BoundaryVersions(t *testing.T) {
	tests := []struct {
		version int64
		seen    bool
		allowed bool
	}{
		{version: 122, seen: true, allowed: false},
		{version: 123, seen: true, allowed: true},
		{version: 124, seen: true, allowed: true},
		{version: 125, seen: true, allowed: true},
		{version: 126, seen: true, allowed: false},
		{version: 130, seen: true, allowed: false},
		{version: 131, seen: true, allowed: false},
		{version: 142, seen: true, allowed: false},
		{version: 0, seen: false, allowed: false},
	}

	for _, tc := range tests {
		t.Run("v"+strconv.FormatInt(tc.version, 10), func(t *testing.T) {
			policy := newSchemaGuardPolicy(tc.version, tc.seen)
			if policy.allowed != tc.allowed {
				t.Errorf("version %d seen=%v: allowed=%v, want %v", tc.version, tc.seen, policy.allowed, tc.allowed)
			}
		})
	}
}

// TestSchemaGuard_FailClosedOnNewSchema proves that mutations are rejected
// when the schema version is outside the tested window.
func TestSchemaGuard_FailClosedOnNewSchema(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(131, true),
	}

	mutations := []struct {
		name string
		msg  protocol.Message
	}{
		{"cancel", &protocol.CancelWorkflowRequest{Envelope: protocol.Envelope{Type: protocol.MessageTypeCancel, RequestID: "1"}, WorkflowID: "wf-1"}},
		{"resume", &protocol.ResumeWorkflowRequest{Envelope: protocol.Envelope{Type: protocol.MessageTypeResume, RequestID: "2"}, WorkflowID: "wf-1"}},
		{"fork", &protocol.ForkWorkflowRequest{Envelope: protocol.Envelope{Type: protocol.MessageTypeForkWorkflow, RequestID: "3"}, Body: protocol.ForkWorkflowRequestBody{WorkflowID: "wf-1"}}},
		{"rewind", &protocol.RewindWorkflowRequest{Envelope: protocol.Envelope{Type: protocol.MessageTypeRewindWorkflow, RequestID: "4"}, Body: protocol.RewindWorkflowRequestBody{WorkflowID: "wf-1"}}},
		{"delete", &protocol.DeleteWorkflowRequest{Envelope: protocol.Envelope{Type: protocol.MessageTypeDelete, RequestID: "5"}, WorkflowID: "wf-1"}},
		{"pause_schedule", &protocol.PauseScheduleRequest{Envelope: protocol.Envelope{Type: protocol.MessageTypePauseSchedule, RequestID: "6"}, ScheduleName: "sched"}},
		{"resume_schedule", &protocol.ResumeScheduleRequest{Envelope: protocol.Envelope{Type: protocol.MessageTypeResumeSchedule, RequestID: "7"}, ScheduleName: "sched"}},
		{"backfill_schedule", &protocol.BackfillScheduleRequest{Envelope: protocol.Envelope{Type: protocol.MessageTypeBackfillSchedule, RequestID: "8"}, ScheduleName: "sched", Start: "2026-01-01T00:00:00Z", End: "2026-01-02T00:00:00Z"}},
		{"trigger_schedule", &protocol.TriggerScheduleRequest{Envelope: protocol.Envelope{Type: protocol.MessageTypeTriggerSchedule, RequestID: "9"}, ScheduleName: "sched"}},
		{"set_latest_version", &protocol.SetLatestApplicationVersionRequest{Envelope: protocol.Envelope{Type: protocol.MessageTypeSetLatestApplicationVersion, RequestID: "10"}, VersionName: "v2"}},
		{"retention", &protocol.RetentionRequest{Envelope: protocol.Envelope{Type: protocol.MessageTypeRetention, RequestID: "11"}}},
	}

	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.Dispatch(context.Background(), tc.msg)
			if err == nil || !errors.Is(err, ErrUnsupportedSchema) {
				t.Fatalf("Dispatch(%s) error = %v, want ErrUnsupportedSchema", tc.name, err)
			}
			if !strings.Contains(err.Error(), "131") {
				t.Errorf("error should mention schema version 131: %v", err)
			}
			if !strings.Contains(err.Error(), string(tc.msg.GetMessageType())) {
				t.Errorf("error should mention operation %s: %v", tc.msg.GetMessageType(), err)
			}
		})
	}
}

// TestSchemaGuard_UndispatchedMutationsFallThrough proves the Dispatch guard
// only covers message types that Dispatch executes against the database.
// Types with no database implementation must not be blocked by
// ErrUnsupportedSchema so they can fall through as ErrUnsupportedOperation.
func TestSchemaGuard_UndispatchedMutationsFallThrough(t *testing.T) {
	messages := []struct {
		name string
		msg  protocol.Message
	}{
		{"fork_from_failure", &protocol.ForkFromFailureRequest{
			Envelope: protocol.Envelope{Type: protocol.MessageTypeForkFromFailure, RequestID: "1"},
			Body:     protocol.ForkFromFailureRequestBody{WorkflowIDs: []string{"wf-1"}},
		}},
		{"import_workflow", &protocol.ImportWorkflowRequest{
			Envelope: protocol.Envelope{Type: protocol.MessageTypeImportWorkflow, RequestID: "2"},
		}},
	}

	for _, tc := range messages {
		t.Run(tc.name, func(t *testing.T) {
			if isDirectDatabaseMutation(tc.msg.GetMessageType()) {
				t.Fatalf("%s must not be treated as a database mutation", tc.msg.GetMessageType())
			}
			client := &SDKClient{
				schemaGuard: newSchemaGuardPolicy(131, true),
			}
			_, err := client.Dispatch(context.Background(), tc.msg)
			if errors.Is(err, ErrUnsupportedSchema) {
				t.Fatalf("%s must not be blocked by ErrUnsupportedSchema: %v", tc.msg.GetMessageType(), err)
			}
		})
	}

	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(131, true),
	}
	_, err := client.Dispatch(context.Background(), &protocol.CancelWorkflowRequest{
		Envelope:   protocol.Envelope{Type: protocol.MessageTypeCancel, RequestID: "3"},
		WorkflowID: "wf-1",
	})
	if !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("actual database mutation should be blocked by ErrUnsupportedSchema, got %v", err)
	}
}

func TestSchemaGuard_FailClosedOnUnknownVersion(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(0, false),
	}

	_, err := client.Dispatch(context.Background(), &protocol.CancelWorkflowRequest{
		Envelope:   protocol.Envelope{Type: protocol.MessageTypeCancel, RequestID: "1"},
		WorkflowID: "wf-1",
	})
	if err == nil || !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("error = %v, want ErrUnsupportedSchema", err)
	}
	if !strings.Contains(err.Error(), "not observed") {
		t.Errorf("error should mention version not observed: %v", err)
	}
}

func TestSchemaGuard_WindowMessageUsesConstants(t *testing.T) {
	window := strconv.FormatInt(DirectSchemaFloor, 10) + "-" + strconv.FormatInt(DirectSchemaCeiling, 10)
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(DirectSchemaCeiling+1, true),
	}
	_, err := client.Dispatch(context.Background(), &protocol.CancelWorkflowRequest{
		Envelope:   protocol.Envelope{Type: protocol.MessageTypeCancel, RequestID: "1"},
		WorkflowID: "wf-1",
	})
	if err == nil || !strings.Contains(err.Error(), window) {
		t.Fatalf("error should mention tested window %s: %v", window, err)
	}
}

func TestSchemaGuard_ReportsCapturedVersion(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(124, true),
	}
	version, seen := client.SchemaVersion()
	if !seen || version != 124 {
		t.Fatalf("SchemaVersion() = (%d, %v), want (124, true)", version, seen)
	}

	unknown := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(0, false),
	}
	version, seen = unknown.SchemaVersion()
	if seen || version != 0 {
		t.Fatalf("SchemaVersion() = (%d, %v), want (0, false)", version, seen)
	}
}

func TestSchemaGuard_AllowsReadsOnNewSchema(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(131, true),
	}

	// Reads should not be blocked by the schema guard (they will fail at
	// the dbos client level, but the schema guard should not reject them).
	_, err := client.Dispatch(context.Background(), &protocol.ListWorkflowsRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "1"},
	})
	if err == nil {
		t.Fatal("expected error from nil client")
	}
	if errors.Is(err, ErrUnsupportedSchema) {
		t.Errorf("read should not be blocked by schema guard: %v", err)
	}
}

func TestSchemaGuard_AllowsReadsOnUnknownVersion(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(0, false),
	}

	_, err := client.Dispatch(context.Background(), &protocol.ListWorkflowsRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "1"},
	})
	if err == nil {
		t.Fatal("expected error from nil client")
	}
	if errors.Is(err, ErrUnsupportedSchema) {
		t.Errorf("read should not be blocked by schema guard: %v", err)
	}
}

func TestSchemaGuard_AllowsMutationsOnTestedSchema(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(125, true),
	}

	// The guard should pass; the error will come from the nil client.
	_, err := client.Dispatch(context.Background(), &protocol.CancelWorkflowRequest{
		Envelope:   protocol.Envelope{Type: protocol.MessageTypeCancel, RequestID: "1"},
		WorkflowID: "wf-1",
	})
	if err == nil {
		t.Fatal("expected error from nil client")
	}
	if errors.Is(err, ErrUnsupportedSchema) {
		t.Errorf("mutation on schema 125 should not be blocked: %v", err)
	}
}

func TestSchemaGuard_EnqueueFailClosed(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(131, true),
	}

	_, err := client.Enqueue(context.Background(), EnqueueWorkflowInput{
		WorkflowName: "test",
		QueueName:    "test-q",
		Payload:      []byte(`{"x":1}`),
	})
	if err == nil || !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("error = %v, want ErrUnsupportedSchema", err)
	}
	if !strings.Contains(err.Error(), "enqueue") {
		t.Errorf("error should mention operation enqueue: %v", err)
	}
}

func TestSchemaGuard_SendFailClosed(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(131, true),
	}

	err := client.Send(context.Background(), SendWorkflowMessageInput{
		DestinationID: "wf-1",
		Topic:         "test",
		Payload:       []byte(`{"x":1}`),
	})
	if err == nil || !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("error = %v, want ErrUnsupportedSchema", err)
	}
	if !strings.Contains(err.Error(), "send") {
		t.Errorf("error should mention operation send: %v", err)
	}
}

func TestSchemaGuard_RecoverFailClosed(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(131, true),
	}

	_, err := client.Recover(context.Background(), []string{"exec-1"}, "v1")
	if err == nil || !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("error = %v, want ErrUnsupportedSchema", err)
	}
	if !strings.Contains(err.Error(), "recover") {
		t.Errorf("error should mention operation recover: %v", err)
	}
}

func TestSchemaGuard_RecoverEmptyListNoOp(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(131, true),
	}

	// Empty executor list should be a no-op even when schema guard would
	// normally block (the guard runs after the empty-list check).
	result, err := client.Recover(context.Background(), nil, "v1")
	if err != nil {
		t.Fatalf("expected nil error for empty executor list, got: %v", err)
	}
	if result != nil {
		t.Fatalf("expected nil result for empty executor list, got: %v", result)
	}
}

func TestSchemaGuard_Version125AllowsMutations(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(125, true),
	}

	// Enqueue should pass the guard (error from nil client, not schema guard)
	_, err := client.Enqueue(context.Background(), EnqueueWorkflowInput{
		WorkflowName: "test",
		QueueName:    "test-q",
		Payload:      []byte(`{"x":1}`),
	})
	if err == nil {
		t.Fatal("expected error from nil client")
	}
	if errors.Is(err, ErrUnsupportedSchema) {
		t.Errorf("schema 125 should allow enqueue: %v", err)
	}
}

func TestSchemaGuard_Version123AllowsMutations(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(123, true),
	}

	_, err := client.Enqueue(context.Background(), EnqueueWorkflowInput{
		WorkflowName: "test",
		QueueName:    "test-q",
		Payload:      []byte(`{"x":1}`),
	})
	if err == nil {
		t.Fatal("expected error from nil client")
	}
	if errors.Is(err, ErrUnsupportedSchema) {
		t.Errorf("schema 123 should allow enqueue: %v", err)
	}
}

func TestSchemaGuard_Version126FailsMutations(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(126, true),
	}

	_, err := client.Enqueue(context.Background(), EnqueueWorkflowInput{
		WorkflowName: "test",
		QueueName:    "test-q",
		Payload:      []byte(`{"x":1}`),
	})
	if err == nil || !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("error = %v, want ErrUnsupportedSchema", err)
	}
}

func TestSchemaGuard_Version130FailsMutations(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(130, true),
	}

	_, err := client.Enqueue(context.Background(), EnqueueWorkflowInput{
		WorkflowName: "test",
		QueueName:    "test-q",
		Payload:      []byte(`{"x":1}`),
	})
	if err == nil || !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("error = %v, want ErrUnsupportedSchema", err)
	}
}

func TestSchemaGuard_Version142FailsMutations(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(142, true),
	}

	_, err := client.Enqueue(context.Background(), EnqueueWorkflowInput{
		WorkflowName: "test",
		QueueName:    "test-q",
		Payload:      []byte(`{"x":1}`),
	})
	if err == nil || !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("error = %v, want ErrUnsupportedSchema", err)
	}
}

func TestSchemaGuard_Version122FailsMutations(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(122, true),
	}

	_, err := client.Enqueue(context.Background(), EnqueueWorkflowInput{
		WorkflowName: "test",
		QueueName:    "test-q",
		Payload:      []byte(`{"x":1}`),
	})
	if err == nil || !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("error = %v, want ErrUnsupportedSchema", err)
	}
}
