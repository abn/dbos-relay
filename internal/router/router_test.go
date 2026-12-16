package router_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/abn/relay/internal/dataplane"
	"github.com/abn/relay/internal/protocol"
	"github.com/abn/relay/internal/router"
	"github.com/abn/relay/internal/store/gen"
)

type mockStore struct {
	getOrgFunc func(ctx context.Context, name string) (gen.Organisation, error)
	getAppFunc func(ctx context.Context, arg gen.GetApplicationByNameParams) (gen.Application, error)
}

func (m *mockStore) GetOrganisationByName(ctx context.Context, name string) (gen.Organisation, error) {
	if m.getOrgFunc != nil {
		return m.getOrgFunc(ctx, name)
	}
	return gen.Organisation{}, errors.New("unexpected call to GetOrganisationByName")
}

func (m *mockStore) GetApplicationByName(ctx context.Context, arg gen.GetApplicationByNameParams) (gen.Application, error) {
	if m.getAppFunc != nil {
		return m.getAppFunc(ctx, arg)
	}
	return gen.Application{}, errors.New("unexpected call to GetApplicationByName")
}

type mockDispatcher struct {
	dispatchFunc func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error)
}

func (m *mockDispatcher) Dispatch(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
	if m.dispatchFunc != nil {
		return m.dispatchFunc(ctx, appID, msg)
	}
	return nil, errors.New("unexpected call to Dispatch")
}

func testUUID(b byte) pgtype.UUID {
	var id pgtype.UUID
	id.Bytes[0] = b
	id.Valid = true
	return id
}

func TestDispatch_Success(t *testing.T) {
	ctx := context.Background()
	orgID := testUUID(1)
	appID := testUUID(2)

	reqMsg := &protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req-1"}
	resMsg := &protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req-1"}

	store := &mockStore{
		getOrgFunc: func(ctx context.Context, name string) (gen.Organisation, error) {
			if name != "my-org" {
				t.Errorf("expected org name 'my-org', got %q", name)
			}
			return gen.Organisation{ID: orgID, Name: name}, nil
		},
		getAppFunc: func(ctx context.Context, arg gen.GetApplicationByNameParams) (gen.Application, error) {
			if arg.OrganisationID != orgID {
				t.Errorf("expected org ID %v, got %v", orgID, arg.OrganisationID)
			}
			if arg.Name != "my-app" {
				t.Errorf("expected app name 'my-app', got %q", arg.Name)
			}
			return gen.Application{ID: appID, OrganisationID: orgID, Name: arg.Name}, nil
		},
	}

	dispatcher := &mockDispatcher{
		dispatchFunc: func(ctx context.Context, id pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			if id != appID {
				t.Errorf("expected app ID %v, got %v", appID, id)
			}
			if msg != reqMsg {
				t.Errorf("expected request message %v, got %v", reqMsg, msg)
			}
			return resMsg, nil
		},
	}

	r := router.New(store, dispatcher)
	got, err := r.Dispatch(ctx, "my-org", "my-app", reqMsg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != resMsg {
		t.Errorf("expected response %v, got %v", resMsg, got)
	}
}

func TestDispatch_DefaultLocalOrg(t *testing.T) {
	ctx := context.Background()
	orgID := testUUID(1)
	appID := testUUID(2)
	reqMsg := &protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req-local"}
	resMsg := &protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req-local"}

	calledOrg := ""
	store := &mockStore{
		getOrgFunc: func(ctx context.Context, name string) (gen.Organisation, error) {
			calledOrg = name
			return gen.Organisation{ID: orgID, Name: name}, nil
		},
		getAppFunc: func(ctx context.Context, arg gen.GetApplicationByNameParams) (gen.Application, error) {
			return gen.Application{ID: appID, OrganisationID: orgID, Name: arg.Name}, nil
		},
	}

	dispatcher := &mockDispatcher{
		dispatchFunc: func(ctx context.Context, id pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return resMsg, nil
		},
	}

	r := router.New(store, dispatcher)
	_, err := r.Dispatch(ctx, "", "app-1", reqMsg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if calledOrg != "local" {
		t.Errorf("expected default org 'local', got %q", calledOrg)
	}
}

func TestDispatch_OrgNotFound(t *testing.T) {
	ctx := context.Background()
	store := &mockStore{
		getOrgFunc: func(ctx context.Context, name string) (gen.Organisation, error) {
			return gen.Organisation{}, pgx.ErrNoRows
		},
	}
	dispatcher := &mockDispatcher{}

	r := router.New(store, dispatcher)
	reqMsg := &protocol.Envelope{RequestID: "req-1"}
	_, err := r.Dispatch(ctx, "nonexistent-org", "app", reqMsg)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, router.ErrOrgNotFound) {
		t.Errorf("expected ErrOrgNotFound, got %v", err)
	}
}

func TestDispatch_AppNotFound(t *testing.T) {
	ctx := context.Background()
	orgID := testUUID(1)
	store := &mockStore{
		getOrgFunc: func(ctx context.Context, name string) (gen.Organisation, error) {
			return gen.Organisation{ID: orgID, Name: name}, nil
		},
		getAppFunc: func(ctx context.Context, arg gen.GetApplicationByNameParams) (gen.Application, error) {
			return gen.Application{}, pgx.ErrNoRows
		},
	}
	dispatcher := &mockDispatcher{}

	r := router.New(store, dispatcher)
	reqMsg := &protocol.Envelope{RequestID: "req-1"}
	_, err := r.Dispatch(ctx, "my-org", "nonexistent-app", reqMsg)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, router.ErrAppNotFound) {
		t.Errorf("expected ErrAppNotFound, got %v", err)
	}
}

func TestDispatch_StoreUnavailable(t *testing.T) {
	ctx := context.Background()
	connErr := errors.New("read: connection reset by peer")
	store := &mockStore{
		getOrgFunc: func(ctx context.Context, name string) (gen.Organisation, error) {
			return gen.Organisation{}, connErr
		},
	}
	dispatcher := &mockDispatcher{}

	r := router.New(store, dispatcher)
	reqMsg := &protocol.Envelope{RequestID: "req-1"}
	_, err := r.Dispatch(ctx, "my-org", "app", reqMsg)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, router.ErrStoreUnavailable) {
		t.Errorf("expected ErrStoreUnavailable, got %v", err)
	}
	if !errors.Is(err, connErr) {
		t.Errorf("expected original error in chain, got %v", err)
	}
}

func TestDispatch_NoLiveExecutor(t *testing.T) {
	orgID := testUUID(1)
	appID := testUUID(2)

	cases := []struct {
		name     string
		errReply error
	}{
		{
			name:     "contains no live executor",
			errReply: errors.New("no live executor connected"),
		},
		{
			name:     "contains no executors registered",
			errReply: errors.New("no executors registered for application"),
		},
		{
			name:     "contains no executors available",
			errReply: errors.New("no executors available for application"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &mockStore{
				getOrgFunc: func(ctx context.Context, name string) (gen.Organisation, error) {
					return gen.Organisation{ID: orgID, Name: name}, nil
				},
				getAppFunc: func(ctx context.Context, arg gen.GetApplicationByNameParams) (gen.Application, error) {
					return gen.Application{ID: appID, OrganisationID: orgID, Name: arg.Name}, nil
				},
			}
			dispatcher := &mockDispatcher{
				dispatchFunc: func(ctx context.Context, id pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
					return nil, tc.errReply
				},
			}

			r := router.New(store, dispatcher)
			reqMsg := &protocol.Envelope{RequestID: "req-1"}
			_, err := r.Dispatch(context.Background(), "my-org", "my-app", reqMsg)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !errors.Is(err, router.ErrNoLiveExecutor) {
				t.Errorf("expected ErrNoLiveExecutor, got %v", err)
			}
		})
	}
}

