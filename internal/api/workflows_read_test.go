package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/abn/relay/api/spec"
	"github.com/abn/relay/internal/api"
	"github.com/abn/relay/internal/api/gen"
	"github.com/abn/relay/internal/dataplane"
	"github.com/abn/relay/internal/protocol"
	"github.com/abn/relay/internal/router"
)

type mockWorkflowRouter struct {
	dispatchFunc func(ctx context.Context, orgName, appName string, msg protocol.Message) (protocol.Message, error)
}

func (m *mockWorkflowRouter) Dispatch(ctx context.Context, orgName, appName string, msg protocol.Message) (protocol.Message, error) {
	if m.dispatchFunc != nil {
		return m.dispatchFunc(ctx, orgName, appName, msg)
	}
	return nil, nil
}

func ptr[T any](v T) *T {
	return &v
}

func TestListWorkflows(t *testing.T) {
	t.Run("successful dispatch and model translation", func(t *testing.T) {
		status := "SUCCESS"
		wfName := "order-process"
		user := "alice"
		appVer := "v1.2.0"
		createdAtStr := "2026-09-01T10:00:00Z"
		updatedAtStr := "2026-09-01T10:05:00Z"
		completedAtStr := "2026-09-01T10:04:30Z"
		deadlineStr := "1788257070000"
		priorityStr := "5"
		timeoutStr := "30000"
		wasForked := true
		input := `{"order_id":123}`
		output := `{"receipt":"rec-456"}`
		objectName := "OrderObject"
		objectID := "order-7"

		var capturedMsg protocol.Message
		r := &mockWorkflowRouter{
			dispatchFunc: func(_ context.Context, orgName, appName string, msg protocol.Message) (protocol.Message, error) {
				if orgName != "my-org" || appName != "my-app" {
					t.Errorf("unexpected org/app: %s/%s", orgName, appName)
				}
				capturedMsg = msg
				return &protocol.ListWorkflowsResponse{
					Envelope: protocol.Envelope{
						Type:      protocol.MessageTypeListWorkflows,
						RequestID: msg.GetRequestID(),
					},
					Output: []protocol.ListWorkflowsResponseBody{
						{
							WorkflowUUID:            "wf-12345",
							Status:                  &status,
							WorkflowName:            &wfName,
							AuthenticatedUser:       &user,
							ApplicationVersion:      &appVer,
							CreatedAt:               &createdAtStr,
							UpdatedAt:               &updatedAtStr,
							CompletedAt:             &completedAtStr,
							WorkflowDeadlineEpochMS: &deadlineStr,
							Priority:                &priorityStr,
							WorkflowTimeoutMS:       &timeoutStr,
							WasForkedFrom:           &wasForked,
							Input:                   &input,
							Output:                  &output,
							ObjectName:              &objectName,
							ObjectID:                &objectID,
						},
					},
				}, nil
			},
		}

		server := api.NewServer(r, nil, nil)
		limit := int64(20)
		offset := int64(10)
		sortDesc := true
		loadInput := true
		loadOutput := true

		respObj, err := server.ListWorkflows(context.Background(), gen.ListWorkflowsRequestObject{
			OrgName: "my-org",
			AppName: "my-app",
			Params: gen.ListWorkflowsParams{
				Status:       &status,
				WorkflowName: &wfName,
				Limit:        &limit,
				Offset:       &offset,
				SortDesc:     &sortDesc,
				LoadInput:    &loadInput,
				LoadOutput:   &loadOutput,
			},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		req, ok := capturedMsg.(*protocol.ListWorkflowsRequest)
		if !ok {
			t.Fatalf("expected *protocol.ListWorkflowsRequest, got %T", capturedMsg)
		}
		if req.Type != protocol.MessageTypeListWorkflows {
			t.Errorf("expected type %s, got %s", protocol.MessageTypeListWorkflows, req.Type)
		}
		if req.RequestID == "" {
			t.Error("expected non-empty RequestID")
		}
		if req.Body.Limit == nil || *req.Body.Limit != 20 {
			t.Errorf("expected limit 20, got %v", req.Body.Limit)
		}
		if req.Body.Offset == nil || *req.Body.Offset != 10 {
			t.Errorf("expected offset 10, got %v", req.Body.Offset)
		}
		if !req.Body.SortDesc {
			t.Error("expected SortDesc true")
		}
		if !req.Body.LoadInput {
			t.Error("expected LoadInput true")
		}
		if !req.Body.LoadOutput {
			t.Error("expected LoadOutput true")
		}

		resp200, ok := respObj.(gen.ListWorkflows200JSONResponse)
		if !ok {
			t.Fatalf("expected gen.ListWorkflows200JSONResponse, got %T", respObj)
		}
		if len(resp200) != 1 {
			t.Fatalf("expected 1 workflow, got %d", len(resp200))
		}
		wf := resp200[0]
		if wf.WorkflowId != "wf-12345" {
			t.Errorf("expected WorkflowId wf-12345, got %s", wf.WorkflowId)
		}
		if wf.Status != status {
			t.Errorf("expected Status %s, got %s", status, wf.Status)
		}
		if wf.WorkflowName == nil || *wf.WorkflowName != wfName {
			t.Errorf("expected WorkflowName %s, got %v", wfName, wf.WorkflowName)
		}
		if wf.Priority != 5 {
			t.Errorf("expected Priority 5, got %d", wf.Priority)
		}
		if wf.TimeoutMs == nil || *wf.TimeoutMs != 30000 {
			t.Errorf("expected TimeoutMs 30000, got %v", wf.TimeoutMs)
		}
		if !wf.WasForkedFrom {
			t.Error("expected WasForkedFrom true")
		}
		if wf.CreatedAt.IsZero() {
			t.Error("expected valid CreatedAt")
		}
		if wf.CompletedAt == nil || wf.CompletedAt.IsZero() {
			t.Error("expected valid CompletedAt")
		}
		if wf.Deadline == nil || wf.Deadline.IsZero() {
			t.Error("expected valid Deadline")
		}
		if wf.ObjectName == nil || *wf.ObjectName != objectName {
			t.Errorf("expected ObjectName %s, got %v", objectName, wf.ObjectName)
		}
		if wf.ObjectId == nil || *wf.ObjectId != objectID {
			t.Errorf("expected ObjectId %s, got %v", objectID, wf.ObjectId)
		}
	})

	t.Run("forwards SUSPENDED status filter", func(t *testing.T) {
		suspended := "SUSPENDED"
		var captured protocol.Message
		r := &mockWorkflowRouter{
			dispatchFunc: func(_ context.Context, _, _ string, msg protocol.Message) (protocol.Message, error) {
				captured = msg
				return &protocol.ListWorkflowsResponse{
					Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: msg.GetRequestID()},
					Output: []protocol.ListWorkflowsResponseBody{
						{WorkflowUUID: "wf-suspended", Status: &suspended},
					},
				}, nil
			},
		}

		server := api.NewServer(r, nil, nil)
		respObj, err := server.ListWorkflows(context.Background(), gen.ListWorkflowsRequestObject{
			OrgName: "my-org",
			AppName: "my-app",
			Params:  gen.ListWorkflowsParams{Status: &suspended},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		req, ok := captured.(*protocol.ListWorkflowsRequest)
		if !ok {
			t.Fatalf("expected *protocol.ListWorkflowsRequest, got %T", captured)
		}
		if len(req.Body.Status) != 1 || req.Body.Status[0] != suspended {
			t.Errorf("expected status filter [SUSPENDED], got %v", req.Body.Status)
		}

		resp200, ok := respObj.(gen.ListWorkflows200JSONResponse)
		if !ok || len(resp200) != 1 {
			t.Fatalf("expected one workflow, got %T %+v", respObj, respObj)
		}
		if resp200[0].Status != suspended {
			t.Errorf("expected SUSPENDED status in the model, got %s", resp200[0].Status)
		}
	})

	t.Run("router error mapping", func(t *testing.T) {
		r := &mockWorkflowRouter{
			dispatchFunc: func(_ context.Context, _, _ string, _ protocol.Message) (protocol.Message, error) {
				return nil, router.ErrOrgNotFound
			},
		}

		server := api.NewServer(r, nil, nil)
		respObj, err := server.ListWorkflows(context.Background(), gen.ListWorkflowsRequestObject{
			OrgName: "unknown-org",
			AppName: "my-app",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		prob, ok := respObj.(gen.ListWorkflowsdefaultApplicationProblemPlusJSONResponse)
		if !ok {
			t.Fatalf("expected default problem response, got %T", respObj)
		}
		if prob.StatusCode != http.StatusNotFound {
			t.Errorf("expected status 404, got %d", prob.StatusCode)
		}
	})

	t.Run("sharded refusal maps to conflict", func(t *testing.T) {
		r := &mockWorkflowRouter{
			dispatchFunc: func(_ context.Context, _, _ string, _ protocol.Message) (protocol.Message, error) {
				return nil, router.ErrUnsupportedSharding
			},
		}

		server := api.NewServer(r, nil, nil)
		respObj, err := server.ListWorkflows(context.Background(), gen.ListWorkflowsRequestObject{
			OrgName: "my-org",
			AppName: "my-app",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		prob, ok := respObj.(gen.ListWorkflowsdefaultApplicationProblemPlusJSONResponse)
		if !ok {
			t.Fatalf("expected default problem response, got %T", respObj)
		}
		if prob.StatusCode != http.StatusConflict {
			t.Errorf("expected status 409, got %d", prob.StatusCode)
		}
	})

	t.Run("envelope error handling", func(t *testing.T) {
		errMsg := "execution failed: database query failed"
		r := &mockWorkflowRouter{
			dispatchFunc: func(_ context.Context, _, _ string, msg protocol.Message) (protocol.Message, error) {
				return &protocol.ListWorkflowsResponse{
					Envelope: protocol.Envelope{
						Type:         protocol.MessageTypeListWorkflows,
						RequestID:    msg.GetRequestID(),
						ErrorMessage: &errMsg,
					},
				}, nil
			},
		}

		server := api.NewServer(r, nil, nil)
		respObj, err := server.ListWorkflows(context.Background(), gen.ListWorkflowsRequestObject{
			OrgName: "my-org",
			AppName: "my-app",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		prob, ok := respObj.(gen.ListWorkflowsdefaultApplicationProblemPlusJSONResponse)
		if !ok {
			t.Fatalf("expected problem response, got %T", respObj)
		}
		if prob.StatusCode != http.StatusBadRequest {
			t.Errorf("expected status 400, got %d", prob.StatusCode)
		}
	})
}

func TestSearchWorkflows(t *testing.T) {
	t.Run("maps body filters to protocol message", func(t *testing.T) {
		var capturedMsg protocol.Message
		r := &mockWorkflowRouter{
			dispatchFunc: func(_ context.Context, _, _ string, msg protocol.Message) (protocol.Message, error) {
				capturedMsg = msg
				return &protocol.ListWorkflowsResponse{
					Envelope: protocol.Envelope{
						Type:      protocol.MessageTypeListWorkflows,
						RequestID: msg.GetRequestID(),
					},
					Output: []protocol.ListWorkflowsResponseBody{},
				}, nil
			},
		}

		server := api.NewServer(r, nil, nil)
		limit := int64(15)
		offset := int64(5)
		sortDesc := true
		loadInput := true
		loadOutput := true
		wasForked := false
		isFork := true
		hasParent := true
		queuesOnly := false
		now := time.Now().UTC()

		respObj, err := server.SearchWorkflows(context.Background(), gen.SearchWorkflowsRequestObject{
			OrgName: "my-org",
			AppName: "my-app",
			Body: &gen.WorkflowSearchBody{
				WorkflowIds:      &[]string{"wf-1", "wf-2"},
				WorkflowName:     &[]string{"test-wf"},
				User:             &[]string{"bob"},
				Status:           &[]string{"PENDING", "SUCCESS"},
				AppVersion:       &[]string{"v1.0.0"},
				ForkedFrom:       &[]string{"wf-parent"},
				ParentWorkflowId: &[]string{"wf-root"},
				QueueName:        &[]string{"default-queue"},
				WorkflowIdPrefix: &[]string{"wf-"},
				ExecutorId:       &[]string{"exec-1"},
				ScheduleName:     &[]string{"daily-cron"},
				Limit:            &limit,
				Offset:           &offset,
				SortDesc:         &sortDesc,
				LoadInput:        &loadInput,
				LoadOutput:       &loadOutput,
				WasForkedFrom:    &wasForked,
				IsFork:           &isFork,
				HasParent:        &hasParent,
				QueuesOnly:       &queuesOnly,
				StartTime:        &now,
				EndTime:          &now,
			},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		req, ok := capturedMsg.(*protocol.ListWorkflowsRequest)
		if !ok {
			t.Fatalf("expected *protocol.ListWorkflowsRequest, got %T", capturedMsg)
		}

		if len(req.Body.WorkflowUUIDs) != 2 || req.Body.WorkflowUUIDs[0] != "wf-1" {
			t.Errorf("unexpected WorkflowUUIDs: %v", req.Body.WorkflowUUIDs)
		}
		if len(req.Body.WorkflowName) != 1 || req.Body.WorkflowName[0] != "test-wf" {
			t.Errorf("unexpected WorkflowName: %v", req.Body.WorkflowName)
		}
		if len(req.Body.AuthenticatedUser) != 1 || req.Body.AuthenticatedUser[0] != "bob" {
			t.Errorf("unexpected AuthenticatedUser: %v", req.Body.AuthenticatedUser)
		}
		if len(req.Body.Status) != 2 {
			t.Errorf("unexpected Status: %v", req.Body.Status)
		}
		if len(req.Body.QueueName) != 1 || req.Body.QueueName[0] != "default-queue" {
			t.Errorf("unexpected QueueName: %v", req.Body.QueueName)
		}
		if req.Body.Limit == nil || *req.Body.Limit != 15 {
			t.Errorf("unexpected Limit: %v", req.Body.Limit)
		}
		if req.Body.Offset == nil || *req.Body.Offset != 5 {
			t.Errorf("unexpected Offset: %v", req.Body.Offset)
		}
		if !req.Body.SortDesc {
			t.Error("expected SortDesc true")
		}
		if !req.Body.LoadInput {
			t.Error("expected LoadInput true")
		}
		if !req.Body.LoadOutput {
			t.Error("expected LoadOutput true")
		}
		if req.Body.IsFork == nil || !*req.Body.IsFork {
			t.Errorf("unexpected IsFork: %v", req.Body.IsFork)
		}

		if _, ok := respObj.(gen.SearchWorkflows200JSONResponse); !ok {
			t.Fatalf("expected gen.SearchWorkflows200JSONResponse, got %T", respObj)
		}
	})
}

func TestSearchWorkflows_TimeWindowAndAttributes(t *testing.T) {
	var capturedMsg protocol.Message
	r := &mockWorkflowRouter{
		dispatchFunc: func(_ context.Context, _, _ string, msg protocol.Message) (protocol.Message, error) {
			capturedMsg = msg
			return &protocol.ListWorkflowsResponse{
				Envelope: protocol.Envelope{
					Type:      protocol.MessageTypeListWorkflows,
					RequestID: msg.GetRequestID(),
				},
				Output: []protocol.ListWorkflowsResponseBody{},
			}, nil
		},
	}

	server := api.NewServer(r, nil, nil)
	completedAfter := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	completedBefore := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	dequeuedAfter := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	dequeuedBefore := time.Date(2026, 2, 15, 0, 0, 0, 0, time.UTC)
	attrs := map[string]any{"tenant": "acme"}

	respObj, err := server.SearchWorkflows(context.Background(), gen.SearchWorkflowsRequestObject{
		OrgName: "my-org",
		AppName: "my-app",
		Body: &gen.WorkflowSearchBody{
			CompletedAfter:  &completedAfter,
			CompletedBefore: &completedBefore,
			DequeuedAfter:   &dequeuedAfter,
			DequeuedBefore:  &dequeuedBefore,
			Attributes:      &attrs,
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	req, ok := capturedMsg.(*protocol.ListWorkflowsRequest)
	if !ok {
		t.Fatalf("expected *protocol.ListWorkflowsRequest, got %T", capturedMsg)
	}
	if req.Body.CompletedAfter == nil || !req.Body.CompletedAfter.Equal(completedAfter) {
		t.Errorf("unexpected CompletedAfter: %v", req.Body.CompletedAfter)
	}
	if req.Body.CompletedBefore == nil || !req.Body.CompletedBefore.Equal(completedBefore) {
		t.Errorf("unexpected CompletedBefore: %v", req.Body.CompletedBefore)
	}
	if req.Body.DequeuedAfter == nil || !req.Body.DequeuedAfter.Equal(dequeuedAfter) {
		t.Errorf("unexpected DequeuedAfter: %v", req.Body.DequeuedAfter)
	}
	if req.Body.DequeuedBefore == nil || !req.Body.DequeuedBefore.Equal(dequeuedBefore) {
		t.Errorf("unexpected DequeuedBefore: %v", req.Body.DequeuedBefore)
	}
	if req.Body.Attributes == nil || req.Body.Attributes["tenant"] != "acme" {
		t.Errorf("unexpected Attributes: %v", req.Body.Attributes)
	}

	if _, ok := respObj.(gen.SearchWorkflows200JSONResponse); !ok {
		t.Fatalf("expected gen.SearchWorkflows200JSONResponse, got %T", respObj)
	}
}

func TestGetWorkflow(t *testing.T) {
	t.Run("returns 200 with workflow details", func(t *testing.T) {
		status := "SUCCESS"
		wfName := "ingest-data"
		createdAtStr := "2026-09-02T12:00:00Z"
		updatedAtStr := "2026-09-02T12:01:00Z"

		r := &mockWorkflowRouter{
			dispatchFunc: func(_ context.Context, _, _ string, msg protocol.Message) (protocol.Message, error) {
				req, ok := msg.(*protocol.GetWorkflowRequest)
				if !ok {
					t.Fatalf("expected *protocol.GetWorkflowRequest, got %T", msg)
				}
				if req.WorkflowID != "target-wf-id" {
					t.Errorf("expected workflow ID 'target-wf-id', got %s", req.WorkflowID)
				}
				if !req.LoadInput || !req.LoadOutput {
					t.Error("expected LoadInput and LoadOutput true")
				}
				return &protocol.GetWorkflowResponse{
					Envelope: protocol.Envelope{
						Type:      protocol.MessageTypeGetWorkflow,
						RequestID: msg.GetRequestID(),
					},
					Output: &protocol.ListWorkflowsResponseBody{
						WorkflowUUID: "target-wf-id",
						Status:       &status,
						WorkflowName: &wfName,
						CreatedAt:    &createdAtStr,
						UpdatedAt:    &updatedAtStr,
					},
				}, nil
			},
		}

		server := api.NewServer(r, nil, nil)
		respObj, err := server.GetWorkflow(context.Background(), gen.GetWorkflowRequestObject{
			OrgName:    "my-org",
			AppName:    "my-app",
			WorkflowId: "target-wf-id",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		resp200, ok := respObj.(gen.GetWorkflow200JSONResponse)
		if !ok {
			t.Fatalf("expected gen.GetWorkflow200JSONResponse, got %T", respObj)
		}
		if resp200.WorkflowId != "target-wf-id" {
			t.Errorf("expected WorkflowId target-wf-id, got %s", resp200.WorkflowId)
		}
		if resp200.Status != "SUCCESS" {
			t.Errorf("expected Status SUCCESS, got %s", resp200.Status)
		}
	})

	t.Run("returns 404 Problem on router.ErrAppNotFound", func(t *testing.T) {
		r := &mockWorkflowRouter{
			dispatchFunc: func(_ context.Context, _, _ string, _ protocol.Message) (protocol.Message, error) {
				return nil, router.ErrAppNotFound
			},
		}

		server := api.NewServer(r, nil, nil)
		respObj, err := server.GetWorkflow(context.Background(), gen.GetWorkflowRequestObject{
			OrgName:    "my-org",
			AppName:    "missing-app",
			WorkflowId: "target-wf-id",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		prob, ok := respObj.(gen.GetWorkflowdefaultApplicationProblemPlusJSONResponse)
		if !ok {
			t.Fatalf("expected problem response, got %T", respObj)
		}
		if prob.StatusCode != http.StatusNotFound {
			t.Errorf("expected status 404, got %d", prob.StatusCode)
		}
		if prob.Body.Title == nil || *prob.Body.Title != "Application not found" {
			t.Errorf("unexpected title: %v", prob.Body.Title)
		}
	})

	t.Run("returns 404 Problem when output is nil", func(t *testing.T) {
		r := &mockWorkflowRouter{
			dispatchFunc: func(_ context.Context, _, _ string, msg protocol.Message) (protocol.Message, error) {
				return &protocol.GetWorkflowResponse{
					Envelope: protocol.Envelope{
						Type:      protocol.MessageTypeGetWorkflow,
						RequestID: msg.GetRequestID(),
					},
					Output: nil,
				}, nil
			},
		}

		server := api.NewServer(r, nil, nil)
		respObj, err := server.GetWorkflow(context.Background(), gen.GetWorkflowRequestObject{
			OrgName:    "my-org",
			AppName:    "my-app",
			WorkflowId: "missing-wf",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		prob, ok := respObj.(gen.GetWorkflowdefaultApplicationProblemPlusJSONResponse)
		if !ok {
			t.Fatalf("expected problem response, got %T", respObj)
		}
		if prob.StatusCode != http.StatusNotFound {
			t.Errorf("expected status 404, got %d", prob.StatusCode)
		}
	})
}

func TestListWorkflowSteps(t *testing.T) {
	t.Run("returns step array", func(t *testing.T) {
		outputVal := `"step-output"`
		started := "1725200000000"
		completed := "1725200001000"
		childID := "child-wf-1"

		r := &mockWorkflowRouter{
			dispatchFunc: func(_ context.Context, _, _ string, msg protocol.Message) (protocol.Message, error) {
				req, ok := msg.(*protocol.ListStepsRequest)
				if !ok {
					t.Fatalf("expected *protocol.ListStepsRequest, got %T", msg)
				}
				if req.WorkflowID != "wf-with-steps" {
					t.Errorf("expected WorkflowID wf-with-steps, got %s", req.WorkflowID)
				}
				return &protocol.ListStepsResponse{
					Envelope: protocol.Envelope{
						Type:      protocol.MessageTypeListSteps,
						RequestID: msg.GetRequestID(),
					},
					Output: &[]protocol.WorkflowStepsResponseBody{
						{
							FunctionID:         1,
							FunctionName:       "stepOne",
							Output:             &outputVal,
							StartedAtEpochMs:   &started,
							CompletedAtEpochMs: &completed,
							ChildWorkflowID:    &childID,
						},
						{
							FunctionID:   2,
							FunctionName: "stepTwo",
						},
					},
				}, nil
			},
		}

		server := api.NewServer(r, nil, nil)
		limit := int64(10)
		respObj, err := server.ListWorkflowSteps(context.Background(), gen.ListWorkflowStepsRequestObject{
			OrgName:    "my-org",
			AppName:    "my-app",
			WorkflowId: "wf-with-steps",
			Params: gen.ListWorkflowStepsParams{
				Limit: &limit,
			},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		resp200, ok := respObj.(gen.ListWorkflowSteps200JSONResponse)
		if !ok {
			t.Fatalf("expected gen.ListWorkflowSteps200JSONResponse, got %T", respObj)
		}
		if len(resp200) != 2 {
			t.Fatalf("expected 2 steps, got %d", len(resp200))
		}
		s1 := resp200[0]
		if s1.StepId != 1 {
			t.Errorf("expected StepId 1, got %d", s1.StepId)
		}
		if s1.StepName != "stepOne" {
			t.Errorf("expected StepName stepOne, got %s", s1.StepName)
		}
		if s1.Output == nil || *s1.Output != outputVal {
			t.Errorf("expected output %s, got %v", outputVal, s1.Output)
		}
		if s1.ChildWorkflowId == nil || *s1.ChildWorkflowId != childID {
			t.Errorf("expected ChildWorkflowId %s, got %v", childID, s1.ChildWorkflowId)
		}
		if s1.StartedAt == nil || s1.StartedAt.IsZero() {
			t.Error("expected valid StartedAt")
		}
		if s1.CompletedAt == nil || s1.CompletedAt.IsZero() {
			t.Error("expected valid CompletedAt")
		}
	})
}

func TestRouterErrorToModel(t *testing.T) {
	t.Run("returns 503 Problem on router.ErrNoLiveExecutor", func(t *testing.T) {
		status, errModel := api.RouterErrorToModel(router.ErrNoLiveExecutor)
		if status != http.StatusServiceUnavailable {
			t.Errorf("expected status 503, got %d", status)
		}
		if errModel.Status == nil || *errModel.Status != int64(http.StatusServiceUnavailable) {
			t.Errorf("expected error model status 503, got %v", errModel.Status)
		}
		if errModel.Title == nil || *errModel.Title != "Service Unavailable" {
			t.Errorf("expected title 'Service Unavailable', got %v", errModel.Title)
		}
	})

	t.Run("returns 504 on router.ErrExecutorTimeout", func(t *testing.T) {
		status, _ := api.RouterErrorToModel(router.ErrExecutorTimeout)
		if status != http.StatusGatewayTimeout {
			t.Errorf("expected status 504, got %d", status)
		}
	})

	t.Run("returns 400 on router.ErrExecutorError", func(t *testing.T) {
		status, _ := api.RouterErrorToModel(router.ErrExecutorError)
		if status != http.StatusBadRequest {
			t.Errorf("expected status 400, got %d", status)
		}
	})

	t.Run("returns 501 on router.ErrOperationUnsupported", func(t *testing.T) {
		status, errModel := api.RouterErrorToModel(router.ErrOperationUnsupported)
		if status != http.StatusNotImplemented {
			t.Errorf("expected status 501, got %d", status)
		}
		if errModel.Status == nil || *errModel.Status != int64(http.StatusNotImplemented) {
			t.Errorf("expected error model status 501, got %v", errModel.Status)
		}
		if errModel.Title == nil || *errModel.Title != "Not Implemented" {
			t.Errorf("expected title 'Not Implemented', got %v", errModel.Title)
		}
	})

	t.Run("returns 500 on unexpected error", func(t *testing.T) {
		status, _ := api.RouterErrorToModel(errors.New("something broke"))
		if status != http.StatusInternalServerError {
			t.Errorf("expected status 500, got %d", status)
		}
	})

	t.Run("returns 409 on router.ErrUnsupportedSchema", func(t *testing.T) {
		status, errModel := api.RouterErrorToModel(router.ErrUnsupportedSchema)
		if status != http.StatusConflict {
			t.Errorf("expected status 409, got %d", status)
		}
		if errModel.Status == nil || *errModel.Status != int64(http.StatusConflict) {
			t.Errorf("expected error model status 409, got %v", errModel.Status)
		}
		if errModel.Title == nil || *errModel.Title != "Conflict" {
			t.Errorf("expected title 'Conflict', got %v", errModel.Title)
		}
	})

	t.Run("returns 409 on a sharded data-plane refusal", func(t *testing.T) {
		// The router wraps data-plane failures as ErrDataPlaneUnavailable but
		// keeps the cause in the chain, so the sharding refusal must win over
		// the generic 503 mapping.
		err := fmt.Errorf("%w: data-plane fallback failed: %w",
			router.ErrDataPlaneUnavailable,
			fmt.Errorf("%w: workflow wf-1 carries shard key %q",
				dataplane.ErrUnsupportedSharding, "tenant-a"))
		status, errModel := api.RouterErrorToModel(err)
		if status != http.StatusConflict {
			t.Errorf("expected status 409, got %d", status)
		}
		if errModel.Status == nil || *errModel.Status != int64(http.StatusConflict) {
			t.Errorf("expected error model status 409, got %v", errModel.Status)
		}
		if errModel.Title == nil || *errModel.Title != "Conflict" {
			t.Errorf("expected title 'Conflict', got %v", errModel.Title)
		}
	})

	t.Run("returns 409 on an unverified delete refusal", func(t *testing.T) {
		err := fmt.Errorf("%w: data-plane fallback failed: %w",
			router.ErrDataPlaneUnavailable,
			fmt.Errorf("%w: refusing deleting workflows; verify archive state, then set allow_unverified_delete: true", dataplane.ErrUnverifiedArchiveState))
		status, errModel := api.RouterErrorToModel(err)
		if status != http.StatusConflict {
			t.Errorf("expected status 409, got %d", status)
		}
		if errModel.Status == nil || *errModel.Status != int64(http.StatusConflict) {
			t.Errorf("expected error model status 409, got %v", errModel.Status)
		}
		if errModel.Detail == nil || !strings.Contains(*errModel.Detail, "allow_unverified_delete") {
			t.Errorf("expected the opt-in guidance in the detail, got %v", errModel.Detail)
		}
	})
}

func TestListWorkflowEvents(t *testing.T) {
	r := &mockWorkflowRouter{
		dispatchFunc: func(_ context.Context, _, _ string, msg protocol.Message) (protocol.Message, error) {
			return &protocol.GetWorkflowEventsResponse{
				Envelope: protocol.Envelope{
					Type:      protocol.MessageTypeGetWorkflowEvents,
					RequestID: msg.GetRequestID(),
				},
				Events: []protocol.EventOutput{
					{Key: "evt-key-1", Value: "evt-val-1"},
					{Key: "evt-key-2", Value: "evt-val-2"},
				},
			}, nil
		},
	}

	server := api.NewServer(r, nil, nil)
	respObj, err := server.ListWorkflowEvents(context.Background(), gen.ListWorkflowEventsRequestObject{
		OrgName:    "my-org",
		AppName:    "my-app",
		WorkflowId: "wf-events",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	events, ok := respObj.(gen.ListWorkflowEvents200JSONResponse)
	if !ok {
		t.Fatalf("expected gen.ListWorkflowEvents200JSONResponse, got %T", respObj)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	if events[0].Key != "evt-key-1" || events[0].Value != "evt-val-1" {
		t.Errorf("unexpected event 0: %+v", events[0])
	}
}

func TestListWorkflowNotifications(t *testing.T) {
	topic := "alerts"
	r := &mockWorkflowRouter{
		dispatchFunc: func(_ context.Context, _, _ string, msg protocol.Message) (protocol.Message, error) {
			return &protocol.GetWorkflowNotificationsResponse{
				Envelope: protocol.Envelope{
					Type:      protocol.MessageTypeGetWorkflowNotifications,
					RequestID: msg.GetRequestID(),
				},
				Notifications: []protocol.NotificationOutput{
					{
						Topic:            &topic,
						Message:          "task complete",
						CreatedAtEpochMs: 1725200000000,
						Consumed:         true,
					},
				},
			}, nil
		},
	}

	server := api.NewServer(r, nil, nil)
	respObj, err := server.ListWorkflowNotifications(context.Background(), gen.ListWorkflowNotificationsRequestObject{
		OrgName:    "my-org",
		AppName:    "my-app",
		WorkflowId: "wf-notifs",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	notifs, ok := respObj.(gen.ListWorkflowNotifications200JSONResponse)
	if !ok {
		t.Fatalf("expected gen.ListWorkflowNotifications200JSONResponse, got %T", respObj)
	}
	if len(notifs) != 1 {
		t.Fatalf("expected 1 notification, got %d", len(notifs))
	}
	if notifs[0].Topic == nil || *notifs[0].Topic != "alerts" {
		t.Errorf("unexpected topic: %v", notifs[0].Topic)
	}
	if notifs[0].Message != "task complete" {
		t.Errorf("unexpected message: %s", notifs[0].Message)
	}
	if !notifs[0].Consumed {
		t.Error("expected consumed true")
	}
	if notifs[0].CreatedAt.IsZero() {
		t.Error("expected valid CreatedAt")
	}
}

func TestListWorkflowStreams(t *testing.T) {
	r := &mockWorkflowRouter{
		dispatchFunc: func(_ context.Context, _, _ string, msg protocol.Message) (protocol.Message, error) {
			return &protocol.GetWorkflowStreamsResponse{
				Envelope: protocol.Envelope{
					Type:      protocol.MessageTypeGetWorkflowStreams,
					RequestID: msg.GetRequestID(),
				},
				Streams: []protocol.StreamEntryOutput{
					{Key: "stream-1", Values: []string{"val1", "val2"}},
				},
			}, nil
		},
	}

	server := api.NewServer(r, nil, nil)
	respObj, err := server.ListWorkflowStreams(context.Background(), gen.ListWorkflowStreamsRequestObject{
		OrgName:    "my-org",
		AppName:    "my-app",
		WorkflowId: "wf-streams",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	streams, ok := respObj.(gen.ListWorkflowStreams200JSONResponse)
	if !ok {
		t.Fatalf("expected gen.ListWorkflowStreams200JSONResponse, got %T", respObj)
	}
	if len(streams) != 1 {
		t.Fatalf("expected 1 stream, got %d", len(streams))
	}
	if streams[0].Key != "stream-1" || len(streams[0].Values) != 2 {
		t.Errorf("unexpected stream entry: %+v", streams[0])
	}
}

func TestExportWorkflow(t *testing.T) {
	serialized := `{"workflow":"exported-data"}`
	r := &mockWorkflowRouter{
		dispatchFunc: func(_ context.Context, _, _ string, msg protocol.Message) (protocol.Message, error) {
			req, ok := msg.(*protocol.ExportWorkflowRequest)
			if !ok {
				t.Fatalf("expected *protocol.ExportWorkflowRequest, got %T", msg)
			}
			if !req.ExportChildren {
				t.Error("expected ExportChildren true")
			}
			return &protocol.ExportWorkflowResponse{
				Envelope: protocol.Envelope{
					Type:      protocol.MessageTypeExportWorkflow,
					RequestID: msg.GetRequestID(),
				},
				SerializedWorkflow: &serialized,
			}, nil
		},
	}

	exportChildren := true
	server := api.NewServer(r, nil, nil)
	respObj, err := server.ExportWorkflow(context.Background(), gen.ExportWorkflowRequestObject{
		OrgName:    "my-org",
		AppName:    "my-app",
		WorkflowId: "wf-export",
		Params: gen.ExportWorkflowParams{
			ExportChildren: &exportChildren,
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	exportResp, ok := respObj.(gen.ExportWorkflow200JSONResponse)
	if !ok {
		t.Fatalf("expected gen.ExportWorkflow200JSONResponse, got %T", respObj)
	}
	if exportResp.SerializedWorkflow != serialized {
		t.Errorf("expected serialized workflow %s, got %s", serialized, exportResp.SerializedWorkflow)
	}
}

func TestGetWorkflowAggregates(t *testing.T) {
	r := &mockWorkflowRouter{
		dispatchFunc: func(_ context.Context, _, _ string, msg protocol.Message) (protocol.Message, error) {
			req, ok := msg.(*protocol.GetWorkflowAggregatesRequest)
			if !ok {
				t.Fatalf("expected *protocol.GetWorkflowAggregatesRequest, got %T", msg)
			}
			if !req.Body.GroupByStatus {
				t.Error("expected GroupByStatus true")
			}
			if req.Body.IsFork == nil || !*req.Body.IsFork {
				t.Errorf("unexpected IsFork: %v", req.Body.IsFork)
			}
			return &protocol.GetWorkflowAggregatesResponse{
				Envelope: protocol.Envelope{
					Type:      protocol.MessageTypeGetWorkflowAggregates,
					RequestID: msg.GetRequestID(),
				},
				Output: []protocol.WorkflowAggregateRow{
					{
						Group:             map[string]*string{"status": ptr("SUCCESS")},
						Count:             ptr(int64(42)),
						MaxQueueWaitMs:    ptr(int64(150)),
						MaxTotalLatencyMs: ptr(int64(500)),
						MinCreatedAt:      ptr(int64(1756713600000)),
					},
				},
			}, nil
		},
	}

	groupByStatus := true
	selectCount := true
	isFork := true
	server := api.NewServer(r, nil, nil)
	respObj, err := server.GetWorkflowAggregates(context.Background(), gen.GetWorkflowAggregatesRequestObject{
		OrgName: "my-org",
		AppName: "my-app",
		Body: &gen.WorkflowAggregatesBody{
			GroupByStatus: &groupByStatus,
			SelectCount:   &selectCount,
			IsFork:        &isFork,
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	aggs, ok := respObj.(gen.GetWorkflowAggregates200JSONResponse)
	if !ok {
		t.Fatalf("expected gen.GetWorkflowAggregates200JSONResponse, got %T", respObj)
	}
	if len(aggs) != 1 {
		t.Fatalf("expected 1 aggregate, got %d", len(aggs))
	}
	agg := aggs[0]
	if agg.Count == nil || *agg.Count != 42 {
		t.Errorf("expected count 42, got %v", agg.Count)
	}
	if agg.MaxQueueWaitMs == nil || *agg.MaxQueueWaitMs != 150 {
		t.Errorf("expected MaxQueueWaitMs 150, got %v", agg.MaxQueueWaitMs)
	}
	if agg.MaxTotalLatencyMs == nil || *agg.MaxTotalLatencyMs != 500 {
		t.Errorf("expected MaxTotalLatencyMs 500, got %v", agg.MaxTotalLatencyMs)
	}
	if agg.MinCreatedAt == nil || agg.MinCreatedAt.IsZero() {
		t.Error("expected valid MinCreatedAt")
	}
	if agg.Group["status"] == nil || *agg.Group["status"] != "SUCCESS" {
		t.Errorf("expected group status SUCCESS, got %v", agg.Group["status"])
	}
}

func TestGetStepAggregates(t *testing.T) {
	r := &mockWorkflowRouter{
		dispatchFunc: func(_ context.Context, _, _ string, msg protocol.Message) (protocol.Message, error) {
			req, ok := msg.(*protocol.GetStepAggregatesRequest)
			if !ok {
				t.Fatalf("expected *protocol.GetStepAggregatesRequest, got %T", msg)
			}
			if !req.Body.GroupByFunctionName {
				t.Error("expected GroupByFunctionName true")
			}
			return &protocol.GetStepAggregatesResponse{
				Envelope: protocol.Envelope{
					Type:      protocol.MessageTypeGetStepAggregates,
					RequestID: msg.GetRequestID(),
				},
				Output: []protocol.StepAggregateRow{
					{
						Group:         map[string]*string{"function_name": ptr("processStep")},
						Count:         ptr(int64(10)),
						MaxDurationMs: ptr(int64(120)),
					},
				},
			}, nil
		},
	}

	groupByFn := true
	server := api.NewServer(r, nil, nil)
	respObj, err := server.GetStepAggregates(context.Background(), gen.GetStepAggregatesRequestObject{
		OrgName: "my-org",
		AppName: "my-app",
		Body: &gen.StepAggregatesBody{
			GroupByFunctionName: &groupByFn,
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	aggs, ok := respObj.(gen.GetStepAggregates200JSONResponse)
	if !ok {
		t.Fatalf("expected gen.GetStepAggregates200JSONResponse, got %T", respObj)
	}
	if len(aggs) != 1 {
		t.Fatalf("expected 1 step aggregate, got %d", len(aggs))
	}
	agg := aggs[0]
	if agg.Count == nil || *agg.Count != 10 {
		t.Errorf("expected count 10, got %v", agg.Count)
	}
	if agg.MaxDurationMs == nil || *agg.MaxDurationMs != 120 {
		t.Errorf("expected MaxDurationMs 120, got %v", agg.MaxDurationMs)
	}
	if agg.Group["function_name"] == nil || *agg.Group["function_name"] != "processStep" {
		t.Errorf("expected group function_name processStep, got %v", agg.Group["function_name"])
	}
}

// schemaProperties returns the properties of one component schema from a
// decoded OpenAPI document.
func schemaProperties(t *testing.T, doc map[string]any, schema string) map[string]any {
	t.Helper()
	props, ok := schemaEntry(t, doc, schema)["properties"].(map[string]any)
	if !ok {
		t.Fatalf("%s schema has no properties", schema)
	}
	return props
}

// schemaEntry returns one component schema from a decoded OpenAPI document.
func schemaEntry(t *testing.T, doc map[string]any, schema string) map[string]any {
	t.Helper()
	components, ok := doc["components"].(map[string]any)
	if !ok {
		t.Fatal("spec has no components")
	}
	schemas, ok := components["schemas"].(map[string]any)
	if !ok {
		t.Fatal("spec has no component schemas")
	}
	entry, ok := schemas[schema].(map[string]any)
	if !ok {
		t.Fatalf("spec has no %s schema", schema)
	}
	return entry
}

// schemaRequired returns the required property names of one component schema.
func schemaRequired(t *testing.T, doc map[string]any, schema string) map[string]bool {
	t.Helper()
	required := map[string]bool{}
	list, _ := schemaEntry(t, doc, schema)["required"].([]any)
	for _, name := range list {
		str, ok := name.(string)
		if !ok {
			t.Fatalf("%s has a non-string required entry: %v", schema, name)
		}
		required[str] = true
	}
	return required
}

// TestOpenAPISchema142Coverage keeps both vendored specs consistent with the
// fields Relay maps from the public v1.11 client: resume queue partition keys,
// durable-object identity, schedule queue identity, and the SUSPENDED status.
func TestOpenAPISchema142Coverage(t *testing.T) {
	v31, err := spec.OpenAPISpec()
	if err != nil {
		t.Fatalf("read OpenAPI 3.1 spec: %v", err)
	}
	v30, err := spec.OpenAPI30Spec()
	if err != nil {
		t.Fatalf("read OpenAPI 3.0 spec: %v", err)
	}
	raw := map[string][]byte{"3.1": v31, "3.0": v30}

	for name, data := range raw {
		t.Run(name, func(t *testing.T) {
			is30 := name == "3.0"
			var doc map[string]any
			if err := json.Unmarshal(data, &doc); err != nil {
				t.Fatalf("decode spec: %v", err)
			}

			// A nullable optional string, expressed in each spec's own dialect.
			assertNullableString := func(label string, prop map[string]any) {
				t.Helper()
				if is30 {
					if prop["nullable"] != true || prop["type"] != "string" {
						t.Errorf("%s should be a nullable string in 3.0, got %v", label, prop)
					}
					return
				}
				types, ok := prop["type"].([]any)
				if !ok || len(types) != 2 || types[0] != "string" || types[1] != "null" {
					t.Errorf("%s should be type [string, null] in 3.1, got %v", label, prop)
				}
				if _, ok := prop["nullable"]; ok {
					t.Errorf("%s must not use nullable in 3.1", label)
				}
			}

			for _, body := range []string{"ResumeWorkflowInputBody", "BulkResumeInputBody"} {
				props := schemaProperties(t, doc, body)
				required := schemaRequired(t, doc, body)
				prop, ok := props["queuePartitionKey"].(map[string]any)
				if !ok {
					t.Errorf("%s is missing queuePartitionKey", body)
					continue
				}
				if required["queuePartitionKey"] {
					t.Errorf("%s.queuePartitionKey must be optional", body)
				}
				if prop["type"] != "string" {
					t.Errorf("%s.queuePartitionKey should be a string, got %v", body, prop)
				}
				if _, ok := prop["nullable"]; ok {
					t.Errorf("%s.queuePartitionKey must not be nullable", body)
				}
			}

			wfProps := schemaProperties(t, doc, "Workflow")
			wfRequired := schemaRequired(t, doc, "Workflow")
			for _, field := range []string{"objectName", "objectId"} {
				prop, ok := wfProps[field].(map[string]any)
				if !ok {
					t.Errorf("Workflow is missing %s", field)
					continue
				}
				if wfRequired[field] {
					t.Errorf("Workflow.%s must stay optional", field)
				}
				assertNullableString("Workflow."+field, prop)
			}
			status, ok := wfProps["status"].(map[string]any)
			if !ok {
				t.Fatal("Workflow.status is not a schema")
			}
			desc, _ := status["description"].(string)
			if !strings.Contains(desc, "SUSPENDED") {
				t.Errorf("Workflow.status description does not mention SUSPENDED: %q", desc)
			}
			if !strings.Contains(desc, "Not an enforced enum") {
				t.Errorf("Workflow.status description no longer says it is not an enforced enum: %q", desc)
			}

			scheduleProps := schemaProperties(t, doc, "Schedule")
			scheduleRequired := schemaRequired(t, doc, "Schedule")
			for _, field := range []string{"queueName", "objectName", "objectId", "queuePartitionKey"} {
				prop, ok := scheduleProps[field].(map[string]any)
				if !ok {
					t.Errorf("Schedule is missing %s", field)
					continue
				}
				if scheduleRequired[field] {
					t.Errorf("Schedule.%s must stay optional", field)
				}
				assertNullableString("Schedule."+field, prop)
			}
			if _, ok := scheduleProps["shardKey"]; ok {
				t.Error("Schedule must not expose shardKey while sharding is fail-closed")
			}
		})
	}
}
