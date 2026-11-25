package exec

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestV31C31Lifecycle(t *testing.T) {
	t.Run("C3313", func(t *testing.T) { testV31C3313(t) })
	t.Run("C3314", func(t *testing.T) { testV31C3314(t) })
	t.Run("C3315", func(t *testing.T) { testV31C3315(t) })
	t.Run("C3316", func(t *testing.T) { testV31C3316(t) })
	t.Run("C3319", func(t *testing.T) { testV31C3319(t) })
	t.Run("C3320", func(t *testing.T) { testV31C3320(t) })
}

type v31PermissionOnCancelRunner struct{}

func (v31PermissionOnCancelRunner) RunQuery(ctx context.Context, _ core.Target, _ core.Secrets, _ string, _ int) (*core.ResultSnapshot, error) {
	<-ctx.Done()
	return nil, core.NewError(core.ErrPermission, "postgres.run", "只读会话拒绝写入", nil)
}

func testV31C3313(t *testing.T) {
	events := core.NewDispatcher()
	service := NewService(events, okResolver{})
	service.RegisterRunner(core.DriverPostgres, v31PermissionOnCancelRunner{})
	terminal := make(chan core.Event, 1)
	events.Subscribe(func(event core.Event) {
		if event.Kind == core.EventRun && core.RunState(event.State).Terminal() {
			terminal <- event
		}
	})
	id, err := service.Start(context.Background(), request(`INSERT INTO t VALUES (1)`))
	if err != nil {
		t.Fatal(err)
	}
	service.Cancel(id)
	event := <-terminal
	service.Close()
	if event.ID != string(id) || event.State != string(core.RunCanceled) || !core.IsKind(event.Err, core.ErrPermission) {
		t.Fatalf("write/cancel terminal=%+v", event)
	}
	t.Logf("driver_error=permission context=canceled terminal=canceled cause_kind=permission terminals=1")
}

func testV31C3314(t *testing.T) {
	_, service, runner := lifecycleFixture(t)
	runner.delay = 150 * time.Millisecond
	started := make(chan struct{})
	var once sync.Once
	runner.onStart = func() { once.Do(func() { close(started) }) }
	first, err := service.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	<-started
	second, err := service.Start(context.Background(), request("SELECT 2"))
	service.Close()
	if first == "" || second != "" || !core.IsKind(err, core.ErrState) {
		t.Fatalf("duplicate start first=%q second=%q err=%v", first, second, err)
	}
	t.Logf("active_run=%s duplicate_rejected=true kind=state reused=false", first)
}

type v31IgnoringCloseRunner struct {
	active  atomic.Int32
	started chan struct{}
	once    sync.Once
}

func (r *v31IgnoringCloseRunner) RunQuery(context.Context, core.Target, core.Secrets, string, int) (*core.ResultSnapshot, error) {
	r.active.Add(1)
	defer r.active.Add(-1)
	r.once.Do(func() { close(r.started) })
	time.Sleep(180 * time.Millisecond)
	return &core.ResultSnapshot{Columns: []core.Column{{Name: "one"}}, Rows: []core.Row{{{Text: "1"}}}}, nil
}

func testV31C3315(t *testing.T) {
	_, service, _ := lifecycleFixture(t)
	runner := &v31IgnoringCloseRunner{started: make(chan struct{})}
	service.RegisterRunner(core.DriverPostgres, runner)
	if _, err := service.Start(context.Background(), request("SELECT 1")); err != nil {
		t.Fatal(err)
	}
	<-runner.started
	began := time.Now()
	service.Close()
	elapsed := time.Since(began)
	if elapsed < 150*time.Millisecond || elapsed > 2*time.Second || runner.active.Load() != 0 {
		t.Fatalf("close elapsed=%s active=%d", elapsed, runner.active.Load())
	}
	if _, err := service.Start(context.Background(), request("SELECT 2")); !core.IsKind(err, core.ErrState) {
		t.Fatalf("start after close=%v", err)
	}
	t.Logf("close_wait_ms=%d active_after=0 new_start=state", elapsed.Milliseconds())
}

