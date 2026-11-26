package exec

import (
	"context"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

type diagnosticProgressRunner struct {
	*lifecycleRunner
}

func (r *diagnosticProgressRunner) RunQueryWithProgress(ctx context.Context, t core.Target, s core.Secrets, sql string, limit int, report func(int, bool)) (*core.ResultSnapshot, error) {
	report(1, false)
	return r.lifecycleRunner.RunQuery(ctx, t, s, sql, limit)
}

func diagnosticEvents(t *testing.T, service *Service, events *core.Dispatcher, req Request) (core.RunID, []core.Event) {
	t.Helper()
	snapshot := trackEvents(events)
	id, err := service.Start(context.Background(), req)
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
	t.Fatalf("run %s did not finish: %+v", id, snapshot())
	return "", nil
}

func diagnosticStages(events []core.Event) []DiagnosticStage {
	var stages []DiagnosticStage
	for _, ev := range events {
		if diag, ok := ev.Payload.(*Diagnostic); ok {
			stages = append(stages, diag.Stage)
		} else if result, ok := ev.Payload.(*Result); ok && result.Diagnostic != nil {
			stages = append(stages, result.Diagnostic.Stage)
		}
	}
	return stages
}

func TestC3651QueuedStageMarker(t *testing.T) {
	events, service, _ := lifecycleFixture(t)
	defer service.Close()
	id, got := diagnosticEvents(t, service, events, request("SELECT 1"))
	if len(got) == 0 || got[0].ID != string(id) || got[0].State != string(core.RunConnecting) {
		t.Fatalf("first event=%+v", got)
	}
	diag, ok := got[0].Payload.(*Diagnostic)
	if !ok || diag.Stage != StageQueued || diag.RunID != id || diag.Attempt != 1 || diag.ElapsedNanos < 0 {
		t.Fatalf("queued diagnostic=%+v", got[0].Payload)
	}
}

func TestC3652ConnectingStageMarker(t *testing.T) {
	events, service, _ := lifecycleFixture(t)
	release := make(chan struct{})
	var once sync.Once
	releaseResolver := func() { once.Do(func() { close(release) }) }
	service.resolver = blockingResolver{block: release}
	snapshot := trackEvents(events)
	id, err := service.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	var connecting *Diagnostic
	for time.Now().Before(deadline) && connecting == nil {
		for _, ev := range snapshot() {
			if diag, ok := ev.Payload.(*Diagnostic); ok && diag.Stage == StageConnecting {
				connecting = diag
			}
		}
	}
	releaseResolver()
	if connecting == nil || connecting.RunID != id || connecting.ElapsedNanos < 0 {
		t.Fatalf("connecting diagnostic=%+v events=%+v", connecting, snapshot())
	}
	service.Close()
}

func TestC3653ExecutingStageMarker(t *testing.T) {
	events, service, runner := lifecycleFixture(t)
	defer service.Close()
	runner.delay = 30 * time.Millisecond
	_, got := diagnosticEvents(t, service, events, request("SELECT 1"))
	stages := diagnosticStages(got)
	if len(stages) < 3 || stages[0] != StageQueued || stages[1] != StageConnecting || stages[2] != StageExecuting {
		t.Fatalf("stages=%v", stages)
	}
	for _, ev := range got {
		if diag, ok := ev.Payload.(*Diagnostic); ok && diag.Stage == StageExecuting && ev.State != string(core.RunRunning) {
			t.Fatalf("executing state=%s", ev.State)
		}
	}
}

func TestC3654FirstRowStageMarker(t *testing.T) {
	events := core.NewDispatcher()
	service := NewService(events, okResolver{})
	service.RegisterRunner(core.DriverPostgres, &diagnosticProgressRunner{lifecycleRunner: &lifecycleRunner{}})
	defer service.Close()
	_, got := diagnosticEvents(t, service, events, request("SELECT 1"))
	stages := diagnosticStages(got)
	want := []DiagnosticStage{StageQueued, StageConnecting, StageExecuting, StageFirstRow, StageCompleted}
	if len(stages) != len(want) {
		t.Fatalf("stages=%v want=%v", stages, want)
	}
	for i := range want {
		if stages[i] != want[i] {
			t.Fatalf("stages=%v want=%v", stages, want)
		}
	}
	for _, ev := range got {
		if diag, ok := ev.Payload.(*Diagnostic); ok && diag.Stage == StageFirstRow {
			if diag.RowsRead != 1 || diag.Truncated || ev.State != string(core.RunRunning) {
				t.Fatalf("first-row diagnostic=%+v state=%s", diag, ev.State)
			}
		}
	}
}

func TestC3655CompletedStageMarker(t *testing.T) {
	events, service, _ := lifecycleFixture(t)
	defer service.Close()
	id, got := diagnosticEvents(t, service, events, request("SELECT 1"))
	terminal := got[len(got)-1]
	result, ok := terminal.Payload.(*Result)
	if !ok || result.Diagnostic == nil || result.Diagnostic.Stage != StageCompleted || result.Diagnostic.RunID != id || result.Diagnostic.RowsRead != 1 {
		t.Fatalf("terminal=%+v", terminal)
	}
	if result.Snapshot.RunID != id || !core.RunState(terminal.State).Terminal() {
		t.Fatalf("terminal ownership=%+v", terminal)
	}
	terminals := 0
	var previous time.Duration
	for _, ev := range got {
		if core.RunState(ev.State).Terminal() {
			terminals++
		}
		if diag, ok := ev.Payload.(*Diagnostic); ok {
			if diag.ElapsedNanos < previous {
				t.Fatalf("diagnostic time moved backwards: %+v", diag)
			}
			previous = diag.ElapsedNanos
		}
	}
	if terminals != 1 {
		t.Fatalf("terminal count=%d", terminals)
	}
}
