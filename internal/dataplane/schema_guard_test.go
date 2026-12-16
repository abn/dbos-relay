package dataplane

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dbos-inc/dbos-transact-golang/dbos"

	"github.com/abn/relay/internal/protocol"
)

// TestDirectSchemaVersion pins the supported generation to the schema the
// pinned Go SDK client verifies at startup. A bump must be a deliberate change
// alongside an SDK upgrade, not an accidental window drift.
func TestDirectSchemaVersion(t *testing.T) {
	if DirectSchemaVersion != 142 {
		t.Fatalf("DirectSchemaVersion = %d, want 142", DirectSchemaVersion)
	}
	if DirectSchemaFloor != DirectSchemaVersion || DirectSchemaCeiling != DirectSchemaVersion {
		t.Fatalf("schema window = %d-%d, want %d-%d", DirectSchemaFloor, DirectSchemaCeiling, DirectSchemaVersion, DirectSchemaVersion)
	}
	if got := SchemaWindow(); got != "142" {
		t.Fatalf("SchemaWindow() = %q, want %q", got, "142")
	}
}

// TestSchemaGuard_BoundaryVersions proves the window comparison works at
// every boundary: below the floor, the floor, the ceiling, and above it.
func TestSchemaGuard_BoundaryVersions(t *testing.T) {
	tests := []struct {
		name    string
		version int64
		seen    bool
		allowed bool
	}{
		{name: "below floor", version: DirectSchemaFloor - 1, seen: true, allowed: false},
		{name: "floor", version: DirectSchemaFloor, seen: true, allowed: true},
		{name: "ceiling", version: DirectSchemaCeiling, seen: true, allowed: true},
		{name: "above ceiling", version: DirectSchemaCeiling + 1, seen: true, allowed: false},
		{name: "migration target", version: 130, seen: true, allowed: false},
		{name: "unobserved", version: 0, seen: false, allowed: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			policy := newSchemaGuardPolicy(tc.version, tc.seen)
			if policy.allowed != tc.allowed {
				t.Errorf("version %d seen=%v: allowed=%v, want %v", tc.version, tc.seen, policy.allowed, tc.allowed)
			}
		})
	}
}

// TestSchemaGuard_FailClosedOnNewSchema proves that mutations are rejected
// when the schema version is outside the supported window.
func TestSchemaGuard_FailClosedOnNewSchema(t *testing.T) {
	newer := int64(DirectSchemaCeiling + 1)
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(newer, true),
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
			if !strings.Contains(err.Error(), strconv.FormatInt(newer, 10)) {
				t.Errorf("error should mention schema version %d: %v", newer, err)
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
				schemaGuard: newSchemaGuardPolicy(DirectSchemaCeiling+1, true),
			}
			_, err := client.Dispatch(context.Background(), tc.msg)
			if errors.Is(err, ErrUnsupportedSchema) {
				t.Fatalf("%s must not be blocked by ErrUnsupportedSchema: %v", tc.msg.GetMessageType(), err)
			}
		})
	}

	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(DirectSchemaCeiling+1, true),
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
	window := SchemaWindow()
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(DirectSchemaCeiling+1, true),
	}
	_, err := client.Dispatch(context.Background(), &protocol.CancelWorkflowRequest{
		Envelope:   protocol.Envelope{Type: protocol.MessageTypeCancel, RequestID: "1"},
		WorkflowID: "wf-1",
	})
	if err == nil || !strings.Contains(err.Error(), window) {
		t.Fatalf("error should mention supported window %s: %v", window, err)
	}
}

func TestSchemaGuard_ReportsCapturedVersion(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(DirectSchemaVersion, true),
	}
	version, seen := client.SchemaVersion()
	if !seen || version != DirectSchemaVersion {
		t.Fatalf("SchemaVersion() = (%d, %v), want (%d, true)", version, seen, DirectSchemaVersion)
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
		schemaGuard: newSchemaGuardPolicy(DirectSchemaCeiling+1, true),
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
		schemaGuard: newSchemaGuardPolicy(DirectSchemaVersion, true),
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
		t.Errorf("mutation on schema %d should not be blocked: %v", DirectSchemaVersion, err)
	}
}

