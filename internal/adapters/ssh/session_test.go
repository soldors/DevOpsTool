package ssh

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

// sessionFixture 组装管理器与受控服务。
func sessionFixture(t *testing.T) (*testSSHServer, *Manager, *core.Dispatcher) {
	t.Helper()
	srv := newSSHServer(t, "ops", "pw-secret")
	store, err := sshcfgOpen(t)
	if err != nil {
		t.Fatal(err)
	}
	// 预确认主机指纹（等价于 UI 完成首次确认流程）。
	host, port := splitAddr(srv.Addr())
	fp := srv.Fingerprint()
	if err := store.Confirm(host, port, "ssh-ed25519", fp); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	m := NewManager(store, events)
	t.Cleanup(m.Close)
	return srv, m, events
}

func waitEvent(t *testing.T, mu *sync.Mutex, got func() []core.Event, id, state string, timeout time.Duration) core.Event {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		for _, ev := range got() {
			if ev.ID == id && ev.State == state {
				return ev
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("未收到 %s 的 %s 事件: %+v", id, state, got())
	return core.Event{}
}

func TestStartWriteEchoAndEvents(t *testing.T) {
	srv, m, events := sessionFixture(t)
	var mu sync.Mutex
	var got []core.Event
	var outputs []string
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})

	id, session, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24},
		func(_ core.SSHID, data []byte) {
			mu.Lock()
			outputs = append(outputs, string(data))
			mu.Unlock()
		}, nil)
	if err != nil {
		t.Fatalf("会话启动失败: %v", err)
	}
	// 事件：connecting → connected。
	mu.Lock()
	states := []string{}
	for _, ev := range got {
		if ev.ID == string(id) {
			states = append(states, ev.State)
		}
	}
	mu.Unlock()
	if len(states) < 2 || states[0] != "connecting" || states[1] != "connected" {
		t.Fatalf("事件序列错误: %v", states)
	}
	// 等 banner。
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		joined := strings.Join(outputs, "")
		mu.Unlock()
		if strings.Contains(joined, "echo ready") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	// 写入并等待回显。
	if _, err := session.Write([]byte("hello-terminal\n")); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	echoed := false
	for time.Now().Before(deadline) && !echoed {
		mu.Lock()
		joined := strings.Join(outputs, "")
		mu.Unlock()
		echoed = strings.Contains(joined, "hello-terminal")
		time.Sleep(10 * time.Millisecond)
	}
	if !echoed {
		t.Fatalf("输出未回显: %+v", outputs)
	}
}

func TestResizeWindow(t *testing.T) {
	srv, m, _ := sessionFixture(t)
	id, session, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = id
	if err := session.Resize(120, 40); err != nil {
		t.Fatalf("窗口变化失败: %v", err)
	}
	if err := session.Resize(0, 0); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("非法尺寸应拒绝: %v", err)
	}
}