func TestDispatch_ExecutorTimeout(t *testing.T) {
	orgID := testUUID(1)
	appID := testUUID(2)

	cases := []struct {
		name     string
		errReply error
	}{
		{
			name:     "context deadline exceeded",
			errReply: context.DeadlineExceeded,
		},
		{
			name:     "request timed out message",
			errReply: errors.New("request timed out"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &mockStore{
				getOrgFunc: func(ctx context.Context, name string) (gen.Organisation, error) {
					return gen.Organisation{ID: orgID, Name: name}, nil
				},
				getAppFunc: func(ctx context.Context, arg gen.GetApplicationByNameParams) (gen.Application, error) {
					return gen.Application{ID: appID, OrganisationID: orgID, Name: arg.Name}, nil
				},
			}
			dispatcher := &mockDispatcher{
				dispatchFunc: func(ctx context.Context, id pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
					return nil, tc.errReply
				},
			}

			r := router.New(store, dispatcher)
			reqMsg := &protocol.Envelope{RequestID: "req-1"}
			_, err := r.Dispatch(context.Background(), "my-org", "my-app", reqMsg)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !errors.Is(err, router.ErrExecutorTimeout) {
				t.Errorf("expected ErrExecutorTimeout, got %v", err)
			}
		})
	}
}

func TestDispatch_UnclassifiedDispatcherError(t *testing.T) {
	ctx := context.Background()
	orgID := testUUID(1)
	appID := testUUID(2)

	expectedErr := errors.New("underlying network failure")

	store := &mockStore{
		getOrgFunc: func(ctx context.Context, name string) (gen.Organisation, error) {
			return gen.Organisation{ID: orgID, Name: name}, nil
		},
		getAppFunc: func(ctx context.Context, arg gen.GetApplicationByNameParams) (gen.Application, error) {
			return gen.Application{ID: appID, OrganisationID: orgID, Name: arg.Name}, nil
		},
	}
	dispatcher := &mockDispatcher{
		dispatchFunc: func(ctx context.Context, id pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, expectedErr
		},
	}

	r := router.New(store, dispatcher)
	reqMsg := &protocol.Envelope{RequestID: "req-1"}
	_, err := r.Dispatch(ctx, "my-org", "my-app", reqMsg)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !errors.Is(err, expectedErr) {
		t.Errorf("expected %v, got %v", expectedErr, err)
	}
}

type mockDataPlaneManager struct {
	hasDataPlane bool
	integration  dataplane.Integration
	onDispatch   func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error)
	onGetEvent   func(ctx context.Context, appID pgtype.UUID, workflowID, key string) (dataplane.WorkflowEvent, error)
	onEnqueue    func(ctx context.Context, appID pgtype.UUID, input dataplane.EnqueueWorkflowInput) (dataplane.EnqueueWorkflowResult, error)
	onSend       func(ctx context.Context, appID pgtype.UUID, input dataplane.SendWorkflowMessageInput) error
	onSetAttr    func(ctx context.Context, appID pgtype.UUID, input dataplane.SetWorkflowAttributesInput) error
	onRewind     func(ctx context.Context, appID pgtype.UUID, input dataplane.RewindWorkflowsInput) error
}

func (m *mockDataPlaneManager) HasDataPlane(appID pgtype.UUID) bool {
	return m.hasDataPlane
}

func (m *mockDataPlaneManager) GetIntegration(appID pgtype.UUID) (dataplane.Integration, bool) {
	if m.integration == "" {
		return dataplane.IntegrationHybrid, true
	}
	return m.integration, true
}

func (m *mockDataPlaneManager) Dispatch(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
	if m.onDispatch != nil {
		return m.onDispatch(ctx, appID, msg)
	}
	return nil, nil
}

func (m *mockDataPlaneManager) GetEvent(ctx context.Context, appID pgtype.UUID, workflowID, key string) (dataplane.WorkflowEvent, error) {
	if m.onGetEvent != nil {
		return m.onGetEvent(ctx, appID, workflowID, key)
	}
	return dataplane.WorkflowEvent{}, errors.New("unexpected call to GetEvent")
}

func (m *mockDataPlaneManager) Enqueue(ctx context.Context, appID pgtype.UUID, input dataplane.EnqueueWorkflowInput) (dataplane.EnqueueWorkflowResult, error) {
	if m.onEnqueue != nil {
		return m.onEnqueue(ctx, appID, input)
	}
	return dataplane.EnqueueWorkflowResult{}, errors.New("unexpected call to Enqueue")
}

func (m *mockDataPlaneManager) Send(ctx context.Context, appID pgtype.UUID, input dataplane.SendWorkflowMessageInput) error {
	if m.onSend != nil {
		return m.onSend(ctx, appID, input)
	}
	return errors.New("unexpected call to Send")
}

func (m *mockDataPlaneManager) SetWorkflowAttributes(ctx context.Context, appID pgtype.UUID, input dataplane.SetWorkflowAttributesInput) error {
	if m.onSetAttr != nil {
		return m.onSetAttr(ctx, appID, input)
	}
	return errors.New("unexpected call to SetWorkflowAttributes")
}

func (m *mockDataPlaneManager) RewindWorkflows(ctx context.Context, appID pgtype.UUID, input dataplane.RewindWorkflowsInput) error {
	if m.onRewind != nil {
		return m.onRewind(ctx, appID, input)
	}
	return errors.New("unexpected call to RewindWorkflows")
}

func TestDispatch_DataPlaneFallbackErrors(t *testing.T) {
	ctx := context.Background()
	orgID := testUUID(1)
	appID := testUUID(2)

	store := &mockStore{
		getOrgFunc: func(ctx context.Context, name string) (gen.Organisation, error) {
			return gen.Organisation{ID: orgID, Name: name}, nil
		},
		getAppFunc: func(ctx context.Context, arg gen.GetApplicationByNameParams) (gen.Application, error) {
			return gen.Application{ID: appID, OrganisationID: orgID, Name: arg.Name}, nil
		},
	}

	// Dispatcher returns ErrNoLiveExecutor so fallback is triggered
	dispatcher := &mockDispatcher{
		dispatchFunc: func(ctx context.Context, id pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, router.ErrNoLiveExecutor
		},
	}

	reqMsg := &protocol.Envelope{RequestID: "req-fallback"}

	// 1. Unsupported operation maps to ErrNoLiveExecutor (yielding 503)
	dpUnsupported := &mockDataPlaneManager{
		hasDataPlane: true,
		onDispatch: func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, dataplane.ErrUnsupportedOperation
		},
	}
	r1 := router.New(store, dispatcher)
	r1.SetDataPlane(dpUnsupported)
	_, err := r1.Dispatch(ctx, "my-org", "my-app", reqMsg)
	if !errors.Is(err, router.ErrNoLiveExecutor) {
		t.Fatalf("expected ErrNoLiveExecutor on dataplane.ErrUnsupportedOperation, got: %v", err)
	}

	// 2. Timeout maps to ErrExecutorTimeout
	dpTimeout := &mockDataPlaneManager{
		hasDataPlane: true,
		onDispatch: func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, context.DeadlineExceeded
		},
	}
	r2 := router.New(store, dispatcher)
	r2.SetDataPlane(dpTimeout)
	_, err = r2.Dispatch(ctx, "my-org", "my-app", reqMsg)
	if !errors.Is(err, router.ErrExecutorTimeout) {
		t.Fatalf("expected ErrExecutorTimeout on context.DeadlineExceeded, got: %v", err)
	}

	// 3. Connection refusal / other failure maps to ErrDataPlaneUnavailable
	dpRefused := &mockDataPlaneManager{
		hasDataPlane: true,
		onDispatch: func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, errors.New("dial tcp 127.0.0.1:5432: connect: connection refused")
		},
	}
	r3 := router.New(store, dispatcher)
	r3.SetDataPlane(dpRefused)
	_, err = r3.Dispatch(ctx, "my-org", "my-app", reqMsg)
	if !errors.Is(err, router.ErrDataPlaneUnavailable) {
		t.Fatalf("expected ErrDataPlaneUnavailable on connection refusal, got: %v", err)
	}
}