func TestSchemaGuard_EnqueueFailClosed(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(DirectSchemaCeiling+1, true),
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
		schemaGuard: newSchemaGuardPolicy(DirectSchemaCeiling+1, true),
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
		schemaGuard: newSchemaGuardPolicy(DirectSchemaCeiling+1, true),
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
		schemaGuard: newSchemaGuardPolicy(DirectSchemaCeiling+1, true),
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

func TestSchemaGuard_Version142AllowsMutations(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(DirectSchemaVersion, true),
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
		t.Errorf("schema %d should allow enqueue: %v", DirectSchemaVersion, err)
	}
}

func TestSchemaGuard_Version141FailsMutations(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(DirectSchemaFloor-1, true),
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

func TestSchemaGuard_Version143FailsMutations(t *testing.T) {
	client := &SDKClient{
		schemaGuard: newSchemaGuardPolicy(DirectSchemaCeiling+1, true),
	}

	// The SDK client tolerates a newer schema for reads, so the guard is the
	// only thing that fails writes closed on a future generation.
	_, err := client.Enqueue(context.Background(), EnqueueWorkflowInput{
		WorkflowName: "test",
		QueueName:    "test-q",
		Payload:      []byte(`{"x":1}`),
	})
	if err == nil || !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("error = %v, want ErrUnsupportedSchema", err)
	}
}

// TestSDKClientConfigNeverEnablesShardingOrExternalStorage pins the
// unsharded invariant: Relay has no sharded routing and no external storage,
// so the client configuration must never turn either on.
func TestSDKClientConfigNeverEnablesShardingOrExternalStorage(t *testing.T) {
	cfg := sdkClientConfig("postgres://example/db", "orders", nil, time.Second)
	if cfg.Sharding {
		t.Fatal("sdkClientConfig enabled sharding")
	}
	if len(cfg.ExternalStores) != 0 {
		t.Fatalf("sdkClientConfig configured %d external store(s)", len(cfg.ExternalStores))
	}
	// A Conductor client has its own sharding rules, so Relay must not
	// configure one either.
	if cfg.ConductorAPIKey != "" || cfg.ConductorURL != "" {
		t.Fatalf("sdkClientConfig configured Conductor (api key set=%v, url=%q)", cfg.ConductorAPIKey != "", cfg.ConductorURL)
	}
}

func TestObserveShardKeyEmptyKeyLeavesClientUnpoisoned(t *testing.T) {
	client := &SDKClient{}
	if err := client.observeShardKey("workflow query", "wf-1", ""); err != nil {
		t.Fatalf("empty shard key refused: %v", err)
	}
	if client.sharded.Load() {
		t.Fatal("empty shard key must not mark the client sharded")
	}
	if err := client.shardingRefusal("enqueue"); err != nil {
		t.Fatalf("client should remain usable: %v", err)
	}
}

func TestObserveShardKeyRefusesAndPoisonsClient(t *testing.T) {
	client := &SDKClient{}
	err := client.observeShardKey("workflow query", "wf-1", "tenant-a")
	if !errors.Is(err, ErrUnsupportedSharding) {
		t.Fatalf("error = %v, want ErrUnsupportedSharding", err)
	}
	if !strings.Contains(err.Error(), "tenant-a") || !strings.Contains(err.Error(), "wf-1") {
		t.Errorf("error should name the workflow and shard key: %v", err)
	}
	if !client.sharded.Load() {
		t.Fatal("observing a shard key must mark the client sharded")
	}
	if err := client.shardingRefusal("enqueue"); !errors.Is(err, ErrUnsupportedSharding) {
		t.Fatalf("later operation error = %v, want ErrUnsupportedSharding", err)
	}
}

// TestObserveUnshardedStatuses refuses synthetic workflow rows. An unsharded
// v1.11 client never loads shard columns, so this proves the backstop rather
// than a real sharded database.
func TestObserveUnshardedStatuses(t *testing.T) {
	tests := []struct {
		name   string
		status dbos.WorkflowStatus
	}{
		{name: "unsharded", status: dbos.WorkflowStatus{ID: "wf-1"}},
		{name: "shard key", status: dbos.WorkflowStatus{ID: "wf-1", ShardKey: "tenant-a"}},
		{name: "parent shard key", status: dbos.WorkflowStatus{ID: "wf-1", ParentShardKey: "tenant-a"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			client := &SDKClient{}
			err := client.observeUnshardedStatuses([]dbos.WorkflowStatus{tc.status})
			if tc.status.ShardKey == "" && tc.status.ParentShardKey == "" {
				if err != nil {
					t.Fatalf("unsharded status refused: %v", err)
				}
				return
			}
			if !errors.Is(err, ErrUnsupportedSharding) {
				t.Fatalf("error = %v, want ErrUnsupportedSharding", err)
			}
		})
	}
}

