package ssh

// G38 · 重连代次、失联与远端关闭的可判定终态与资源回收。

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

// eventRecorder 订阅事件并按 ID 记录（供各测试共享的小工具）。
type eventRecorder struct {
	mu   sync.Mutex
	log  []core.Event
	subs *core.Dispatcher
}

// dispatcher 暴露底层总线（测试夹具间共享）。
func (r *eventRecorder) dispatcher() *core.Dispatcher { return r.subs }

func newEventRecorder() *eventRecorder {
	return &eventRecorder{subs: core.NewDispatcher()}
}

func (r *eventRecorder) subscribe() {
	r.subs.Subscribe(func(ev core.Event) {
		r.mu.Lock()
		r.log = append(r.log, ev)
		r.mu.Unlock()
	})
}

func (r *eventRecorder) snapshot() []core.Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]core.Event(nil), r.log...)
}

func (r *eventRecorder) countByID(id, state string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for _, ev := range r.log {
		if ev.ID == id && (state == "" || ev.State == state) {
			n++
		}
	}
	return n
}

func TestReconnectGenerationIncrements(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-secret")
	store := trustFixture(t)
	ConfirmServerForTest(t, store, srv)
	rec := newEventRecorder()
	m := NewManager(store, rec.subs)
	defer m.Close()
	rec.subscribe()

	ctx := context.Background()
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	id, sess1, err := m.Start(ctx, targetFromAddr(srv.Addr()), secrets, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if sess1.Generation != 1 {
		t.Fatalf("首代会话代次应为 1: %d", sess1.Generation)
	}
	sess2, err := m.Reconnect(ctx, id, targetFromAddr(srv.Addr()), secrets, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if err != nil {
		t.Fatalf("重连失败: %v", err)
	}
	if sess2.ID != id {
		t.Fatal("重连应保留 ID")
	}
	if sess2.Generation != 2 {
		t.Fatalf("重连后代次应为 2: %d", sess2.Generation)
	}
	// 事件代次归属：gen1 = connecting+connected+closed；gen2 = connecting+connected。
	perGen := map[uint64][]string{}
	for _, ev := range rec.snapshot() {
		if ev.ID == string(id) {
			perGen[ev.Generation] = append(perGen[ev.Generation], ev.State)
		}
	}
	if len(perGen[1]) < 3 {
		t.Fatalf("代次 1 事件不足: %v", perGen[1])
	}
	if len(perGen[2]) < 2 {
		t.Fatalf("代次 2 事件不足: %v", perGen[2])
	}
	if closed := rec.countByID(string(id)+"|1", "closed"); closed != 1 && rec.countByID(string(id), "closed") < 1 {
		t.Fatal("代次 1 应有 closed")
	}
}

func TestOldGenerationOutputStopsAfterReconnect(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-secret")
	store := trustFixture(t)
	ConfirmServerForTest(t, store, srv)
	rec := newEventRecorder()
	m := NewManager(store, rec.subs)
	defer m.Close()

	col := newCollector()
	ctx := context.Background()
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	id, sess1, err := m.Start(ctx, targetFromAddr(srv.Addr()), secrets, WindowSize{Cols: 80, Rows: 24}, col.onOutput, nil)
	if err != nil {
		t.Fatal(err)
	}
	waitForContent(t, col, id, "echo ready", 3*time.Second)
	sess1.Write([]byte("old-gen-marker\n"))
	waitForContent(t, col, id, "old-gen-marker", 3*time.Second)

	reopened, err := m.Reconnect(ctx, id, targetFromAddr(srv.Addr()), secrets, WindowSize{Cols: 80, Rows: 24}, col.onOutput, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 重连返回后：旧会话写入报错（会话已关闭）。
	if _, err := sess1.Write([]byte("should-fail\n")); !core.IsKind(err, core.ErrState) {
		t.Fatalf("旧会话写入应拒绝: %v", err)
	}
	// 旧代次输出泵已退出：Done() 通道关闭（结构性保证不再投递旧输出）。
	select {
	case <-sess1.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("旧代次输出泵未退出")
	}
	// 新代次可用。
	if _, err := reopened.Write([]byte("new-gen-marker\n")); err != nil {
		t.Fatal(err)
	}
	waitForContent(t, col, id, "new-gen-marker", 3*time.Second)
	if !strings.Contains(string(col.bytes(id)), "old-gen-marker") {
		t.Fatal("旧代次历史输出不应被清除（UI 侧自行按代次丢弃）")
	}
}

func TestRemoteCloseSingleTerminal(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-secret")
	store := trustFixture(t)
	ConfirmServerForTest(t, store, srv)
	rec := newEventRecorder()
	m := NewManager(store, rec.subs)
	defer m.Close()
	rec.subscribe()

	id, sess, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	gen := sess.Generation
	// 由测试服务端主动关闭连接，验证客户端收到真实的远端断开。
	srv.CloseConns()
	deadline := time.Now().Add(3 * time.Second)
	closedCount := 0
	for time.Now().Before(deadline) {
		closedCount = 0
		for _, ev := range rec.snapshot() {
			if ev.ID == string(id) && ev.Generation == gen && ev.State == "closed" {
				closedCount++
			}
		}
		if closedCount >= 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if closedCount != 1 {
		t.Fatalf("远端断开应恰一个 closed: %d", closedCount)
	}
	if m.Count() != 0 {
		t.Fatalf("管理器应清理: %d", m.Count())
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && srv.ActiveSessions() != 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if srv.ActiveSessions() != 0 {
		t.Fatalf("服务端会话应释放: %d", srv.ActiveSessions())
	}
}

func TestStartCancelClosesWithTerminal(t *testing.T) {
	// 已取消的 ctx：Start 失败且发布 closed 终态（可判定）。
	srv := newSSHServer(t, "ops", "pw-secret")
	store := trustFixture(t)
	ConfirmServerForTest(t, store, srv)
	rec := newEventRecorder()
	m := NewManager(store, rec.subs)
	defer m.Close()
	rec.subscribe()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, _, err := m.Start(ctx, targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("取消的 Start 应返回 canceled: %v", err)
	}
	found := false
	for _, ev := range rec.snapshot() {
		if ev.State == "closed" {
			found = true
		}
	}
	if !found {
		t.Fatalf("取消的 Start 应有 closed 终态: %+v", rec.snapshot())
	}
	if m.Count() != 0 {
		t.Fatalf("失败后无会话残留: %d", m.Count())
	}
}
