package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/abn/relay/internal/dataplane"
	"github.com/abn/relay/internal/protocol"
	"github.com/abn/relay/internal/router"
	storegen "github.com/abn/relay/internal/store/gen"
)

type extensionMockRouter struct {
	enqueue  func(ctx context.Context, orgName, appName string, input dataplane.EnqueueWorkflowInput) (dataplane.EnqueueWorkflowResult, error)
	send     func(ctx context.Context, orgName, appName string, input dataplane.SendWorkflowMessageInput) error
	getEvent func(ctx context.Context, orgName, appName, workflowID, key string) (dataplane.WorkflowEvent, error)
	setAttr  func(ctx context.Context, orgName, appName string, input dataplane.SetWorkflowAttributesInput) error
	rewind   func(ctx context.Context, orgName, appName string, input dataplane.RewindWorkflowsInput) error
}

func (m *extensionMockRouter) Dispatch(context.Context, string, string, protocol.Message) (protocol.Message, error) {
	return nil, nil
}

func (m *extensionMockRouter) GetWorkflowEvent(ctx context.Context, orgName, appName, workflowID, key string) (dataplane.WorkflowEvent, error) {
	if m.getEvent != nil {
		return m.getEvent(ctx, orgName, appName, workflowID, key)
	}
	return dataplane.WorkflowEvent{Key: key}, nil
}

func (m *extensionMockRouter) EnqueueWorkflow(ctx context.Context, orgName, appName string, input dataplane.EnqueueWorkflowInput) (dataplane.EnqueueWorkflowResult, error) {
	if m.enqueue != nil {
		return m.enqueue(ctx, orgName, appName, input)
	}
	return dataplane.EnqueueWorkflowResult{}, nil
}

func (m *extensionMockRouter) SendWorkflowMessage(ctx context.Context, orgName, appName string, input dataplane.SendWorkflowMessageInput) error {
	if m.send != nil {
		return m.send(ctx, orgName, appName, input)
	}
	return nil
}

func (m *extensionMockRouter) SetWorkflowAttributes(ctx context.Context, orgName, appName string, input dataplane.SetWorkflowAttributesInput) error {
	if m.setAttr != nil {
		return m.setAttr(ctx, orgName, appName, input)
	}
	return nil
}

func (m *extensionMockRouter) RewindWorkflows(ctx context.Context, orgName, appName string, input dataplane.RewindWorkflowsInput) error {
	if m.rewind != nil {
		return m.rewind(ctx, orgName, appName, input)
	}
	return nil
}

// stubStore is enough for NewHandler in no-auth mode; the extension handlers
// do not touch the store.
type stubStore struct{}

func (stubStore) Ping(context.Context) error { return nil }

func newExtensionHandler(m *extensionMockRouter) http.Handler {
	srv := NewServer(m, nil, nil)
	return NewHandler(stubStore{}, srv)
}

