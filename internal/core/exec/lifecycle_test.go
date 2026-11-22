package exec

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
)

// lifecycleRunner 记录调用次数与活跃数，可配置忽略取消。
type lifecycleRunner struct {
	mu        sync.Mutex
	active    int32
	peak      int32
	ignoreCtx bool
	delay     time.Duration
	err       error
	onStart   func()
}

func (f *lifecycleRunner) RunQuery(ctx context.Context, t core.Target, _ core.Secrets, sql string, limit int) (*core.ResultSnapshot, error) {
	n := atomic.AddInt32(&f.active, 1)
	for {
		peak := atomic.LoadInt32(&f.peak)
		if peak >= n || atomic.CompareAndSwapInt32(&f.peak, peak, n) {
			break
		}
	}
	defer atomic.AddInt32(&f.active, -1)
	if f.onStart != nil {
		f.onStart()
	}
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			if !f.ignoreCtx {
				return nil, ctx.Err()
			}
		}
	}
	if f.err != nil {
		return nil, f.err
	}
	return &core.ResultSnapshot{
		Columns: []core.Column{{Name: "one", TypeName: "int4"}},
		Rows:    []core.Row{{{Value: int64(1), Text: "1"}}},
	}, nil
}

func lifecycleFixture(t *testing.T) (*core.Dispatcher, *Service, *lifecycleRunner) {
	t.Helper()
	events := core.NewDispatcher()
	s := NewService(events, okResolver{})
	r := &lifecycleRunner{}
	s.RegisterRunner(core.DriverPostgres, r)
	return events, s, r
}

