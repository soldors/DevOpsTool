package exec

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sqltext"
)

type v33FreezeCall struct {
	target core.Target
	sql    string
}

type v33FreezeRunner struct {
	mu    sync.Mutex
	calls []v33FreezeCall
	fn    func(context.Context, int) (*core.ResultSnapshot, error)
}

func (r *v33FreezeRunner) RunQuery(ctx context.Context, target core.Target, _ core.Secrets, sql string, _ int) (*core.ResultSnapshot, error) {
	r.mu.Lock()
	r.calls = append(r.calls, v33FreezeCall{target: target, sql: sql})
	index := len(r.calls) - 1
	r.mu.Unlock()
	if r.fn != nil {
		return r.fn(ctx, index)
	}
	return &core.ResultSnapshot{Columns: []core.Column{{Name: "one", TypeName: "int4"}}, Rows: []core.Row{{{Value: int64(1), Text: "1"}}}}, nil
}

func (r *v33FreezeRunner) snapshot() []v33FreezeCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]v33FreezeCall(nil), r.calls...)
}

func v33RetryFixture(t *testing.T) (*core.Dispatcher, *Service, *v33FreezeRunner) {
	t.Helper()
	events := core.NewDispatcher()
	s := NewService(events, okResolver{})
	t.Cleanup(s.Close)
	runner := &v33FreezeRunner{}
	s.RegisterRunner(core.DriverPostgres, runner)
	return events, s, runner
}

func v33WaitRun(t *testing.T, snapshot func() []core.Event, id core.RunID) core.Event {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, event := range snapshot() {
			if event.ID == string(id) && core.RunState(event.State).Terminal() {
				return event
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("run %s did not terminate", id)
	return core.Event{}
}

func v33LocatedRequest(t *testing.T, script, selected string, target core.Target, session core.SessionID) (Request, sqltext.Statement) {
	t.Helper()
	start := strings.Index(script, selected)
	if start < 0 {
		t.Fatalf("selected text %q missing from script", selected)
	}
	statement, ok := sqltext.Locate(script, start, start+len(selected))
	if !ok || statement.Text != selected {
		t.Fatalf("located statement = %+v, want %q", statement, selected)
	}
	return Request{SessionID: session, Generation: 1, Target: target, SQL: statement.Text}, statement
}

func TestV33C3431RetryFreeze(t *testing.T) {
	target := roTarget()
	script := "SELECT 1; SELECT 2;"
	req, statement := v33LocatedRequest(t, script, "SELECT 2", target, "tab-a")
	t.Run("C3431", func(t *testing.T) {
		events, s, runner := v33RetryFixture(t)
		snapshot := trackEvents(events)
		started := make(chan struct{})
		var once sync.Once
		runner.fn = func(ctx context.Context, index int) (*core.ResultSnapshot, error) {
			if index == 0 {
				once.Do(func() { close(started) })
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return &core.ResultSnapshot{}, nil
		}
		firstID, err := s.Start(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		<-started
		s.Cancel(firstID)
		if terminal := v33WaitRun(t, snapshot, firstID); terminal.State != string(core.RunCanceled) {
			t.Fatalf("canceled terminal = %+v", terminal)
		}
		secondID, err := s.Start(context.Background(), req)
		if err != nil {
			t.Fatal(err)
		}
		if terminal := v33WaitRun(t, snapshot, secondID); terminal.State != string(core.RunSucceeded) {
			t.Fatalf("retry terminal = %+v", terminal)
		}
		calls := runner.snapshot()
		if len(calls) != 2 || calls[0] != calls[1] || script[statement.Start:statement.End] != req.SQL {
			t.Fatalf("cancel retry changed frozen input: calls=%+v range=%+v", calls, statement)
		}
	})
	t.Run("C3432", func(t *testing.T) {
		_, s, runner := v33RetryFixture(t)
		runner.fn = func(_ context.Context, index int) (*core.ResultSnapshot, error) {
			if index == 0 {
				return nil, core.NewError(core.ErrInternal, "fixture", "synthetic failure", nil)
			}
			return &core.ResultSnapshot{}, nil
		}
		if _, err := s.Run(context.Background(), req); err == nil {
			t.Fatal("expected synthetic failure")
		}
		result, err := s.Run(context.Background(), req)
		if err != nil || result == nil {
			t.Fatalf("retry after failure: %+v, %v", result, err)
		}
		calls := runner.snapshot()
		if len(calls) != 2 || calls[0] != calls[1] || result.Snapshot.SQL != req.SQL || result.Snapshot.Target != target {
			t.Fatalf("failure retry changed frozen input: calls=%+v snapshot=%+v", calls, result.Snapshot)
		}
	})
	t.Run("C3433", func(t *testing.T) {
		_, s, runner := v33RetryFixture(t)
		if _, err := s.Run(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		edited := "SELECT 1; SELECT 22;"
		editedReq, editedStatement := v33LocatedRequest(t, edited, "SELECT 22", target, "tab-a")
		if _, err := s.Run(context.Background(), editedReq); err != nil {
			t.Fatal(err)
		}
		calls := runner.snapshot()
		if len(calls) != 2 || calls[0].sql != "SELECT 2" || calls[1].sql != "SELECT 22" || edited[editedStatement.Start:editedStatement.End] != editedReq.SQL || calls[0].target != calls[1].target {
			t.Fatalf("edited run did not freeze new text independently: calls=%+v range=%+v", calls, editedStatement)
		}
	})
	t.Run("C3434", func(t *testing.T) {
		_, s, runner := v33RetryFixture(t)
		if _, err := s.Run(context.Background(), req); err != nil {
			t.Fatal(err)
		}
		renamed := req
		renamed.Target.AssetName = "renamed display label"
		if _, err := s.Run(context.Background(), renamed); err != nil {
			t.Fatal(err)
		}
		calls := runner.snapshot()
		if len(calls) != 2 || calls[0].sql != calls[1].sql || calls[0].target.AssetID != calls[1].target.AssetID || calls[0].target.Host != calls[1].target.Host || calls[0].target.Database != calls[1].target.Database || calls[1].target.AssetName != renamed.Target.AssetName {
			t.Fatalf("asset rename changed target identity: calls=%+v", calls)
		}
	})
	t.Run("C3435", func(t *testing.T) {
		_, s, runner := v33RetryFixture(t)
		tabA := req
		tabA.SessionID = "tab-a"
		tabB := req
		tabB.SessionID = "tab-b"
		first, err := s.Run(context.Background(), tabA)
		if err != nil {
			t.Fatal(err)
		}
		second, err := s.Run(context.Background(), tabB)
		if err != nil {
			t.Fatal(err)
		}
		calls := runner.snapshot()
		if first.RunID == second.RunID || len(calls) != 2 || calls[0] != calls[1] || first.Snapshot.SQL != second.Snapshot.SQL || first.Snapshot.Target != second.Snapshot.Target {
			t.Fatalf("two-tab query freeze mismatch: first=%+v second=%+v calls=%+v", first, second, calls)
		}
	})
}