func TestEnqueueWorkflowExtension(t *testing.T) {
	var gotOrg, gotApp string
	var gotInput dataplane.EnqueueWorkflowInput
	m := &extensionMockRouter{
		enqueue: func(ctx context.Context, orgName, appName string, input dataplane.EnqueueWorkflowInput) (dataplane.EnqueueWorkflowResult, error) {
			gotOrg, gotApp, gotInput = orgName, appName, input
			return dataplane.EnqueueWorkflowResult{WorkflowID: "wf-new"}, nil
		},
	}
	handler := newExtensionHandler(m)

	body := `{"workflowName":"orders","queueName":"orders-q","payload":{"order":42}}`
	req := httptest.NewRequest(http.MethodPost, "/v2/orgs/acme/apps/shop/workflows/enqueue", strings.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	if gotOrg != "acme" || gotApp != "shop" {
		t.Fatalf("expected org acme app shop, got org=%q app=%q", gotOrg, gotApp)
	}
	if gotInput.WorkflowName != "orders" || gotInput.QueueName != "orders-q" {
		t.Fatalf("unexpected input: %+v", gotInput)
	}
	if string(gotInput.Payload) != `{"order":42}` {
		t.Fatalf("payload changed: %s", gotInput.Payload)
	}
	if loc := rec.Header().Get("Location"); loc != "/v2/orgs/acme/apps/shop/workflows/wf-new" {
		t.Fatalf("unexpected Location: %q", loc)
	}
	var out enqueueWorkflowResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if out.WorkflowID != "wf-new" {
		t.Fatalf("expected wf-new, got %q", out.WorkflowID)
	}
}

func TestSendWorkflowMessageExtension(t *testing.T) {
	var gotInput dataplane.SendWorkflowMessageInput
	m := &extensionMockRouter{
		send: func(ctx context.Context, orgName, appName string, input dataplane.SendWorkflowMessageInput) error {
			gotInput = input
			return nil
		},
	}
	handler := newExtensionHandler(m)

	body := `{"topic":"orders","payload":["ready",true]}`
	req := httptest.NewRequest(http.MethodPost, "/v2/orgs/acme/apps/shop/workflows/wf-1/send", strings.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
	if gotInput.DestinationID != "wf-1" || gotInput.Topic != "orders" {
		t.Fatalf("unexpected input: %+v", gotInput)
	}
	if string(gotInput.Payload) != `["ready",true]` {
		t.Fatalf("payload changed: %s", gotInput.Payload)
	}
}

func TestWorkflowExtensionsErrors(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		body       string
		mock       *extensionMockRouter
		wantStatus int
		wantTitle  string
	}{
		{
			name: "enqueue read-only",
			path: "/v2/orgs/acme/apps/shop/workflows/enqueue",
			body: `{"workflowName":"orders","queueName":"orders-q","payload":{}}`,
			mock: &extensionMockRouter{
				enqueue: func(context.Context, string, string, dataplane.EnqueueWorkflowInput) (dataplane.EnqueueWorkflowResult, error) {
					return dataplane.EnqueueWorkflowResult{}, router.ErrReadOnlyMode
				},
			},
			wantStatus: http.StatusForbidden,
			wantTitle:  "Forbidden",
		},
		{
			name: "send missing data plane",
			path: "/v2/orgs/acme/apps/shop/workflows/wf-1/send",
			body: `{"payload":"hello"}`,
			mock: &extensionMockRouter{
				send: func(context.Context, string, string, dataplane.SendWorkflowMessageInput) error {
					return router.ErrOperationUnsupported
				},
			},
			wantStatus: http.StatusNotImplemented,
			wantTitle:  "Not Implemented",
		},
		{
			name:       "enqueue missing payload",
			path:       "/v2/orgs/acme/apps/shop/workflows/enqueue",
			body:       `{"workflowName":"orders","queueName":"orders-q"}`,
			mock:       &extensionMockRouter{},
			wantStatus: http.StatusBadRequest,
			wantTitle:  "Bad Request",
		},
		{
			name:       "send invalid JSON",
			path:       "/v2/orgs/acme/apps/shop/workflows/wf-1/send",
			body:       `{"payload":not-json}`,
			mock:       &extensionMockRouter{},
			wantStatus: http.StatusBadRequest,
			wantTitle:  "Bad Request",
		},
		{
			name:       "unknown field",
			path:       "/v2/orgs/acme/apps/shop/workflows/enqueue",
			body:       `{"workflowName":"orders","queueName":"orders-q","payload":{},"extra":1}`,
			mock:       &extensionMockRouter{},
			wantStatus: http.StatusBadRequest,
			wantTitle:  "Bad Request",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			handler := newExtensionHandler(tc.mock)
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("expected %d, got %d: %s", tc.wantStatus, rec.Code, rec.Body.String())
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
				t.Fatalf("expected problem+json, got %q", ct)
			}
			var prob struct {
				Title  string `json:"title"`
				Status int    `json:"status"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &prob); err != nil {
				t.Fatalf("decode problem: %v", err)
			}
			if prob.Status != tc.wantStatus || prob.Title != tc.wantTitle {
				t.Fatalf("unexpected problem: %+v", prob)
			}
		})
	}
}

func TestGetWorkflowEventExtension(t *testing.T) {
	var gotOrg, gotApp, gotWorkflow, gotKey string
	m := &extensionMockRouter{
		getEvent: func(ctx context.Context, orgName, appName, workflowID, key string) (dataplane.WorkflowEvent, error) {
			gotOrg, gotApp, gotWorkflow, gotKey = orgName, appName, workflowID, key
			return dataplane.WorkflowEvent{Key: key, Value: map[string]any{"status": "ready"}}, nil
		},
	}
	handler := newExtensionHandler(m)

	req := httptest.NewRequest(http.MethodGet, "/v2/orgs/acme/apps/shop/workflows/wf-1/event?key=order%20status", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("expected application/json, got %q", ct)
	}
	if gotOrg != "acme" || gotApp != "shop" || gotWorkflow != "wf-1" || gotKey != "order status" {
		t.Fatalf("unexpected arguments: org=%q app=%q workflow=%q key=%q", gotOrg, gotApp, gotWorkflow, gotKey)
	}
	var out workflowEventResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if out.Key != "order status" {
		t.Fatalf("expected key %q, got %q", "order status", out.Key)
	}
	value, ok := out.Value.(map[string]any)
	if !ok || value["status"] != "ready" {
		t.Fatalf("unexpected value: %#v", out.Value)
	}
}

func TestGetWorkflowEventExtensionErrors(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		mock       *extensionMockRouter
		wantStatus int
		wantTitle  string
		wantDetail string
	}{
		{
			name:       "missing key",
			path:       "/v2/orgs/acme/apps/shop/workflows/wf-1/event",
			mock:       &extensionMockRouter{},
			wantStatus: http.StatusBadRequest,
			wantTitle:  "Bad Request",
			wantDetail: "event key is required",
		},
		{
			name: "event not found",
			path: "/v2/orgs/acme/apps/shop/workflows/wf-1/event?key=status",
			mock: &extensionMockRouter{
				getEvent: func(context.Context, string, string, string, string) (dataplane.WorkflowEvent, error) {
					return dataplane.WorkflowEvent{}, fmt.Errorf("%w: event %q not found for workflow wf-1", router.ErrEventNotFound, "status")
				},
			},
			wantStatus: http.StatusNotFound,
			wantTitle:  "Not Found",
			wantDetail: `event "status" not found`,
		},
		{
			name: "unsupported mode",
			path: "/v2/orgs/acme/apps/shop/workflows/wf-1/event?key=status",
			mock: &extensionMockRouter{
				getEvent: func(context.Context, string, string, string, string) (dataplane.WorkflowEvent, error) {
					return dataplane.WorkflowEvent{}, router.ErrOperationUnsupported
				},
			},
			wantStatus: http.StatusNotImplemented,
			wantTitle:  "Not Implemented",
		},
		{
			name: "read-only error",
			path: "/v2/orgs/acme/apps/shop/workflows/wf-1/event?key=status",
			mock: &extensionMockRouter{
				getEvent: func(context.Context, string, string, string, string) (dataplane.WorkflowEvent, error) {
					return dataplane.WorkflowEvent{}, router.ErrReadOnlyMode
				},
			},
			wantStatus: http.StatusForbidden,
			wantTitle:  "Forbidden",
		},
		{
			name: "data-plane unavailable",
			path: "/v2/orgs/acme/apps/shop/workflows/wf-1/event?key=status",
			mock: &extensionMockRouter{
				getEvent: func(context.Context, string, string, string, string) (dataplane.WorkflowEvent, error) {
					return dataplane.WorkflowEvent{}, router.ErrDataPlaneUnavailable
				},
			},
			wantStatus: http.StatusServiceUnavailable,
			wantTitle:  "Service Unavailable",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			handler := newExtensionHandler(tc.mock)
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("expected %d, got %d: %s", tc.wantStatus, rec.Code, rec.Body.String())
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
				t.Fatalf("expected problem+json, got %q", ct)
			}
			var prob struct {
				Title  string `json:"title"`
				Status int    `json:"status"`
				Detail string `json:"detail"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &prob); err != nil {
				t.Fatalf("decode problem: %v", err)
			}
			if prob.Status != tc.wantStatus || prob.Title != tc.wantTitle {
				t.Fatalf("unexpected problem: %+v", prob)
			}
			if tc.wantDetail != "" && !strings.Contains(prob.Detail, tc.wantDetail) {
				t.Fatalf("expected detail to contain %q, got %q", tc.wantDetail, prob.Detail)
			}
		})
	}
}

