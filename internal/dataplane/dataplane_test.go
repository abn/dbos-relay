package dataplane_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/abn/relay/internal/dataplane"
	"github.com/abn/relay/internal/protocol"
)

type mockClient struct {
	onDispatch    func(ctx context.Context, msg protocol.Message) (protocol.Message, error)
	onGetEvent    func(ctx context.Context, workflowID, key string) (dataplane.WorkflowEvent, error)
	onEnqueue     func(ctx context.Context, input dataplane.EnqueueWorkflowInput) (dataplane.EnqueueWorkflowResult, error)
	onSend        func(ctx context.Context, input dataplane.SendWorkflowMessageInput) error
	onSetAttr     func(ctx context.Context, input dataplane.SetWorkflowAttributesInput) error
	onRewindBatch func(ctx context.Context, input dataplane.RewindWorkflowsInput) error
	onRecover     func(ctx context.Context, executorIDs []string, appVersion string) ([]string, error)
	closed        bool
}

func (m *mockClient) Dispatch(ctx context.Context, msg protocol.Message) (protocol.Message, error) {
	if m.onDispatch != nil {
		return m.onDispatch(ctx, msg)
	}
	return nil, nil
}

func (m *mockClient) GetEvent(ctx context.Context, workflowID, key string) (dataplane.WorkflowEvent, error) {
	if m.onGetEvent != nil {
		return m.onGetEvent(ctx, workflowID, key)
	}
	return dataplane.WorkflowEvent{Key: key}, nil
}

func (m *mockClient) Enqueue(ctx context.Context, input dataplane.EnqueueWorkflowInput) (dataplane.EnqueueWorkflowResult, error) {
	if m.onEnqueue != nil {
		return m.onEnqueue(ctx, input)
	}
	return dataplane.EnqueueWorkflowResult{WorkflowID: "wf-enqueue"}, nil
}

func (m *mockClient) Send(ctx context.Context, input dataplane.SendWorkflowMessageInput) error {
	if m.onSend != nil {
		return m.onSend(ctx, input)
	}
	return nil
}

func (m *mockClient) SetWorkflowAttributes(ctx context.Context, input dataplane.SetWorkflowAttributesInput) error {
	if m.onSetAttr != nil {
		return m.onSetAttr(ctx, input)
	}
	return errors.New("unexpected call to SetWorkflowAttributes")
}

func (m *mockClient) RewindWorkflows(ctx context.Context, input dataplane.RewindWorkflowsInput) error {
	if m.onRewindBatch != nil {
		return m.onRewindBatch(ctx, input)
	}
	return errors.New("unexpected call to RewindWorkflows")
}

func (m *mockClient) Recover(ctx context.Context, executorIDs []string, appVersion string) ([]string, error) {
	if m.onRecover != nil {
		return m.onRecover(ctx, executorIDs, appVersion)
	}
	return executorIDs, nil
}

func (m *mockClient) HasPendingWorkflows(ctx context.Context, executorID, appVersion string) (bool, error) {
	return false, nil
}

func (m *mockClient) Close() error {
	m.closed = true
	return nil
}

