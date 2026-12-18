package ssh

// p1_features_test.go · P1 核心能力回归：跳板链、交互式认证、Agent 错误、
// 隧道（本地/动态 SOCKS5/临时端口）与 SFTP 远端管理。

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	gossh "golang.org/x/crypto/ssh"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/core"
)

func TestResolveJumpChainOrderCycleAndMax(t *testing.T) {
	hosts := map[string]JumpHost{
		"a": {ID: "a", Host: "a", JumpHostID: "b"},
		"b": {ID: "b", Host: "b", JumpHostID: "c"},
		"c": {ID: "c", Host: "c"},
	}
	chain, err := ResolveJumpChain(JumpHost{ID: "target", JumpHostID: "a"}, func(id string) (JumpHost, bool) {
		h, ok := hosts[id]
		return h, ok
	})
	if err != nil || len(chain) != 3 || chain[0].ID != "c" || chain[1].ID != "b" || chain[2].ID != "a" {
		t.Fatalf("chain=%+v err=%v", chain, err)
	}
	// 环路 A->B->A 阻断。
	hosts["a"] = JumpHost{ID: "a", Host: "a", JumpHostID: "b"}
	hosts["b"] = JumpHost{ID: "b", Host: "b", JumpHostID: "a"}
	_, err = ResolveJumpChain(JumpHost{ID: "target", JumpHostID: "a"}, func(id string) (JumpHost, bool) {
		h, ok := hosts[id]
		return h, ok
	})
	if err == nil || !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("cycle err=%v", err)
	}
	// 超过 5 跳。
	hosts = map[string]JumpHost{}
	for i := 1; i <= 6; i++ {
		id := "h" + itoaTest(i)
		next := ""
		if i > 1 {
			next = "h" + itoaTest(i-1)
		}
		hosts[id] = JumpHost{ID: id, Host: "h", JumpHostID: next}
	}
	_, err = ResolveJumpChain(JumpHost{ID: "target", JumpHostID: "h6"}, func(id string) (JumpHost, bool) {
		h, ok := hosts[id]
		return h, ok
	})
	if err == nil || !strings.Contains(err.Error(), "5") {
		t.Fatalf("max hops err=%v", err)
	}
}

func TestKeyboardInteractiveAutoPasswordAndHandler(t *testing.T) {
	// 单题非回显：自动使用已解析密码。
	cb := keyboardInteractive("s3cret", nil)
	ans, err := cb("", "Password:", []string{"Password:"}, []bool{false})
	if err != nil || len(ans) != 1 || ans[0] != "s3cret" {
		t.Fatalf("auto ans=%v err=%v", ans, err)
	}
	// 第二轮单题不得再次自动应答。
	if _, err := cb("", "Password:", []string{"Password:"}, []bool{false}); err == nil {
		t.Fatal("second auto answer should require handler")
	}
	// 多题/验证码走回调。
	called := 0
	cb = keyboardInteractive("pw", func(ctx context.Context, name, instruction string, q []string, e []bool) ([]string, error) {
		called++
		if len(q) != 2 || !e[0] || e[1] {
			t.Fatalf("questions=%v echos=%v", q, e)
		}
		return []string{"otp-1234", "second"}, nil
	})
	ans, err = cb("", "2FA", []string{"Verification code:", "Password:"}, []bool{true, false})
	if err != nil || called != 1 || ans[0] != "otp-1234" {
		t.Fatalf("handler ans=%v err=%v called=%d", ans, err, called)
	}
	// 取消映射 ErrCanceled。
	cb = keyboardInteractive("pw", func(context.Context, string, string, []string, []bool) ([]string, error) {
		return nil, context.Canceled
	})
	if _, err := cb("", "", []string{"OTP:"}, []bool{true}); err == nil || !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("cancel err=%v", err)
	}
	// 轮次上限。
	cb = keyboardInteractive("pw", func(context.Context, string, string, []string, []bool) ([]string, error) {
		return []string{"x"}, nil
	})
	for i := 0; i < 3; i++ {
		if _, err := cb("", "", []string{"OTP:"}, []bool{true}); err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
	}
	if _, err := cb("", "", []string{"OTP:"}, []bool{true}); err == nil {
		t.Fatal("round limit not enforced")
	}
}