func TestObserveUnshardedSteps(t *testing.T) {
	client := &SDKClient{}
	if err := client.observeUnshardedSteps("wf-1", []dbos.StepInfo{{StepID: 1}}); err != nil {
		t.Fatalf("unsharded step refused: %v", err)
	}
	err := client.observeUnshardedSteps("wf-1", []dbos.StepInfo{{StepID: 1, ChildShardKey: "tenant-a"}})
	if !errors.Is(err, ErrUnsupportedSharding) {
		t.Fatalf("error = %v, want ErrUnsupportedSharding", err)
	}
}

func TestObserveUnshardedSchedules(t *testing.T) {
	client := &SDKClient{}
	if err := client.observeUnshardedSchedules([]dbos.WorkflowSchedule{{ScheduleName: "nightly"}}); err != nil {
		t.Fatalf("unsharded schedule refused: %v", err)
	}
	err := client.observeUnshardedSchedules([]dbos.WorkflowSchedule{{ScheduleName: "nightly", ShardKey: "tenant-a"}})
	if !errors.Is(err, ErrUnsupportedSharding) {
		t.Fatalf("error = %v, want ErrUnsupportedSharding", err)
	}
}

// TestShardedClientRefusesEveryOperation proves the latch closes every public
// path before it reaches the SDK. The latch is set directly because a sharded
// database cannot be reached with Sharding disabled; a zero-value SDKClient has
// no DBOS client, so a path that got past the latch would panic or return a
// different error.
func TestShardedClientRefusesEveryOperation(t *testing.T) {
	poisoned := func() *SDKClient {
		client := &SDKClient{}
		client.sharded.Store(true)
		return client
	}
	tests := []struct {
		name string
		call func(*SDKClient) error
	}{
		{
			name: "dispatch read",
			call: func(c *SDKClient) error {
				_, err := c.Dispatch(context.Background(), &protocol.ListWorkflowsRequest{
					Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "1"},
				})
				return err
			},
		},
		{
			name: "dispatch mutation",
			call: func(c *SDKClient) error {
				_, err := c.Dispatch(context.Background(), &protocol.CancelWorkflowRequest{
					Envelope:   protocol.Envelope{Type: protocol.MessageTypeCancel, RequestID: "2"},
					WorkflowID: "wf-1",
				})
				return err
			},
		},
		{
			name: "enqueue",
			call: func(c *SDKClient) error {
				_, err := c.Enqueue(context.Background(), EnqueueWorkflowInput{
					WorkflowName: "wf", QueueName: "q", Payload: []byte(`{}`),
				})
				return err
			},
		},
		{
			name: "send",
			call: func(c *SDKClient) error {
				return c.Send(context.Background(), SendWorkflowMessageInput{
					DestinationID: "wf-1", Payload: []byte(`{}`),
				})
			},
		},
		{
			name: "recover",
			call: func(c *SDKClient) error {
				_, err := c.Recover(context.Background(), []string{"exec-1"}, "v1")
				return err
			},
		},
		{
			name: "event",
			call: func(c *SDKClient) error {
				_, err := c.GetEvent(context.Background(), "wf-1", "key")
				return err
			},
		},
		{
			name: "has pending",
			call: func(c *SDKClient) error {
				_, err := c.HasPendingWorkflows(context.Background(), "exec-1", "v1")
				return err
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.call(poisoned())
			if !errors.Is(err, ErrUnsupportedSharding) {
				t.Fatalf("error = %v, want ErrUnsupportedSharding", err)
			}
			if !strings.Contains(err.Error(), "restart Relay") {
				t.Errorf("error should explain the latch: %v", err)
			}
		})
	}
}

// TestShardedLatchIsRaceSafe exercises concurrent observation and refusal under
// -race. The latch is an atomic, and the refusal must never read it as unset
// after an observation has stored it.
func TestShardedLatchIsRaceSafe(t *testing.T) {
	client := &SDKClient{}
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			_ = client.observeShardKey("workflow query", "wf-1", "tenant-a")
		}()
		go func() {
			defer wg.Done()
			_ = client.shardingRefusal("enqueue")
		}()
	}
	wg.Wait()
	if !client.sharded.Load() {
		t.Fatal("concurrent observations must leave the latch set")
	}
}