type trackingStore struct {
	getOrgFunc       func(ctx context.Context, name string) (gen.Organisation, error)
	getAppFunc       func(ctx context.Context, arg gen.GetApplicationByNameParams) (gen.Application, error)
	listExecsFunc    func(ctx context.Context, appID pgtype.UUID) ([]gen.Executor, error)
	getInstanceFunc  func(ctx context.Context, id pgtype.UUID) (gen.Instance, error)
	getInstanceCalls int
}

func (t *trackingStore) GetOrganisationByName(ctx context.Context, name string) (gen.Organisation, error) {
	if t.getOrgFunc != nil {
		return t.getOrgFunc(ctx, name)
	}
	return gen.Organisation{ID: testUUID(1), Name: name}, nil
}

func (t *trackingStore) GetApplicationByName(ctx context.Context, arg gen.GetApplicationByNameParams) (gen.Application, error) {
	if t.getAppFunc != nil {
		return t.getAppFunc(ctx, arg)
	}
	return gen.Application{ID: testUUID(2), OrganisationID: arg.OrganisationID, Name: arg.Name}, nil
}

func (t *trackingStore) ListConnectedExecutorsByApplication(ctx context.Context, appID pgtype.UUID) ([]gen.Executor, error) {
	if t.listExecsFunc != nil {
		return t.listExecsFunc(ctx, appID)
	}
	return nil, nil
}

func (t *trackingStore) GetInstance(ctx context.Context, id pgtype.UUID) (gen.Instance, error) {
	t.getInstanceCalls++
	if t.getInstanceFunc != nil {
		return t.getInstanceFunc(ctx, id)
	}
	return gen.Instance{
		ID:               id,
		AdvertiseAddress: "127.0.0.1",
		Port:             8090,
		HeartbeatAt:      pgtype.Timestamptz{Time: time.Now(), Valid: true},
	}, nil
}

type recordingPeerForwarder struct {
	forwardCalls    int
	recordedTargets []string
	forwardFunc     func(ctx context.Context, targetURL string, msg protocol.Message) (protocol.Message, error)
}

func (rf *recordingPeerForwarder) Forward(ctx context.Context, targetURL string, msg protocol.Message) (protocol.Message, error) {
	rf.forwardCalls++
	rf.recordedTargets = append(rf.recordedTargets, targetURL)
	if rf.forwardFunc != nil {
		return rf.forwardFunc(ctx, targetURL, msg)
	}
	return nil, errors.New("peer forward failed")
}

// TestRouter_PeerForwarding_DeduplicationAndFleetScale tests 5,000 connected executors owned by 2 peers.
func TestRouter_PeerForwarding_DeduplicationAndFleetScale(t *testing.T) {
	ctx := context.Background()
	localInstID := testUUID(1)
	peer1 := testUUID(2)
	peer2 := testUUID(3)
	appID := testUUID(4)

	// Create 5,000 executors split between peer1 and peer2
	executors := make([]gen.Executor, 5000)
	for i := range executors {
		owner := peer1
		if i%2 == 1 {
			owner = peer2
		}
		executors[i] = gen.Executor{
			ApplicationID:   appID,
			ExecutorID:      fmt.Sprintf("exec-%d", i),
			Status:          "connected",
			OwnerInstanceID: owner,
			LeaseExpiresAt:  pgtype.Timestamptz{Time: time.Now().Add(5 * time.Minute), Valid: true},
		}
	}

	store := &trackingStore{
		listExecsFunc: func(ctx context.Context, id pgtype.UUID) ([]gen.Executor, error) {
			return executors, nil
		},
	}

	dispatcher := &mockDispatcher{
		dispatchFunc: func(ctx context.Context, id pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, errors.New("no live executor connected")
		},
	}

	forwarder := &recordingPeerForwarder{}

	r := router.New(store, dispatcher)
	r.SetForwarder(forwarder, localInstID)

	reqMsg := &protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req-fleet"}
	_, err := r.Dispatch(ctx, "my-org", "my-app", reqMsg)
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	// Must deduplicate by owner instance: at most 1 GetInstance and 1 Forward per distinct owner (2 total)
	if store.getInstanceCalls > 2 {
		t.Errorf("expected at most 2 GetInstance calls, got %d", store.getInstanceCalls)
	}
	if forwarder.forwardCalls > 2 {
		t.Errorf("expected at most 2 Forward calls, got %d", forwarder.forwardCalls)
	}
}

// TestRouter_PeerForwarding_UnreachableInstanceBounded tests 3 executors on 1 unreachable instance.
func TestRouter_PeerForwarding_UnreachableInstanceBounded(t *testing.T) {
	ctx := context.Background()
	localInstID := testUUID(1)
	peer1 := testUUID(2)
	appID := testUUID(3)

	executors := make([]gen.Executor, 3)
	for i := range executors {
		executors[i] = gen.Executor{
			ApplicationID:   appID,
			ExecutorID:      fmt.Sprintf("exec-%d", i),
			Status:          "connected",
			OwnerInstanceID: peer1,
			LeaseExpiresAt:  pgtype.Timestamptz{Time: time.Now().Add(5 * time.Minute), Valid: true},
		}
	}

	store := &trackingStore{
		listExecsFunc: func(ctx context.Context, id pgtype.UUID) ([]gen.Executor, error) {
			return executors, nil
		},
	}

	dispatcher := &mockDispatcher{
		dispatchFunc: func(ctx context.Context, id pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, errors.New("no live executor connected")
		},
	}

	forwarder := &recordingPeerForwarder{
		forwardFunc: func(ctx context.Context, targetURL string, msg protocol.Message) (protocol.Message, error) {
			time.Sleep(10 * time.Millisecond)
			return nil, errors.New("dial tcp: connection refused")
		},
	}

	r := router.New(store, dispatcher)
	r.SetForwarder(forwarder, localInstID)

	reqMsg := &protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req-unreachable"}
	start := time.Now()
	_, err := r.Dispatch(ctx, "my-org", "my-app", reqMsg)
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected error, got nil")
	}

	// Exactly 1 forward attempt and 1 GetInstance call
	if store.getInstanceCalls != 1 {
		t.Errorf("expected exactly 1 GetInstance call, got %d", store.getInstanceCalls)
	}
	if forwarder.forwardCalls != 1 {
		t.Errorf("expected exactly 1 Forward call, got %d", forwarder.forwardCalls)
	}
	if elapsed > 1*time.Second {
		t.Errorf("expected dispatch to return within configured budget, took %v", elapsed)
	}
}