func TestTwoSessionsNoCrosstalk(t *testing.T) {
	srv, m, _ := sessionFixture(t)
	var mu sync.Mutex
	outA, outB := "", ""
	idA, sessionA, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24},
		func(_ core.SSHID, data []byte) { mu.Lock(); outA += string(data); mu.Unlock() }, nil)
	if err != nil {
		t.Fatal(err)
	}
	idB, sessionB, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24},
		func(_ core.SSHID, data []byte) { mu.Lock(); outB += string(data); mu.Unlock() }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if idA == idB {
		t.Fatal("会话 ID 应独立")
	}
	// 等 banner（两个标记不同）。
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		ready := strings.Contains(outA, "s1>") && strings.Contains(outB, "s2>")
		mu.Unlock()
		if ready {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	// A 写入，B 不应看到。
	if _, err := sessionA.Write([]byte("only-for-A\n")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	aGot, bCrosstalk := strings.Contains(outA, "only-for-A"), strings.Contains(outB, "only-for-A")
	mu.Unlock()
	if !aGot {
		t.Fatal("A 未收到自己的回显")
	}
	if bCrosstalk {
		t.Fatal("B 串扰收到 A 的输出")
	}
	// 关闭 A，B 仍可写。
	if err := sessionA.Close(); err != nil {
		t.Fatalf("关闭 A 失败: %v", err)
	}
	if _, err := sessionB.Write([]byte("still-open\n")); err != nil {
		t.Fatalf("B 应继续可用: %v", err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		ok := strings.Contains(outB, "still-open")
		mu.Unlock()
		if ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	ok := strings.Contains(outB, "still-open")
	mu.Unlock()
	if !ok {
		t.Fatalf("B 关闭 A 后回显失败: %q", outB)
	}
}

func TestCloseReleasesResources(t *testing.T) {
	srv, m, events := sessionFixture(t)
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
	id, session, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if srv.ActiveSessions() != 1 {
		t.Fatalf("服务端应有 1 个活跃会话: %d", srv.ActiveSessions())
	}
	if err := session.Close(); err != nil {
		t.Fatalf("关闭失败: %v", err)
	}
	// 幂等。
	if err := session.Close(); err != nil {
		t.Fatalf("重复关闭应安全: %v", err)
	}
	if m.Count() != 0 {
		t.Fatalf("管理器应清空会话: %d", m.Count())
	}
	// 服务端会话释放（等待 EOF 传播）。
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && srv.ActiveSessions() != 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if srv.ActiveSessions() != 0 {
		t.Fatalf("服务端会话未释放: %d", srv.ActiveSessions())
	}
	// closed 终态事件。
	waitEvent(t, &mu, snapshot, string(id), "closed", 2*time.Second)
	// 关闭后写入报错。
	if _, err := session.Write([]byte("x")); !core.IsKind(err, core.ErrState) {
		t.Fatalf("关闭后写入应拒绝: %v", err)
	}
}

func TestRemoteClosePropagates(t *testing.T) {
	srv, m, events := sessionFixture(t)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	id, session, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 直接断开底层连接，模拟远端断线。
	session.conn.Close()
	waitEvent(t, &mu, func() []core.Event {
		mu.Lock()
		defer mu.Unlock()
		return append([]core.Event(nil), got...)
	}, string(id), "closed", 2*time.Second)
}

func TestReconnectKeepsID(t *testing.T) {
	srv, m, _ := sessionFixture(t)
	var mu sync.Mutex
	outputs := ""
	id, session, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24},
		func(_ core.SSHID, data []byte) { mu.Lock(); outputs += string(data); mu.Unlock() }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	// 重连：同一 ID。
	oldID := id
	reopened, err := m.Reconnect(context.Background(), id, targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24},
		func(_ core.SSHID, data []byte) { mu.Lock(); outputs += string(data); mu.Unlock() }, nil)
	if err != nil {
		t.Fatalf("重连失败: %v", err)
	}
	if reopened.ID != oldID {
		t.Fatalf("重连应保留 ID: %s vs %s", reopened.ID, oldID)
	}
	if m.Count() != 1 {
		t.Fatalf("重连后会话数应为 1: %d", m.Count())
	}
}

func TestManagerCloseReleasesAll(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-secret")
	store, _ := sshcfgOpen(t)
	host, port := splitAddr(srv.Addr())
	if err := store.Confirm(host, port, "ssh-ed25519", srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	m := NewManager(store, core.NewDispatcher())
	for i := 0; i < 3; i++ {
		_, _, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
			core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24}, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
	}
	if m.Count() != 3 {
		t.Fatalf("应有 3 个会话: %d", m.Count())
	}
	m.Close()
	if m.Count() != 0 {
		t.Fatalf("Close 后应清空: %d", m.Count())
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && srv.ActiveSessions() != 0 {
		time.Sleep(20 * time.Millisecond)
	}
	if srv.ActiveSessions() != 0 {
		t.Fatalf("服务端会话未全部释放: %d", srv.ActiveSessions())
	}
	if _, _, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24}, nil, nil); !core.IsKind(err, core.ErrState) {
		t.Fatalf("关闭后应拒绝新会话: %v", err)
	}
}

func TestAuthFailureNoLeak(t *testing.T) {
	srv, m, _ := sessionFixture(t)
	_, _, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "WRONG"}, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if !core.IsKind(err, core.ErrAuth) {
		t.Fatalf("认证失败应分类 auth: %v", err)
	}
	if m.Count() != 0 {
		t.Fatalf("失败后不应残留会话: %d", m.Count())
	}
}

func sshcfgOpen(t *testing.T) (*sshcfg.Store, error) {
	t.Helper()
	return sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
}

func targetFromAddr(addr string) core.Target {
	host, port := splitAddr(addr)
	t := target(host, port)
	return t
}