func TestStartEventSequenceAndRetry(t *testing.T) {
	events, s, _ := lifecycleFixture(t)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	snapshot := func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}

	id, err := s.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	var terminal *core.Event
	for time.Now().Before(deadline) && terminal == nil {
		for _, ev := range snapshot() {
			if ev.ID == string(id) && core.RunState(ev.State).Terminal() {
				e := ev
				terminal = &e
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	if terminal == nil {
		t.Fatalf("未收到终态: %+v", snapshot())
	}
	if terminal.State != string(core.RunSucceeded) {
		t.Fatalf("应成功: %+v", terminal)
	}
	result, ok := terminal.Payload.(*Result)
	if !ok || result.RunID != id || result.Snapshot == nil {
		t.Fatalf("成功终态应携带结果: %+v", terminal.Payload)
	}
	if result.Snapshot.RunID != id || result.Snapshot.Target != roTarget() && result.Snapshot.SQL != "SELECT 1" {
		t.Fatalf("快照归属错误: %+v", result.Snapshot)
	}
	if terminal.SessionID == "" || terminal.Generation != 1 {
		t.Fatalf("事件应携带会话与代次: %+v", terminal)
	}
	// 重试：终态后可再次发起，获得新 RunID。
	id2, err := s.Start(context.Background(), request("SELECT 2"))
	if err != nil {
		t.Fatalf("重试应允许: %v", err)
	}
	if id2 == id {
		t.Fatal("重试应产生新 RunID")
	}
	s.Close()
}

func TestSingleTaskConcurrencyRule(t *testing.T) {
	_, s, r := lifecycleFixture(t)
	r.delay = 200 * time.Millisecond
	started := make(chan struct{})
	var once sync.Once
	r.onStart = func() { once.Do(func() { close(started) }) }

	id1, err := s.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	<-started
	// 第二次发起被拒绝。
	_, err = s.Start(context.Background(), request("SELECT 2"))
	if !core.IsKind(err, core.ErrState) {
		t.Fatalf("并发发起应拒绝: %v", err)
	}
	if _, _, ok := s.ActiveRun(); !ok {
		t.Fatal("任务应仍在运行")
	}
	// 等待第一条完成。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, _, ok := s.ActiveRun(); !ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	// 完成后可再次发起。
	if _, err := s.Start(context.Background(), request("SELECT 3")); err != nil {
		t.Fatalf("完成后应允许新任务: %v", err)
	}
	_ = id1
	s.Close()
}

func TestCancelOnlyAffectsOwnedTask(t *testing.T) {
	events, s, r := lifecycleFixture(t)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	r.delay = 400 * time.Millisecond
	probeCtx := make(chan context.Context, 1)
	oldStart := r.onStart
	r.onStart = nil
	_ = oldStart
	// 用包装 runner 捕获 ctx。
	inner := r
	wrapped := ctxCapture{inner: inner, out: probeCtx}
	s.RegisterRunner(core.DriverPostgres, &wrapped)

	id, err := s.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := <-probeCtx
	// 错误 ID 的取消无效。
	s.Cancel(core.RunID("run-bogus"))
	select {
	case <-ctx.Done():
		t.Fatal("错误 ID 不应取消任务")
	default:
	}
	s.Cancel(id)
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("取消未传播")
	}
	// 等待终态事件（驱动返回与发布之间有窗口）。
	deadline := time.Now().Add(2 * time.Second)
	var terminal *core.Event
	var requested bool
	for time.Now().Before(deadline) && terminal == nil {
		mu.Lock()
		for _, ev := range got {
			if ev.ID != string(id) {
				continue
			}
			if ev.State == string(core.RunCancelRequested) {
				requested = true
			}
			if core.RunState(ev.State).Terminal() {
				e := ev
				terminal = &e
			}
		}
		mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	if terminal == nil || terminal.State != string(core.RunCanceled) || !requested {
		mu.Lock()
		t.Fatalf("事件序列缺少取消态: %+v", got)
		mu.Unlock()
	}
	s.Close()
}

type ctxCapture struct {
	inner *lifecycleRunner
	out   chan context.Context
}

func (c *ctxCapture) RunQuery(ctx context.Context, t core.Target, s core.Secrets, sql string, limit int) (*core.ResultSnapshot, error) {
	select {
	case c.out <- ctx:
	default:
	}
	return c.inner.RunQuery(ctx, t, s, sql, limit)
}

func TestCancelDuringConnecting(t *testing.T) {
	events, s, _ := lifecycleFixture(t)
	// 阻塞解析器模拟连接阶段。
	block := make(chan struct{})
	s.resolver = blockingResolver{block: block}
	var got []core.Event
	events.Subscribe(func(ev core.Event) { got = append(got, ev) })

	id, err := s.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	s.Cancel(id)
	deadline := time.Now().Add(2 * time.Second)
	var terminal *core.Event
	for time.Now().Before(deadline) && terminal == nil {
		for _, ev := range got {
			if ev.ID == string(id) && core.RunState(ev.State).Terminal() {
				e := ev
				terminal = &e
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	if terminal == nil || terminal.State != string(core.RunCanceled) {
		t.Fatalf("连接阶段取消应得到 canceled: %+v", got)
	}
	close(block)
	s.Close()
}

type blockingResolver struct {
	block chan struct{}
}

func (b blockingResolver) Resolve(ctx context.Context, ref core.CredentialRef) (core.Secrets, error) {
	select {
	case <-b.block:
		return core.Secrets{"password": "x"}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestTimeoutProducesTimedOutState(t *testing.T) {
	events, s, r := lifecycleFixture(t)
	r.delay = 500 * time.Millisecond
	var got []core.Event
	events.Subscribe(func(ev core.Event) { got = append(got, ev) })
	req := request("SELECT pg_sleep(1)")
	req.Timeout = 80 * time.Millisecond
	id, err := s.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	var terminal *core.Event
	for time.Now().Before(deadline) && terminal == nil {
		for _, ev := range got {
			if ev.ID == string(id) && core.RunState(ev.State).Terminal() {
				e := ev
				terminal = &e
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	if terminal == nil || terminal.State != string(core.RunTimedOut) {
		t.Fatalf("应超时: %+v", got)
	}
	if terminal.Err == nil || terminal.Err.Kind != core.ErrTimeout {
		t.Fatalf("超时应携带 timeout 错误: %+v", terminal.Err)
	}
	s.Close()
}

func TestFailureTerminal(t *testing.T) {
	events, s, r := lifecycleFixture(t)
	r.err = core.NewError(core.ErrInternal, "pg", "ERROR 语法错误", nil)
	var got []core.Event
	events.Subscribe(func(ev core.Event) { got = append(got, ev) })
	id, err := s.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	var terminal *core.Event
	for time.Now().Before(deadline) && terminal == nil {
		for _, ev := range got {
			if ev.ID == string(id) && core.RunState(ev.State).Terminal() {
				e := ev
				terminal = &e
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	if terminal == nil || terminal.State != string(core.RunFailed) {
		t.Fatalf("应失败: %+v", got)
	}
	s.Close()
}

func TestCloseReclaimsAndRefuses(t *testing.T) {
	_, s, r := lifecycleFixture(t)
	r.delay = 2 * time.Second
	started := make(chan struct{})
	var once sync.Once
	r.onStart = func() { once.Do(func() { close(started) }) }
	if _, err := s.Start(context.Background(), request("SELECT 1")); err != nil {
		t.Fatal(err)
	}
	<-started
	done := make(chan struct{})
	go func() { s.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Close 未等待任务退出")
	}
	if n := atomic.LoadInt32(&r.active); n != 0 {
		t.Fatalf("Close 后应有 0 个活跃执行: %d", n)
	}
	if _, err := s.Start(context.Background(), request("SELECT 2")); !core.IsKind(err, core.ErrState) {
		t.Fatalf("关闭后应拒绝: %v", err)
	}
}

func TestCancelRequestedThenDriverSuccess(t *testing.T) {
	// 用户取消请求先到，但驱动在取消生效前完成：等驱动返回后确认成功。
	events, s, r := lifecycleFixture(t)
	r.delay = 150 * time.Millisecond
	r.ignoreCtx = true // 忽略取消，照常返回结果
	var got []core.Event
	events.Subscribe(func(ev core.Event) { got = append(got, ev) })
	id, err := s.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	s.Cancel(id)
	deadline := time.Now().Add(2 * time.Second)
	var terminal *core.Event
	for time.Now().Before(deadline) && terminal == nil {
		for _, ev := range got {
			if ev.ID == string(id) && core.RunState(ev.State).Terminal() {
				e := ev
				terminal = &e
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	if terminal == nil || terminal.State != string(core.RunSucceeded) {
		t.Fatalf("驱动先完成应确认成功: %+v", got)
	}
	s.Close()
}