// TestRouter_PeerForwarding_StaleHeartbeatSkipped tests that an instance with stale heartbeat is skipped.
func TestRouter_PeerForwarding_StaleHeartbeatSkipped(t *testing.T) {
	ctx := context.Background()
	localInstID := testUUID(1)
	stalePeer := testUUID(2)
	appID := testUUID(3)

	store := &trackingStore{
		listExecsFunc: func(ctx context.Context, id pgtype.UUID) ([]gen.Executor, error) {
			return []gen.Executor{
				{
					ApplicationID:   appID,
					ExecutorID:      "exec-stale",
					Status:          "connected",
					OwnerInstanceID: stalePeer,
					LeaseExpiresAt:  pgtype.Timestamptz{Time: time.Now().Add(5 * time.Minute), Valid: true},
				},
			}, nil
		},
		getInstanceFunc: func(ctx context.Context, id pgtype.UUID) (gen.Instance, error) {
			return gen.Instance{
				ID:               id,
				AdvertiseAddress: "127.0.0.1",
				Port:             8090,
				// Heartbeat older than 2 minutes
				HeartbeatAt: pgtype.Timestamptz{Time: time.Now().Add(-5 * time.Minute), Valid: true},
			}, nil
		},
	}

	dispatcher := &mockDispatcher{
		dispatchFunc: func(ctx context.Context, id pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, errors.New("no live executor connected")
		},
	}

	forwarder := &recordingPeerForwarder{}

	r := router.New(store, dispatcher)
	r.SetForwarder(forwarder, localInstID)

	reqMsg := &protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req-stale"}
	_, err := r.Dispatch(ctx, "my-org", "my-app", reqMsg)
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	if forwarder.forwardCalls != 0 {
		t.Errorf("expected 0 forward calls for stale heartbeat peer, got %d", forwarder.forwardCalls)
	}
}

// TestRouter_PeerForwarding_CancelledContext tests that a cancelled context terminates immediately.
func TestRouter_PeerForwarding_CancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel before dispatch

	localInstID := testUUID(1)
	peer1 := testUUID(2)
	appID := testUUID(3)

	store := &trackingStore{
		listExecsFunc: func(ctx context.Context, id pgtype.UUID) ([]gen.Executor, error) {
			return []gen.Executor{
				{
					ApplicationID:   appID,
					ExecutorID:      "exec-cancelled",
					Status:          "connected",
					OwnerInstanceID: peer1,
					LeaseExpiresAt:  pgtype.Timestamptz{Time: time.Now().Add(5 * time.Minute), Valid: true},
				},
			}, nil
		},
	}

	dispatcher := &mockDispatcher{
		dispatchFunc: func(ctx context.Context, id pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, errors.New("no live executor connected")
		},
	}

	forwarder := &recordingPeerForwarder{}

	r := router.New(store, dispatcher)
	r.SetForwarder(forwarder, localInstID)

	reqMsg := &protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req-cancelled"}
	_, err := r.Dispatch(ctx, "my-org", "my-app", reqMsg)
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	if forwarder.forwardCalls != 0 {
		t.Errorf("expected 0 forward calls for cancelled context, got %d", forwarder.forwardCalls)
	}
}

func TestRouter_PeerForwarding_SchemeSupport(t *testing.T) {
	ctx := context.Background()
	localInstID := testUUID(1)
	peer1 := testUUID(2)
	appID := testUUID(3)

	store := &trackingStore{
		listExecsFunc: func(ctx context.Context, id pgtype.UUID) ([]gen.Executor, error) {
			return []gen.Executor{
				{
					ApplicationID:   appID,
					ExecutorID:      "exec-tls",
					Status:          "connected",
					OwnerInstanceID: peer1,
					LeaseExpiresAt:  pgtype.Timestamptz{Time: time.Now().Add(5 * time.Minute), Valid: true},
				},
			}, nil
		},
		getInstanceFunc: func(ctx context.Context, id pgtype.UUID) (gen.Instance, error) {
			return gen.Instance{
				ID:               peer1,
				AdvertiseAddress: "https://peer-tls.example.internal",
				Port:             8090,
				HeartbeatAt:      pgtype.Timestamptz{Time: time.Now(), Valid: true},
			}, nil
		},
	}

	dispatcher := &mockDispatcher{
		dispatchFunc: func(ctx context.Context, id pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, errors.New("no live executor connected")
		},
	}

	forwarder := &recordingPeerForwarder{}

	r := router.New(store, dispatcher)
	r.SetForwarder(forwarder, localInstID)

	reqMsg := &protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req-scheme"}
	_, _ = r.Dispatch(ctx, "my-org", "my-app", reqMsg)

	if len(forwarder.recordedTargets) == 0 {
		t.Fatal("expected at least 1 forward target recorded")
	}
	target := forwarder.recordedTargets[0]
	if !strings.HasPrefix(target, "https://") {
		t.Fatalf("expected forward target to use https scheme, got %s", target)
	}
}

func directTestRouter(t *testing.T, integration dataplane.Integration, dpDispatch func(context.Context, pgtype.UUID, protocol.Message) (protocol.Message, error), hubDispatch func(context.Context, pgtype.UUID, protocol.Message) (protocol.Message, error)) *router.DefaultRouter {
	t.Helper()
	orgID := testUUID(1)
	appID := testUUID(2)
	store := &mockStore{
		getOrgFunc: func(ctx context.Context, name string) (gen.Organisation, error) {
			return gen.Organisation{ID: orgID, Name: name}, nil
		},
		getAppFunc: func(ctx context.Context, arg gen.GetApplicationByNameParams) (gen.Application, error) {
			return gen.Application{ID: appID, OrganisationID: orgID, Name: arg.Name}, nil
		},
	}
	hub := &mockDispatcher{dispatchFunc: hubDispatch}
	r := router.New(store, hub)
	r.SetDataPlane(&mockDataPlaneManager{
		hasDataPlane: true,
		integration:  integration,
		onDispatch:   dpDispatch,
	})
	return r
}

func TestDispatch_DirectPrefersDatabase(t *testing.T) {
	dpRes := &protocol.ListWorkflowsResponse{Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req"}}
	r := directTestRouter(t, dataplane.IntegrationDirect,
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return dpRes, nil
		},
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			t.Fatal("hub should not be called when Direct mode succeeds")
			return nil, nil
		},
	)
	got, err := r.Dispatch(context.Background(), "acme", "billing", &protocol.ListWorkflowsRequest{Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != dpRes {
		t.Fatalf("expected data-plane response, got %v", got)
	}
}

func TestDispatch_DirectFallsThroughOnUnsupported(t *testing.T) {
	hubRes := &protocol.ListWorkflowsResponse{Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req"}}
	r := directTestRouter(t, dataplane.IntegrationDirect,
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, fmt.Errorf("%w: %s", dataplane.ErrUnsupportedOperation, msg.GetMessageType())
		},
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return hubRes, nil
		},
	)
	got, err := r.Dispatch(context.Background(), "acme", "billing", &protocol.ListWorkflowsRequest{Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != hubRes {
		t.Fatalf("expected hub response, got %v", got)
	}
}

func TestDispatch_DirectExplainsExecutorOnlyOperations(t *testing.T) {
	messageTypes := []protocol.MessageType{
		protocol.MessageTypeGetWorkflowEvents,
		protocol.MessageTypeGetWorkflowNotifications,
		protocol.MessageTypeGetWorkflowStreams,
		protocol.MessageTypeExportWorkflow,
		protocol.MessageTypeImportWorkflow,
	}
	for _, messageType := range messageTypes {
		t.Run(string(messageType), func(t *testing.T) {
			r := directTestRouter(t, dataplane.IntegrationDirect,
				func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
					return nil, fmt.Errorf("%w: %s", dataplane.ErrUnsupportedOperation, msg.GetMessageType())
				},
				func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
					return nil, errors.New("no live executor connected")
				},
			)
			_, err := r.Dispatch(context.Background(), "acme", "billing", &protocol.Envelope{
				Type:      messageType,
				RequestID: "req",
			})
			if !errors.Is(err, router.ErrNoLiveExecutor) {
				t.Fatalf("expected ErrNoLiveExecutor, got %v", err)
			}
			if reason := dataplane.NonDatabaseReason(messageType); reason == "" || !strings.Contains(err.Error(), reason) {
				t.Fatalf("expected the executor-only reason in %q", err)
			}
		})
	}
}

