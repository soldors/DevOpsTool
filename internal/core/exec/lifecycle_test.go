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

func trackEvents(events *core.Dispatcher) func() []core.Event {
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	return func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}
}

func TestStartEventSequenceAndRetry(t *testing.T) {
	events, s, _ := lifecycleFixture(t)
	snapshot := trackEvents(events)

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

// 并发规则（G09 演进）：只读查询可有上限并行，同一会话只允许一条。
func TestConcurrentReadOnlyRunsAreBounded(t *testing.T) {
	_, s, r := lifecycleFixture(t)
	r.delay = 200 * time.Millisecond
	started := make(chan struct{}, 8)
	r.onStart = func() {
		select {
		case started <- struct{}{}:
		default:
		}
	}
	s.SetMaxConcurrent(2)
	defer s.Close()

	reqA := request("SELECT 1")
	reqB := request("SELECT 1")
	if _, err := s.Start(context.Background(), reqA); err != nil {
		t.Fatal(err)
	}
	// 不同标签（会话）可并行。
	if _, err := s.Start(context.Background(), reqB); err != nil {
		t.Fatalf("第二个只读查询应允许并行: %v", err)
	}
	// 同一会话重复发起被拦截。
	dup := reqA
	dup.SQL = "SELECT 2"
	if _, err := s.Start(context.Background(), dup); !core.IsKind(err, core.ErrState) {
		t.Fatalf("同一标签重复发起应拒绝: %v", err)
	}
	// 达到上限后第 3 个并行查询被拒绝。
	if _, err := s.Start(context.Background(), request("SELECT 3")); !core.IsKind(err, core.ErrState) {
		t.Fatalf("超过并发上限应拒绝: %v", err)
	}
	if got := len(s.ActiveRuns()); got != 2 {
		t.Fatalf("active runs=%d want 2", got)
	}
	// 等待全部完成后可再次发起。
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && len(s.ActiveRuns()) > 0 {
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := s.Start(context.Background(), request("SELECT 4")); err != nil {
		t.Fatalf("完成后应允许新任务: %v", err)
	}
}

// 写操作必须独占：只读并行期间写请求被拒绝，写运行期间只读也被拒绝。
func TestWriteRunStaysExclusive(t *testing.T) {
	_, s, r := lifecycleFixture(t)
	r.delay = 200 * time.Millisecond
	defer s.Close()

	readOnly := request("SELECT 1")
	if _, err := s.Start(context.Background(), readOnly); err != nil {
		t.Fatal(err)
	}
	write := request("UPDATE t SET a=1")
	if _, err := s.Start(context.Background(), write); !core.IsKind(err, core.ErrState) {
		t.Fatalf("只读并行期间写请求应被拒绝: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && len(s.ActiveRuns()) > 0 {
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := s.Start(context.Background(), write); err != nil {
		t.Fatalf("空闲时写请求应允许: %v", err)
	}
	// 写运行期间只读被拒（独占门禁）。
	if _, err := s.Start(context.Background(), request("SELECT 2")); !core.IsKind(err, core.ErrState) {
		t.Fatalf("写运行期间只读请求应被拒绝: %v", err)
	}
}

// 取消 A 不影响 B，且各自终态独立。
func TestCancelOneRunDoesNotAffectOther(t *testing.T) {
	events, s, r := lifecycleFixture(t)
	r.delay = 400 * time.Millisecond
	snapshot := trackEvents(events)
	defer s.Close()

	idA, err := s.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	idB, err := s.Start(context.Background(), request("SELECT 2"))
	if err != nil {
		t.Fatal(err)
	}
	s.Cancel(idA)
	termA := waitDiagnosticTerminal(t, snapshot, idA)
	termB := waitDiagnosticTerminal(t, snapshot, idB)
	if termA.State != string(core.RunCanceled) {
		t.Fatalf("A state=%s want canceled", termA.State)
	}
	if termB.State != string(core.RunSucceeded) {
		t.Fatalf("B state=%s want succeeded（取消 A 不应影响 B）", termB.State)
	}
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
	snapshot := trackEvents(events)

	id, err := s.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(30 * time.Millisecond)
	s.Cancel(id)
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
	if terminal == nil || terminal.State != string(core.RunCanceled) {
		t.Fatalf("连接阶段取消应得到 canceled: %+v", snapshot())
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
	snapshot := trackEvents(events)
	req := request("SELECT pg_sleep(1)")
	req.Timeout = 80 * time.Millisecond
	id, err := s.Start(context.Background(), req)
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
	if terminal == nil || terminal.State != string(core.RunTimedOut) {
		t.Fatalf("应超时: %+v", snapshot())
	}
	if terminal.Err == nil || terminal.Err.Kind != core.ErrTimeout {
		t.Fatalf("超时应携带 timeout 错误: %+v", terminal.Err)
	}
	s.Close()
}

func TestFailureTerminal(t *testing.T) {
	events, s, r := lifecycleFixture(t)
	r.err = core.NewError(core.ErrInternal, "pg", "ERROR 语法错误", nil)
	snapshot := trackEvents(events)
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
	if terminal == nil || terminal.State != string(core.RunFailed) {
		t.Fatalf("应失败: %+v", snapshot())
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
	snapshot := trackEvents(events)
	id, err := s.Start(context.Background(), request("SELECT 1"))
	if err != nil {
		t.Fatal(err)
	}
	s.Cancel(id)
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
	if terminal == nil || terminal.State != string(core.RunSucceeded) {
		t.Fatalf("驱动先完成应确认成功: %+v", snapshot())
	}
	s.Close()
}
