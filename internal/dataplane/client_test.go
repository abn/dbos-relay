package dataplane

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	dbos "github.com/dbos-inc/dbos-transact-golang/dbos"

	"github.com/abn/relay/internal/protocol"
)

func TestNonDatabaseReason(t *testing.T) {
	executorOnly := []protocol.MessageType{
		protocol.MessageTypeGetWorkflowEvents,
		protocol.MessageTypeGetWorkflowNotifications,
		protocol.MessageTypeGetWorkflowStreams,
		protocol.MessageTypeExportWorkflow,
		protocol.MessageTypeImportWorkflow,
	}
	for _, messageType := range executorOnly {
		if reason := NonDatabaseReason(messageType); reason == "" {
			t.Errorf("expected a reason for %s", messageType)
		}
	}
	// Import is a mutation the database path cannot serve, not an operation
	// Direct mode forbids: read-write mode falls through to a live executor.
	importReason := NonDatabaseReason(protocol.MessageTypeImportWorkflow)
	if !strings.Contains(importReason, "live executor") || !strings.Contains(importReason, "no import operation") {
		t.Errorf("import reason should name the live-executor requirement and the missing client operation, got %q", importReason)
	}
	if strings.Contains(importReason, "not supported in Direct") || strings.Contains(importReason, "retry") {
		t.Errorf("import reason must not claim Direct mode forbids it or that a mutation is retried, got %q", importReason)
	}
	databaseBacked := []protocol.MessageType{
		protocol.MessageTypeGetMetrics,
		protocol.MessageTypeRetention,
		protocol.MessageTypeListWorkflows,
	}
	for _, messageType := range databaseBacked {
		if reason := NonDatabaseReason(messageType); reason != "" {
			t.Errorf("expected no executor-only reason for %s, got %q", messageType, reason)
		}
	}
}

// TestListWorkflowsRequestBody_FieldCoverage guards against request filter fields
// that are neither applied by the local data plane nor knowingly forwarded without
// local application.
func TestListWorkflowsRequestBody_FieldCoverage(t *testing.T) {
	expectedMappedFields := map[string]bool{
		"WorkflowUUIDs":      true,
		"WorkflowName":       true,
		"AuthenticatedUser":  true,
		"StartTime":          true,
		"EndTime":            true,
		"CompletedAfter":     true,
		"CompletedBefore":    true,
		"DequeuedAfter":      true,
		"DequeuedBefore":     true,
		"Status":             true,
		"ApplicationVersion": true,
		"ForkedFrom":         true,
		"ParentWorkflowID":   true,
		"WasForkedFrom":      true,
		"HasParent":          true,
		"IsFork":             true,
		"QueueName":          true,
		"Limit":              true,
		"Offset":             true,
		"SortDesc":           true,
		"WorkflowIDPrefix":   true,
		"LoadInput":          true,
		"LoadOutput":         true,
		"ExecutorID":         true,
		"QueuesOnly":         true,
		"Attributes":         true,
		"ScheduleName":       true,
		"ApplicationName":    true,
	}

	typ := reflect.TypeOf(protocol.ListWorkflowsRequestBody{})
	if got := typ.NumField(); got != len(expectedMappedFields) {
		t.Fatalf("ListWorkflowsRequestBody field count mismatch: struct has %d fields, expected %d mapped", got, len(expectedMappedFields))
	}

	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if expectedMappedFields[field.Name] {
			continue
		}
		t.Errorf("ListWorkflowsRequestBody field %q is not mapped by the data plane", field.Name)
	}
}

