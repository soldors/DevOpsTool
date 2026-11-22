package ssh

// G65 · 阶段边界回归：探查、握手、认证、已确认后变更指纹。
// 证据：认证尝试计数 = 0（指纹未确认前不提交认证数据）。

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

func TestPhaseBoundaryMatrix(t *testing.T) {
	srv := newSSHServer(t, "ops", "pw-phase-65")
	store := trustFixture(t)
	c := New(store)
	host, port := splitAddr(srv.Addr())
	tgt := target(host, port)
	ctx := context.Background()

	// 阶段 1：探查（未确认）—— 不提交认证数据。
	_, state, err := c.InspectHostKey(ctx, host, port)
	if !core.IsKind(err, core.ErrHostKey) || state != sshcfg.TrustUnknown {
		t.Fatalf("阶段 1 探查: %v %s", err, state)
	}
	if got := srv.AuthAttempts(); got != 0 {
		t.Fatalf("未确认前认证尝试 %d ≠ 0", got)
	}

	// 阶段 2：握手（已确认）+ 认证失败 —— 认证计数 ≥ 1。
	if err := store.Confirm(host, port, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	_, err = c.Ping(ctx, tgt, core.Secrets{"username": "ops", "password": "wrong-phase-65"})
	if !core.IsKind(err, core.ErrAuth) {
		t.Fatalf("阶段 2 认证失败: %v", err)
	}
	if got := srv.AuthAttempts(); got < 1 {
		t.Fatalf("已确认后应有认证尝试: %d", got)
	}
	attemptsAfterBad := srv.AuthAttempts()

	// 阶段 3：已确认后变更指纹 —— 握手即断，认证尝试不再增加。
	if err := srv.RotateKey(); err != nil {
		t.Fatal(err)
	}
	_, phaseErr := c.Ping(ctx, tgt, core.Secrets{"username": "ops", "password": "pw-phase-65"})
	if !core.IsKind(phaseErr, core.ErrHostKey) {
		t.Fatalf("阶段 3 变更指纹应阻断: %v", phaseErr)
	}
	if got := srv.AuthAttempts(); got != attemptsAfterBad {
		t.Fatalf("变更指纹不应进入认证: %d → %d", attemptsAfterBad, got)
	}
}

func TestDialTimeoutStalledListener(t *testing.T) {
	// 停滞监听器：接受 TCP 但不响应握手 → ctx 超时。
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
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

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, _, err = c.InspectHostKey(ctx, host, port)
	elapsed := time.Since(started)
	if !core.IsKind(err, core.ErrTimeout) {
		t.Fatalf("停滞握手应超时: %v", err)
	}
	if elapsed > 2*time.Second {
		t.Fatalf("超时未及时返回: %v", elapsed)
	}
}

func TestLateConnectionReclaimedAfterCancel(t *testing.T) {
	// 取消后迟到连接被关闭（回归 G35）。
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	var conns, closed int32Counter
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conns.add()
			go func(c net.Conn) {
				defer func() {
					c.Close()
					closed.add()
				}()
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
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	_, _, inspectErr := c.InspectHostKey(ctx, host, port)
	if inspectErr == nil {
		t.Fatal("停滞握手应失败")
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if conns.get() > 0 && closed.get() >= conns.get() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("迟到连接未回收: accepted=%d closed=%d", conns.get(), closed.get())
}

// int32Counter 是并发安全的计数器（G65 连接回收测量）。
type int32Counter struct {
	v atomic.Int32
}

func (c *int32Counter) add()       { c.v.Add(1) }
func (c *int32Counter) get() int32 { return c.v.Load() }