func TestWorkflowExtensionsRejectEmptyBody(t *testing.T) {
	handler := newExtensionHandler(&extensionMockRouter{})
	req := httptest.NewRequest(http.MethodPost, "/v2/orgs/acme/apps/shop/workflows/enqueue", strings.NewReader(""))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "request body is required") {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
}

func TestSetWorkflowAttributesExtension(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		wantAttrs map[string]any
		wantMerge bool
	}{
		{
			name:      "replace",
			body:      `{"attributes":{"team":"payments","tier":2}}`,
			wantAttrs: map[string]any{"team": "payments", "tier": json.Number("2")},
		},
		{
			name:      "merge",
			body:      `{"attributes":{"tier":3},"merge":true}`,
			wantAttrs: map[string]any{"tier": json.Number("3")},
			wantMerge: true,
		},
		{
			name:      "merge with null value",
			body:      `{"attributes":{"team":null,"tier":4},"merge":true}`,
			wantAttrs: map[string]any{"team": nil, "tier": json.Number("4")},
			wantMerge: true,
		},
		{
			name: "nested values and large integer",
			body: `{"attributes":{"order":{"id":9007199254740993,"note":null},"tags":["a",2]}}`,
			wantAttrs: map[string]any{
				"order": map[string]any{"id": json.Number("9007199254740993"), "note": nil},
				"tags":  []any{"a", json.Number("2")},
			},
		},
		{
			name: "clear with null",
		},
		{
			name:      "clear with empty object",
			body:      `{"attributes":{}}`,
			wantAttrs: map[string]any{},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			var got dataplane.SetWorkflowAttributesInput
			m := &extensionMockRouter{
				setAttr: func(ctx context.Context, orgName, appName string, input dataplane.SetWorkflowAttributesInput) error {
					if orgName != "acme" || appName != "shop" {
						t.Fatalf("unexpected scope: org=%q app=%q", orgName, appName)
					}
					called = true
					got = input
					return nil
				},
			}
			handler := newExtensionHandler(m)
			body := tc.body
			if body == "" {
				body = `{"attributes":null}`
			}
			req := httptest.NewRequest(http.MethodPut, "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes", strings.NewReader(body))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusNoContent {
				t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
			}
			if !called {
				t.Fatal("expected the router to be called")
			}
			if got.WorkflowID != "wf-1" {
				t.Fatalf("expected workflow wf-1, got %q", got.WorkflowID)
			}
			if got.Merge != tc.wantMerge {
				t.Fatalf("expected merge %v, got %v", tc.wantMerge, got.Merge)
			}
			if !reflect.DeepEqual(tc.wantAttrs, got.Attributes) {
				t.Fatalf("expected attributes %#v, got %#v", tc.wantAttrs, got.Attributes)
			}
			if tc.name == "nested values and large integer" {
				encoded, err := json.Marshal(got.Attributes)
				if err != nil {
					t.Fatalf("marshal attributes: %v", err)
				}
				if !strings.Contains(string(encoded), "9007199254740993") {
					t.Fatalf("large integer lost precision: %s", encoded)
				}
			}
		})
	}
}