func TestManager_LifecycleAndDispatch(t *testing.T) {
	appID := pgtype.UUID{Bytes: [16]byte{1, 2, 3}, Valid: true}
	mock := &mockClient{
		onDispatch: func(ctx context.Context, msg protocol.Message) (protocol.Message, error) {
			return &protocol.ListWorkflowsResponse{
				Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req-1"},
			}, nil
		},
	}

	mgr := dataplane.NewManager(func(cfg dataplane.AppConfig) (dataplane.Client, error) {
		return mock, nil
	})

	// Before registration
	if mgr.HasDataPlane(appID) {
		t.Fatalf("expected HasDataPlane to be false before registration")
	}

	// Register with read-only mode
	err := mgr.RegisterApp(dataplane.AppConfig{
		ApplicationID: appID,
		DatabaseURL:   "postgres://localhost:5432/test",
		Mode:          dataplane.ModeRead,
	})
	if err != nil {
		t.Fatalf("RegisterApp failed: %v", err)
	}

	if !mgr.HasDataPlane(appID) {
		t.Fatalf("expected HasDataPlane to be true after registration")
	}

	mode, ok := mgr.GetMode(appID)
	if !ok || mode != dataplane.ModeRead {
		t.Fatalf("expected mode read, got %s", mode)
	}

	// Read dispatch succeeds
	readMsg := &protocol.ListWorkflowsRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req-1"},
	}
	res, err := mgr.Dispatch(context.Background(), appID, readMsg)
	if err != nil {
		t.Fatalf("expected read dispatch to succeed, got %v", err)
	}
	if res.GetMessageType() != protocol.MessageTypeListWorkflows {
		t.Fatalf("expected ListWorkflowsResponse, got %s", res.GetMessageType())
	}

	// Mutation dispatch in read-only mode fails with ErrReadOnlyMode
	mutMsg := &protocol.CancelWorkflowRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeCancel, RequestID: "req-2"},
	}
	_, err = mgr.Dispatch(context.Background(), appID, mutMsg)
	if !errors.Is(err, dataplane.ErrReadOnlyMode) {
		t.Fatalf("expected ErrReadOnlyMode, got %v", err)
	}

	// Re-register with read-write mode
	err = mgr.RegisterApp(dataplane.AppConfig{
		ApplicationID: appID,
		DatabaseURL:   "postgres://localhost:5432/test",
		Mode:          dataplane.ModeReadWrite,
	})
	if err != nil {
		t.Fatalf("re-register failed: %v", err)
	}

	mock.onDispatch = func(ctx context.Context, msg protocol.Message) (protocol.Message, error) {
		return &protocol.CancelWorkflowResponse{
			Envelope: protocol.Envelope{Type: protocol.MessageTypeCancel, RequestID: "req-2"},
			Success:  true,
		}, nil
	}

	res, err = mgr.Dispatch(context.Background(), appID, mutMsg)
	if err != nil {
		t.Fatalf("expected mutation to succeed in read-write mode, got %v", err)
	}
	if res.GetMessageType() != protocol.MessageTypeCancel {
		t.Fatalf("expected CancelWorkflowResponse, got %s", res.GetMessageType())
	}

	// Unregister shuts down client
	mgr.UnregisterApp(appID)
	if mgr.HasDataPlane(appID) {
		t.Fatalf("expected HasDataPlane to be false after unregister")
	}
	if !mock.closed {
		t.Fatalf("expected mock client to be closed on unregister")
	}
}

