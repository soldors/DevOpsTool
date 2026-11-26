package exec

import (
	"context"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

func retryDiagnosticEvents(t *testing.T, service *Service, events *core.Dispatcher, previous core.RunID, req Request) (core.RunID, []core.Event) {
	t.Helper()
	snapshot := trackEvents(events)
	id, err := service.Retry(context.Background(), previous, req)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		got := snapshot()
		for _, ev := range got {
			if ev.ID == string(id) && core.RunState(ev.State).Terminal() {
				return id, got
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("retry %s did not terminate: %+v", id, snapshot())
	return "", nil
}

func assertRetryDiagnostic(t *testing.T, previous, retry core.RunID, events []core.Event) {
	t.Helper()
	if retry == previous {
		t.Fatal("retry reused the previous RunID")
	}
	terminal := events[len(events)-1]
	result, ok := terminal.Payload.(*Result)
	if !ok || result.Diagnostic == nil || result.Diagnostic.RunID != retry || result.Diagnostic.RetryOf != previous || result.Diagnostic.Attempt != 2 {
		t.Fatalf("retry terminal=%+v", terminal)
	}
}

func TestC3666RetryAfterNetworkRecovery(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	runner.err = core.NewError(core.ErrAddress, "postgres.connect", "connection refused", nil)
	req := request("SELECT 1")
	previous, first := diagnosticEvents(t, service, events, req)
	if first[len(first)-1].State != string(core.RunFailed) {
		t.Fatalf("first=%+v", first[len(first)-1])
	}
	runner.err = nil
	retry, got := retryDiagnosticEvents(t, service, events, previous, req)
	assertRetryDiagnostic(t, previous, retry, got)
}

func TestC3667RetryAfterAuthenticationRecovery(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	runner.err = core.NewError(core.ErrAuth, "postgres.connect", "authentication failed", nil)
	req := request("SELECT 1")
	previous, first := diagnosticEvents(t, service, events, req)
	if first[len(first)-1].State != string(core.RunFailed) {
		t.Fatalf("first=%+v", first[len(first)-1])
	}
	runner.err = nil
	retry, got := retryDiagnosticEvents(t, service, events, previous, req)
	assertRetryDiagnostic(t, previous, retry, got)
}

func TestC3668RetryAfterTimeout(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	runner.delay = 150 * time.Millisecond
	req := request("SELECT 1")
	req.Timeout = 25 * time.Millisecond
	previous, first := diagnosticEvents(t, service, events, req)
	if first[len(first)-1].State != string(core.RunTimedOut) {
		t.Fatalf("first=%+v", first[len(first)-1])
	}
	runner.delay = 0
	retry, got := retryDiagnosticEvents(t, service, events, previous, req)
	assertRetryDiagnostic(t, previous, retry, got)
}

func TestC3669RetryAfterSelectionChange(t *testing.T) {
	events, service, runner := fixture(t)
	defer service.Close()
	runner.err = core.NewError(core.ErrInvalid, "postgres.run", "syntax error", nil)
	previous, first := diagnosticEvents(t, service, events, request("SELEC 1"))
	if first[len(first)-1].State != string(core.RunFailed) {
		t.Fatalf("first=%+v", first[len(first)-1])
	}
	runner.err = nil
	retry, got := retryDiagnosticEvents(t, service, events, previous, request("SELECT 2"))
	assertRetryDiagnostic(t, previous, retry, got)
	if runner.lastSQL != "SELECT 2" {
		t.Fatalf("retry SQL=%q", runner.lastSQL)
	}
}

func TestC3670RetryAfterUserCancel(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	started := make(chan struct{})
	var once sync.Once
	runner.delay = 300 * time.Millisecond
	runner.onStart = func() { once.Do(func() { close(started) }) }
	snapshot := trackEvents(events)
	req := request("SELECT 1")
	previous, err := service.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("runner did not start")
	}
	service.Cancel(previous)
	terminal := waitDiagnosticTerminal(t, snapshot, previous)
	if terminal.State != string(core.RunCanceled) {
		t.Fatalf("cancel terminal=%+v", terminal)
	}
	runner.delay, runner.onStart = 0, nil
	retry, got := retryDiagnosticEvents(t, service, events, previous, req)
	assertRetryDiagnostic(t, previous, retry, got)
}