func TestDispatch_DirectImportFallsThroughToLiveExecutor(t *testing.T) {
	hubRes := &protocol.ImportWorkflowResponse{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeImportWorkflow, RequestID: "req"},
	}
	r := directTestRouter(t, dataplane.IntegrationDirect,
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, fmt.Errorf("%w: %s", dataplane.ErrUnsupportedOperation, msg.GetMessageType())
		},
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return hubRes, nil
		},
	)
	got, err := r.Dispatch(context.Background(), "acme", "billing", &protocol.ImportWorkflowRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeImportWorkflow, RequestID: "req"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != hubRes {
		t.Fatalf("expected the live executor response, got %v", got)
	}
}

func TestDispatch_AttachedIgnoresDatabase(t *testing.T) {
	hubRes := &protocol.ListWorkflowsResponse{Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req"}}
	r := directTestRouter(t, dataplane.IntegrationAttached,
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			t.Fatal("data plane should not be called in Attached mode")
			return nil, nil
		},
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return hubRes, nil
		},
	)
	got, err := r.Dispatch(context.Background(), "acme", "billing", &protocol.ListWorkflowsRequest{Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != hubRes {
		t.Fatalf("expected hub response, got %v", got)
	}
}

func TestDispatch_DirectRetriesHubOnDatabaseFailure(t *testing.T) {
	hubRes := &protocol.ListWorkflowsResponse{Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req"}}
	r := directTestRouter(t, dataplane.IntegrationDirect,
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, errors.New("database is down")
		},
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return hubRes, nil
		},
	)
	got, err := r.Dispatch(context.Background(), "acme", "billing", &protocol.ListWorkflowsRequest{Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != hubRes {
		t.Fatalf("expected hub response, got %v", got)
	}
}

func TestDispatch_DirectSurfacesDatabaseFailureWhenNoExecutor(t *testing.T) {
	r := directTestRouter(t, dataplane.IntegrationDirect,
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, errors.New("database is down")
		},
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, errors.New("no live executor connected")
		},
	)
	_, err := r.Dispatch(context.Background(), "acme", "billing", &protocol.ListWorkflowsRequest{Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req"}})
	if !errors.Is(err, router.ErrDataPlaneUnavailable) {
		t.Fatalf("expected ErrDataPlaneUnavailable, got %v", err)
	}
}

func TestDispatch_DirectReadOnlyMutationIsTerminal(t *testing.T) {
	hubCalled := false
	r := directTestRouter(t, dataplane.IntegrationDirect,
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, dataplane.ErrReadOnlyMode
		},
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			hubCalled = true
			return &protocol.CancelWorkflowResponse{Success: true}, nil
		},
	)
	_, err := r.Dispatch(context.Background(), "acme", "billing", &protocol.CancelWorkflowRequest{
		Envelope:   protocol.Envelope{Type: protocol.MessageTypeCancel, RequestID: "cancel"},
		WorkflowID: "wf-1",
	})
	if !errors.Is(err, router.ErrReadOnlyMode) {
		t.Fatalf("expected ErrReadOnlyMode, got %v", err)
	}
	if hubCalled {
		t.Fatal("read-only mutation must not fall through to the executor")
	}
}

func TestDispatch_DirectMutationFailureIsNotRetried(t *testing.T) {
	hubCalled := false
	r := directTestRouter(t, dataplane.IntegrationDirect,
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, errors.New("database is down")
		},
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			hubCalled = true
			return &protocol.CancelWorkflowResponse{Success: true}, nil
		},
	)
	_, err := r.Dispatch(context.Background(), "acme", "billing", &protocol.CancelWorkflowRequest{
		Envelope:   protocol.Envelope{Type: protocol.MessageTypeCancel, RequestID: "cancel"},
		WorkflowID: "wf-1",
	})
	if !errors.Is(err, router.ErrDataPlaneUnavailable) {
		t.Fatalf("expected ErrDataPlaneUnavailable, got %v", err)
	}
	if hubCalled {
		t.Fatal("a failed mutation must not be retried over the socket")
	}
}

func TestDispatch_DirectNotFoundIsTerminal(t *testing.T) {
	hubCalled := false
	r := directTestRouter(t, dataplane.IntegrationDirect,
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, errors.New("schedule not found")
		},
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			hubCalled = true
			return &protocol.GetScheduleResponse{}, nil
		},
	)
	got, err := r.Dispatch(context.Background(), "acme", "billing", &protocol.GetScheduleRequest{
		Envelope:     protocol.Envelope{Type: protocol.MessageTypeGetSchedule, RequestID: "get"},
		ScheduleName: "missing",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	resp, ok := got.(*protocol.GetScheduleResponse)
	if !ok || resp.Output != nil {
		t.Fatalf("expected an empty schedule response, got %#v", got)
	}
	if hubCalled {
		t.Fatal("a direct not-found must not fall through to the executor")
	}
}

func TestDispatch_DirectReadOnlyUnsupportedMutationIsTerminal(t *testing.T) {
	hubCalled := false
	r := directTestRouter(t, dataplane.IntegrationDirect,
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, dataplane.ErrReadOnlyMode
		},
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			hubCalled = true
			return &protocol.ForkFromFailureResponse{}, nil
		},
	)
	_, err := r.Dispatch(context.Background(), "acme", "billing", &protocol.ForkFromFailureRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeForkFromFailure, RequestID: "fork-failure"},
		Body:     protocol.ForkFromFailureRequestBody{WorkflowIDs: []string{"wf-1"}},
	})
	if !errors.Is(err, router.ErrReadOnlyMode) {
		t.Fatalf("expected ErrReadOnlyMode, got %v", err)
	}
	if hubCalled {
		t.Fatal("a read-only unsupported mutation must not fall through to the executor")
	}
}