func TestManager_StatementTimeout(t *testing.T) {
	appID := pgtype.UUID{Bytes: [16]byte{4, 5, 6}, Valid: true}
	slowMock := &mockClient{
		onDispatch: func(ctx context.Context, msg protocol.Message) (protocol.Message, error) {
			select {
			case <-time.After(100 * time.Millisecond):
				return nil, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}

	mgr := dataplane.NewManager(func(cfg dataplane.AppConfig) (dataplane.Client, error) {
		return slowMock, nil
	})

	err := mgr.RegisterApp(dataplane.AppConfig{
		ApplicationID:    appID,
		DatabaseURL:      "postgres://localhost:5432/test",
		StatementTimeout: 20 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("RegisterApp failed: %v", err)
	}

	readMsg := &protocol.ListWorkflowsRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req-t"},
	}
	_, err = mgr.Dispatch(context.Background(), appID, readMsg)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
}

func TestManager_ConcurrentInitialization(t *testing.T) {
	appA := pgtype.UUID{Bytes: [16]byte{10, 1, 1}, Valid: true}
	appB := pgtype.UUID{Bytes: [16]byte{10, 1, 2}, Valid: true}

	blockA := make(chan struct{})
	factory := func(cfg dataplane.AppConfig) (dataplane.Client, error) {
		if cfg.ApplicationID == appA {
			<-blockA
		}
		return &mockClient{}, nil
	}

	mgr := dataplane.NewManager(factory)

	// App A initialization will block in factory; execute concurrently
	appARegistered := make(chan struct{})
	go func() {
		close(appARegistered)
		_ = mgr.RegisterApp(dataplane.AppConfig{ApplicationID: appA, DatabaseURL: "postgres://localhost/a"})
	}()
	<-appARegistered
	time.Sleep(10 * time.Millisecond)

	if err := mgr.RegisterApp(dataplane.AppConfig{ApplicationID: appB, DatabaseURL: "postgres://localhost/b"}); err != nil {
		t.Fatalf("register appB failed: %v", err)
	}

	appBDone := make(chan error, 1)
	go func() {
		readMsg := &protocol.ListWorkflowsRequest{
			Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req-b"},
		}
		_, err := mgr.Dispatch(context.Background(), appB, readMsg)
		appBDone <- err
	}()

	select {
	case err := <-appBDone:
		if err != nil {
			t.Fatalf("appB dispatch failed: %v", err)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("appB dispatch timed out while appA was initializing")
	}

	close(blockA)
}

func TestManager_NegativeCaching(t *testing.T) {
	appC := pgtype.UUID{Bytes: [16]byte{10, 1, 3}, Valid: true}
	factoryCalls := 0

	mgr := dataplane.NewManager(func(cfg dataplane.AppConfig) (dataplane.Client, error) {
		factoryCalls++
		return nil, errors.New("connection failed")
	})

	_ = mgr.RegisterApp(dataplane.AppConfig{ApplicationID: appC, DatabaseURL: "postgres://localhost/c"})

	readMsg := &protocol.ListWorkflowsRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req-c1"},
	}

	_, err1 := mgr.Dispatch(context.Background(), appC, readMsg)
	if err1 == nil {
		t.Fatalf("expected first dispatch to fail")
	}

	callsAfterFirst := factoryCalls

	_, err2 := mgr.Dispatch(context.Background(), appC, readMsg)
	if err2 == nil {
		t.Fatalf("expected second dispatch to fail")
	}

	if factoryCalls != callsAfterFirst {
		t.Fatalf("expected factory not to be called again during negative cache cooldown")
	}
}

func TestManager_AggregatesDispatch(t *testing.T) {
	appID := pgtype.UUID{Bytes: [16]byte{10, 1, 4}, Valid: true}

	mock := &mockClient{
		onDispatch: func(ctx context.Context, msg protocol.Message) (protocol.Message, error) {
			switch msg.GetMessageType() {
			case protocol.MessageTypeGetWorkflowAggregates:
				return &protocol.GetWorkflowAggregatesResponse{
					Envelope: protocol.Envelope{Type: protocol.MessageTypeGetWorkflowAggregates, RequestID: "req-agg-1"},
				}, nil
			case protocol.MessageTypeGetStepAggregates:
				return &protocol.GetStepAggregatesResponse{
					Envelope: protocol.Envelope{Type: protocol.MessageTypeGetStepAggregates, RequestID: "req-agg-2"},
				}, nil
			default:
				return nil, errors.New("unsupported")
			}
		},
	}

	mgr := dataplane.NewManager(func(cfg dataplane.AppConfig) (dataplane.Client, error) {
		return mock, nil
	})

	if err := mgr.RegisterApp(dataplane.AppConfig{
		ApplicationID: appID,
		DatabaseURL:   "postgres://localhost/agg",
		Mode:          dataplane.ModeRead,
	}); err != nil {
		t.Fatalf("register failed: %v", err)
	}

	wfAgg := &protocol.GetWorkflowAggregatesRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeGetWorkflowAggregates, RequestID: "req-agg-1"},
	}
	res1, err := mgr.Dispatch(context.Background(), appID, wfAgg)
	if err != nil {
		t.Fatalf("dispatch workflow aggregates failed: %v", err)
	}
	if res1.GetMessageType() != protocol.MessageTypeGetWorkflowAggregates {
		t.Fatalf("expected MessageTypeGetWorkflowAggregates, got %s", res1.GetMessageType())
	}

	stepAgg := &protocol.GetStepAggregatesRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeGetStepAggregates, RequestID: "req-agg-2"},
	}
	res2, err := mgr.Dispatch(context.Background(), appID, stepAgg)
	if err != nil {
		t.Fatalf("dispatch step aggregates failed: %v", err)
	}
	if res2.GetMessageType() != protocol.MessageTypeGetStepAggregates {
		t.Fatalf("expected MessageTypeGetStepAggregates, got %s", res2.GetMessageType())
	}
}

func TestManager_RegisterApp_NoDeadlockOnValidationError(t *testing.T) {
	mgr := dataplane.NewManager(nil)
	appID := pgtype.UUID{Bytes: [16]byte{1, 9, 9}, Valid: true}

	// Invalid DatabaseURL must return error
	err := mgr.RegisterApp(dataplane.AppConfig{
		ApplicationID: appID,
		DatabaseURL:   "",
	})
	if err == nil {
		t.Fatal("expected error for empty DatabaseURL, got nil")
	}

	// Manager must not be deadlocked: HasDataPlane and subsequent RegisterApp must proceed promptly
	done := make(chan bool, 1)
	go func() {
		_ = mgr.HasDataPlane(appID)
		_ = mgr.RegisterApp(dataplane.AppConfig{
			ApplicationID: appID,
			DatabaseURL:   "postgres://localhost:5432/test",
		})
		done <- true
	}()

	select {
	case <-done:
		// Success: no deadlock
	case <-time.After(1 * time.Second):
		t.Fatal("manager deadlocked after failed RegisterApp")
	}
}

