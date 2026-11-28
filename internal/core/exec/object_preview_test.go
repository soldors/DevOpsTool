package exec

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

type objectPreviewRunner struct {
	fakeRunner
	mu        sync.Mutex
	calls     int
	textCalls int
	request   browse.ObjectPreviewRequest
	target    core.Target
	entered   chan struct{}
	release   chan struct{}
	err       error
}

func (r *objectPreviewRunner) RunQuery(context.Context, core.Target, core.Secrets, string, int) (*core.ResultSnapshot, error) {
	r.mu.Lock()
	r.textCalls++
	r.mu.Unlock()
	return nil, core.NewError(core.ErrInvalid, "mssql.run", "text execution disabled", nil)
}

func (r *objectPreviewRunner) RunObjectPreview(ctx context.Context, target core.Target, _ core.Secrets, req browse.ObjectPreviewRequest) (*core.ResultSnapshot, error) {
	r.mu.Lock()
	r.calls++
	r.request, r.target = req, target
	r.mu.Unlock()
	if r.entered != nil {
		close(r.entered)
	}
	if r.err != nil {
		return nil, r.err
	}
	if r.release != nil {
		select {
		case <-r.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return &core.ResultSnapshot{SQL: "SELECT TOP (1) * FROM [demo].[dbo].[orders]", Permission: core.PermissionReadOnly,
		Columns: []core.Column{{Name: "id", TypeName: "bigint"}}, Rows: []core.Row{{{Value: int64(1), Text: "1"}}}, ReadRows: 1}, nil
}

func objectPreviewTarget() core.Target {
	return core.Target{AssetID: "asset-mssql", Driver: core.DriverMSSQL, Host: "127.0.0.1", Port: 1433,
		Database: "demo", CredentialRef: "cred"}
}

func objectPreviewExecRequest() Request {
	return Request{SessionID: "session", Generation: 1, Target: objectPreviewTarget(), Object: &browse.ObjectPreviewRequest{
		Object: browse.ObjectRef{AssetID: "asset-mssql", Driver: core.DriverMSSQL, Database: "demo", Schema: "dbo",
			Relation: "orders", Kind: browse.ObjectTable, OID: 42}, Limit: 1}}
}

func objectPreviewService(t *testing.T, runner *objectPreviewRunner) (*core.Dispatcher, *Service) {
	t.Helper()
	events := core.NewDispatcher()
	s := NewService(events, okResolver{})
	s.RegisterRunner(core.DriverMSSQL, runner)
	return events, s
}

func TestObjectPreviewLifecycleAndFrozenRequest(t *testing.T) {
	runner := &objectPreviewRunner{entered: make(chan struct{}), release: make(chan struct{})}
	events, s := objectPreviewService(t, runner)
	defer s.Close()
	snapshot := trackEvents(events)
	req := objectPreviewExecRequest()
	req.Object.Limit = 0
	id, err := s.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-runner.entered:
	case <-time.After(time.Second):
		t.Fatal("preview did not start")
	}
	req.Object.Object.Relation = "changed"
	req.Object.Limit = 99
	close(runner.release)
	terminal := waitForRunTerminal(t, snapshot, string(id), 2*time.Second)
	result, ok := terminal.Payload.(*Result)
	if terminal.State != string(core.RunSucceeded) || !ok || result.RunID != id || result.Snapshot.RunID != id {
		t.Fatalf("preview terminal: %+v", terminal)
	}
	if result.Snapshot.SQL != "SELECT TOP (1) * FROM [demo].[dbo].[orders]" || result.Snapshot.Target != runner.target {
		t.Fatalf("generated SQL or target overwritten: %+v", result.Snapshot)
	}
	runner.mu.Lock()
	defer runner.mu.Unlock()
	if runner.textCalls != 0 || runner.request.Limit != browse.DefaultObjectPreviewLimit || runner.request.Object.Relation != "orders" {
		t.Fatalf("preview request was not frozen or text path was used: %+v", runner)
	}
}

func TestObjectPreviewValidationAndCapability(t *testing.T) {
	runner := &objectPreviewRunner{}
	_, s := objectPreviewService(t, runner)
	defer s.Close()
	for _, mutate := range []func(*Request){
		func(req *Request) { req.SQL = "SELECT 1" },
		func(req *Request) { req.Object.Object.AssetID = "other" },
		func(req *Request) { req.Object.Limit = core.PreviewRowLimit + 1 },
		func(req *Request) { req.Object.Object.Kind = browse.ObjectMaterializedView },
		func(req *Request) { req.Attempt = -1 },
	} {
		req := objectPreviewExecRequest()
		mutate(&req)
		if _, err := s.Run(context.Background(), req); !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("invalid preview accepted: %+v %v", req, err)
		}
	}
	runner.mu.Lock()
	calls, textCalls := runner.calls, runner.textCalls
	runner.mu.Unlock()
	if calls != 0 || textCalls != 0 {
		t.Fatalf("invalid preview reached a runner: object=%d text=%d", calls, textCalls)
	}
	pgEvents, pgService, _ := fixture(t)
	defer pgService.Close()
	_ = pgEvents
	req := objectPreviewExecRequest()
	req.Target.Driver, req.Object.Object.Driver = core.DriverPostgres, core.DriverPostgres
	if _, err := pgService.Start(context.Background(), req); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("unsupported preview capability: %v", err)
	}
}