func TestWriteOperations_Routing(t *testing.T) {
	orgID := testUUID(1)
	appID := testUUID(2)

	store := &mockStore{
		getOrgFunc: func(ctx context.Context, name string) (gen.Organisation, error) {
			return gen.Organisation{ID: orgID, Name: name}, nil
		},
		getAppFunc: func(ctx context.Context, arg gen.GetApplicationByNameParams) (gen.Application, error) {
			return gen.Application{ID: appID, OrganisationID: orgID, Name: arg.Name}, nil
		},
	}
	hub := &mockDispatcher{
		dispatchFunc: func(ctx context.Context, id pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			t.Fatal("write operations must not be retried over an executor socket")
			return nil, nil
		},
	}

	payload := []byte(`{"order":42}`)

	t.Run("direct enqueue", func(t *testing.T) {
		var got dataplane.EnqueueWorkflowInput
		dp := &mockDataPlaneManager{
			hasDataPlane: true,
			integration:  dataplane.IntegrationDirect,
			onEnqueue: func(ctx context.Context, id pgtype.UUID, input dataplane.EnqueueWorkflowInput) (dataplane.EnqueueWorkflowResult, error) {
				if id != appID {
					t.Fatalf("expected app ID %v, got %v", appID, id)
				}
				got = input
				return dataplane.EnqueueWorkflowResult{WorkflowID: "wf-direct"}, nil
			},
		}
		r := router.New(store, hub)
		r.SetDataPlane(dp)
		ctx, tracker := router.ContextWithServedFromTracker(context.Background())

		res, err := r.EnqueueWorkflow(ctx, "my-org", "my-app", dataplane.EnqueueWorkflowInput{
			WorkflowName: "orders",
			QueueName:    "orders-q",
			Payload:      payload,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if res.WorkflowID != "wf-direct" {
			t.Fatalf("expected wf-direct, got %q", res.WorkflowID)
		}
		if string(got.Payload) != string(payload) {
			t.Fatalf("payload changed: %s", got.Payload)
		}
		if tracker.Source != "database" {
			t.Fatalf("expected served_from database, got %q", tracker.Source)
		}
	})

	t.Run("hybrid send", func(t *testing.T) {
		var got dataplane.SendWorkflowMessageInput
		dp := &mockDataPlaneManager{
			hasDataPlane: true,
			integration:  dataplane.IntegrationHybrid,
			onSend: func(ctx context.Context, id pgtype.UUID, input dataplane.SendWorkflowMessageInput) error {
				got = input
				return nil
			},
		}
		r := router.New(store, hub)
		r.SetDataPlane(dp)

		err := r.SendWorkflowMessage(context.Background(), "my-org", "my-app", dataplane.SendWorkflowMessageInput{
			DestinationID: "wf-1",
			Topic:         "orders",
			Payload:       payload,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.DestinationID != "wf-1" || string(got.Payload) != string(payload) {
			t.Fatalf("send input changed: %+v", got)
		}
	})

	t.Run("direct attributes and bulk rewind", func(t *testing.T) {
		var gotAttr dataplane.SetWorkflowAttributesInput
		var gotRewind dataplane.RewindWorkflowsInput
		dp := &mockDataPlaneManager{
			hasDataPlane: true,
			integration:  dataplane.IntegrationDirect,
			onSetAttr: func(ctx context.Context, id pgtype.UUID, input dataplane.SetWorkflowAttributesInput) error {
				if id != appID {
					t.Fatalf("expected app ID %v, got %v", appID, id)
				}
				gotAttr = input
				return nil
			},
			onRewind: func(ctx context.Context, id pgtype.UUID, input dataplane.RewindWorkflowsInput) error {
				if id != appID {
					t.Fatalf("expected app ID %v, got %v", appID, id)
				}
				gotRewind = input
				return nil
			},
		}
		r := router.New(store, hub)
		r.SetDataPlane(dp)
		ctx, tracker := router.ContextWithServedFromTracker(context.Background())

		attrInput := dataplane.SetWorkflowAttributesInput{WorkflowID: "wf-1", Attributes: map[string]any{"team": "payments"}, Merge: true}
		if err := r.SetWorkflowAttributes(ctx, "my-org", "my-app", attrInput); err != nil {
			t.Fatalf("unexpected attributes error: %v", err)
		}
		if gotAttr.WorkflowID != "wf-1" || !gotAttr.Merge || gotAttr.Attributes["team"] != "payments" {
			t.Fatalf("attributes input changed: %+v", gotAttr)
		}

		rewindInput := dataplane.RewindWorkflowsInput{WorkflowIDs: []string{"wf-1", "wf-2"}, StartSteps: []int{0, 4}}
		if err := r.RewindWorkflows(ctx, "my-org", "my-app", rewindInput); err != nil {
			t.Fatalf("unexpected bulk rewind error: %v", err)
		}
		if len(gotRewind.WorkflowIDs) != 2 || gotRewind.StartSteps[1] != 4 {
			t.Fatalf("bulk rewind input changed: %+v", gotRewind)
		}
		if tracker.Source != "database" {
			t.Fatalf("expected served_from database, got %q", tracker.Source)
		}
	})

	t.Run("attached refuses", func(t *testing.T) {
		dp := &mockDataPlaneManager{
			hasDataPlane: true,
			integration:  dataplane.IntegrationAttached,
		}
		r := router.New(store, hub)
		r.SetDataPlane(dp)

		err := r.SendWorkflowMessage(context.Background(), "my-org", "my-app", dataplane.SendWorkflowMessageInput{
			DestinationID: "wf-1",
			Payload:       payload,
		})
		if !errors.Is(err, router.ErrOperationUnsupported) {
			t.Fatalf("expected ErrOperationUnsupported, got %v", err)
		}
		if err := r.SetWorkflowAttributes(context.Background(), "my-org", "my-app", dataplane.SetWorkflowAttributesInput{
			WorkflowID: "wf-1",
			Attributes: map[string]any{"team": "payments"},
		}); !errors.Is(err, router.ErrOperationUnsupported) {
			t.Fatalf("expected ErrOperationUnsupported for attributes, got %v", err)
		}
		if err := r.RewindWorkflows(context.Background(), "my-org", "my-app", dataplane.RewindWorkflowsInput{
			WorkflowIDs: []string{"wf-1"},
			StartSteps:  []int{0},
		}); !errors.Is(err, router.ErrOperationUnsupported) {
			t.Fatalf("expected ErrOperationUnsupported for bulk rewind, got %v", err)
		}
	})

	t.Run("read-only fails closed", func(t *testing.T) {
		dp := &mockDataPlaneManager{
			hasDataPlane: true,
			integration:  dataplane.IntegrationDirect,
			onEnqueue: func(ctx context.Context, id pgtype.UUID, input dataplane.EnqueueWorkflowInput) (dataplane.EnqueueWorkflowResult, error) {
				return dataplane.EnqueueWorkflowResult{}, dataplane.ErrReadOnlyMode
			},
		}
		r := router.New(store, hub)
		r.SetDataPlane(dp)

		_, err := r.EnqueueWorkflow(context.Background(), "my-org", "my-app", dataplane.EnqueueWorkflowInput{
			WorkflowName: "orders",
			QueueName:    "orders-q",
			Payload:      payload,
		})
		if !errors.Is(err, router.ErrReadOnlyMode) {
			t.Fatalf("expected ErrReadOnlyMode, got %v", err)
		}
	})

	t.Run("hybrid attributes and bulk rewind use the database", func(t *testing.T) {
		var attributeCalls, rewindCalls int
		dp := &mockDataPlaneManager{
			hasDataPlane: true,
			integration:  dataplane.IntegrationHybrid,
			onSetAttr: func(ctx context.Context, id pgtype.UUID, input dataplane.SetWorkflowAttributesInput) error {
				attributeCalls++
				return nil
			},
			onRewind: func(ctx context.Context, id pgtype.UUID, input dataplane.RewindWorkflowsInput) error {
				rewindCalls++
				return nil
			},
		}
		r := router.New(store, hub)
		r.SetDataPlane(dp)

		if err := r.SetWorkflowAttributes(context.Background(), "my-org", "my-app", dataplane.SetWorkflowAttributesInput{
			WorkflowID: "wf-1",
			Attributes: map[string]any{"team": "payments"},
		}); err != nil {
			t.Fatalf("unexpected attributes error: %v", err)
		}
		if err := r.RewindWorkflows(context.Background(), "my-org", "my-app", dataplane.RewindWorkflowsInput{
			WorkflowIDs: []string{"wf-1"},
			StartSteps:  []int{0},
		}); err != nil {
			t.Fatalf("unexpected bulk rewind error: %v", err)
		}
		if attributeCalls != 1 || rewindCalls != 1 {
			t.Fatalf("expected one database call each, got attributes=%d rewind=%d", attributeCalls, rewindCalls)
		}
	})

	t.Run("no data plane refuses", func(t *testing.T) {
		r := router.New(store, hub)
		err := r.SendWorkflowMessage(context.Background(), "my-org", "my-app", dataplane.SendWorkflowMessageInput{
			DestinationID: "wf-1",
			Payload:       payload,
		})
		if !errors.Is(err, router.ErrOperationUnsupported) {
			t.Fatalf("expected ErrOperationUnsupported, got %v", err)
		}
		if err := r.SetWorkflowAttributes(context.Background(), "my-org", "my-app", dataplane.SetWorkflowAttributesInput{
			WorkflowID: "wf-1",
			Attributes: map[string]any{"team": "payments"},
		}); !errors.Is(err, router.ErrOperationUnsupported) {
			t.Fatalf("expected ErrOperationUnsupported for attributes, got %v", err)
		}
		if err := r.RewindWorkflows(context.Background(), "my-org", "my-app", dataplane.RewindWorkflowsInput{
			WorkflowIDs: []string{"wf-1"},
			StartSteps:  []int{0},
		}); !errors.Is(err, router.ErrOperationUnsupported) {
			t.Fatalf("expected ErrOperationUnsupported for bulk rewind, got %v", err)
		}
	})
}

func TestGetWorkflowEvent_Routing(t *testing.T) {
	orgID := testUUID(1)
	appID := testUUID(2)

	store := &mockStore{
		getOrgFunc: func(ctx context.Context, name string) (gen.Organisation, error) {
			return gen.Organisation{ID: orgID, Name: name}, nil
		},
		getAppFunc: func(ctx context.Context, arg gen.GetApplicationByNameParams) (gen.Application, error) {
			return gen.Application{ID: appID, OrganisationID: orgID, Name: arg.Name}, nil
		},
	}
	hub := &mockDispatcher{
		dispatchFunc: func(ctx context.Context, id pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			t.Fatal("event lookup must not use an executor")
			return nil, nil
		},
	}

	t.Run("direct reads an event in read-only mode", func(t *testing.T) {
		want := dataplane.WorkflowEvent{Key: "status", Value: map[string]any{"ready": true}}
		dp := &mockDataPlaneManager{
			hasDataPlane: true,
			integration:  dataplane.IntegrationDirect,
			onGetEvent: func(ctx context.Context, id pgtype.UUID, workflowID, key string) (dataplane.WorkflowEvent, error) {
				if id != appID || workflowID != "wf-1" || key != "status" {
					t.Fatalf("unexpected arguments: id=%v workflow=%q key=%q", id, workflowID, key)
				}
				return want, nil
			},
		}
		r := router.New(store, hub)
		r.SetDataPlane(dp)
		ctx, tracker := router.ContextWithServedFromTracker(context.Background())

		got, err := r.GetWorkflowEvent(ctx, "my-org", "my-app", "wf-1", "status")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		value, ok := got.Value.(map[string]any)
		if got.Key != "status" || !ok || value["ready"] != true {
			t.Fatalf("unexpected event: %+v", got)
		}
		if tracker.Source != "database" {
			t.Fatalf("expected served_from database, got %q", tracker.Source)
		}
	})

	t.Run("attached refuses", func(t *testing.T) {
		dp := &mockDataPlaneManager{hasDataPlane: true, integration: dataplane.IntegrationAttached}
		r := router.New(store, hub)
		r.SetDataPlane(dp)

		_, err := r.GetWorkflowEvent(context.Background(), "my-org", "my-app", "wf-1", "status")
		if !errors.Is(err, router.ErrOperationUnsupported) {
			t.Fatalf("expected ErrOperationUnsupported, got %v", err)
		}
	})

	t.Run("no data plane refuses", func(t *testing.T) {
		r := router.New(store, hub)
		_, err := r.GetWorkflowEvent(context.Background(), "my-org", "my-app", "wf-1", "status")
		if !errors.Is(err, router.ErrOperationUnsupported) {
			t.Fatalf("expected ErrOperationUnsupported, got %v", err)
		}
	})

	t.Run("not found is terminal", func(t *testing.T) {
		dp := &mockDataPlaneManager{
			hasDataPlane: true,
			integration:  dataplane.IntegrationDirect,
			onGetEvent: func(context.Context, pgtype.UUID, string, string) (dataplane.WorkflowEvent, error) {
				return dataplane.WorkflowEvent{}, dataplane.ErrEventNotFound
			},
		}
		r := router.New(store, hub)
		r.SetDataPlane(dp)

		_, err := r.GetWorkflowEvent(context.Background(), "my-org", "my-app", "wf-1", "status")
		if !errors.Is(err, router.ErrEventNotFound) {
			t.Fatalf("expected ErrEventNotFound, got %v", err)
		}
		if !strings.Contains(err.Error(), `event "status" not found for workflow wf-1`) {
			t.Fatalf("expected a clear not-found detail, got %q", err)
		}
	})

	t.Run("database failure is unavailable", func(t *testing.T) {
		dp := &mockDataPlaneManager{
			hasDataPlane: true,
			integration:  dataplane.IntegrationDirect,
			onGetEvent: func(context.Context, pgtype.UUID, string, string) (dataplane.WorkflowEvent, error) {
				return dataplane.WorkflowEvent{}, errors.New("connection refused")
			},
		}
		r := router.New(store, hub)
		r.SetDataPlane(dp)

		_, err := r.GetWorkflowEvent(context.Background(), "my-org", "my-app", "wf-1", "status")
		if !errors.Is(err, router.ErrDataPlaneUnavailable) {
			t.Fatalf("expected ErrDataPlaneUnavailable, got %v", err)
		}
	})
}

func TestDispatch_DirectSchemaGuardIsTerminal(t *testing.T) {
	hubCalled := false
	r := directTestRouter(t, dataplane.IntegrationDirect,
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, dataplane.ErrUnsupportedSchema
		},
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			hubCalled = true
			return &protocol.CancelWorkflowResponse{Success: true}, nil
		},
	)
	_, err := r.Dispatch(context.Background(), "acme", "billing", &protocol.CancelWorkflowRequest{
		Envelope:   protocol.Envelope{Type: protocol.MessageTypeCancel, RequestID: "cancel"},
		WorkflowID: "wf-1",
	})
	if !errors.Is(err, router.ErrUnsupportedSchema) {
		t.Fatalf("expected ErrUnsupportedSchema, got %v", err)
	}
	if hubCalled {
		t.Fatal("schema-guarded mutation must not fall through to the executor")
	}
}

// TestDispatch_DirectShardingIsTerminal proves a poisoned Direct read never
// falls back to a live executor: the executor could serve a different tenant's
// view of a workflow ID that is only unique per shard.
func TestDispatch_DirectShardingIsTerminal(t *testing.T) {
	hubCalled := false
	r := directTestRouter(t, dataplane.IntegrationDirect,
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, dataplane.ErrUnsupportedSharding
		},
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			hubCalled = true
			return &protocol.ListWorkflowsResponse{Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows}}, nil
		},
	)
	_, err := r.Dispatch(context.Background(), "acme", "billing", &protocol.ListWorkflowsRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "list"},
	})
	if !errors.Is(err, router.ErrUnsupportedSharding) {
		t.Fatalf("expected ErrUnsupportedSharding, got %v", err)
	}
	if hubCalled {
		t.Fatal("a poisoned Direct read must not fall through to the executor")
	}
}