// TestMapWorkflowStatus_FieldParity tests that all expressible fields from dbos.WorkflowStatus
// are populated on protocol.ListWorkflowsResponseBody with exact upstream parity.
func TestMapWorkflowStatus_FieldParity(t *testing.T) {
	now := time.Now().Truncate(time.Millisecond)
	timeout := 30 * time.Second
	deadline := now.Add(1 * time.Minute)
	startedAt := now.Add(-5 * time.Second)
	completedAt := now
	delayUntil := now.Add(10 * time.Second)

	rawInput := map[string]any{"arg": "value"}
	rawOutput := map[string]any{"result": "success"}
	rawInputBytes, _ := json.Marshal(rawInput)
	rawOutputBytes, _ := json.Marshal(rawOutput)

	status := dbos.WorkflowStatus{
		ID:                 "wf-test-123",
		Status:             dbos.WorkflowStatusPending,
		Name:               "TestWorkflow",
		AuthenticatedUser:  "testuser",
		AssumedRole:        "admin",
		AuthenticatedRoles: []string{"admin", "operator"},
		ApplicationVersion: "v1.2.3",
		ExecutorID:         "exec-456",
		CreatedAt:          now.Add(-10 * time.Second),
		UpdatedAt:          now,
		QueueName:          "priority-queue",
		ForkedFrom:         "wf-parent-000",
		WasForkedFrom:      false,
		ParentWorkflowID:   "wf-root-999",
		CompletedAt:        completedAt,
		Timeout:            timeout,
		Deadline:           deadline,
		StartedAt:          startedAt,
		DeduplicationID:    "dedup-789",
		Priority:           0,
		QueuePartitionKey:  "part-key-1",
		DelayUntil:         delayUntil,
		Attributes:         map[string]any{"tier": "gold"},
		ScheduleName:       "hourly-sync",
		ApplicationName:    "order-service",
		ObjectName:         "OrderObject",
		ObjectID:           "order-7",
		Input:              rawInputBytes,
		Output:             rawOutputBytes,
		Error:              errors.New("simulated error"),
	}

	mapped := mapWorkflowStatus(status)

	// Verify specific parity invariants
	if mapped.WorkflowUUID != "wf-test-123" {
		t.Errorf("expected WorkflowUUID wf-test-123, got %s", mapped.WorkflowUUID)
	}
	if mapped.Priority == nil || *mapped.Priority != "0" {
		t.Errorf("expected Priority unconditionally set to \"0\", got %v", mapped.Priority)
	}
	if mapped.WasForkedFrom == nil || *mapped.WasForkedFrom != false {
		t.Errorf("expected WasForkedFrom unconditionally set to false, got %v", mapped.WasForkedFrom)
	}
	if mapped.ObjectName == nil || *mapped.ObjectName != "OrderObject" {
		t.Errorf("expected ObjectName OrderObject, got %v", mapped.ObjectName)
	}
	if mapped.ObjectID == nil || *mapped.ObjectID != "order-7" {
		t.Errorf("expected ObjectID order-7, got %v", mapped.ObjectID)
	}
	if mapped.DequeuedAt == nil {
		t.Error("expected DequeuedAt to be set when status is PENDING with non-zero StartedAt")
	} else {
		expectedDequeued := strconv.FormatInt(startedAt.UnixMilli(), 10)
		if *mapped.DequeuedAt != expectedDequeued {
			t.Errorf("expected DequeuedAt %s, got %s", expectedDequeued, *mapped.DequeuedAt)
		}
	}

	// For non-pending workflow, DequeuedAt should not be set
	statusSuccess := status
	statusSuccess.Status = dbos.WorkflowStatusSuccess
	mappedSuccess := mapWorkflowStatus(statusSuccess)
	if mappedSuccess.DequeuedAt != nil {
		t.Errorf("expected DequeuedAt to be nil for SUCCESS status, got %s", *mappedSuccess.DequeuedAt)
	}

	// Reflection check: assert all 28 expressible fields are non-nil
	unmappedAllowed := map[string]bool{
		"WorkflowClassName":  true,
		"WorkflowConfigName": true,
	}

	val := reflect.ValueOf(mapped)
	typ := val.Type()
	for i := 0; i < typ.NumField(); i++ {
		fieldName := typ.Field(i).Name
		if unmappedAllowed[fieldName] {
			continue
		}
		fieldVal := val.Field(i)
		if fieldName == "WorkflowUUID" {
			if fieldVal.String() == "" {
				t.Errorf("expected non-empty WorkflowUUID")
			}
			continue
		}
		if fieldVal.Kind() == reflect.Pointer && fieldVal.IsNil() {
			t.Errorf("expected field %q to be populated, but was nil", fieldName)
		}
	}
}