func TestManager_RegisterApp_Concurrency(t *testing.T) {
	mgr := dataplane.NewManager(nil)
	var wg sync.WaitGroup

	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			appID := pgtype.UUID{Bytes: [16]byte{byte(idx), 1, 2}, Valid: true}
			_ = mgr.RegisterApp(dataplane.AppConfig{
				ApplicationID: appID,
				DatabaseURL:   "postgres://localhost:5432/test",
			})
			_ = mgr.HasDataPlane(appID)
			_ = mgr.RegisterApp(dataplane.AppConfig{
				ApplicationID: appID,
				DatabaseURL:   "postgres://localhost:5432/test",
				Mode:          dataplane.ModeReadWrite,
			})
		}(i)
	}
	wg.Wait()
}

func TestManager_ConcurrentInitialization_WarmClient(t *testing.T) {
	appA := pgtype.UUID{Bytes: [16]byte{20, 1, 1}, Valid: true}
	appB := pgtype.UUID{Bytes: [16]byte{20, 1, 2}, Valid: true}

	blockA := make(chan struct{})
	mockB := &mockClient{
		onDispatch: func(ctx context.Context, msg protocol.Message) (protocol.Message, error) {
			return &protocol.ListWorkflowsResponse{
				Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "b-resp"},
			}, nil
		},
	}

	mgr := dataplane.NewManager(func(cfg dataplane.AppConfig) (dataplane.Client, error) {
		if cfg.ApplicationID == appA {
			<-blockA
			return &mockClient{}, nil
		}
		return mockB, nil
	})

	// Register appB and warm it up
	if err := mgr.RegisterApp(dataplane.AppConfig{ApplicationID: appB, DatabaseURL: "postgres://localhost/b"}); err != nil {
		t.Fatalf("register appB failed: %v", err)
	}

	readMsg := &protocol.ListWorkflowsRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req-b-warm"},
	}
	if _, err := mgr.Dispatch(context.Background(), appB, readMsg); err != nil {
		t.Fatalf("warm up dispatch for appB failed: %v", err)
	}

	// Register appA in background: client construction blocks on blockA
	go func() {
		_ = mgr.RegisterApp(dataplane.AppConfig{ApplicationID: appA, DatabaseURL: "postgres://localhost/a"})
	}()

	time.Sleep(20 * time.Millisecond)

	// Dispatch appB while appA initialization is blocked: must return immediately
	start := time.Now()
	bMsg := &protocol.ListWorkflowsRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req-b-fast"},
	}
	res, err := mgr.Dispatch(context.Background(), appB, bMsg)
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("appB dispatch failed: %v", err)
	}
	if res == nil {
		t.Fatal("expected non-nil response for appB")
	}
	if elapsed > 100*time.Millisecond {
		t.Fatalf("appB dispatch was blocked by appA initialization: took %v", elapsed)
	}

	close(blockA)
}

func TestManager_EagerInitializationFailureLogsWarning(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))

	appID := pgtype.UUID{Bytes: [16]byte{9, 9, 9}, Valid: true}
	mgr := dataplane.NewManager(func(cfg dataplane.AppConfig) (dataplane.Client, error) {
		return nil, errors.New("connection refused to target application db")
	})
	mgr.SetLogger(logger)

	err := mgr.RegisterApp(dataplane.AppConfig{
		ApplicationID: appID,
		DatabaseURL:   "postgres://fake/db",
	})
	if err != nil {
		t.Fatalf("RegisterApp failed: %v", err)
	}

	logOutput := buf.String()
	if !bytes.Contains([]byte(logOutput), []byte("failed eager data-plane client initialization")) {
		t.Fatalf("expected warning log on eager client init failure, got: %s", logOutput)
	}
}

