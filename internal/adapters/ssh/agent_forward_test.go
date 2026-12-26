package ssh

import (
	"context"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"opstool/internal/core"
)

type agentConnCounter struct {
	net.Conn
	closed atomic.Int32
}

func (c *agentConnCounter) Close() error {
	c.closed.Add(1)
	return c.Conn.Close()
}

func TestSSHAgentForwardRegistrationAndClose(t *testing.T) {
	srv, m, _ := sessionFixture(t)
	oldOpen := sshAgentConnOpen
	t.Cleanup(func() { sshAgentConnOpen = oldOpen })

	var opened atomic.Int32
	var last *agentConnCounter
	sshAgentConnOpen = func() (net.Conn, error) {
		opened.Add(1)
		a, b := net.Pipe()
		last = &agentConnCounter{Conn: a}
		// Drain the peer so a mock agent protocol write can never block.
		go func() { defer b.Close(); buf := make([]byte, 32); _, _ = b.Read(buf) }()
		return last, nil
	}

	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	_, plain, err := m.Start(context.Background(), targetFromAddr(srv.Addr()), secrets, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if srv.AgentForwardRequests() != 0 || opened.Load() != 0 {
		t.Fatalf("default ForwardAgent=false requested forwarding: srv=%d opened=%d", srv.AgentForwardRequests(), opened.Load())
	}
	_ = plain.Close()

	ctx := WithDialOptions(context.Background(), DialOptions{ForwardAgent: true})
	_, sess, err := m.Start(ctx, targetFromAddr(srv.Addr()), secrets, WindowSize{Cols: 80, Rows: 24}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if srv.AgentForwardRequests() == 0 || opened.Load() != 1 {
		t.Fatalf("ForwardAgent=true did not register forwarding: srv=%d opened=%d", srv.AgentForwardRequests(), opened.Load())
	}
	if sess.agentConn == nil || last == nil {
		t.Fatal("session did not retain agent connection")
	}
	_ = sess.Close()
	if last.closed.Load() != 1 {
		t.Fatalf("agent connection close count=%d want 1", last.closed.Load())
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && srv.ActiveSessions() != 0 {
		time.Sleep(10 * time.Millisecond)
	}
	if srv.ActiveSessions() != 0 {
		t.Fatal("session still active after close")
	}

	// 显式开启但本机 agent 不可用时：保留连接并输出明确告警，不阻断登录。
	sshAgentConnOpen = func() (net.Conn, error) {
		return nil, core.NewError(core.ErrState, "ssh.agent", "mock agent unavailable", nil)
	}
	var out strings.Builder
	_, sess2, err := m.Start(ctx, targetFromAddr(srv.Addr()), secrets, WindowSize{Cols: 80, Rows: 24}, func(_ core.SSHID, data []byte) {
		out.Write(data)
	}, nil)
	if err != nil {
		t.Fatalf("agent unavailable blocked session: %v", err)
	}
	_ = sess2.Close()
	if !strings.Contains(out.String(), "SSH Agent 转发") {
		t.Fatalf("missing agent forwarding warning: %q", out.String())
	}
}