// TestMapSchedule_FieldParity covers the WorkflowSchedule fields the public
// v1.11 client exposes to Relay. ShardKey is deliberately absent: sharded
// system databases stay fail-closed and are not part of the supported response.
func TestMapSchedule_FieldParity(t *testing.T) {
	lastFired := time.Now().UTC().Truncate(time.Second)
	schedule := dbos.WorkflowSchedule{
		ScheduleID:        "sched-1",
		ScheduleName:      "nightly-report",
		WorkflowName:      "report",
		WorkflowClassName: "Reports",
		Schedule:          "0 0 * * *",
		Status:            dbos.ScheduleStatusActive,
		Context:           json.RawMessage(`{"k":"v"}`),
		LastFiredAt:       &lastFired,
		AutomaticBackfill: true,
		CronTimezone:      "UTC",
		QueueName:         "reports-queue",
		ApplicationName:   "orders",
		ShardKey:          "shard-must-not-leak",
		ObjectName:        "ReportObject",
		ObjectID:          "report-42",
		QueuePartitionKey: "tenant-a",
	}

	mapped := mapSchedule(schedule, true)

	if mapped.QueueName == nil || *mapped.QueueName != "reports-queue" {
		t.Errorf("expected QueueName reports-queue, got %v", mapped.QueueName)
	}
	if mapped.ObjectName == nil || *mapped.ObjectName != "ReportObject" {
		t.Errorf("expected ObjectName ReportObject, got %v", mapped.ObjectName)
	}
	if mapped.ObjectID == nil || *mapped.ObjectID != "report-42" {
		t.Errorf("expected ObjectID report-42, got %v", mapped.ObjectID)
	}
	if mapped.QueuePartitionKey == nil || *mapped.QueuePartitionKey != "tenant-a" {
		t.Errorf("expected QueuePartitionKey tenant-a, got %v", mapped.QueuePartitionKey)
	}
	if mapped.LastFiredAt == nil || *mapped.LastFiredAt != lastFired.Format(time.RFC3339Nano) {
		t.Errorf("expected LastFiredAt %s, got %v", lastFired.Format(time.RFC3339Nano), mapped.LastFiredAt)
	}

	// Context is only loaded on request.
	if mapped.Context == nil {
		t.Error("expected Context to be loaded")
	}
	if unloaded := mapSchedule(schedule, false); unloaded.Context != nil {
		t.Errorf("expected Context to be omitted, got %v", unloaded.Context)
	}
}

func TestWriteInputValidation(t *testing.T) {
	if err := (EnqueueWorkflowInput{WorkflowName: "wf", QueueName: "q", Payload: []byte(`{"a":1}`)}).Validate(); err != nil {
		t.Fatalf("expected valid enqueue input, got %v", err)
	}
	if err := (EnqueueWorkflowInput{WorkflowName: "", QueueName: "q", Payload: []byte(`{}`)}).Validate(); err == nil {
		t.Fatal("expected missing workflow name to fail")
	}
	if err := (EnqueueWorkflowInput{WorkflowName: "wf", QueueName: "", Payload: []byte(`{}`)}).Validate(); err == nil {
		t.Fatal("expected missing queue name to fail")
	}
	if err := (EnqueueWorkflowInput{WorkflowName: "wf", QueueName: "q", Payload: []byte(`not-json`)}).Validate(); err == nil {
		t.Fatal("expected invalid JSON payload to fail")
	}
	if err := (EnqueueWorkflowInput{WorkflowName: "wf", QueueName: "q"}).Validate(); err == nil {
		t.Fatal("expected empty payload to fail")
	}

	if err := (SendWorkflowMessageInput{DestinationID: "wf-1", Payload: []byte(`"opaque"`)}).Validate(); err != nil {
		t.Fatalf("expected valid send input, got %v", err)
	}
	if err := (SendWorkflowMessageInput{DestinationID: "", Payload: []byte(`"x"`)}).Validate(); err == nil {
		t.Fatal("expected missing destination to fail")
	}
	if err := (SendWorkflowMessageInput{DestinationID: "wf-1", Payload: []byte(`not-json`)}).Validate(); err == nil {
		t.Fatal("expected invalid JSON payload to fail")
	}
}

