package dataplane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/abn/relay/internal/protocol"
)

var (
	ErrNoDataPlaneConfigured  = errors.New("no data-plane configured for application")
	ErrReadOnlyMode           = errors.New("data-plane is in read-only mode")
	ErrUnsupportedOperation   = errors.New("operation not supported by data-plane")
	ErrUnsupportedSchema      = errors.New("direct mutations are not supported for this schema version")
	ErrUnsupportedSharding    = errors.New("sharded system databases are not supported by the Direct data plane")
	ErrUnverifiedArchiveState = errors.New("archive and external-object state cannot be verified through the public client")
	ErrEventNotFound          = errors.New("workflow event not found")
	ErrWorkflowNotFound       = errors.New("workflow not found")
	ErrWorkflowConflict       = errors.New("workflow state conflict")
)

// Mode defines the access mode for an application's data plane connection.
type Mode string

const (
	ModeRead      Mode = "read"
	ModeReadWrite Mode = "read-write"
)

// Integration selects how Relay reaches an application.
type Integration string

const (
	// IntegrationHybrid prefers a live executor and falls back to the system
	// database when no executor is reachable. This is the default for existing
	// data_plane configurations.
	IntegrationHybrid Integration = "hybrid"
	// IntegrationDirect prefers the system database for every operation and uses
	// a live executor only when the database path cannot serve the operation.
	IntegrationDirect Integration = "direct"
	// IntegrationAttached uses the executor WebSocket only and ignores the
	// database configuration.
	IntegrationAttached Integration = "attached"
)

// Valid reports whether the integration value is known.
func (i Integration) Valid() bool {
	switch i {
	case IntegrationHybrid, IntegrationDirect, IntegrationAttached:
		return true
	default:
		return false
	}
}

// AppConfig specifies connection and guardrail parameters for an application's system database.
// Relay v1 actively enforces bounded connection pool sizing (MaxConnections) and per-query
// cancellation and statement timeouts (StatementTimeout). Additional scale-tier guardrails,
// including rate limits, read replica pool routing, and dedicated data-plane OpenMetrics
// counters and latency histograms, are planned for a subsequent release.
type AppConfig struct {
	ApplicationID    pgtype.UUID
	ApplicationName  string
	DatabaseURL      string
	Mode             Mode
	Integration      Integration
	MaxConnections   int
	StatementTimeout time.Duration
	// AllowUnverifiedDelete permits explicit delete and row-deleting
	// retention when archive and external-object state cannot be inspected
	// through the public client. Default false: destructive operations are
	// refused until the operator confirms the application has no
	// archive_pending rows or external objects.
	AllowUnverifiedDelete bool
	// Logger receives the SDK client's diagnostics. A nil logger leaves the
	// SDK default in place.
	Logger *slog.Logger
}

// EnqueueWorkflowInput describes a workflow to enqueue through the application
// system database. Payload is a JSON value and is stored with the DBOS portable
// JSON serializer, wrapped as the workflow's single positional argument.
type EnqueueWorkflowInput struct {
	WorkflowName       string
	QueueName          string
	Payload            json.RawMessage
	WorkflowID         *string
	ApplicationVersion *string
	QueuePartitionKey  *string
}

// EnqueueWorkflowResult reports the workflow ID created by an enqueue.
type EnqueueWorkflowResult struct {
	WorkflowID string
}

// SendWorkflowMessageInput describes a message to deliver to a workflow. Payload
// is a JSON value stored with the DBOS portable JSON serializer.
type SendWorkflowMessageInput struct {
	DestinationID  string
	Topic          string
	Payload        json.RawMessage
	IdempotencyKey *string
}

// WorkflowEvent is the decoded value stored under a workflow event key.
type WorkflowEvent struct {
	Key   string
	Value any
}

// SetWorkflowAttributesInput describes an attribute update for one workflow.
// With Merge false the attributes replace the stored object, and a nil map
// clears it. With Merge true the top-level keys are shallow-merged into the
// stored object, so a nil map is refused.
type SetWorkflowAttributesInput struct {
	WorkflowID string
	Attributes map[string]any
	Merge      bool
}

// RewindWorkflowsInput describes a bulk rewind. WorkflowIDs and StartSteps are
// parallel, and the batch is all or nothing: a missing or active workflow
// refuses every workflow in it. Empty ApplicationVersion, QueueName, and
// QueuePartitionKey keep each workflow's stored values.
type RewindWorkflowsInput struct {
	WorkflowIDs        []string
	StartSteps         []int
	ApplicationVersion string
	QueueName          string
	QueuePartitionKey  string
}

// Validate checks that the input can be written without re-encoding an opaque
// value. Writes accept JSON only so a value Relay cannot decode is rejected
// rather than reinterpreted.
func (i EnqueueWorkflowInput) Validate() error {
	if i.WorkflowName == "" {
		return fmt.Errorf("workflow name is required")
	}
	if i.QueueName == "" {
		return fmt.Errorf("queue name is required")
	}
	return validateJSONPayload(i.Payload)
}

// Validate checks that the input can be written without re-encoding an opaque
// value.
func (i SendWorkflowMessageInput) Validate() error {
	if i.DestinationID == "" {
		return fmt.Errorf("destination workflow ID is required")
	}
	return validateJSONPayload(i.Payload)
}

