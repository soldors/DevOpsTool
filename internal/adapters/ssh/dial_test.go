package ssh

// G35 · 探查/连接/握手的 context 取消与资源回收。

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

// stalledListener 接受 TCP 但不发送 SSH 版本串（停在握手前）。
type stalledListener struct {
	net.Listener
	accepted atomic.Int32
	closed   atomic.Int32
}

func TestInspectCancelDuringHandshake(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var conns atomic.Int32
	var closedConns atomic.Int32
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conns.Add(1)
			go func(c net.Conn) {
				defer func() {
					c.Close()
					closedConns.Add(1)
				}()
				// 不发送版本串：客户端停在握手读取。
				buf := make([]byte, 64)
				for {
					if _, err := c.Read(buf); err != nil {
						return
					}
				}
			}(conn)
		}
	}()

	store := trustFixture(t)
	c := New(store)
	host, port := splitAddr(listener.Addr().String())

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()
	started := time.Now()
	_, _, err = c.InspectHostKey(ctx, host, port)
	elapsed := time.Since(started)
	if !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("握手取消应返回 canceled: %v", err)
	}
	if elapsed > time.Second {
		t.Fatalf("取消应立即返回: %v", elapsed)
	}
	// 迟到连接被关闭：等待服务端观察连接关闭。
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if conns.Load() > 0 && closedConns.Load() >= conns.Load() {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if conns.Load() == 0 {
		t.Fatal("服务端应观察到连接")
	}
	if closedConns.Load() < conns.Load() {
		t.Fatalf("迟到连接未被关闭: accepted=%d closed=%d", conns.Load(), closedConns.Load())
	}
}

func TestNearSimultaneousSuccess(t *testing.T) {
	// 探查在取消前一瞬间完成：结果仍可用；取消只影响后续操作。
	srv := newSSHServer(t, "ops", "pw")
	store := trustFixture(t)
	fxtest.ConfirmServer(t, store, srv)
	c := New(store)
	host, port := splitAddr(srv.Addr())

	ctx, cancel := context.WithCancel(context.Background())
	info, state, err := c.InspectHostKey(ctx, host, port)
	cancel()
	if err != nil {
		t.Fatalf("近同时完成应成功: %v", err)
	}
	if state != sshcfg.TrustConfirmed || info.Fingerprint == "" {
		t.Fatalf("结果不完整: %+v %s", info, state)
	}
	// 取消后的上下文不再发起新连接。
	ctx2, cancel2 := context.WithCancel(context.Background())
	cancel2()
	_, _, err = c.InspectHostKey(ctx2, host, port)
	if !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("已取消上下文应直接返回: %v", err)
	}
}

func TestFingerprintVerifiedBeforeAuth(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw")
	store := trustFixture(t)
	// 预写一个错误指纹（模拟变更）。
	host, port := splitAddr(srv.Addr())
	if err := store.Confirm(host, port, srv.KeyAlgorithm(), "SHA256:stale-not-matching"); err != nil {
		t.Fatal(err)
	}
	c := New(store)

	_, err := c.Ping(context.Background(), target(host, port), core.Secrets{"username": "ops", "password": "pw"})
	if !core.IsKind(err, core.ErrHostKey) {
		t.Fatalf("指纹不符应在认证前阻断: %v", err)
	}
	// 服务端未收到任何认证尝试：正确密码同样被拒（握手即断）。
	// 通过观察 srv 会话计数为 0 佐证。
	if srv.ActiveSessions() != 0 {
		t.Fatalf("不应建立会话: %d", srv.ActiveSessions())
	}
}