// TestSetWorkflowAttributesRejectsMissingField proves a body without the
// attributes member is refused before the router, so it cannot clear stored
// attributes by omission.
func TestSetWorkflowAttributesRejectsMissingField(t *testing.T) {
	for _, body := range []string{`{}`, `{"merge":false}`, `{"merge":true}`} {
		t.Run(body, func(t *testing.T) {
			called := false
			m := &extensionMockRouter{
				setAttr: func(context.Context, string, string, dataplane.SetWorkflowAttributesInput) error {
					called = true
					return nil
				},
			}
			handler := newExtensionHandler(m)
			req := httptest.NewRequest(http.MethodPut, "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes", strings.NewReader(body))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}
			if called {
				t.Fatal("a body without attributes must not reach the router")
			}
		})
	}
}

func TestBulkRewindWorkflowsExtension(t *testing.T) {
	var got dataplane.RewindWorkflowsInput
	m := &extensionMockRouter{
		rewind: func(ctx context.Context, orgName, appName string, input dataplane.RewindWorkflowsInput) error {
			if orgName != "acme" || appName != "shop" {
				t.Fatalf("unexpected scope: org=%q app=%q", orgName, appName)
			}
			got = input
			return nil
		},
	}
	handler := newExtensionHandler(m)

	body := `{"workflowIds":["wf-1","wf-2"],"startStep":4,"appVersion":"v2","queueName":"orders-q","queuePartitionKey":"tenant-a"}`
	req := httptest.NewRequest(http.MethodPost, "/v2/orgs/acme/apps/shop/workflows/bulk-rewind", strings.NewReader(body))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(got.WorkflowIDs) != 2 || got.WorkflowIDs[0] != "wf-1" || got.WorkflowIDs[1] != "wf-2" {
		t.Fatalf("unexpected workflow IDs: %v", got.WorkflowIDs)
	}
	if len(got.StartSteps) != 2 || got.StartSteps[0] != 4 || got.StartSteps[1] != 4 {
		t.Fatalf("expected startStep 4 for every workflow, got %v", got.StartSteps)
	}
	if got.ApplicationVersion != "v2" || got.QueueName != "orders-q" || got.QueuePartitionKey != "tenant-a" {
		t.Fatalf("unexpected optional fields: %+v", got)
	}

	got = dataplane.RewindWorkflowsInput{}
	req = httptest.NewRequest(http.MethodPost, "/v2/orgs/acme/apps/shop/workflows/bulk-rewind", strings.NewReader(`{"workflowIds":["wf-1"]}`))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(got.StartSteps) != 1 || got.StartSteps[0] != 0 {
		t.Fatalf("expected default startStep 0, got %v", got.StartSteps)
	}
	if got.ApplicationVersion != "" || got.QueueName != "" || got.QueuePartitionKey != "" {
		t.Fatalf("expected empty optional fields, got %+v", got)
	}
}