func TestWorkflowExtensionInputValidation(t *testing.T) {
	if err := (SetWorkflowAttributesInput{WorkflowID: "wf-1", Attributes: map[string]any{"team": "payments"}}).Validate(); err != nil {
		t.Fatalf("expected valid replace input, got %v", err)
	}
	if err := (SetWorkflowAttributesInput{WorkflowID: "wf-1", Merge: true, Attributes: map[string]any{}}).Validate(); err != nil {
		t.Fatalf("expected valid merge input, got %v", err)
	}
	if err := (SetWorkflowAttributesInput{WorkflowID: "", Attributes: map[string]any{}}).Validate(); err == nil {
		t.Fatal("expected missing workflow ID to fail")
	}
	if err := (SetWorkflowAttributesInput{WorkflowID: "wf-1", Merge: true}).Validate(); err == nil {
		t.Fatal("expected merge with nil attributes to fail")
	}
	if err := (SetWorkflowAttributesInput{WorkflowID: "wf-1", Attributes: map[string]any{"id": json.Number("9007199254740993")}}).Validate(); err != nil {
		t.Fatalf("expected a large JSON number to validate, got %v", err)
	}
	if err := (SetWorkflowAttributesInput{WorkflowID: "wf-1", Attributes: map[string]any{"bad": make(chan int)}}).Validate(); err == nil {
		t.Fatal("expected non-JSON attributes to fail")
	}
	if err := (SetWorkflowAttributesInput{WorkflowID: "wf-1", Attributes: map[string]any{"bad": func() {}}}).Validate(); err == nil {
		t.Fatal("expected a function attribute to fail")
	}

	valid := RewindWorkflowsInput{WorkflowIDs: []string{"wf-1", "wf-2"}, StartSteps: []int{0, 3}}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid rewind input, got %v", err)
	}
	invalid := []RewindWorkflowsInput{
		{StartSteps: []int{}},
		{WorkflowIDs: []string{"wf-1"}},
		{WorkflowIDs: []string{"wf-1"}, StartSteps: []int{0, 1}},
		{WorkflowIDs: []string{"wf-1", "wf-1"}, StartSteps: []int{0, 0}},
		{WorkflowIDs: []string{"wf-1", "  "}, StartSteps: []int{0, 0}},
		{WorkflowIDs: []string{"wf-1"}, StartSteps: []int{-1}},
	}
	for idx, input := range invalid {
		if err := input.Validate(); err == nil {
			t.Errorf("expected invalid rewind input %d to fail: %+v", idx, input)
		}
	}
}

func TestClassifyWorkflowMutationError(t *testing.T) {
	activeRefusal := errors.New("cannot rewind workflow wf-1 while it is ENQUEUED: only a workflow in a terminal state can be rewound, so cancel it first")
	tests := []struct {
		name string
		err  error
		want error
	}{
		{name: "missing workflow", err: dbos.ErrNonExistentWorkflow, want: ErrWorkflowNotFound},
		{name: "wrapped missing workflow", err: fmt.Errorf("batch: %w", dbos.ErrNonExistentWorkflow), want: ErrWorkflowNotFound},
		{name: "invalid option", err: dbos.ErrInvalidOption, want: ErrWorkflowConflict},
		{name: "unexpected workflow", err: dbos.ErrUnexpectedWorkflow, want: ErrWorkflowConflict},
		{name: "conflicting ID", err: dbos.ErrConflictingWorkflowID, want: ErrWorkflowConflict},
		{name: "active rewind refusal", err: activeRefusal, want: ErrWorkflowConflict},
		{name: "unrelated rewind text", err: errors.New("cannot rewind workflow wf-1: unknown failure"), want: nil},
		{name: "availability failure", err: errors.New("connection refused"), want: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyWorkflowMutationError(tc.err)
			if tc.want == nil {
				if errors.Is(got, ErrWorkflowNotFound) || errors.Is(got, ErrWorkflowConflict) {
					t.Fatalf("expected no workflow sentinel, got %v", got)
				}
				return
			}
			if !errors.Is(got, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, got)
			}
		})
	}
}