// Validate checks that an attribute update names a workflow, that a merge
// carries an object to merge, and that the attributes are JSON-serializable.
// The SDK marshals the map itself, so an unserializable value is refused here
// rather than surfacing as a late data-plane error.
func (i SetWorkflowAttributesInput) Validate() error {
	if strings.TrimSpace(i.WorkflowID) == "" {
		return fmt.Errorf("workflow ID is required")
	}
	if i.Merge && i.Attributes == nil {
		return fmt.Errorf("attributes are required when merge is true")
	}
	if _, err := json.Marshal(i.Attributes); err != nil {
		return fmt.Errorf("attributes must be JSON-serializable: %w", err)
	}
	return nil
}

// Validate checks that a bulk rewind has one unique, non-blank workflow ID and
// a non-negative start step for each entry.
func (i RewindWorkflowsInput) Validate() error {
	if len(i.WorkflowIDs) == 0 {
		return fmt.Errorf("workflow IDs are required")
	}
	if len(i.StartSteps) != len(i.WorkflowIDs) {
		return fmt.Errorf("start steps must be provided for every workflow")
	}
	seen := make(map[string]struct{}, len(i.WorkflowIDs))
	for idx, id := range i.WorkflowIDs {
		if strings.TrimSpace(id) == "" {
			return fmt.Errorf("workflow ID at position %d is blank", idx)
		}
		if _, dup := seen[id]; dup {
			return fmt.Errorf("duplicate workflow ID %q", id)
		}
		seen[id] = struct{}{}
		if i.StartSteps[idx] < 0 {
			return fmt.Errorf("start step must be non-negative for workflow %s", id)
		}
	}
	return nil
}

func validateJSONPayload(payload json.RawMessage) error {
	if len(payload) == 0 {
		return fmt.Errorf("payload is required")
	}
	if !json.Valid(payload) {
		return fmt.Errorf("payload must be valid JSON")
	}
	return nil
}

// NonDatabaseReason explains why an operation has no database path. It returns
// an empty string when the data plane handles the operation. The reasons are
// user-visible so a Direct-only deployment can tell which operations need a
// live executor and which one Direct mode refuses outright.
//
// The Go SDK exposes keyed event and stream reads, not listings, and it has no
// export or import operation. Relay does not read the system tables directly,
// so these operations stay off the database path until the MIT client publishes
// a suitable operation.
func NonDatabaseReason(msgType protocol.MessageType) string {
	switch msgType {
	case protocol.MessageTypeGetWorkflowEvents:
		return "workflow event listing requires a live executor: the MIT Go client reads events by key and has no event listing operation"
	case protocol.MessageTypeGetWorkflowNotifications:
		return "workflow notification listing requires a live executor: the MIT Go client has no notification listing operation"
	case protocol.MessageTypeGetWorkflowStreams:
		return "workflow stream listing requires a live executor: the MIT Go client reads streams by key and has no stream listing operation"
	case protocol.MessageTypeExportWorkflow:
		return "workflow export requires a live executor: the serialized workflow format belongs to the executor and the MIT Go client has no export operation"
	case protocol.MessageTypeImportWorkflow:
		return "workflow import requires a live executor: the MIT Go client has no import operation"
	default:
		return ""
	}
}

// Client represents the data-plane interface to an application's system database.
type Client interface {
	Dispatch(ctx context.Context, msg protocol.Message) (protocol.Message, error)
	GetEvent(ctx context.Context, workflowID, key string) (WorkflowEvent, error)
	Enqueue(ctx context.Context, input EnqueueWorkflowInput) (EnqueueWorkflowResult, error)
	Send(ctx context.Context, input SendWorkflowMessageInput) error
	SetWorkflowAttributes(ctx context.Context, input SetWorkflowAttributesInput) error
	RewindWorkflows(ctx context.Context, input RewindWorkflowsInput) error
	Recover(ctx context.Context, executorIDs []string, appVersion string) ([]string, error)
	HasPendingWorkflows(ctx context.Context, executorID, appVersion string) (bool, error)
	Close() error
}

// Manager manages per-application data-plane client pools and routing.
type Manager interface {
	RegisterApp(config AppConfig) error
	UnregisterApp(appID pgtype.UUID)
	HasDataPlane(appID pgtype.UUID) bool
	GetMode(appID pgtype.UUID) (Mode, bool)
	GetIntegration(appID pgtype.UUID) (Integration, bool)
	Dispatch(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error)
	GetEvent(ctx context.Context, appID pgtype.UUID, workflowID, key string) (WorkflowEvent, error)
	Enqueue(ctx context.Context, appID pgtype.UUID, input EnqueueWorkflowInput) (EnqueueWorkflowResult, error)
	Send(ctx context.Context, appID pgtype.UUID, input SendWorkflowMessageInput) error
	SetWorkflowAttributes(ctx context.Context, appID pgtype.UUID, input SetWorkflowAttributesInput) error
	RewindWorkflows(ctx context.Context, appID pgtype.UUID, input RewindWorkflowsInput) error
	Recover(ctx context.Context, appID pgtype.UUID, executorIDs []string, appVersion string) ([]string, error)
	HasPendingWorkflows(ctx context.Context, appID pgtype.UUID, executorID, appVersion string) (bool, error)
	Close() error
}