func TestRetentionMayDelete(t *testing.T) {
	cutoff := 1
	zero := 0
	negative := -1
	tests := []struct {
		name string
		body protocol.RetentionRequestBody
		want bool
	}{
		{name: "empty", body: protocol.RetentionRequestBody{}, want: false},
		{name: "timeout only", body: protocol.RetentionRequestBody{TimeoutCutoffEpochMs: &cutoff}, want: false},
		{name: "batch size only", body: protocol.RetentionRequestBody{GCBatchSize: &cutoff}, want: false},
		{name: "time cutoff", body: protocol.RetentionRequestBody{GCCutoffEpochMs: &cutoff}, want: true},
		{name: "rows threshold", body: protocol.RetentionRequestBody{GCRowsThreshold: &cutoff}, want: true},
		{name: "zero rows threshold is invalid", body: protocol.RetentionRequestBody{GCRowsThreshold: &zero}, want: false},
		{name: "negative rows threshold is invalid", body: protocol.RetentionRequestBody{GCRowsThreshold: &negative}, want: false},
		{name: "negative batch is invalid", body: protocol.RetentionRequestBody{GCCutoffEpochMs: &cutoff, GCBatchSize: &negative}, want: false},
		{name: "time cutoff with invalid rows threshold", body: protocol.RetentionRequestBody{GCCutoffEpochMs: &cutoff, GCRowsThreshold: &negative}, want: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := retentionMayDelete(tc.body); got != tc.want {
				t.Fatalf("retentionMayDelete() = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestDeleteAndRetentionRequireUnverifiedDeleteOptIn proves the archive guard
// runs on the Dispatch paths before any SDK call. The schema guard is allowed so
// it cannot mask the archive refusal.
func TestDeleteAndRetentionRequireUnverifiedDeleteOptIn(t *testing.T) {
	allowed := newSchemaGuardPolicy(DirectSchemaVersion, true)
	cutoff := 1

	t.Run("delete refused by default", func(t *testing.T) {
		client := &SDKClient{schemaGuard: allowed}
		_, err := client.Dispatch(context.Background(), &protocol.DeleteWorkflowRequest{
			Envelope:   protocol.Envelope{Type: protocol.MessageTypeDelete, RequestID: "delete"},
			WorkflowID: "wf-1",
		})
		if !errors.Is(err, ErrUnverifiedArchiveState) {
			t.Fatalf("error = %v, want ErrUnverifiedArchiveState", err)
		}
		if !strings.Contains(err.Error(), "allow_unverified_delete") {
			t.Errorf("error should name the opt-in: %v", err)
		}
	})

	t.Run("deleting retention refused by default", func(t *testing.T) {
		client := &SDKClient{schemaGuard: allowed}
		_, err := client.Dispatch(context.Background(), &protocol.RetentionRequest{
			Envelope: protocol.Envelope{Type: protocol.MessageTypeRetention, RequestID: "retention"},
			Body:     protocol.RetentionRequestBody{GCCutoffEpochMs: &cutoff},
		})
		if !errors.Is(err, ErrUnverifiedArchiveState) {
			t.Fatalf("error = %v, want ErrUnverifiedArchiveState", err)
		}
	})

	t.Run("cancel-only retention passes the archive guard", func(t *testing.T) {
		client := &SDKClient{schemaGuard: allowed}
		_, err := client.Dispatch(context.Background(), &protocol.RetentionRequest{
			Envelope: protocol.Envelope{Type: protocol.MessageTypeRetention, RequestID: "retention"},
			Body:     protocol.RetentionRequestBody{TimeoutCutoffEpochMs: &cutoff},
		})
		if errors.Is(err, ErrUnverifiedArchiveState) {
			t.Fatalf("cancel-only retention must not need the opt-in: %v", err)
		}
	})

	t.Run("opt-in reaches the SDK", func(t *testing.T) {
		client := &SDKClient{schemaGuard: allowed, config: AppConfig{AllowUnverifiedDelete: true}}
		_, err := client.Dispatch(context.Background(), &protocol.DeleteWorkflowRequest{
			Envelope:   protocol.Envelope{Type: protocol.MessageTypeDelete, RequestID: "delete"},
			WorkflowID: "wf-1",
		})
		if errors.Is(err, ErrUnverifiedArchiveState) {
			t.Fatalf("opt-in must pass the archive guard: %v", err)
		}
	})
}
