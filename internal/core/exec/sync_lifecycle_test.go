package exec

import (
	"context"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

type blockingExplainer struct {
	closeTrackingRunner
	started chan struct{}
	once    sync.Once
}

func (r *blockingExplainer) Explain(ctx context.Context, _ core.Target, _ core.Secrets, _ string) (*core.ResultSnapshot, error) {
	r.once.Do(func() { close(r.started) })
	<-ctx.Done()
	return nil, ctx.Err()
}

func (r *blockingExplainer) RunQuery(ctx context.Context, t core.Target, s core.Secrets, sql string, _ int) (*core.ResultSnapshot, error) {
	return r.Explain(ctx, t, s, sql)
}

func TestSynchronousRunCloseCancelsAndWaits(t *testing.T) {
	service := NewService(core.NewDispatcher(), okResolver{})
	runner := &blockingExplainer{closeTrackingRunner: closeTrackingRunner{}, started: make(chan struct{})}
	service.RegisterRunner(core.DriverPostgres, runner)
	done := make(chan error, 1)
	go func() {
		_, err := service.Run(context.Background(), request("SELECT 1"))
		done <- err
	}()
	<-runner.started
	service.Close()
	select {
	case err := <-done:
		if !core.IsKind(err, core.ErrCanceled) {
			t.Fatalf("close cancellation mapping: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("close did not wait for synchronous run")
	}
	if runner.closed != 1 {
		t.Fatalf("runner resources closed %d times", runner.closed)
	}
}

func TestSynchronousExplainSharesLifecycleAndClose(t *testing.T) {
	service := NewService(core.NewDispatcher(), okResolver{})
	runner := &blockingExplainer{closeTrackingRunner: closeTrackingRunner{}, started: make(chan struct{})}
	service.RegisterRunner(core.DriverPostgres, runner)
	target := roTarget()
	done := make(chan error, 1)
	go func() {
		_, err := service.Explain(context.Background(), target, "SELECT 1")
		done <- err
	}()
	<-runner.started
	if _, err := service.Start(context.Background(), request("SELECT 1")); !core.IsKind(err, core.ErrState) {
		t.Fatalf("async start bypassed active synchronous explain: %v", err)
	}
	if _, err := service.Run(context.Background(), request("SELECT 1")); !core.IsKind(err, core.ErrState) {
		t.Fatalf("synchronous run bypassed active explain: %v", err)
	}
	service.Close()
	select {
	case err := <-done:
		if !core.IsKind(err, core.ErrCanceled) {
			t.Fatalf("close cancellation mapping: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("close did not wait for synchronous explain")
	}
	if runner.closed != 1 {
		t.Fatalf("runner resources closed %d times", runner.closed)
	}
	if _, err := service.Explain(context.Background(), target, "SELECT 1"); !core.IsKind(err, core.ErrState) {
		t.Fatalf("closed service accepted explain: %v", err)
	}
}

type lifecycleExplainer struct{ *lifecycleRunner }

func (r lifecycleExplainer) Explain(ctx context.Context, t core.Target, s core.Secrets, sql string) (*core.ResultSnapshot, error) {
	return r.RunQuery(ctx, t, s, sql, core.PreviewRowLimit)
}

func TestAsynchronousRunRejectsSynchronousWork(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	explainer := lifecycleExplainer{lifecycleRunner: runner}
	service.RegisterRunner(core.DriverPostgres, explainer)
	defer service.Close()
	started, release := make(chan struct{}), make(chan struct{})
	runner.onStart = func() { close(started); <-release }
	snapshot := trackEvents(events)
	id, err := service.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if _, err := service.Run(context.Background(), request("SELECT 1")); !core.IsKind(err, core.ErrState) {
		t.Fatalf("synchronous run bypassed active asynchronous task: %v", err)
	}
	if _, err := service.Explain(context.Background(), roTarget(), "SELECT 1"); !core.IsKind(err, core.ErrState) {
		t.Fatalf("synchronous explain bypassed active asynchronous task: %v", err)
	}
	close(release)
	terminal := waitDiagnosticTerminal(t, snapshot, id)
	if terminal.State != string(core.RunSucceeded) {
		t.Fatalf("terminal state: %s", terminal.State)
	}
}

type staticExplainer struct{ fakeRunner }

func (staticExplainer) Explain(context.Context, core.Target, core.Secrets, string) (*core.ResultSnapshot, error) {
	return &core.ResultSnapshot{Columns: []core.Column{{Name: "执行计划", TypeName: "NVARCHAR"}}}, nil
}

func TestExplainFreezesRunAndTargetOwnership(t *testing.T) {
	service := NewService(core.NewDispatcher(), okResolver{})
	service.RegisterRunner(core.DriverPostgres, &staticExplainer{})
	defer service.Close()
	target := roTarget()
	snapshot, err := service.Explain(context.Background(), target, "SELECT 1")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.RunID == "" || snapshot.Target != target || snapshot.SQL != "SELECT 1" || snapshot.Permission != core.PermissionUnknown {
		t.Fatalf("explain snapshot ownership: %+v", snapshot)
	}
}