func TestManager_LazyInitializationFailureLogsWarning(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))

	appID := pgtype.UUID{Bytes: [16]byte{8, 8, 8}, Valid: true}
	mgr := dataplane.NewManager(func(cfg dataplane.AppConfig) (dataplane.Client, error) {
		return nil, errors.New("connection refused to target application db")
	})
	mgr.SetLogger(logger)

	if err := mgr.RegisterApp(dataplane.AppConfig{
		ApplicationID: appID,
		DatabaseURL:   "postgres://fake/db",
	}); err != nil {
		t.Fatalf("RegisterApp failed: %v", err)
	}

	// The eager attempt fails and starts the init backoff
	// (dataplane.initBackoff); sleep past it so Dispatch takes the
	// lazy factory path instead of the backoff shortcut, which logs
	// nothing. Bump this sleep if initBackoff changes.
	buf.Reset()
	time.Sleep(6 * time.Second)

	_, err := mgr.Dispatch(context.Background(), appID, &protocol.ListWorkflowsRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeListWorkflows, RequestID: "req-lazy"},
	})
	if err == nil {
		t.Fatal("expected Dispatch to fail with a failing factory")
	}

	logOutput := buf.String()
	if !bytes.Contains([]byte(logOutput), []byte("failed lazy data-plane client initialization")) {
		t.Fatalf("expected warning log on lazy client init failure, got: %s", logOutput)
	}
}

func TestManager_CloseShutsDownClients(t *testing.T) {
	appID := pgtype.UUID{Bytes: [16]byte{5, 5, 5}, Valid: true}
	mock := &mockClient{}

	mgr := dataplane.NewManager(func(cfg dataplane.AppConfig) (dataplane.Client, error) {
		return mock, nil
	})

	err := mgr.RegisterApp(dataplane.AppConfig{
		ApplicationID: appID,
		DatabaseURL:   "postgres://fake/db",
	})
	if err != nil {
		t.Fatalf("RegisterApp failed: %v", err)
	}

	if err := mgr.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	if !mock.closed {
		t.Fatalf("expected mock client to be closed on mgr.Close()")
	}
	if mgr.HasDataPlane(appID) {
		t.Fatalf("expected HasDataPlane to be false after Close()")
	}
}

type schemaMockClient struct {
	*mockClient
	version int64
	seen    bool
}

func (m *schemaMockClient) SchemaVersion() (int64, bool) {
	return m.version, m.seen
}

func TestManager_SchemaGuardPrecedesReadOnlyGate(t *testing.T) {
	appID := pgtype.UUID{Bytes: [16]byte{40, 1, 1}, Valid: true}
	ctx := context.Background()

	newManager := func(t *testing.T, version int64, seen bool) (*dataplane.DefaultManager, *schemaMockClient, *int) {
		t.Helper()
		recoverCalls := 0
		base := &mockClient{
			onRecover: func(ctx context.Context, executorIDs []string, appVersion string) ([]string, error) {
				recoverCalls++
				return []string{"wf-1"}, nil
			},
			onDispatch: func(ctx context.Context, msg protocol.Message) (protocol.Message, error) {
				return &protocol.CancelWorkflowResponse{Success: true}, nil
			},
		}
		client := &schemaMockClient{mockClient: base, version: version, seen: seen}
		mgr := dataplane.NewManager(func(cfg dataplane.AppConfig) (dataplane.Client, error) {
			return client, nil
		})
		if err := mgr.RegisterApp(dataplane.AppConfig{
			ApplicationID: appID,
			DatabaseURL:   "postgres://localhost:5432/test",
			Mode:          dataplane.ModeRead,
			Integration:   dataplane.IntegrationDirect,
		}); err != nil {
			t.Fatalf("RegisterApp failed: %v", err)
		}
		t.Cleanup(func() { _ = mgr.Close() })
		return mgr, client, &recoverCalls
	}

	mutations := []struct {
		name string
		run  func(ctx context.Context, mgr *dataplane.DefaultManager) error
	}{
		{
			name: "dispatch cancel",
			run: func(ctx context.Context, mgr *dataplane.DefaultManager) error {
				_, err := mgr.Dispatch(ctx, appID, &protocol.CancelWorkflowRequest{
					Envelope:   protocol.Envelope{Type: protocol.MessageTypeCancel, RequestID: "1"},
					WorkflowID: "wf-1",
				})
				return err
			},
		},
		{
			name: "enqueue",
			run: func(ctx context.Context, mgr *dataplane.DefaultManager) error {
				_, err := mgr.Enqueue(ctx, appID, dataplane.EnqueueWorkflowInput{
					WorkflowName: "test",
					QueueName:    "test-q",
					Payload:      []byte(`{"x":1}`),
				})
				return err
			},
		},
		{
			name: "send",
			run: func(ctx context.Context, mgr *dataplane.DefaultManager) error {
				return mgr.Send(ctx, appID, dataplane.SendWorkflowMessageInput{
					DestinationID: "wf-1",
					Topic:         "test",
					Payload:       []byte(`{"x":1}`),
				})
			},
		},
		{
			name: "set attributes",
			run: func(ctx context.Context, mgr *dataplane.DefaultManager) error {
				return mgr.SetWorkflowAttributes(ctx, appID, dataplane.SetWorkflowAttributesInput{
					WorkflowID: "wf-1",
					Attributes: map[string]any{"x": 1},
				})
			},
		},
		{
			name: "bulk rewind",
			run: func(ctx context.Context, mgr *dataplane.DefaultManager) error {
				return mgr.RewindWorkflows(ctx, appID, dataplane.RewindWorkflowsInput{
					WorkflowIDs: []string{"wf-1"},
					StartSteps:  []int{0},
				})
			},
		},
		{
			name: "recover",
			run: func(ctx context.Context, mgr *dataplane.DefaultManager) error {
				_, err := mgr.Recover(ctx, appID, []string{"exec-1"}, "v1")
				return err
			},
		},
	}

	for _, tc := range mutations {
		t.Run(tc.name+" unsupported schema refused before read-only", func(t *testing.T) {
			mgr, _, recoverCalls := newManager(t, 131, true)
			err := tc.run(ctx, mgr)
			if !errors.Is(err, dataplane.ErrUnsupportedSchema) {
				t.Fatalf("expected ErrUnsupportedSchema, got %v", err)
			}
			if *recoverCalls != 0 {
				t.Fatalf("refused recover must not reach client, got %d calls", *recoverCalls)
			}
		})
		t.Run(tc.name+" unknown schema refused before read-only", func(t *testing.T) {
			mgr, _, recoverCalls := newManager(t, 0, false)
			err := tc.run(ctx, mgr)
			if !errors.Is(err, dataplane.ErrUnsupportedSchema) {
				t.Fatalf("expected ErrUnsupportedSchema, got %v", err)
			}
			if *recoverCalls != 0 {
				t.Fatalf("refused recover must not reach client, got %d calls", *recoverCalls)
			}
		})
		t.Run(tc.name+" supported schema keeps read-only refusal", func(t *testing.T) {
			mgr, _, recoverCalls := newManager(t, dataplane.DirectSchemaVersion, true)
			err := tc.run(ctx, mgr)
			if !errors.Is(err, dataplane.ErrReadOnlyMode) {
				t.Fatalf("expected ErrReadOnlyMode, got %v", err)
			}
			if *recoverCalls != 0 {
				t.Fatalf("read-only recover must not reach client, got %d calls", *recoverCalls)
			}
		})
	}
}

