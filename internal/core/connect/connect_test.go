package connect

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

// fakeResolver 固定返回一组秘密或错误。
type fakeResolver struct {
	err error
}

func (f fakeResolver) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	if f.err != nil {
		return nil, f.err
	}
	return core.Secrets{"password": "hunter2-secret"}, nil
}

// fakeDialer 计数活跃连接，注入延迟与错误，验证资源释放。
type fakeDialer struct {
	mu      sync.Mutex
	active  int
	peak    int
	delay   time.Duration
	err     *core.Error
	observe func(ctx context.Context) // 观察取消传播
}

func (f *fakeDialer) Ping(ctx context.Context, _ core.Target, _ core.Secrets) (core.ServerInfo, error) {
	f.mu.Lock()
	f.active++
	if f.active > f.peak {
		f.peak = f.active
	}
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.active--
		f.mu.Unlock()
	}()
	if f.observe != nil {
		f.observe(ctx)
	}
	select {
	case <-time.After(f.delay):
	case <-ctx.Done():
		return core.ServerInfo{}, ctx.Err()
	}
	if f.err != nil {
		return core.ServerInfo{}, f.err
	}
	return core.ServerInfo{Version: "PostgreSQL 16.2", Permission: core.PermissionReadOnly, TLSUsed: false}, nil
}

func (f *fakeDialer) ActiveCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.active
}

func targetFor(driver core.Driver) core.Target {
	return core.Target{
		AssetID:       core.NewAssetID(),
		AssetName:     "测试资产",
		Environment:   core.EnvTesting,
		Driver:        driver,
		Host:          "127.0.0.1",
		Port:          5432,
		Database:      "demo",
		CredentialRef: "cred-1",
		ReadOnly:      true,
	}
}

func newFixture(t *testing.T) (*core.Dispatcher, *Service, *fakeDialer) {
	t.Helper()
	events := core.NewDispatcher()
	s := NewService(events, fakeResolver{})
	d := &fakeDialer{}
	s.RegisterDialer(core.DriverPostgres, d)
	return events, s, d
}

func collectEvents(t *testing.T, events *core.Dispatcher) (func() []core.Event, func()) {
	t.Helper()
	var mu sync.Mutex
	var got []core.Event
	cancel := events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	return func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, cancel
}

func TestSuccessFlowAndOwnership(t *testing.T) {
	events, s, d := newFixture(t)
	d.delay = 10 * time.Millisecond // 保证耗时可在 Windows 粗粒度时钟上测到
	got, stop := collectEvents(t, events)
	defer stop()

	outcome := s.StartSync(context.Background(), targetFor(core.DriverPostgres))
	if outcome.State != core.TestSucceeded || outcome.Info == nil {
		t.Fatalf("应成功: %+v", outcome)
	}
	if outcome.Info.Version == "" || outcome.Elapsed <= 0 {
		t.Fatalf("服务器信息不完整: %+v", outcome.Info)
	}
	list := got()
	if len(list) != 2 {
		t.Fatalf("应有 2 个事件: %d", len(list))
	}
	if list[0].State != string(core.TestConnecting) || list[1].State != string(core.TestSucceeded) {
		t.Fatalf("事件序列不正确: %+v", list)
	}
	for _, ev := range list {
		if ev.ID != string(outcome.TestID) || ev.Kind != core.EventConnectTest {
			t.Fatalf("事件归属错误: %+v", ev)
		}
	}
	payload, ok := list[1].Payload.(*core.TestOutcome)
	if !ok || payload.TestID != outcome.TestID {
		t.Fatalf("终态事件应携带归属 outcome: %+v", list[1].Payload)
	}
}

func TestFailureClassification(t *testing.T) {
	cases := []struct {
		name string
		err  *core.Error
		want core.TestState
		kind core.ErrorKind
	}{
		{"地址", core.NewError(core.ErrAddress, "x", "无法连接", nil), core.TestFailed, core.ErrAddress},
		{"认证", core.NewError(core.ErrAuth, "x", "认证失败", nil), core.TestFailed, core.ErrAuth},
		{"证书", core.NewError(core.ErrTLS, "x", "证书校验失败", nil), core.TestFailed, core.ErrTLS},
		{"权限", core.NewError(core.ErrPermission, "x", "权限不足", nil), core.TestFailed, core.ErrPermission},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			events := core.NewDispatcher()
			s := NewService(events, fakeResolver{})
			s.RegisterDialer(core.DriverPostgres, &fakeDialer{err: c.err})
			outcome := s.StartSync(context.Background(), targetFor(core.DriverPostgres))
			if outcome.State != c.want || outcome.Err == nil || outcome.Err.Kind != c.kind {
				t.Fatalf("分类不符: %+v", outcome)
			}
		})
	}
}

func TestDialerSecretsNotInMessages(t *testing.T) {
	events := core.NewDispatcher()
	s := NewService(events, fakeResolver{})
	// 驱动返回未分类错误且文案带密码；服务必须归为 internal 并脱敏。
	leak := &fakeDialer{err: core.NewError(core.ErrInternal, "d", "dial tcp: password=hunter2-secret failed", nil)}
	s.RegisterDialer(core.DriverPostgres, leak)
	outcome := s.StartSync(context.Background(), targetFor(core.DriverPostgres))
	if strings.Contains(outcome.Err.Message, "hunter2-secret") {
		t.Fatalf("消息未脱敏: %s", outcome.Err.Message)
	}
}