func TestAgentMissingError(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", filepath.Join(t.TempDir(), "missing-agent.sock"))
	if _, err := agentSigners(); err == nil {
		t.Fatal("expected agent missing error")
	} else if !strings.Contains(err.Error(), "OpenSSH Agent") && !strings.Contains(err.Error(), "SSH Agent") {
		t.Fatalf("agent error=%v", err)
	}
}

func TestTunnelLocalAndDynamicSOCKS5(t *testing.T) {
	// 本地回显服务作为远端目标。
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = io.Copy(c, c); c.Close() }()
		}
	}()
	echoHost, echoPort, _ := net.SplitHostPort(echo.Addr().String())
	portNum := atoiTest(t, echoPort)
	fake := &Conn{dialFn: func(network, addr string) (net.Conn, error) {
		return net.Dial("tcp", addr)
	}}
	m := NewTunnelManager(nil, nil, func(ctx context.Context, hostID string) (*Conn, error) { return fake, nil }, "")
	t.Cleanup(func() { _ = m.Close() })
	spec := TunnelSpec{ID: "t1", Name: "echo", HostID: "h1", Mode: TunnelLocal, BindAddr: "127.0.0.1",
		LocalPort: 0, RemoteHost: echoHost, RemotePort: portNum}
	// LocalPort=0 被校验拒绝；动态分配一个空闲端口。
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	spec.LocalPort = ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	if err := m.Add(spec); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background(), "t1"); err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", itoaTest(spec.LocalPort)), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Write([]byte("ping"))
	buf := make([]byte, 4)
	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("local forward=%q err=%v", buf, err)
	}
	conn.Close()
	// 动态 SOCKS5：IPv4 与域名各一次。
	dyn := TunnelSpec{ID: "d1", Name: "socks", HostID: "h1", Mode: TunnelDynamic, BindAddr: "127.0.0.1", LocalPort: spec.LocalPort}
	// 换一个端口避免冲突。
	ln2, _ := net.Listen("tcp", "127.0.0.1:0")
	dyn.LocalPort = ln2.Addr().(*net.TCPAddr).Port
	ln2.Close()
	if err := m.Add(dyn); err != nil {
		t.Fatal(err)
	}
	if err := m.Start(context.Background(), "d1"); err != nil {
		t.Fatal(err)
	}
	for _, targetHost := range []string{echoHost, "localhost"} {
		sc, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", itoaTest(dyn.LocalPort)))
		if err != nil {
			t.Fatal(err)
		}
		// 无认证协商。
		_, _ = sc.Write([]byte{0x05, 0x01, 0x00})
		rep := make([]byte, 2)
		if _, err := io.ReadFull(sc, rep); err != nil || rep[1] != 0 {
			t.Fatalf("socks method reply=%v err=%v", rep, err)
		}
		hostBytes := []byte(targetHost)
		req := []byte{0x05, 0x01, 0x00, 0x03, byte(len(hostBytes))}
		req = append(req, hostBytes...)
		req = append(req, byte(portNum>>8), byte(portNum))
		_, _ = sc.Write(req)
		reply := make([]byte, 10)
		if _, err := io.ReadFull(sc, reply); err != nil || reply[1] != 0 {
			t.Fatalf("socks connect reply=%v err=%v", reply, err)
		}
		_, _ = sc.Write([]byte("ok"))
		b := make([]byte, 2)
		_ = sc.SetReadDeadline(time.Now().Add(2 * time.Second))
		if _, err := io.ReadFull(sc, b); err != nil || string(b) != "ok" {
			t.Fatalf("socks echo=%q err=%v", b, err)
		}
		sc.Close()
	}
	// 临时本地端口：复用与引用计数释放。
	p1, err := m.EnsureEphemeralLocal(context.Background(), "h1", echoHost, portNum)
	if err != nil || p1 <= 0 {
		t.Fatalf("ephemeral port=%d err=%v", p1, err)
	}
	p2, _ := m.EnsureEphemeralLocal(context.Background(), "h1", echoHost, portNum)
	if p1 != p2 {
		t.Fatalf("ephemeral not reused: %d/%d", p1, p2)
	}
	m.ReleaseEphemeralLocal("h1", echoHost, portNum)
	m.ReleaseEphemeralLocal("h1", echoHost, portNum)
	if err := m.Stop("t1"); err != nil {
		t.Fatal(err)
	}
	if err := m.Stop("d1"); err != nil {
		t.Fatal(err)
	}
	// 停止后本地端口不可再连。
	if c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", itoaTest(spec.LocalPort)), 300*time.Millisecond); err == nil {
		c.Close()
		t.Fatal("local listener still open after Stop")
	}
}

