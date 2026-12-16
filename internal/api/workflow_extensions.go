package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/abn/relay/internal/api/gen"
	"github.com/abn/relay/internal/dataplane"
	"github.com/abn/relay/internal/problem"
)

// Relay extension routes for workflow writes. These operations are not part of
// the vendored Conductor OpenAPI contract; their request and response shapes
// are documented in docs/usage/direct.md as Relay extensions.

const extensionBodyLimit = 1 << 20

type enqueueWorkflowRequest struct {
	WorkflowName       string          `json:"workflowName"`
	QueueName          string          `json:"queueName"`
	Payload            json.RawMessage `json:"payload"`
	WorkflowID         *string         `json:"workflowId,omitempty"`
	ApplicationVersion *string         `json:"appVersion,omitempty"`
	QueuePartitionKey  *string         `json:"queuePartitionKey,omitempty"`
}

type enqueueWorkflowResponse struct {
	WorkflowID string `json:"workflowId"`
}

type sendWorkflowMessageRequest struct {
	Topic          string          `json:"topic,omitempty"`
	Payload        json.RawMessage `json:"payload"`
	IdempotencyKey *string         `json:"idempotencyKey,omitempty"`
}

type workflowEventResponse struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

type setWorkflowAttributesRequest struct {
	// Attributes stays raw so a missing field is distinguishable from an
	// explicit null: null clears, a missing field is rejected.
	Attributes json.RawMessage `json:"attributes"`
	Merge      *bool           `json:"merge,omitempty"`
}

type bulkRewindWorkflowsRequest struct {
	WorkflowIDs       []string `json:"workflowIds"`
	StartStep         *int32   `json:"startStep,omitempty"`
	AppVersion        *string  `json:"appVersion,omitempty"`
	QueueName         *string  `json:"queueName,omitempty"`
	QueuePartitionKey *string  `json:"queuePartitionKey,omitempty"`
}