func TestTimeoutMapsToTimedOut(t *testing.T) {
	_, s, d := newFixture(t)
	d.delay = 300 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	outcome := s.StartSync(ctx, targetFor(core.DriverPostgres))
	if outcome.State != core.TestTimedOut {
		t.Fatalf("应超时: %+v", outcome)
	}
	if !core.IsKind(outcome.Err, core.ErrTimeout) {
		t.Fatalf("应分类为 timeout: %+v", outcome.Err)
	}
	if d.ActiveCount() != 0 {
		t.Fatal("超时后连接资源应释放")
	}
}

func TestCancelAndResourceRelease(t *testing.T) {
	events, s, d := newFixture(t)
	got, stop := collectEvents(t, events)
	defer stop()

	d.delay = 500 * time.Millisecond
	released := make(chan struct{})
	pingStarted := make(chan struct{})
	d.observe = func(ctx context.Context) {
		close(pingStarted)
		go func() {
			<-ctx.Done()
			close(released)
		}()
	}
	id, err := s.Start(context.Background(), targetFor(core.DriverPostgres))
	if err != nil {
		t.Fatalf("发起失败: %v", err)
	}
	<-pingStarted // 等待连接真正建立后再取消
	s.Cancel(id)
	select {
	case <-released:
	case <-time.After(2 * time.Second):
		t.Fatal("取消未传播到底层连接")
	}
	// 等终态事件。
	var terminal *core.Event
	for i := 0; i < 100 && terminal == nil; i++ {
		for _, ev := range got() {
			if ev.ID == string(id) && ev.State == string(core.TestCanceled) {
				e := ev
				terminal = &e
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if terminal == nil {
		t.Fatalf("未收到取消终态: %+v", got())
	}
	if d.ActiveCount() != 0 {
		t.Fatal("取消后连接资源应释放")
	}
	s.Close()
	if s.Active() != 0 {
		t.Fatal("Close 后不应有活跃测试")
	}
}

func TestCloseCancelsRunningTests(t *testing.T) {
	_, s, d := newFixture(t)
	d.delay = 2 * time.Second
	_, err := s.Start(context.Background(), targetFor(core.DriverPostgres))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for s.Active() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	done := make(chan struct{})
	go func() { s.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Close 未在期限内等待测试退出")
	}
	if d.ActiveCount() != 0 {
		t.Fatal("Close 后连接资源未释放")
	}
	_, err = s.Start(context.Background(), targetFor(core.DriverPostgres))
	if !core.IsKind(err, core.ErrState) {
		t.Fatalf("关闭后应拒绝新测试: %v", err)
	}
}

func TestMissingCredentialIsReported(t *testing.T) {
	events := core.NewDispatcher()
	s := NewService(events, fakeResolver{err: core.NewError(core.ErrNotFound, "cred", "凭据引用不存在", nil)})
	s.RegisterDialer(core.DriverPostgres, &fakeDialer{})
	outcome := s.StartSync(context.Background(), targetFor(core.DriverPostgres))
	if outcome.State != core.TestFailed || !core.IsKind(outcome.Err, core.ErrNotFound) {
		t.Fatalf("凭据缺失应失败: %+v", outcome)
	}
}

func TestValidationBeforeDialing(t *testing.T) {
	events := core.NewDispatcher()
	s := NewService(events, fakeResolver{})
	s.RegisterDialer(core.DriverPostgres, &fakeDialer{})
	bad := []core.Target{
		{Driver: core.DriverPostgres, CredentialRef: "c"},                     // 无主机
		{Host: "h", Port: 0, Driver: core.DriverPostgres, CredentialRef: "c"}, // 无端口
		{Host: "h", Port: 5432, CredentialRef: "c"},                           // 未注册驱动
		{Host: "h", Port: 5432, Driver: core.DriverPostgres},                  // 无凭据引用
	}
	for i, tgt := range bad {
		_, err := s.Start(context.Background(), tgt)
		if !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("用例 %d 应拒绝: %v", i, err)
		}
		outcome := s.StartSync(context.Background(), tgt)
		if outcome.State != core.TestFailed || !core.IsKind(outcome.Err, core.ErrInvalid) {
			t.Fatalf("用例 %d 同步测试应失败: %+v", i, outcome)
		}
	}
}

func TestConcurrentTestsOwnership(t *testing.T) {
	events := core.NewDispatcher()
	s := NewService(events, fakeResolver{})
	d := &fakeDialer{delay: 100 * time.Millisecond}
	s.RegisterDialer(core.DriverPostgres, d)

	var mu sync.Mutex
	ids := map[string]int{}
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		ids[ev.ID]++
		mu.Unlock()
	})
	const n = 5
	idList := make([]core.TestID, n)
	for i := 0; i < n; i++ {
		id, err := s.Start(context.Background(), targetFor(core.DriverPostgres))
		if err != nil {
			t.Fatal(err)
		}
		idList[i] = id
	}
	s.Close()
	mu.Lock()
	defer mu.Unlock()
	if len(ids) != n {
		t.Fatalf("事件 ID 应互不串扰: %d", len(ids))
	}
	for _, id := range idList {
		if ids[string(id)] < 2 { // connecting + 终态
			t.Fatalf("测试 %s 事件不完整: %d", id, ids[string(id)])
		}
	}
}

func TestResolverErrorClassified(t *testing.T) {
	events := core.NewDispatcher()
	// 凭据服务（G03）保证其错误文案安全；未知错误在服务层归为 internal。
	resolver := fakeResolver{err: core.NewError(core.ErrNotFound, "cred", "凭据引用不存在", nil)}
	s := NewService(events, resolver)
	s.RegisterDialer(core.DriverPostgres, &fakeDialer{})
	outcome := s.StartSync(context.Background(), targetFor(core.DriverPostgres))
	if !core.IsKind(outcome.Err, core.ErrNotFound) {
		t.Fatalf("分类错误应保留类别: %+v", outcome.Err)
	}
}