func TestManager_UndispatchedMutationNotSchemaGuarded(t *testing.T) {
	appID := pgtype.UUID{Bytes: [16]byte{40, 2, 1}, Valid: true}
	base := &mockClient{
		onDispatch: func(ctx context.Context, msg protocol.Message) (protocol.Message, error) {
			return nil, dataplane.ErrUnsupportedOperation
		},
	}
	client := &schemaMockClient{mockClient: base, version: 131, seen: true}
	mgr := dataplane.NewManager(func(cfg dataplane.AppConfig) (dataplane.Client, error) {
		return client, nil
	})
	if err := mgr.RegisterApp(dataplane.AppConfig{
		ApplicationID: appID,
		DatabaseURL:   "postgres://localhost:5432/test",
		Mode:          dataplane.ModeReadWrite,
		Integration:   dataplane.IntegrationDirect,
	}); err != nil {
		t.Fatalf("RegisterApp failed: %v", err)
	}
	defer func() { _ = mgr.Close() }()

	_, err := mgr.Dispatch(context.Background(), appID, &protocol.ForkFromFailureRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeForkFromFailure, RequestID: "1"},
		Body:     protocol.ForkFromFailureRequestBody{WorkflowIDs: []string{"wf-1"}},
	})
	if !errors.Is(err, dataplane.ErrUnsupportedOperation) {
		t.Fatalf("expected ErrUnsupportedOperation, got %v", err)
	}
	if errors.Is(err, dataplane.ErrUnsupportedSchema) {
		t.Fatalf("undispatched mutation must not be schema-guarded: %v", err)
	}
}

