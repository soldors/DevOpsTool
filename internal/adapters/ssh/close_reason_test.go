package ssh

// close_reason_test.go · 关闭原因分类：远端正常退出 vs 本地断开 vs 意外中断（真实会话）。

import (
	"context"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
)

// startWithClose 启动会话并返回 onClose 收到的错误分类。
func closeKindOf(t *testing.T, srv *testSSHServer, m *Manager, trigger func(sess *Session)) CloseKind {
	t.Helper()
	var mu sync.Mutex
	var closeErr error
	closed := make(chan struct{})
	_, session, err := m.Start(context.Background(), targetFromAddr(srv.Addr()),
		core.Secrets{"username": "ops", "password": "pw-secret"}, WindowSize{Cols: 80, Rows: 24},
		func(core.SSHID, []byte) {},
		func(_ core.SSHID, e error) {
			mu.Lock()
			closeErr = e
			mu.Unlock()
			select {
			case <-closed:
			default:
				close(closed)
			}
		})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	// 等 banner 就绪
	time.Sleep(100 * time.Millisecond)
	trigger(session)
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("onClose not fired")
	}
	mu.Lock()
	defer mu.Unlock()
	return ClassifyClose(closeErr)
}

func TestCloseKindRemoteExit(t *testing.T) {
	srv, m, _ := sessionFixture(t)
	kind := closeKindOf(t, srv, m, func(s *Session) {
		_, _ = s.Write([]byte("exit\n")) // 服务器干净关闭通道 → 客户端 EOF
	})
	if kind != CloseRemoteExit {
		t.Fatalf("remote exit classified as %q want remote-exit", kind)
	}
	if IsUnexpected(ErrRemoteExit) {
		t.Fatal("remote exit must not be unexpected")
	}
}

func TestCloseKindLocalClose(t *testing.T) {
	srv, m, _ := sessionFixture(t)
	kind := closeKindOf(t, srv, m, func(s *Session) { _ = s.Close() })
	if kind != CloseLocal {
		t.Fatalf("local close classified as %q want local", kind)
	}
}

func TestCloseKindInterrupt(t *testing.T) {
	srv, m, _ := sessionFixture(t)
	kind := closeKindOf(t, srv, m, func(s *Session) {
		srv.CloseConns() // 底层连接断开 → 传输错误
	})
	if kind != CloseInterrupt {
		t.Fatalf("interrupt classified as %q want interrupt", kind)
	}
	if !IsUnexpected(core.NewError(core.ErrAddress, "ssh.interrupt", "x", nil)) {
		t.Fatal("transport error must be unexpected")
	}
	if IsUnexpected(ErrRemoteExit) || IsUnexpected(ErrLocalClose) {
		t.Fatal("remote-exit/local must not be unexpected")
	}
}
