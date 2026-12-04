package exec

// timeout_unlimited_test.go · 「执行超时：不限」语义回归。
//
// 约定：Request.NoTimeout=true（或 Timeout<0）表示不设执行截止时间；
// 用户仍可通过取消（停止/关闭）终止。Timeout==0 保持旧行为（默认 30s）。

import (
	"context"
	"testing"
	"time"

	"opstool/internal/core"
)

// ① NoTimeout：不携带 deadline，且上下文可正常取消。
func TestRunContextNoTimeoutHasNoDeadline(t *testing.T) {
	ctx, cancel := runContext(context.Background(), Request{NoTimeout: true})
	defer cancel()
	if _, ok := ctx.Deadline(); ok {
		t.Fatal("NoTimeout request must not carry a deadline")
	}
	if err := ctx.Err(); err != nil {
		t.Fatalf("NoTimeout context should be live: %v", err)
	}
}

// ② 负超时同样视为不限（Explain 路径用 -1 表达）。
func TestRunContextNegativeTimeoutMeansUnlimited(t *testing.T) {
	ctx, cancel := runContext(context.Background(), Request{Timeout: -1 * time.Second})
	defer cancel()
	if _, ok := ctx.Deadline(); ok {
		t.Fatal("negative timeout must mean unlimited")
	}
}

// ③ 未设超时仍回落默认 30s；显式超时保留。
func TestRunContextDefaultsAndExplicit(t *testing.T) {
	ctx, cancel := runContext(context.Background(), Request{})
	defer cancel()
	dl, ok := ctx.Deadline()
	if !ok {
		t.Fatal("zero timeout must fall back to the default deadline")
	}
	if d := time.Until(dl); d > core.DefaultQueryTimeout+time.Second {
		t.Fatalf("default deadline too far: %v", d)
	}

	ctx2, cancel2 := runContext(context.Background(), Request{Timeout: 2 * time.Second})
	defer cancel2()
	dl2, ok := ctx2.Deadline()
	if !ok {
		t.Fatal("explicit timeout must set a deadline")
	}
	if d := time.Until(dl2); d > 3*time.Second {
		t.Fatalf("explicit deadline wrong: %v", d)
	}
}

// waitTerminal 等待指定 run 的终态事件，返回其状态。
func waitTerminal(t *testing.T, snapshot func() []core.Event, id core.RunID, within time.Duration) core.RunState {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		for _, ev := range snapshot() {
			if ev.ID == string(id) && core.RunState(ev.State).Terminal() {
				return core.RunState(ev.State)
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("未在 %v 内收到终态: %+v", within, snapshot())
	return ""
}

// ④ 端到端：NoTimeout 的慢查询能跑完（150ms，远超对照组 60ms 超时）。
func TestStartNoTimeoutQueryCompletes(t *testing.T) {
	events, s, r := lifecycleFixture(t)
	snapshot := trackEvents(events)
	r.delay = 150 * time.Millisecond
	defer s.Close()

	req := request("SELECT pg_sleep(0.15)")
	req.NoTimeout = true
	id, err := s.Start(context.Background(), req)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if got := waitTerminal(t, snapshot, id, 3*time.Second); got != core.RunSucceeded {
		t.Fatalf("no-timeout query must succeed, got %s", got)
	}
}

// ⑤ 对照组：同样的慢查询，显式 60ms 超时必须超时（确认超时机制仍生效）。
func TestStartExplicitTimeoutStillFires(t *testing.T) {
	events, s, r := lifecycleFixture(t)
	snapshot := trackEvents(events)
	r.delay = 400 * time.Millisecond
	defer s.Close()

	req := request("SELECT pg_sleep(0.4)")
	req.Timeout = 60 * time.Millisecond
	id, err := s.Start(context.Background(), req)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	got := waitTerminal(t, snapshot, id, 3*time.Second)
	if got != core.RunTimedOut && got != core.RunCanceled && got != core.RunFailed {
		t.Fatalf("explicit timeout must not succeed, got %s", got)
	}
}

// ⑥ 不限语义下「停止」仍可取消。
func TestStartNoTimeoutStillCancellable(t *testing.T) {
	events, s, r := lifecycleFixture(t)
	snapshot := trackEvents(events)
	r.delay = 3 * time.Second
	defer s.Close()

	req := request("SELECT pg_sleep(3)")
	req.NoTimeout = true
	id, err := s.Start(context.Background(), req)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	// 等它真正进入 running 再取消，避免取消早于启动。
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) && len(s.ActiveRuns()) == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	s.Cancel(id)
	got := waitTerminal(t, snapshot, id, 3*time.Second)
	if got == core.RunSucceeded {
		t.Fatal("cancel must terminate a no-timeout run")
	}
}

// ⑦ Explain 的「不限」语义：负超时不下发 deadline。
func TestExplainContextUnlimited(t *testing.T) {
	ctx, cancel := explainContext(context.Background(), -1)
	defer cancel()
	if _, ok := ctx.Deadline(); ok {
		t.Fatal("negative explain timeout must not set a deadline")
	}
	ctx2, cancel2 := explainContext(context.Background(), 2*time.Second)
	defer cancel2()
	if _, ok := ctx2.Deadline(); !ok {
		t.Fatal("explicit explain timeout must set a deadline")
	}
}