func TestManager_IntegrationDefaultsAndRecovery(t *testing.T) {
	appID := pgtype.UUID{Bytes: [16]byte{9, 9, 9}, Valid: true}
	mock := &mockClient{
		onRecover: func(ctx context.Context, executorIDs []string, appVersion string) ([]string, error) {
			if appVersion != "v1" {
				t.Fatalf("expected app version v1, got %q", appVersion)
			}
			return []string{"wf-1"}, nil
		},
	}
	mgr := dataplane.NewManager(func(cfg dataplane.AppConfig) (dataplane.Client, error) {
		return mock, nil
	})

	if err := mgr.RegisterApp(dataplane.AppConfig{
		ApplicationID: appID,
		DatabaseURL:   "postgres://fake/db",
		Mode:          dataplane.ModeRead,
	}); err != nil {
		t.Fatalf("RegisterApp failed: %v", err)
	}
	integration, ok := mgr.GetIntegration(appID)
	if !ok || integration != dataplane.IntegrationHybrid {
		t.Fatalf("expected hybrid integration by default, got %q", integration)
	}
	if _, err := mgr.Recover(context.Background(), appID, []string{"exec-1"}, "v1"); !errors.Is(err, dataplane.ErrReadOnlyMode) {
		t.Fatalf("expected read-only recovery to fail, got %v", err)
	}

	if err := mgr.RegisterApp(dataplane.AppConfig{
		ApplicationID: appID,
		DatabaseURL:   "postgres://fake/db",
		Mode:          dataplane.ModeReadWrite,
		Integration:   dataplane.IntegrationDirect,
	}); err != nil {
		t.Fatalf("RegisterApp failed: %v", err)
	}
	integration, ok = mgr.GetIntegration(appID)
	if !ok || integration != dataplane.IntegrationDirect {
		t.Fatalf("expected direct integration, got %q", integration)
	}
	ids, err := mgr.Recover(context.Background(), appID, []string{"exec-1"}, "v1")
	if err != nil {
		t.Fatalf("recovery failed: %v", err)
	}
	if len(ids) != 1 || ids[0] != "wf-1" {
		t.Fatalf("unexpected recovered ids: %v", ids)
	}
}

