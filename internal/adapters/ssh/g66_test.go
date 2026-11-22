package ssh

// G66 · 开始连接时的任务归属、重连代次与状态映射。

import (
	"context"
	"net"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestStartCancelWhileBlockedInDial(t *testing.T) {
	// 停滞监听器：Start 阻塞在拨号/握手；ctx 取消在线程与 ID 尚未返回时生效。
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, aerr := listener.Accept()
			if aerr != nil {
				return
			}
			go func(c net.Conn) {
				buf := make([]byte, 64)
				for {
					if _, rerr := c.Read(buf); rerr != nil {
						return
					}
				}
			}(conn)
		}
	}()

	store := trustFixture(t)
	rec := newEventRecorder()
	rec.subscribe()
	m := NewManager(store, rec.subs)
	defer m.Close()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	var id core.SSHID
	go func() {
		started, _, serr := m.Start(ctx, targetFromAddr(listener.Addr().String()),
			core.Secrets{"username": "ops", "password": "pw"}, WindowSize{Cols: 80, Rows: 24}, nil, nil)
		id = started
		done <- serr
	}()
	time.Sleep(100 * time.Millisecond) // Start 仍阻塞
	cancel()
	select {
	case err := <-done:
		if !core.IsKind(err, core.ErrCanceled) {
			t.Fatalf("阻塞拨号的取消应生效: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("取消未让 Start 返回")
	}
	// 终态可判定：closed（含 canceled 错误分类）。
	deadline := time.Now().Add(2 * time.Second)
	found := false
	for time.Now().Before(deadline) {
		for _, ev := range rec.snapshot() {
			if ev.ID == string(id) && ev.State == "closed" {
				found = true
			}
		}
		if found {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !found {
		t.Fatalf("取消后应有 closed 终态: %+v", rec.snapshot())
	}
	if m.Count() != 0 {
		t.Fatalf("失败后无会话残留: %d", m.Count())
	}
}

func TestOldGenerationTerminalCannotOverrideNew(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-secret")
	store := trustFixture(t)
	ConfirmServerForTest(t, store, srv)
	rec := newEventRecorder()
	rec.subscribe()
	m := NewManager(store, rec.subs)
	defer m.Close()

	ctx := context.Background()
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	id, sess1, err := m.Start(ctx, targetFromAddr(srv.Addr()), secrets, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	sess2, err := m.Reconnect(ctx, id, targetFromAddr(srv.Addr()), secrets, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}

	// UI 侧状态映射：按 (ID, Generation) 应用终态与在线状态。
	type sessionView struct {
		gen      uint64
		state    string // 最新状态
		closed   bool
		closedAt time.Time
	}
	views := map[uint64]*sessionView{}
	apply := func(ev core.Event) {
		v, ok := views[ev.Generation]
		if !ok {
			v = &sessionView{gen: ev.Generation}
			views[ev.Generation] = v
		}
		switch ev.State {
		case "connecting", "connected":
			// 旧代次的状态不得覆盖新代次（按代次隔离）。
			v.state = ev.State
		case "closed":
			v.closed = true
			v.closedAt = ev.At
		}
	}
	for _, ev := range rec.snapshot() {
		apply(ev)
	}
	// 代次 1 已 closed；代次 2 在线（connected）。
	if !views[1].closed {
		t.Fatal("代次 1 应 closed")
	}
	if views[2].state != "connected" || views[2].closed {
		t.Fatalf("代次 2 应在线: %+v", views[2])
	}
	// 旧代次 closed 不能覆盖新代次：视图 2 的 closed 仍为 false。
	if views[1].closedAt.After(time.Now()) {
		t.Fatal("时间异常")
	}
	_ = sess1
	_ = sess2
}