func testV31C3316(t *testing.T) {
	events := core.NewDispatcher()
	service := NewService(events, okResolver{})
	queue := make(chan core.Event, 32)
	events.Subscribe(func(event core.Event) {
		if event.Kind == core.EventRun {
			queue <- event
		}
	})
	service.RegisterRunner(core.DriverPostgres, fastRunner{})
	oldID, err := service.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, _, active := service.ActiveRun(); !active {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("old run did not finish")
		}
		time.Sleep(5 * time.Millisecond)
	}

	runner := &lifecycleRunner{delay: 250 * time.Millisecond}
	started := make(chan struct{})
	var once sync.Once
	runner.onStart = func() { once.Do(func() { close(started) }) }
	service.RegisterRunner(core.DriverPostgres, runner)
	newID, err := service.Start(context.Background(), request("SELECT 2"))
	if err != nil {
		t.Fatal(err)
	}
	<-started
	oldTerminal := false
	newTerminal := false
	for !oldTerminal || !newTerminal {
		select {
		case event := <-queue:
			if event.ID == string(oldID) && core.RunState(event.State).Terminal() {
				oldTerminal = true
				if activeID, _, active := service.ActiveRun(); !active || activeID != newID {
					t.Fatalf("late old terminal disturbed new run: active=%q,%v", activeID, active)
				}
			}
			if event.ID == string(newID) && core.RunState(event.State).Terminal() {
				newTerminal = true
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for terminal events")
		}
	}
	service.Close()
	if oldID == newID {
		t.Fatal("old and new RunID reused")
	}
	t.Logf("old_terminal_delivered_while_new_active=true new_run=%s new_terminal=succeeded", newID)
}

func testV31C3319(t *testing.T) {
	events := core.NewDispatcher()
	service := NewService(events, okResolver{})
	service.RegisterRunner(core.DriverPostgres, fastRunner{})
	var mu sync.Mutex
	var log []core.Event
	events.Subscribe(func(event core.Event) {
		mu.Lock()
		log = append(log, event)
		mu.Unlock()
	})
	target := roTarget()
	first := request("SELECT 1")
	first.Target = target
	first.SessionID = "session-a"
	second := request("SELECT 2")
	second.Target = target
	second.SessionID = "session-b"
	second.Generation = 2
	firstID, err := service.Start(context.Background(), first)
	if err != nil {
		t.Fatal(err)
	}
	waitTerminalFor(t, &mu, &log, string(firstID))
	secondID, err := service.Start(context.Background(), second)
	if err != nil {
		t.Fatal(err)
	}
	waitTerminalFor(t, &mu, &log, string(secondID))
	service.Close()
	if firstID == secondID {
		t.Fatal("session RunID reused")
	}
	counts := map[string]int{}
	for _, event := range log {
		if event.ID != string(firstID) && event.ID != string(secondID) {
			t.Fatalf("unexpected event owner=%+v", event)
		}
		wantSession := first.SessionID
		wantGeneration := first.Generation
		if event.ID == string(secondID) {
			wantSession = second.SessionID
			wantGeneration = second.Generation
		}
		if event.SessionID != wantSession || event.Generation != wantGeneration {
			t.Fatalf("session attribution=%+v", event)
		}
		if core.RunState(event.State).Terminal() {
			counts[event.ID]++
		}
	}
	if counts[string(firstID)] != 1 || counts[string(secondID)] != 1 {
		t.Fatalf("terminal counts=%v", counts)
	}
	t.Logf("same_database=true sessions=2 run_ids_distinct=true terminal_each=1 generations=1,2")
}

func testV31C3320(t *testing.T) {
	events := core.NewDispatcher()
	service := NewService(events, okResolver{})
	runner := &lifecycleRunner{delay: time.Second}
	started := make(chan struct{})
	var once sync.Once
	runner.onStart = func() { once.Do(func() { close(started) }) }
	service.RegisterRunner(core.DriverPostgres, runner)
	var mu sync.Mutex
	terminals := 0
	events.Subscribe(func(event core.Event) {
		if event.Kind == core.EventRun && core.RunState(event.State).Terminal() {
			mu.Lock()
			terminals++
			mu.Unlock()
		}
	})
	id, err := service.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	<-started
	for i := 0; i < 20; i++ {
		service.Cancel(id)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		done := terminals == 1
		mu.Unlock()
		if done {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	service.Close()
	mu.Lock()
	defer mu.Unlock()
	if terminals != 1 {
		t.Fatalf("terminal count after repeated cancel=%d", terminals)
	}
	t.Logf("cancel_calls=20 terminal_events=1 state=canceled")
}