func TestObjectPreviewCancelTimeoutAndPermission(t *testing.T) {
	for _, tt := range []struct {
		name    string
		timeout time.Duration
		cancel  bool
		err     error
		state   core.RunState
		kind    core.ErrorKind
	}{
		{name: "cancel", cancel: true, state: core.RunCanceled, kind: core.ErrCanceled},
		{name: "timeout", timeout: 20 * time.Millisecond, state: core.RunTimedOut, kind: core.ErrTimeout},
		{name: "permission", err: core.NewError(core.ErrPermission, "mssql.preview", "denied", nil), state: core.RunFailed, kind: core.ErrPermission},
	} {
		t.Run(tt.name, func(t *testing.T) {
			runner := &objectPreviewRunner{entered: make(chan struct{}), release: make(chan struct{}), err: tt.err}
			events, s := objectPreviewService(t, runner)
			defer s.Close()
			snapshot := trackEvents(events)
			req := objectPreviewExecRequest()
			req.Timeout = tt.timeout
			id, err := s.Start(context.Background(), req)
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-runner.entered:
			case <-time.After(time.Second):
				t.Fatal("preview did not start")
			}
			if tt.cancel {
				s.Cancel(id)
			}
			terminal := waitForRunTerminal(t, snapshot, string(id), 2*time.Second)
			if terminal.State != string(tt.state) || terminal.Err == nil || terminal.Err.Kind != tt.kind {
				t.Fatalf("terminal %+v", terminal)
			}
		})
	}
}

func TestObjectPreviewRetryAndConcurrencyOwnership(t *testing.T) {
	runner := &objectPreviewRunner{}
	events, s := objectPreviewService(t, runner)
	defer s.Close()
	first, _ := diagnosticEvents(t, s, events, objectPreviewExecRequest())
	snapshotForRetry := trackEvents(events)
	retry, err := s.Retry(context.Background(), first, objectPreviewExecRequest())
	if err != nil {
		t.Fatal(err)
	}
	if retry == first {
		t.Fatal("retry reused a RunID")
	}
	terminal := waitForRunTerminal(t, snapshotForRetry, string(retry), 2*time.Second)
	result := terminal.Payload.(*Result)
	if result.Diagnostic.Attempt != 2 || result.Diagnostic.RetryOf != first {
		t.Fatalf("retry lineage: %+v", result.Diagnostic)
	}

	blocking := &objectPreviewRunner{entered: make(chan struct{}), release: make(chan struct{})}
	events2, s2 := objectPreviewService(t, blocking)
	defer s2.Close()
	snapshot := trackEvents(events2)
	req := objectPreviewExecRequest()
	id, err := s2.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	<-blocking.entered
	other := objectPreviewExecRequest()
	other.Target.AssetID, other.Object.Object.AssetID = "other", "other"
	if _, err := s2.Start(context.Background(), other); !errors.Is(err, core.ErrAlreadyRunning) {
		t.Fatalf("concurrent target was not rejected: %v", err)
	}
	close(blocking.release)
	terminal = waitForRunTerminal(t, snapshot, string(id), 2*time.Second)
	result = terminal.Payload.(*Result)
	if result.Snapshot.Target.AssetID != "asset-mssql" {
		t.Fatalf("result target ownership changed: %+v", result.Snapshot.Target)
	}
}

func waitForRunTerminal(t *testing.T, snapshot func() []core.Event, id string, timeout time.Duration) core.Event {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		for _, event := range snapshot() {
			if event.ID == id && core.RunState(event.State).Terminal() {
				return event
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("run %s did not terminate: %+v", id, snapshot())
	return core.Event{}
}