// TestDispatch_DirectUnverifiedArchiveIsTerminal proves a refused delete is
// not retried over an executor socket.
func TestDispatch_DirectUnverifiedArchiveIsTerminal(t *testing.T) {
	hubCalled := false
	r := directTestRouter(t, dataplane.IntegrationDirect,
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			return nil, dataplane.ErrUnverifiedArchiveState
		},
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			hubCalled = true
			return &protocol.DeleteWorkflowResponse{Success: true}, nil
		},
	)
	_, err := r.Dispatch(context.Background(), "acme", "billing", &protocol.DeleteWorkflowRequest{
		Envelope:   protocol.Envelope{Type: protocol.MessageTypeDelete, RequestID: "delete"},
		WorkflowID: "wf-1",
	})
	if !errors.Is(err, router.ErrUnverifiedArchiveState) {
		t.Fatalf("expected ErrUnverifiedArchiveState, got %v", err)
	}
	if hubCalled {
		t.Fatal("an unverified delete must not fall through to the executor")
	}
}

func TestDispatch_DirectSchemaGuardReadsAllowed(t *testing.T) {
	hubCalled := false
	r := directTestRouter(t, dataplane.IntegrationDirect,
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			// Schema guard passes for reads; the mock returns success.
			return &protocol.ListWorkflowsResponse{Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req"}}, nil
		},
		func(ctx context.Context, appID pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			hubCalled = true
			return nil, nil
		},
	)
	got, err := r.Dispatch(context.Background(), "acme", "billing", &protocol.ListWorkflowsRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == nil {
		t.Fatal("expected a response for a read on unsupported schema")
	}
	if hubCalled {
		t.Fatal("read should be served by data-plane, not hub")
	}
}

func TestWriteOperations_SchemaGuard(t *testing.T) {
	orgID := testUUID(1)
	appID := testUUID(2)

	store := &mockStore{
		getOrgFunc: func(ctx context.Context, name string) (gen.Organisation, error) {
			return gen.Organisation{ID: orgID, Name: name}, nil
		},
		getAppFunc: func(ctx context.Context, arg gen.GetApplicationByNameParams) (gen.Application, error) {
			return gen.Application{ID: appID, OrganisationID: orgID, Name: arg.Name}, nil
		},
	}
	hub := &mockDispatcher{
		dispatchFunc: func(ctx context.Context, id pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			t.Fatal("write operations must not be retried over an executor socket")
			return nil, nil
		},
	}

	t.Run("direct enqueue schema guard", func(t *testing.T) {
		dp := &mockDataPlaneManager{
			hasDataPlane: true,
			integration:  dataplane.IntegrationDirect,
			onEnqueue: func(ctx context.Context, id pgtype.UUID, input dataplane.EnqueueWorkflowInput) (dataplane.EnqueueWorkflowResult, error) {
				return dataplane.EnqueueWorkflowResult{}, dataplane.ErrUnsupportedSchema
			},
		}
		r := router.New(store, hub)
		r.SetDataPlane(dp)

		_, err := r.EnqueueWorkflow(context.Background(), "my-org", "my-app", dataplane.EnqueueWorkflowInput{
			WorkflowName: "orders",
			QueueName:    "orders-q",
			Payload:      []byte(`{"order":42}`),
		})
		if !errors.Is(err, router.ErrUnsupportedSchema) {
			t.Fatalf("expected ErrUnsupportedSchema, got %v", err)
		}
	})

	t.Run("direct send schema guard", func(t *testing.T) {
		dp := &mockDataPlaneManager{
			hasDataPlane: true,
			integration:  dataplane.IntegrationDirect,
			onSend: func(ctx context.Context, id pgtype.UUID, input dataplane.SendWorkflowMessageInput) error {
				return dataplane.ErrUnsupportedSchema
			},
		}
		r := router.New(store, hub)
		r.SetDataPlane(dp)

		err := r.SendWorkflowMessage(context.Background(), "my-org", "my-app", dataplane.SendWorkflowMessageInput{
			DestinationID: "wf-1",
			Topic:         "orders",
			Payload:       []byte(`{"status": "ready"}`),
		})
		if !errors.Is(err, router.ErrUnsupportedSchema) {
			t.Fatalf("expected ErrUnsupportedSchema, got %v", err)
		}
	})

	t.Run("direct attribute and bulk rewind schema guard", func(t *testing.T) {
		dp := &mockDataPlaneManager{
			hasDataPlane: true,
			integration:  dataplane.IntegrationDirect,
			onSetAttr: func(ctx context.Context, id pgtype.UUID, input dataplane.SetWorkflowAttributesInput) error {
				return dataplane.ErrUnsupportedSchema
			},
			onRewind: func(ctx context.Context, id pgtype.UUID, input dataplane.RewindWorkflowsInput) error {
				return dataplane.ErrUnsupportedSharding
			},
		}
		r := router.New(store, hub)
		r.SetDataPlane(dp)

		if err := r.SetWorkflowAttributes(context.Background(), "my-org", "my-app", dataplane.SetWorkflowAttributesInput{
			WorkflowID: "wf-1",
			Attributes: map[string]any{"team": "payments"},
		}); !errors.Is(err, router.ErrUnsupportedSchema) {
			t.Fatalf("expected ErrUnsupportedSchema, got %v", err)
		}
		if err := r.RewindWorkflows(context.Background(), "my-org", "my-app", dataplane.RewindWorkflowsInput{
			WorkflowIDs: []string{"wf-1"},
			StartSteps:  []int{0},
		}); !errors.Is(err, router.ErrUnsupportedSharding) {
			t.Fatalf("expected ErrUnsupportedSharding, got %v", err)
		}
	})
}

func TestWorkflowExtensionErrorMapping(t *testing.T) {
	orgID := testUUID(1)
	appID := testUUID(2)
	store := &mockStore{
		getOrgFunc: func(ctx context.Context, name string) (gen.Organisation, error) {
			return gen.Organisation{ID: orgID, Name: name}, nil
		},
		getAppFunc: func(ctx context.Context, arg gen.GetApplicationByNameParams) (gen.Application, error) {
			return gen.Application{ID: appID, OrganisationID: orgID, Name: arg.Name}, nil
		},
	}
	hub := &mockDispatcher{
		dispatchFunc: func(ctx context.Context, id pgtype.UUID, msg protocol.Message) (protocol.Message, error) {
			t.Fatal("workflow extensions must not use an executor")
			return nil, nil
		},
	}
	tests := []struct {
		name  string
		dpErr error
		want  error
	}{
		{name: "missing workflow", dpErr: dataplane.ErrWorkflowNotFound, want: router.ErrWorkflowNotFound},
		{name: "workflow conflict", dpErr: dataplane.ErrWorkflowConflict, want: router.ErrWorkflowConflict},
		{name: "availability failure", dpErr: errors.New("connection refused"), want: router.ErrDataPlaneUnavailable},
		{name: "statement timeout", dpErr: context.DeadlineExceeded, want: router.ErrExecutorTimeout},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dp := &mockDataPlaneManager{
				hasDataPlane: true,
				integration:  dataplane.IntegrationDirect,
				onSetAttr: func(context.Context, pgtype.UUID, dataplane.SetWorkflowAttributesInput) error {
					return tc.dpErr
				},
				onRewind: func(context.Context, pgtype.UUID, dataplane.RewindWorkflowsInput) error {
					return tc.dpErr
				},
			}
			r := router.New(store, hub)
			r.SetDataPlane(dp)

			attrErr := r.SetWorkflowAttributes(context.Background(), "my-org", "my-app", dataplane.SetWorkflowAttributesInput{
				WorkflowID: "wf-1",
				Attributes: map[string]any{"team": "payments"},
			})
			if !errors.Is(attrErr, tc.want) {
				t.Fatalf("attributes: expected %v, got %v", tc.want, attrErr)
			}
			rewindErr := r.RewindWorkflows(context.Background(), "my-org", "my-app", dataplane.RewindWorkflowsInput{
				WorkflowIDs: []string{"wf-1"},
				StartSteps:  []int{0},
			})
			if !errors.Is(rewindErr, tc.want) {
				t.Fatalf("bulk rewind: expected %v, got %v", tc.want, rewindErr)
			}
			if !errors.Is(tc.want, router.ErrDataPlaneUnavailable) {
				if errors.Is(attrErr, router.ErrDataPlaneUnavailable) || errors.Is(rewindErr, router.ErrDataPlaneUnavailable) {
					t.Fatalf("workflow refusal must not become a data-plane availability error: %v / %v", attrErr, rewindErr)
				}
			}
		})
	}
}