func TestWorkflowExtensionValidationErrors(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{name: "attributes empty body", method: http.MethodPut, path: "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes", body: ""},
		{name: "attributes unknown field", method: http.MethodPut, path: "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes", body: `{"attributes":{},"extra":1}`},
		{name: "attributes not an object", method: http.MethodPut, path: "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes", body: `{"attributes":[1,2]}`},
		{name: "attributes scalar", method: http.MethodPut, path: "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes", body: `{"attributes":"team"}`},
		{name: "merge null attributes", method: http.MethodPut, path: "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes", body: `{"attributes":null,"merge":true}`},
		{name: "merge missing attributes", method: http.MethodPut, path: "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes", body: `{"merge":true}`},
		{name: "bulk rewind empty body", method: http.MethodPost, path: "/v2/orgs/acme/apps/shop/workflows/bulk-rewind", body: ""},
		{name: "bulk rewind unknown field", method: http.MethodPost, path: "/v2/orgs/acme/apps/shop/workflows/bulk-rewind", body: `{"workflowIds":["wf-1"],"extra":true}`},
		{name: "bulk rewind missing ids", method: http.MethodPost, path: "/v2/orgs/acme/apps/shop/workflows/bulk-rewind", body: `{}`},
		{name: "bulk rewind empty ids", method: http.MethodPost, path: "/v2/orgs/acme/apps/shop/workflows/bulk-rewind", body: `{"workflowIds":[]}`},
		{name: "bulk rewind duplicate ids", method: http.MethodPost, path: "/v2/orgs/acme/apps/shop/workflows/bulk-rewind", body: `{"workflowIds":["wf-1","wf-1"]}`},
		{name: "bulk rewind blank id", method: http.MethodPost, path: "/v2/orgs/acme/apps/shop/workflows/bulk-rewind", body: `{"workflowIds":["wf-1","  "]}`},
		{name: "bulk rewind negative start step", method: http.MethodPost, path: "/v2/orgs/acme/apps/shop/workflows/bulk-rewind", body: `{"workflowIds":["wf-1"],"startStep":-1}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			handler := newExtensionHandler(&extensionMockRouter{})
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
				t.Fatalf("expected problem+json, got %q", ct)
			}
		})
	}
}

func TestWorkflowExtensionRouterErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
	}{
		{name: "read-only", err: router.ErrReadOnlyMode, wantStatus: http.StatusForbidden},
		{name: "unsupported", err: router.ErrOperationUnsupported, wantStatus: http.StatusNotImplemented},
		{name: "schema", err: router.ErrUnsupportedSchema, wantStatus: http.StatusConflict},
		{name: "sharding", err: router.ErrUnsupportedSharding, wantStatus: http.StatusConflict},
		{name: "workflow not found", err: router.ErrWorkflowNotFound, wantStatus: http.StatusNotFound},
		{name: "workflow conflict", err: router.ErrWorkflowConflict, wantStatus: http.StatusConflict},
		{name: "unavailable", err: router.ErrDataPlaneUnavailable, wantStatus: http.StatusServiceUnavailable},
		{name: "timeout", err: router.ErrExecutorTimeout, wantStatus: http.StatusGatewayTimeout},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := &extensionMockRouter{
				setAttr: func(context.Context, string, string, dataplane.SetWorkflowAttributesInput) error {
					return tc.err
				},
				rewind: func(context.Context, string, string, dataplane.RewindWorkflowsInput) error {
					return tc.err
				},
			}
			handler := newExtensionHandler(m)

			req := httptest.NewRequest(http.MethodPut, "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes", strings.NewReader(`{"attributes":{}}`))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("attributes: expected %d, got %d: %s", tc.wantStatus, rec.Code, rec.Body.String())
			}

			req = httptest.NewRequest(http.MethodPost, "/v2/orgs/acme/apps/shop/workflows/bulk-rewind", strings.NewReader(`{"workflowIds":["wf-1"]}`))
			rec = httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("bulk rewind: expected %d, got %d: %s", tc.wantStatus, rec.Code, rec.Body.String())
			}
		})
	}
}

// auditCaptureStore records audit entries. Only the two methods the audit path
// calls are implemented; the embedded interface covers the rest.
type auditCaptureStore struct {
	StoreReader
	entries []storegen.CreateAuditLogParams
}

func (s *auditCaptureStore) GetOrganisationByName(ctx context.Context, name string) (storegen.Organisation, error) {
	if err := ctx.Err(); err != nil {
		return storegen.Organisation{}, err
	}
	return storegen.Organisation{ID: pgtype.UUID{Bytes: [16]byte{7}, Valid: true}, Name: name}, nil
}

func (s *auditCaptureStore) CreateAuditLog(ctx context.Context, arg storegen.CreateAuditLogParams) (storegen.AuditLog, error) {
	if err := ctx.Err(); err != nil {
		return storegen.AuditLog{}, err
	}
	s.entries = append(s.entries, arg)
	return storegen.AuditLog{}, nil
}

// dispatchOnlyRouter implements only the base Router interface, so the
// extension handlers' type assertions fail with 501.
type dispatchOnlyRouter struct{}

func (dispatchOnlyRouter) Dispatch(context.Context, string, string, protocol.Message) (protocol.Message, error) {
	return nil, nil
}

func TestWorkflowExtensionAudit(t *testing.T) {
	tests := []struct {
		name           string
		method         string
		path           string
		body           string
		routerErr      error
		wantAction     string
		wantStatus     string
		wantTargetType string
		wantTargetID   string
	}{
		{
			name:           "attributes success",
			method:         http.MethodPut,
			path:           "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes",
			body:           `{"attributes":{"team":"payments"}}`,
			wantAction:     "workflow.attributes",
			wantStatus:     "success",
			wantTargetType: "workflow",
			wantTargetID:   "wf-1",
		},
		{
			name:           "attributes failure",
			method:         http.MethodPut,
			path:           "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes",
			body:           `{"attributes":{"team":"payments"}}`,
			routerErr:      router.ErrReadOnlyMode,
			wantAction:     "workflow.attributes",
			wantStatus:     "failure",
			wantTargetType: "workflow",
			wantTargetID:   "wf-1",
		},
		{
			name:       "bulk rewind success",
			method:     http.MethodPost,
			path:       "/v2/orgs/acme/apps/shop/workflows/bulk-rewind",
			body:       `{"workflowIds":["wf-1","wf-2"]}`,
			wantAction: "workflow.bulk_rewind",
			wantStatus: "success",
		},
		{
			name:       "bulk rewind failure",
			method:     http.MethodPost,
			path:       "/v2/orgs/acme/apps/shop/workflows/bulk-rewind",
			body:       `{"workflowIds":["wf-1","wf-2"]}`,
			routerErr:  router.ErrDataPlaneUnavailable,
			wantAction: "workflow.bulk_rewind",
			wantStatus: "failure",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &auditCaptureStore{}
			m := &extensionMockRouter{
				setAttr: func(context.Context, string, string, dataplane.SetWorkflowAttributesInput) error {
					return tc.routerErr
				},
				rewind: func(context.Context, string, string, dataplane.RewindWorkflowsInput) error {
					return tc.routerErr
				},
			}
			srv := NewServer(m, store, nil)
			handler := NewHandler(stubStore{}, srv)
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if len(store.entries) != 1 {
				t.Fatalf("expected 1 audit entry, got %d", len(store.entries))
			}
			entry := store.entries[0]
			if entry.Action != tc.wantAction {
				t.Fatalf("action = %q, want %q", entry.Action, tc.wantAction)
			}
			var details map[string]any
			if err := json.Unmarshal(entry.Details, &details); err != nil {
				t.Fatalf("decode audit details: %v", err)
			}
			if details["status"] != tc.wantStatus {
				t.Fatalf("status = %v, want %q", details["status"], tc.wantStatus)
			}
			if tc.wantTargetType != "" {
				if details["target_type"] != tc.wantTargetType || details["target_id"] != tc.wantTargetID {
					t.Fatalf("unexpected target: %v %v", details["target_type"], details["target_id"])
				}
			}
			if tc.wantAction == "workflow.bulk_rewind" {
				ids, ok := details["workflow_ids"].([]any)
				if !ok || len(ids) != 2 {
					t.Fatalf("expected workflow_ids in audit details, got %v", details["workflow_ids"])
				}
			}
		})
	}
}

func TestWorkflowExtensionRejectsNonObjectRoot(t *testing.T) {
	called := false
	m := &extensionMockRouter{
		setAttr: func(context.Context, string, string, dataplane.SetWorkflowAttributesInput) error {
			called = true
			return nil
		},
		rewind: func(context.Context, string, string, dataplane.RewindWorkflowsInput) error {
			called = true
			return nil
		},
	}
	handler := newExtensionHandler(m)
	tests := []struct {
		method, path, body string
	}{
		{http.MethodPut, "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes", `null`},
		{http.MethodPut, "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes", `[{"attributes":{"team":"payments"}}]`},
		{http.MethodPut, "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes", `"attributes"`},
		{http.MethodPost, "/v2/orgs/acme/apps/shop/workflows/bulk-rewind", `null`},
		{http.MethodPost, "/v2/orgs/acme/apps/shop/workflows/bulk-rewind", `[]`},
	}
	for _, tc := range tests {
		t.Run(tc.method+" "+tc.body, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), "request body must be a JSON object") {
				t.Fatalf("unexpected problem detail: %s", rec.Body.String())
			}
		})
	}
	if called {
		t.Fatal("a non-object request body must not reach the router")
	}
}

func TestWorkflowExtensionInvalidRequestAudit(t *testing.T) {
	tests := []struct {
		name           string
		method         string
		path           string
		body           string
		wantAction     string
		wantTargetType string
		wantTargetID   string
		wantWorkflowID bool
	}{
		{
			name:           "attributes non-object root",
			method:         http.MethodPut,
			path:           "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes",
			body:           `null`,
			wantAction:     "workflow.attributes",
			wantTargetType: "workflow",
			wantTargetID:   "wf-1",
		},
		{
			name:           "attributes merge with null",
			method:         http.MethodPut,
			path:           "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes",
			body:           `{"attributes":null,"merge":true}`,
			wantAction:     "workflow.attributes",
			wantTargetType: "workflow",
			wantTargetID:   "wf-1",
		},
		{
			name:           "attributes missing field",
			method:         http.MethodPut,
			path:           "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes",
			body:           `{}`,
			wantAction:     "workflow.attributes",
			wantTargetType: "workflow",
			wantTargetID:   "wf-1",
		},
		{
			name:           "attributes empty body",
			method:         http.MethodPut,
			path:           "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes",
			body:           ``,
			wantAction:     "workflow.attributes",
			wantTargetType: "workflow",
			wantTargetID:   "wf-1",
		},
		{
			name:           "bulk rewind duplicate IDs",
			method:         http.MethodPost,
			path:           "/v2/orgs/acme/apps/shop/workflows/bulk-rewind",
			body:           `{"workflowIds":["wf-1","wf-1"]}`,
			wantAction:     "workflow.bulk_rewind",
			wantWorkflowID: true,
		},
		{
			name:       "bulk rewind malformed body",
			method:     http.MethodPost,
			path:       "/v2/orgs/acme/apps/shop/workflows/bulk-rewind",
			body:       `{`,
			wantAction: "workflow.bulk_rewind",
		},
		{
			name:       "bulk rewind empty body",
			method:     http.MethodPost,
			path:       "/v2/orgs/acme/apps/shop/workflows/bulk-rewind",
			body:       ``,
			wantAction: "workflow.bulk_rewind",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &auditCaptureStore{}
			calls := 0
			m := &extensionMockRouter{
				setAttr: func(context.Context, string, string, dataplane.SetWorkflowAttributesInput) error {
					calls++
					return nil
				},
				rewind: func(context.Context, string, string, dataplane.RewindWorkflowsInput) error {
					calls++
					return nil
				},
			}
			srv := NewServer(m, store, nil)
			handler := NewHandler(stubStore{}, srv)
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}
			if calls != 0 {
				t.Fatalf("invalid request reached the router %d times", calls)
			}
			if len(store.entries) != 1 {
				t.Fatalf("expected 1 audit entry, got %d", len(store.entries))
			}
			entry := store.entries[0]
			if entry.Action != tc.wantAction {
				t.Fatalf("action = %q, want %q", entry.Action, tc.wantAction)
			}
			var details map[string]any
			if err := json.Unmarshal(entry.Details, &details); err != nil {
				t.Fatalf("decode audit details: %v", err)
			}
			if details["status"] != "failure" {
				t.Fatalf("status = %v, want failure", details["status"])
			}
			if tc.wantTargetType != "" {
				if details["target_type"] != tc.wantTargetType || details["target_id"] != tc.wantTargetID {
					t.Fatalf("unexpected target: %v %v", details["target_type"], details["target_id"])
				}
			}
			if tc.wantWorkflowID {
				ids, ok := details["workflow_ids"].([]any)
				if !ok || len(ids) != 2 {
					t.Fatalf("expected workflow_ids in audit details, got %v", details["workflow_ids"])
				}
			}
		})
	}
}

func TestWorkflowExtensionUnsupportedRouterAudit(t *testing.T) {
	tests := []struct {
		name           string
		method         string
		path           string
		body           string
		wantAction     string
		wantTargetType string
		wantTargetID   string
	}{
		{
			name:           "attributes",
			method:         http.MethodPut,
			path:           "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes",
			body:           `{"attributes":{"team":"payments"}}`,
			wantAction:     "workflow.attributes",
			wantTargetType: "workflow",
			wantTargetID:   "wf-1",
		},
		{
			name:       "bulk rewind",
			method:     http.MethodPost,
			path:       "/v2/orgs/acme/apps/shop/workflows/bulk-rewind",
			body:       `{"workflowIds":["wf-1"]}`,
			wantAction: "workflow.bulk_rewind",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &auditCaptureStore{}
			srv := NewServer(dispatchOnlyRouter{}, store, nil)
			handler := NewHandler(stubStore{}, srv)
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusNotImplemented {
				t.Fatalf("expected 501, got %d: %s", rec.Code, rec.Body.String())
			}
			if len(store.entries) != 1 {
				t.Fatalf("expected 1 audit entry, got %d", len(store.entries))
			}
			entry := store.entries[0]
			if entry.Action != tc.wantAction {
				t.Fatalf("action = %q, want %q", entry.Action, tc.wantAction)
			}
			var details map[string]any
			if err := json.Unmarshal(entry.Details, &details); err != nil {
				t.Fatalf("decode audit details: %v", err)
			}
			if details["status"] != "failure" {
				t.Fatalf("status = %v, want failure", details["status"])
			}
			if tc.wantTargetType != "" {
				if details["target_type"] != tc.wantTargetType || details["target_id"] != tc.wantTargetID {
					t.Fatalf("unexpected target: %v %v", details["target_type"], details["target_id"])
				}
			}
		})
	}
}

// TestWorkflowExtensionAuditSurvivesCanceledRequest proves post-mutation audit
// entries use a detached context: a canceled request context must not suppress
// them, as an uncancellable bulk rewind can commit after the client disconnects.
func TestWorkflowExtensionAuditSurvivesCanceledRequest(t *testing.T) {
	tests := []struct {
		name       string
		method     string
		path       string
		body       string
		routerErr  error
		wantStatus int
		wantAudit  string
	}{
		{
			name:       "attributes success",
			method:     http.MethodPut,
			path:       "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes",
			body:       `{"attributes":{"team":"payments"}}`,
			wantStatus: http.StatusNoContent,
			wantAudit:  "success",
		},
		{
			name:       "attributes failure",
			method:     http.MethodPut,
			path:       "/v2/orgs/acme/apps/shop/workflows/wf-1/attributes",
			body:       `{"attributes":{"team":"payments"}}`,
			routerErr:  router.ErrWorkflowConflict,
			wantStatus: http.StatusConflict,
			wantAudit:  "failure",
		},
		{
			name:       "bulk rewind success",
			method:     http.MethodPost,
			path:       "/v2/orgs/acme/apps/shop/workflows/bulk-rewind",
			body:       `{"workflowIds":["wf-1"]}`,
			wantStatus: http.StatusNoContent,
			wantAudit:  "success",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := &auditCaptureStore{}
			m := &extensionMockRouter{
				setAttr: func(context.Context, string, string, dataplane.SetWorkflowAttributesInput) error {
					return tc.routerErr
				},
				rewind: func(context.Context, string, string, dataplane.RewindWorkflowsInput) error {
					return tc.routerErr
				},
			}
			srv := NewServer(m, store, nil)
			handler := NewHandler(stubStore{}, srv)

			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body)).WithContext(ctx)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("expected %d, got %d: %s", tc.wantStatus, rec.Code, rec.Body.String())
			}
			if len(store.entries) != 1 {
				t.Fatalf("expected 1 audit entry with a canceled request context, got %d", len(store.entries))
			}
			var details map[string]any
			if err := json.Unmarshal(store.entries[0].Details, &details); err != nil {
				t.Fatalf("decode audit details: %v", err)
			}
			if details["status"] != tc.wantAudit {
				t.Fatalf("status = %v, want %q", details["status"], tc.wantAudit)
			}
		})
	}
}
