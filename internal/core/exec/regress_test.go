package exec

// G46 · 生命周期回归：快速完成竞争、取消后重试、超时与关闭、旧代次；
// 终态只记录一次（SQL-01–SQL-04）。

import (
	"context"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

// fastRunner 立即返回结果（忽略取消）。
type fastRunner struct{}

func (fastRunner) RunQuery(context.Context, core.Target, core.Secrets, string, int) (*core.ResultSnapshot, error) {
	return &core.ResultSnapshot{
		Columns:     []core.Column{{Name: "one", TypeName: "int4"}},
		Rows:        []core.Row{{{Value: int64(1), Text: "1"}}},
		ReadRows:    1,
		CompletedAt: time.Now(),
	}, nil
}

// TestRapidCompletionRaceCancel 快速完成与取消竞争：每个 RunID 恰一个终态。
func TestRapidCompletionRaceCancel(t *testing.T) {
	events := core.NewDispatcher()
	s := NewService(events, okResolver{})
	s.RegisterRunner(core.DriverPostgres, fastRunner{})

	var mu sync.Mutex
	terminals := map[string][]string{}
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		if ev.Kind == core.EventRun && core.RunState(ev.State).Terminal() {
			terminals[ev.ID] = append(terminals[ev.ID], ev.State)
		}
		mu.Unlock()
	})

	const n = 30
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(k int) {
			defer wg.Done()
			ctx := context.Background()
			var cancel context.CancelFunc
			if k%3 == 0 {
				ctx, cancel = context.WithCancel(ctx)
				go func() {
					time.Sleep(time.Duration(k%7) * time.Millisecond)
					cancel()
				}()
			}
			id, err := s.Start(ctx, request("SELECT 1"))
			if err != nil {
				return // 已取消或被单任务槽拒绝
			}
			// 竞争：立即取消（多数落在完成之后 → 无效取消）。
			if k%2 == 0 {
				s.Cancel(id)
			}
			if cancel != nil {
				cancel()
			}
		}(i)
	}
	// 等全部完成。
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		done := 0
		for _, states := range terminals {
			if len(states) == 1 {
				done++
			}
		}
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		if _, _, active := s.ActiveRun(); !active {
			mu.Lock()
			count := len(terminals)
			mu.Unlock()
			if count >= n/2 { // 至少一半走到了终态
				break
			}
		}
	}
	s.Close()
	mu.Lock()
	defer mu.Unlock()
	for id, states := range terminals {
		if len(states) != 1 {
			t.Fatalf("RunID %s 终态数量 %d ≠ 1: %v", id, len(states), states)
		}
	}
}

// TestCancelThenRetry 取消后重试（审计幂等见 audit 包 TestAuditCountMatchesExecution）。
func TestCancelThenRetry(t *testing.T) {
	events := core.NewDispatcher()
	s := NewService(events, okResolver{})
	slow := &lifecycleRunner{delay: time.Second}
	s.RegisterRunner(core.DriverPostgres, slow)

	var mu sync.Mutex
	var log []core.Event
	events.Subscribe(func(ev core.Event) { mu.Lock(); log = append(log, ev); mu.Unlock() })
	target := roTarget()
	target.Database = "audit-once"

	// 运行 1：取消。
	id1, err := s.Start(context.Background(), Request{SessionID: "s1", Target: target, SQL: "SELECT 1", Generation: 1})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	s.Cancel(id1)
	waitTerminalFor(t, &mu, &log, string(id1))
	// 运行 2：重试（快 runner，直接成功）。
	s.RegisterRunner(core.DriverPostgres, fastRunner{})
	id2, err := s.Start(context.Background(), Request{SessionID: "s1", Target: target, SQL: "SELECT 2", Generation: 1})
	if err != nil {
		t.Fatal(err)
	}
	waitTerminalFor(t, &mu, &log, string(id2))

}

func waitTerminalFor(t *testing.T, mu *sync.Mutex, log *[]core.Event, id string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		found := false
		for _, ev := range *log {
			if ev.ID == id && core.RunState(ev.State).Terminal() {
				found = true
			}
		}
		mu.Unlock()
		if found {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("任务 %s 未到终态", id)
}

// TestTimeoutAndCloseRegression 超时与关闭回归（单任务槽下交互）。
func TestTimeoutAndCloseRegression(t *testing.T) {
	events := core.NewDispatcher()
	s := NewService(events, okResolver{})
	r := &lifecycleRunner{delay: time.Second}
	s.RegisterRunner(core.DriverPostgres, r)

	var mu sync.Mutex
	var log []core.Event
	events.Subscribe(func(ev core.Event) { mu.Lock(); log = append(log, ev); mu.Unlock() })

	// 超时。
	req := request("SELECT pg_sleep(1)")
	req.Timeout = 50 * time.Millisecond
	id, err := s.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	waitTerminalFor(t, &mu, &log, string(id))
	if _, _, active := s.ActiveRun(); active {
		t.Fatal("超时后应释放运行槽")
	}
	// 关闭：拒绝新任务。
	s.Close()
	if _, err := s.Start(context.Background(), request("SELECT 1")); !core.IsKind(err, core.ErrState) {
		t.Fatalf("关闭后应拒绝: %v", err)
	}
}