func TestSFTPManagement(t *testing.T) {
	srv, m, _, root := sftpFixture(t)
	client := New(m.trust)
	sc, err := client.OpenSFTP(context.Background(), ftpTarget(srv), core.Secrets{"username": "ops", "password": "pw-secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()
	ctx := context.Background()
	if err := sc.Mkdir(ctx, "sub"); err != nil {
		t.Fatal(err)
	}
	if err := sc.Mkdir(ctx, "sub/bad/.."); err == nil {
		t.Fatal("path with slash should be rejected as a name")
	}
	if _, err := os.Stat(filepath.Join(root, "sub")); err != nil {
		t.Fatal(err)
	}
	if err := sc.Rename(ctx, "sub", "renamed"); err != nil {
		t.Fatal(err)
	}
	if err := sc.Chmod(ctx, "renamed", 0o750); err != nil {
		t.Fatal(err)
	}
	if st, _ := os.Stat(filepath.Join(root, "renamed")); runtime.GOOS != "windows" && st.Mode().Perm() != 0o750 {
		t.Fatalf("mode=%o", st.Mode().Perm())
	}
	// 二进制与超限拒绝。
	if err := os.WriteFile(filepath.Join(root, "bin.dat"), []byte{'a', 0, 'b'}, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := sc.ReadSmallFile(ctx, "bin.dat", 1024); !errors.Is(err, ErrSFTPBinary) {
		t.Fatalf("binary err=%v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "big.txt"), []byte(strings.Repeat("x", 20)), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := sc.ReadSmallFile(ctx, "big.txt", 10); !errors.Is(err, ErrSFTPTooLarge) {
		t.Fatalf("limit err=%v", err)
	}
	// 冲突检测与强制覆盖、权限保留。
	if err := os.WriteFile(filepath.Join(root, "edit.txt"), []byte("one"), 0o640); err != nil {
		t.Fatal(err)
	}
	data, mod, mode, err := sc.ReadSmallFile(ctx, "edit.txt", 1024)
	if err != nil || string(data) != "one" {
		t.Fatalf("read=%q err=%v", data, err)
	}
	// 模拟远端并发修改。
	time.Sleep(1100 * time.Millisecond)
	if err := os.WriteFile(filepath.Join(root, "edit.txt"), []byte("remote"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := sc.WriteSmallFile(ctx, "edit.txt", []byte("mine"), mode, mod, false); !errors.Is(err, ErrSFTPConflict) {
		t.Fatalf("conflict err=%v", err)
	}
	if err := sc.WriteSmallFile(ctx, "edit.txt", []byte("mine"), mode, time.Time{}, true); err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(filepath.Join(root, "edit.txt"))
	if string(body) != "mine" {
		t.Fatalf("write body=%q", body)
	}
	if st, _ := os.Stat(filepath.Join(root, "edit.txt")); runtime.GOOS != "windows" && st.Mode().Perm() != 0o640 {
		t.Fatalf("write mode=%o", st.Mode().Perm())
	}
	// 删除安全护栏与递归删除。
	if err := sc.Remove(ctx, "/", true); err == nil {
		t.Fatal("root delete must be rejected")
	}
	if err := sc.Remove(ctx, "renamed", false); err == nil {
		t.Fatal("directory without recursive must be rejected")
	}
	if err := os.WriteFile(filepath.Join(root, "renamed", "child.txt"), []byte("c"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := sc.Remove(ctx, "renamed", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "renamed")); !os.IsNotExist(err) {
		t.Fatalf("recursive remove left dir: %v", err)
	}
}

func TestProxyJumpSingleDoubleAndUnknownFingerprint(t *testing.T) {
	a := fxtest.NewSSHServer(t, "ops", "pw-a")
	b := fxtest.NewSSHServer(t, "ops", "pw-b")
	c := fxtest.NewSSHServer(t, "ops", "pw-c")
	store := fxtest.OpenTrustStore(t)
	fxtest.ConfirmServer(t, store, a)
	fxtest.ConfirmServer(t, store, b)
	fxtest.ConfirmServer(t, store, c)
	client := New(store)
	hostA, portA := a.HostPort()
	hostB, portB := b.HostPort()
	hostC, portC := c.HostPort()
	hopA := JumpHost{ID: "a", Name: "a", Host: hostA, Port: portA, User: "ops",
		Secrets: core.Secrets{"username": "ops", "password": "pw-a"}}
	hopB := JumpHost{ID: "b", Name: "b", Host: hostB, Port: portB, User: "ops",
		Secrets: core.Secrets{"username": "ops", "password": "pw-b"}}
	targetB := core.Target{Host: hostB, Port: portB, ConnectUser: "ops"}
	ctx := WithDialOptions(context.Background(), DialOptions{JumpHosts: []JumpHost{hopA}})
	if _, err := client.Ping(ctx, targetB, core.Secrets{"username": "ops", "password": "pw-b"}); err != nil {
		t.Fatalf("single jump: %v", err)
	}
	// 双跳：a -> b -> c。
	targetC := core.Target{Host: hostC, Port: portC, ConnectUser: "ops"}
	ctx = WithDialOptions(context.Background(), DialOptions{JumpHosts: []JumpHost{hopA, hopB}})
	if _, err := client.Ping(ctx, targetC, core.Secrets{"username": "ops", "password": "pw-c"}); err != nil {
		t.Fatalf("double jump: %v", err)
	}
	// 跳板机未知指纹：返回带跳身份的 HostKeyPromptError，不绕过 Verify。
	untrusted := fxtest.NewSSHServer(t, "ops", "pw-u")
	uHost, uPort := untrusted.HostPort()
	ctx = WithDialOptions(context.Background(), DialOptions{JumpHosts: []JumpHost{{
		ID: "unknown-jump", Name: "u", Host: uHost, Port: uPort, User: "ops",
		Secrets: core.Secrets{"username": "ops", "password": "pw-u"},
	}}})
	// 未信任的跳板应先于不可达目标报错，禁止先直探目标。
	targetB.Host = "127.0.0.1"
	targetB.Port = 65536
	_, err := client.Ping(ctx, targetB, core.Secrets{"username": "ops", "password": "pw-b"})
	var pe *HostKeyPromptError
	if !errors.As(err, &pe) || pe.HostID != "unknown-jump" || pe.Host != uHost || pe.Fingerprint == "" {
		t.Fatalf("unknown jump fingerprint err=%v", err)
	}
	if !core.IsKind(err, core.ErrHostKey) {
		t.Fatalf("unknown jump kind=%v", core.KindOf(err))
	}
}

func TestKeyboardInteractiveServerFallback(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "server-password")
	// 只接受 keyboard-interactive 的单题非回显密码提示；密码认证失败。
	srv.SetKeyboardInteractive([]string{"Password:"}, []bool{false})
	store := fxtest.OpenTrustStore(t)
	fxtest.ConfirmServer(t, store, srv)
	host, port := srv.HostPort()
	client := New(store)
	target := core.Target{Host: host, Port: port, ConnectUser: "ops"}
	if _, err := client.Ping(context.Background(), target, core.Secrets{"username": "ops", "password": "server-password"}); err != nil {
		t.Fatalf("keyboard-interactive fallback: %v", err)
	}
}

func atoiTest(t *testing.T, s string) int {
	t.Helper()
	n := 0
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			t.Fatalf("not a port: %q", s)
		}
		n = n*10 + int(ch-'0')
	}
	return n
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

var _ = gossh.Password
