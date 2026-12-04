package exec

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
)

type countingResolver struct {
	calls atomic.Int32
	block chan struct{}
}

func (r *countingResolver) Resolve(ctx context.Context, _ core.CredentialRef) (core.Secrets, error) {
	r.calls.Add(1)
	if r.block != nil {
		select {
		case <-r.block:
			return core.Secrets{"password": "x"}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return core.Secrets{"password": "x"}, nil
}

func waitDiagnosticTerminal(t *testing.T, snapshot func() []core.Event, id core.RunID) core.Event {
	t.Helper()
	// 10s 上限：该助手在多包并行、机器繁忙时会被调度挤占，
	// 2s 曾出现"未终止"的假失败；语义断言（必须到达终态）不变。
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, ev := range snapshot() {
			if ev.ID == string(id) && core.RunState(ev.State).Terminal() {
				return ev
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("run %s did not terminate: %+v", id, snapshot())
	return core.Event{}
}

func TestC3661CancelBeforeConnect(t *testing.T) {
	events := core.NewDispatcher()
	resolver := &countingResolver{}
	service := NewService(events, resolver)
	service.RegisterRunner(core.DriverPostgres, &lifecycleRunner{})
	defer service.Close()
	snapshot := trackEvents(events)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	id, err := service.Start(ctx, request("SELECT 1"))
	if id != "" || !core.IsKind(err, core.ErrCanceled) || resolver.calls.Load() != 0 || len(snapshot()) != 0 {
		t.Fatalf("id=%s err=%v resolverCalls=%d events=%+v", id, err, resolver.calls.Load(), snapshot())
	}
}

func TestC3662DeadlineBeforeConnected(t *testing.T) {
	events := core.NewDispatcher()
	resolver := &countingResolver{block: make(chan struct{})}
	service := NewService(events, resolver)
	runner := &lifecycleRunner{}
	service.RegisterRunner(core.DriverPostgres, runner)
	defer service.Close()
	snapshot := trackEvents(events)
	req := request("SELECT 1")
	req.Timeout = 30 * time.Millisecond
	id, err := service.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	terminal := waitDiagnosticTerminal(t, snapshot, id)
	if terminal.State != string(core.RunTimedOut) || terminal.Err == nil || terminal.Err.Kind != core.ErrTimeout {
		t.Fatalf("terminal=%+v", terminal)
	}
	diag := terminal.Payload.(*Diagnostic)
	if diag.Stage != StageCompleted || diag.ErrorKind != core.ErrTimeout || diag.ElapsedNanos <= 0 {
		t.Fatalf("diagnostic=%+v", diag)
	}
	seenConnecting := false
	for _, ev := range snapshot() {
		if d, ok := ev.Payload.(*Diagnostic); ok && d.Stage == StageConnecting {
			seenConnecting = true
		}
	}
	if !seenConnecting || resolver.calls.Load() != 1 {
		t.Fatalf("connecting=%v resolverCalls=%d", seenConnecting, resolver.calls.Load())
	}
}

func TestC3663ServerCancellation(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	runner.err = core.NewError(core.ErrCanceled, "postgres.run", "服务器取消语句", nil)
	_, got := diagnosticEvents(t, service, events, request("SELECT pg_sleep(1)"))
	terminal := got[len(got)-1]
	diag, ok := terminal.Payload.(*Diagnostic)
	if terminal.State != string(core.RunCanceled) || !ok || diag.ErrorKind != core.ErrCanceled || diag.Stage != StageCompleted {
		t.Fatalf("terminal=%+v diag=%+v", terminal, diag)
	}
}

func TestC3664ExecutionTimeout(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	runner.delay = 200 * time.Millisecond
	req := request("SELECT pg_sleep(1)")
	req.Timeout = 30 * time.Millisecond
	_, got := diagnosticEvents(t, service, events, req)
	terminal := got[len(got)-1]
	diag, ok := terminal.Payload.(*Diagnostic)
	if terminal.State != string(core.RunTimedOut) || !ok || diag.ErrorKind != core.ErrTimeout || diag.ElapsedNanos <= 0 {
		t.Fatalf("terminal=%+v diag=%+v", terminal, diag)
	}
	seenExecuting := false
	for _, ev := range got {
		if d, ok := ev.Payload.(*Diagnostic); ok && d.Stage == StageExecuting {
			seenExecuting = true
		}
	}
	if !seenExecuting {
		t.Fatalf("missing executing stage: %+v", got)
	}
}

func TestC3665ReadInterruption(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	runner.err = core.NewError(core.ErrInternal, "postgres.fetch", "结果读取中断，连接异常", nil)
	_, got := diagnosticEvents(t, service, events, request("SELECT 1"))
	terminal := got[len(got)-1]
	diag, ok := terminal.Payload.(*Diagnostic)
	if terminal.State != string(core.RunFailed) || !ok || diag.ErrorKind != core.ErrInternal || terminal.Err == nil || terminal.Err.Op != "postgres.fetch" {
		t.Fatalf("terminal=%+v diag=%+v", terminal, diag)
	}
}
