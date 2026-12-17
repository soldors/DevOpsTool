package ssh

import (
	"context"
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"
)

func freeLocalPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return port
}

func startEcho(t *testing.T) (string, int) {
	t.Helper()
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { echo.Close() })
	go func() {
		for {
			c, aerr := echo.Accept()
			if aerr != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); c.Close() }()
		}
	}()
	host, port, _ := net.SplitHostPort(echo.Addr().String())
	return host, atoiTest(t, port)
}

func echoRoundTrip(t *testing.T, addr string) {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatalf("dial %s: %v", addr, err)
	}
	defer c.Close()
	if _, err := c.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("echo=%q err=%v", buf, err)
	}
}

func TestTunnelRemoteForwardAndUpdateLifecycle(t *testing.T) {
	echoHost, echoPort := startEcho(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fake := &Conn{
		dialFn:   func(network, addr string) (net.Conn, error) { return net.Dial("tcp", addr) },
		listenFn: func(string, string) (net.Listener, error) { return ln, nil },
	}
	m := NewTunnelManager(nil, nil, func(context.Context, string) (*Conn, error) { return fake, nil }, "")
	t.Cleanup(func() { _ = m.Close() })
	spec := TunnelSpec{ID: "r1", Name: "echo-remote", HostID: "h1", Mode: TunnelRemote,
		RemoteHost: "127.0.0.1", RemotePort: 9999, LocalPort: echoPort, LocalHost: echoHost}
	if err := m.Add(spec); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background(), "r1"); err != nil {
		t.Fatal(err)
	}
	echoRoundTrip(t, ln.Addr().String())
	states := m.Status()
	if len(states) != 1 || states[0].Status != TunnelRunning || states[0].Spec.Mode != TunnelRemote {
		t.Fatalf("states=%+v", states)
	}
	// 运行中更新：先停止旧监听，保存新配置；随后可重新启动。
	updated := spec
	updated.Name = "echo-remote-2"
	updated.RemotePort = 9998
	if err := m.Update(updated); err != nil {
		t.Fatal(err)
	}
	if states = m.Status(); states[0].Spec.Name != "echo-remote-2" || states[0].Status != TunnelStopped {
		t.Fatalf("after update=%+v", states[0])
	}
	if c, err := net.DialTimeout("tcp", ln.Addr().String(), 200*time.Millisecond); err == nil {
		c.Close()
		t.Fatal("listener still open after Update stopped the tunnel")
	}
}

func TestTunnelManagerPersistAndPortRelease(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ssh_tunnels.json")
	echoHost, echoPort := startEcho(t)
	port := freeLocalPort(t)
	fake := &Conn{dialFn: func(network, addr string) (net.Conn, error) { return net.Dial("tcp", addr) }}
	dial := func(context.Context, string) (*Conn, error) { return fake, nil }
	m := NewTunnelManager(nil, nil, dial, path)
	spec := TunnelSpec{ID: "l1", Name: "echo", HostID: "h1", Mode: TunnelLocal,
		BindAddr: "127.0.0.1", LocalPort: port, RemoteHost: echoHost, RemotePort: echoPort, AutoStart: true}
	if err := m.Add(spec); err != nil {
		t.Fatal(err)
	}
	// 重复 ID / 校验失败不得落盘。
	if err := m.Add(spec); err == nil {
		t.Fatal("duplicate Add should fail")
	}
	if err := m.Add(TunnelSpec{ID: "bad", HostID: "h1", Mode: TunnelLocal, LocalPort: 0}); err == nil {
		t.Fatal("invalid Add should fail")
	}
	if err := m.Start(context.Background(), "l1"); err != nil {
		t.Fatal(err)
	}
	echoRoundTrip(t, net.JoinHostPort("127.0.0.1", itoaTest(port)))
	if err := m.Stop("l1"); err != nil {
		t.Fatal(err)
	}
	// 停止后端口立即释放，可被再次监听。
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", itoaTest(port)))
	if err != nil {
		t.Fatalf("port %d not released after Stop: %v", port, err)
	}
	ln.Close()
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	// 重启后从 ssh_tunnels.json 恢复配置（含 AutoStart）。
	reopened := NewTunnelManager(nil, nil, dial, path)
	t.Cleanup(func() { _ = reopened.Close() })
	states := reopened.Status()
	if len(states) != 1 || states[0].Spec.ID != "l1" || !states[0].Spec.AutoStart ||
		states[0].Spec.LocalPort != port || states[0].Status != TunnelStopped {
		t.Fatalf("reopened=%+v", states)
	}
}

func TestTunnelDialContextAndSocks5ReachTarget(t *testing.T) {
	echoHost, echoPort := startEcho(t)
	fake := &Conn{dialFn: func(network, addr string) (net.Conn, error) { return net.Dial("tcp", addr) }}
	m := NewTunnelManager(nil, nil, func(context.Context, string) (*Conn, error) { return fake, nil }, "")
	t.Cleanup(func() { _ = m.Close() })
	ctx := context.Background()
	dial, err := m.DialContext(ctx, "h1")
	if err != nil {
		t.Fatal(err)
	}
	c, err := dial(ctx, "tcp", net.JoinHostPort(echoHost, itoaTest(echoPort)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write([]byte("abcd")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "abcd" {
		t.Fatalf("dial ctx echo=%q err=%v", buf, err)
	}
	c.Close()
	// 动态 SOCKS5：域名目标也必须经 client.Dial 到达。
	dyn := TunnelSpec{ID: "d2", Name: "socks", HostID: "h1", Mode: TunnelDynamic,
		BindAddr: "127.0.0.1", LocalPort: freeLocalPort(t)}
	if err := m.Add(dyn); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(ctx, "d2"); err != nil {
		t.Fatal(err)
	}
	sc, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", itoaTest(dyn.LocalPort)))
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()
	_, _ = sc.Write([]byte{0x05, 0x01, 0x00})
	rep := make([]byte, 2)
	if _, err := io.ReadFull(sc, rep); err != nil || rep[1] != 0 {
		t.Fatalf("socks method=%v err=%v", rep, err)
	}
	hostBytes := []byte(echoHost)
	req := append([]byte{0x05, 0x01, 0x00, 0x03, byte(len(hostBytes))}, hostBytes...)
	req = append(req, byte(echoPort>>8), byte(echoPort))
	_, _ = sc.Write(req)
	reply := make([]byte, 10)
	if _, err := io.ReadFull(sc, reply); err != nil || reply[1] != 0 {
		t.Fatalf("socks reply=%v err=%v", reply, err)
	}
	_, _ = sc.Write([]byte("xy"))
	out := make([]byte, 2)
	_ = sc.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.ReadFull(sc, out); err != nil || string(out) != "xy" {
		t.Fatalf("socks echo=%q err=%v", out, err)
	}
}