// ServeEnqueueWorkflow handles POST .../workflows/enqueue.
func (s *Server) ServeEnqueueWorkflow(w http.ResponseWriter, r *http.Request) {
	var body enqueueWorkflowRequest
	if err := decodeExtensionBody(w, r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "Bad Request", err.Error())
		return
	}

	input := dataplane.EnqueueWorkflowInput{
		WorkflowName:       body.WorkflowName,
		QueueName:          body.QueueName,
		Payload:            body.Payload,
		WorkflowID:         body.WorkflowID,
		ApplicationVersion: body.ApplicationVersion,
		QueuePartitionKey:  body.QueuePartitionKey,
	}
	if err := input.Validate(); err != nil {
		writeProblem(w, http.StatusBadRequest, "Bad Request", err.Error())
		return
	}

	router, ok := s.router.(interface {
		EnqueueWorkflow(ctx context.Context, orgName, appName string, input dataplane.EnqueueWorkflowInput) (dataplane.EnqueueWorkflowResult, error)
	})
	if !ok {
		writeProblem(w, http.StatusNotImplemented, "Not Implemented", "enqueue is not supported by this server")
		return
	}

	orgName := normalizeOrg(r.PathValue("orgName"))
	appName := r.PathValue("appName")
	res, err := router.EnqueueWorkflow(r.Context(), orgName, appName, input)
	if err != nil {
		writeRouterProblem(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Location", fmt.Sprintf("/v2/orgs/%s/apps/%s/workflows/%s", orgName, appName, res.WorkflowID))
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(enqueueWorkflowResponse{WorkflowID: res.WorkflowID})
}

// ServeGetWorkflowEvent handles GET .../workflows/{workflowId}/event?key=.
func (s *Server) ServeGetWorkflowEvent(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	if strings.TrimSpace(key) == "" {
		writeProblem(w, http.StatusBadRequest, "Bad Request", "event key is required")
		return
	}

	router, ok := s.router.(interface {
		GetWorkflowEvent(ctx context.Context, orgName, appName, workflowID, key string) (dataplane.WorkflowEvent, error)
	})
	if !ok {
		writeProblem(w, http.StatusNotImplemented, "Not Implemented", "event lookup is not supported by this server")
		return
	}

	orgName := normalizeOrg(r.PathValue("orgName"))
	appName := r.PathValue("appName")
	event, err := router.GetWorkflowEvent(r.Context(), orgName, appName, r.PathValue("workflowId"), key)
	if err != nil {
		writeRouterProblem(w, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(workflowEventResponse{Key: event.Key, Value: event.Value})
}

// ServeSendWorkflowMessage handles POST .../workflows/{workflowId}/send.
func (s *Server) ServeSendWorkflowMessage(w http.ResponseWriter, r *http.Request) {
	var body sendWorkflowMessageRequest
	if err := decodeExtensionBody(w, r, &body); err != nil {
		writeProblem(w, http.StatusBadRequest, "Bad Request", err.Error())
		return
	}

	input := dataplane.SendWorkflowMessageInput{
		DestinationID:  r.PathValue("workflowId"),
		Topic:          body.Topic,
		Payload:        body.Payload,
		IdempotencyKey: body.IdempotencyKey,
	}
	if err := input.Validate(); err != nil {
		writeProblem(w, http.StatusBadRequest, "Bad Request", err.Error())
		return
	}

	router, ok := s.router.(interface {
		SendWorkflowMessage(ctx context.Context, orgName, appName string, input dataplane.SendWorkflowMessageInput) error
	})
	if !ok {
		writeProblem(w, http.StatusNotImplemented, "Not Implemented", "send is not supported by this server")
		return
	}

	orgName := normalizeOrg(r.PathValue("orgName"))
	appName := r.PathValue("appName")
	if err := router.SendWorkflowMessage(r.Context(), orgName, appName, input); err != nil {
		writeRouterProblem(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// ServeSetWorkflowAttributes handles PUT .../workflows/{workflowId}/attributes.
// The attributes replace the stored object by default, a null or empty object
// clears it, and merge shallow-merges the top-level keys instead.
func (s *Server) ServeSetWorkflowAttributes(w http.ResponseWriter, r *http.Request) {
	orgName := normalizeOrg(r.PathValue("orgName"))
	appName := r.PathValue("appName")
	workflowID := r.PathValue("workflowId")

	var body setWorkflowAttributesRequest
	if err := decodeExtensionBody(w, r, &body); err != nil {
		s.auditOperation(r.Context(), orgName, appName, auditOpWorkflowAttributes, auditStatusFailure, string(gen.AuditTargetTypeWorkflow), workflowID, nil)
		writeProblem(w, http.StatusBadRequest, "Bad Request", err.Error())
		return
	}

	merge := body.Merge != nil && *body.Merge
	attributes, err := decodeWorkflowAttributes(body.Attributes)
	if err != nil {
		s.auditOperation(r.Context(), orgName, appName, auditOpWorkflowAttributes, auditStatusFailure, string(gen.AuditTargetTypeWorkflow), workflowID, nil)
		writeProblem(w, http.StatusBadRequest, "Bad Request", err.Error())
		return
	}
	if merge && attributes == nil {
		s.auditOperation(r.Context(), orgName, appName, auditOpWorkflowAttributes, auditStatusFailure, string(gen.AuditTargetTypeWorkflow), workflowID, nil)
		writeProblem(w, http.StatusBadRequest, "Bad Request", "attributes are required when merge is true")
		return
	}
	input := dataplane.SetWorkflowAttributesInput{
		WorkflowID: workflowID,
		Attributes: attributes,
		Merge:      merge,
	}
	if err := input.Validate(); err != nil {
		s.auditOperation(r.Context(), orgName, appName, auditOpWorkflowAttributes, auditStatusFailure, string(gen.AuditTargetTypeWorkflow), workflowID, nil)
		writeProblem(w, http.StatusBadRequest, "Bad Request", err.Error())
		return
	}

	router, ok := s.router.(interface {
		SetWorkflowAttributes(ctx context.Context, orgName, appName string, input dataplane.SetWorkflowAttributesInput) error
	})
	if !ok {
		s.auditOperation(r.Context(), orgName, appName, auditOpWorkflowAttributes, auditStatusFailure, string(gen.AuditTargetTypeWorkflow), workflowID, nil)
		writeProblem(w, http.StatusNotImplemented, "Not Implemented", "workflow attributes are not supported by this server")
		return
	}

	if err := router.SetWorkflowAttributes(r.Context(), orgName, appName, input); err != nil {
		auditCtx, cancel := extensionAuditContext(r.Context())
		s.auditOperation(auditCtx, orgName, appName, auditOpWorkflowAttributes, auditStatusFailure, string(gen.AuditTargetTypeWorkflow), input.WorkflowID, nil)
		cancel()
		writeRouterProblem(w, err)
		return
	}

	auditCtx, cancel := extensionAuditContext(r.Context())
	s.auditOperation(auditCtx, orgName, appName, auditOpWorkflowAttributes, auditStatusSuccess, string(gen.AuditTargetTypeWorkflow), input.WorkflowID, nil)
	cancel()
	w.WriteHeader(http.StatusNoContent)
}

// ServeBulkRewindWorkflows handles POST .../workflows/bulk-rewind. The batch is
// all or nothing, and startStep defaults to 0 for every workflow.
func (s *Server) ServeBulkRewindWorkflows(w http.ResponseWriter, r *http.Request) {
	orgName := normalizeOrg(r.PathValue("orgName"))
	appName := r.PathValue("appName")

	var body bulkRewindWorkflowsRequest
	if err := decodeExtensionBody(w, r, &body); err != nil {
		// The body did not decode, so no workflow IDs are available yet.
		s.auditOperation(r.Context(), orgName, appName, auditOpWorkflowBulkRewind, auditStatusFailure, "", "", nil)
		writeProblem(w, http.StatusBadRequest, "Bad Request", err.Error())
		return
	}

	startStep := int32(0)
	if body.StartStep != nil {
		startStep = *body.StartStep
	}
	startSteps := make([]int, len(body.WorkflowIDs))
	for i := range startSteps {
		startSteps[i] = int(startStep)
	}
	input := dataplane.RewindWorkflowsInput{
		WorkflowIDs:        body.WorkflowIDs,
		StartSteps:         startSteps,
		ApplicationVersion: stringOrEmpty(body.AppVersion),
		QueueName:          stringOrEmpty(body.QueueName),
		QueuePartitionKey:  stringOrEmpty(body.QueuePartitionKey),
	}
	if err := input.Validate(); err != nil {
		s.auditOperation(r.Context(), orgName, appName, auditOpWorkflowBulkRewind, auditStatusFailure, "", "", map[string]any{"workflow_ids": body.WorkflowIDs})
		writeProblem(w, http.StatusBadRequest, "Bad Request", err.Error())
		return
	}

	router, ok := s.router.(interface {
		RewindWorkflows(ctx context.Context, orgName, appName string, input dataplane.RewindWorkflowsInput) error
	})
	if !ok {
		s.auditOperation(r.Context(), orgName, appName, auditOpWorkflowBulkRewind, auditStatusFailure, "", "", map[string]any{"workflow_ids": input.WorkflowIDs})
		writeProblem(w, http.StatusNotImplemented, "Not Implemented", "bulk rewind is not supported by this server")
		return
	}

	if err := router.RewindWorkflows(r.Context(), orgName, appName, input); err != nil {
		auditCtx, cancel := extensionAuditContext(r.Context())
		s.auditOperation(auditCtx, orgName, appName, auditOpWorkflowBulkRewind, auditStatusFailure, "", "", map[string]any{"workflow_ids": input.WorkflowIDs})
		cancel()
		writeRouterProblem(w, err)
		return
	}

	auditCtx, cancel := extensionAuditContext(r.Context())
	s.auditOperation(auditCtx, orgName, appName, auditOpWorkflowBulkRewind, auditStatusSuccess, "", "", map[string]any{"workflow_ids": input.WorkflowIDs})
	cancel()
	w.WriteHeader(http.StatusNoContent)
}

func stringOrEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// decodeWorkflowAttributes distinguishes a missing field from an explicit
// null. Null and an empty object both clear the stored attributes; any other
// value must be an object. Numbers are kept as json.Number so large integers
// round-trip exactly when the SDK marshals the map back to JSON.
func decodeWorkflowAttributes(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("attributes is required")
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var attributes map[string]any
	if err := dec.Decode(&attributes); err != nil {
		return nil, fmt.Errorf("attributes must be a JSON object or null")
	}
	return attributes, nil
}

// extensionAuditTimeout bounds a detached audit write. Post-mutation audit
// entries do not use the request context: an uncancellable bulk rewind can
// commit after the client disconnects, and the entry must still be recorded.
const extensionAuditTimeout = 5 * time.Second

func extensionAuditContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), extensionAuditTimeout)
}

func decodeExtensionBody(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return fmt.Errorf("request body is required")
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, extensionBodyLimit))
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		if err == io.EOF {
			return fmt.Errorf("request body is required")
		}
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("request body must contain a single JSON object")
	}
	// A JSON null decodes into a struct without error and would leave every
	// field at its zero value, which for a nullable attributes object would
	// silently clear the stored value. Extension bodies are objects only.
	root := bytes.TrimSpace(raw)
	if len(root) == 0 || root[0] != '{' {
		return fmt.Errorf("request body must be a JSON object")
	}
	body := json.NewDecoder(bytes.NewReader(root))
	body.UseNumber()
	body.DisallowUnknownFields()
	return body.Decode(dst)
}

func writeProblem(w http.ResponseWriter, status int, title, detail string) {
	problem.Write(w, &problem.Problem{
		Type:   "about:blank",
		Title:  title,
		Status: status,
		Detail: detail,
	})
}

func writeRouterProblem(w http.ResponseWriter, err error) {
	status, model := RouterErrorToModel(err)
	title := "Error"
	if model.Title != nil {
		title = *model.Title
	}
	detail := ""
	if model.Detail != nil {
		detail = *model.Detail
	}
	writeProblem(w, status, title, detail)
}