func TestManager_WriteOperationsRequireReadWrite(t *testing.T) {
	appID := pgtype.UUID{Bytes: [16]byte{30, 1, 1}, Valid: true}
	var enqueueCalls, sendCalls, attributeCalls, rewindCalls int
	mock := &mockClient{
		onEnqueue: func(ctx context.Context, input dataplane.EnqueueWorkflowInput) (dataplane.EnqueueWorkflowResult, error) {
			enqueueCalls++
			if string(input.Payload) != `{"order":42}` {
				t.Fatalf("expected payload to be preserved, got %s", input.Payload)
			}
			return dataplane.EnqueueWorkflowResult{WorkflowID: "wf-new"}, nil
		},
		onSend: func(ctx context.Context, input dataplane.SendWorkflowMessageInput) error {
			sendCalls++
			if string(input.Payload) != `["ready",true]` {
				t.Fatalf("expected payload to be preserved, got %s", input.Payload)
			}
			return nil
		},
		onSetAttr: func(ctx context.Context, input dataplane.SetWorkflowAttributesInput) error {
			attributeCalls++
			if input.WorkflowID != "wf-1" || !input.Merge {
				t.Fatalf("unexpected attribute input: %+v", input)
			}
			return nil
		},
		onRewindBatch: func(ctx context.Context, input dataplane.RewindWorkflowsInput) error {
			rewindCalls++
			if len(input.WorkflowIDs) != 1 || input.StartSteps[0] != 2 {
				t.Fatalf("unexpected rewind input: %+v", input)
			}
			return nil
		},
	}

	mgr := dataplane.NewManager(func(cfg dataplane.AppConfig) (dataplane.Client, error) {
		return mock, nil
	})
	if err := mgr.RegisterApp(dataplane.AppConfig{
		ApplicationID: appID,
		DatabaseURL:   "postgres://localhost:5432/test",
		Mode:          dataplane.ModeRead,
		Integration:   dataplane.IntegrationDirect,
	}); err != nil {
		t.Fatalf("register failed: %v", err)
	}

	enqueueInput := dataplane.EnqueueWorkflowInput{
		WorkflowName: "orders",
		QueueName:    "orders-q",
		Payload:      []byte(`{"order":42}`),
	}
	if _, err := mgr.Enqueue(context.Background(), appID, enqueueInput); !errors.Is(err, dataplane.ErrReadOnlyMode) {
		t.Fatalf("expected read-only enqueue to fail, got %v", err)
	}
	sendInput := dataplane.SendWorkflowMessageInput{
		DestinationID: "wf-1",
		Topic:         "orders",
		Payload:       []byte(`["ready",true]`),
	}
	if err := mgr.Send(context.Background(), appID, sendInput); !errors.Is(err, dataplane.ErrReadOnlyMode) {
		t.Fatalf("expected read-only send to fail, got %v", err)
	}
	attributeInput := dataplane.SetWorkflowAttributesInput{
		WorkflowID: "wf-1",
		Attributes: map[string]any{"team": "payments"},
		Merge:      true,
	}
	if err := mgr.SetWorkflowAttributes(context.Background(), appID, attributeInput); !errors.Is(err, dataplane.ErrReadOnlyMode) {
		t.Fatalf("expected read-only attributes to fail, got %v", err)
	}
	rewindInput := dataplane.RewindWorkflowsInput{
		WorkflowIDs: []string{"wf-1"},
		StartSteps:  []int{2},
	}
	if err := mgr.RewindWorkflows(context.Background(), appID, rewindInput); !errors.Is(err, dataplane.ErrReadOnlyMode) {
		t.Fatalf("expected read-only bulk rewind to fail, got %v", err)
	}
	// Import is a mutation even though the database path cannot execute it:
	// the read-only gate rejects it before any executor fallback.
	if _, err := mgr.Dispatch(context.Background(), appID, &protocol.ImportWorkflowRequest{
		Envelope: protocol.Envelope{Type: protocol.MessageTypeImportWorkflow, RequestID: "import"},
	}); !errors.Is(err, dataplane.ErrReadOnlyMode) {
		t.Fatalf("expected read-only import to fail, got %v", err)
	}
	if enqueueCalls != 0 || sendCalls != 0 || attributeCalls != 0 || rewindCalls != 0 {
		t.Fatalf("read-only writes reached the client: enqueue=%d send=%d attributes=%d rewind=%d", enqueueCalls, sendCalls, attributeCalls, rewindCalls)
	}

	if err := mgr.RegisterApp(dataplane.AppConfig{
		ApplicationID: appID,
		DatabaseURL:   "postgres://localhost:5432/test",
		Mode:          dataplane.ModeReadWrite,
		Integration:   dataplane.IntegrationDirect,
	}); err != nil {
		t.Fatalf("re-register failed: %v", err)
	}
	res, err := mgr.Enqueue(context.Background(), appID, enqueueInput)
	if err != nil {
		t.Fatalf("read-write enqueue failed: %v", err)
	}
	if res.WorkflowID != "wf-new" {
		t.Fatalf("expected workflow ID wf-new, got %q", res.WorkflowID)
	}
	if err := mgr.Send(context.Background(), appID, sendInput); err != nil {
		t.Fatalf("read-write send failed: %v", err)
	}
	if err := mgr.SetWorkflowAttributes(context.Background(), appID, attributeInput); err != nil {
		t.Fatalf("read-write attributes failed: %v", err)
	}
	if err := mgr.RewindWorkflows(context.Background(), appID, rewindInput); err != nil {
		t.Fatalf("read-write bulk rewind failed: %v", err)
	}
	if enqueueCalls != 1 || sendCalls != 1 || attributeCalls != 1 || rewindCalls != 1 {
		t.Fatalf("expected one write each, got enqueue=%d send=%d attributes=%d rewind=%d", enqueueCalls, sendCalls, attributeCalls, rewindCalls)
	}
}

func TestManager_GetEventWorksInReadOnlyMode(t *testing.T) {
	appID := pgtype.UUID{Bytes: [16]byte{31, 1, 1}, Valid: true}
	mock := &mockClient{
		onGetEvent: func(ctx context.Context, workflowID, key string) (dataplane.WorkflowEvent, error) {
			if workflowID != "wf-1" || key != "status" {
				t.Fatalf("unexpected arguments: workflow=%q key=%q", workflowID, key)
			}
			return dataplane.WorkflowEvent{Key: key, Value: map[string]any{"ready": true}}, nil
		},
	}

	mgr := dataplane.NewManager(func(cfg dataplane.AppConfig) (dataplane.Client, error) {
		return mock, nil
	})
	if err := mgr.RegisterApp(dataplane.AppConfig{
		ApplicationID: appID,
		DatabaseURL:   "postgres://localhost:5432/test",
		Mode:          dataplane.ModeRead,
		Integration:   dataplane.IntegrationDirect,
	}); err != nil {
		t.Fatalf("register failed: %v", err)
	}

	event, err := mgr.GetEvent(context.Background(), appID, "wf-1", "status")
	if err != nil {
		t.Fatalf("read-only event lookup failed: %v", err)
	}
	value, ok := event.Value.(map[string]any)
	if event.Key != "status" || !ok || value["ready"] != true {
		t.Fatalf("unexpected event: %+v", event)
	}
}
