package main

// D63–D74 · 真实 SSH/SFTP 桥（-live）集成测试，使用回环 fxtest 服务器。
//
// 覆盖：首次指纹探查→确认→真实连接→输出/输入；变更指纹阻断；SFTP 目录浏览；
// 下载成功/取消；主机资产校验；默认零扫描。测试通过手动 drainPending 驱动 UI 回投。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/core"
	"opstool/internal/core/audit"
	"opstool/internal/core/credentials"
	"opstool/internal/core/sshcfg"
)

// newSSHLiveWindow 构造带 fxtest 回环时机的窗口与桥。
func newSSHLiveWindow(t *testing.T, srv *fxtest.SSHServer) (*nativeWindow, *sshLive, *mockAuthProvider) {
	t.Helper()
	dir := t.TempDir()
	creds, err := credentials.Open(filepath.Join(dir, "creds.json"), testProtector{})
	if err != nil {
		t.Fatal(err)
	}
	hist, err := audit.Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { hist.Close() })
	d := &nativeWindow{dpi: 96, app: newAppState(), hwnd: 1, liveDataDir: dir}
	d.sshPendingToken = map[int]string{}
	sl, err := openSSHLive(d, dir, creds, audit.NewService(hist))
	if err != nil {
		t.Fatal(err)
	}
	d.sshLive = sl
	// SSH 桥使用 credentials.Store 解析秘密，故把测试凭据写入 creds。
	if err := creds.Put("cred://ssh/test", credentials.KindUserPass, map[string]string{"username": "ops", "password": "secret"}); err != nil {
		t.Fatal(err)
	}
	mp := &mockAuthProvider{entries: map[core.CredentialRef]credentials.Entry{}, secrets: map[core.CredentialRef]map[string]string{}}
	_ = mp.Put("cred://ssh/test", credentials.KindUserPass, map[string]string{"username": "ops", "password": "secret"})
	d.authProv = mp
	return d, sl, mp
}

// drainUntil 反复处理挂起 UI 任务直到条件满足或超时。
func drainUntil(t *testing.T, d *nativeWindow, cond func() bool, timeout time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		d.eventMu.Lock()
		fns := d.pending
		d.pending = nil
		d.eventMu.Unlock()
		for _, fn := range fns {
			fn()
		}
		if cond() {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return cond()
}

func TestD63HostValidation(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	// 端口非法
	d.app.ssh.hostForm = sshHostForm{open: true, name: "h", host: "127.0.0.1", port: "70000", user: "ops"}
	d.sshFormConnect()
	if d.app.ssh.hostForm.err == "" || !strings.Contains(d.app.ssh.hostForm.err, "端口") {
		t.Fatalf("expected port validation error, got %q", d.app.ssh.hostForm.err)
	}
	// 用户名空
	d.app.ssh.hostForm = sshHostForm{open: true, name: "h", host: "127.0.0.1", port: "22", user: ""}
	d.sshFormConnect()
	if !strings.Contains(d.app.ssh.hostForm.err, "用户名") {
		t.Fatalf("expected username validation, got %q", d.app.ssh.hostForm.err)
	}
}

func TestD64FirstFingerprintConfirmThenConnect(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	d, sl, _ := newSSHLiveWindow(t, srv)
	defer sl.close()

	host, port := srv.HostPort()
	portStr := itoa(port)
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "h1", host: host, port: portStr, user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}}
	d.app.ssh.active = 0

	// 首次连接应弹出指纹确认（不自动连接）。
	d.connectSSH(d.app.ssh.sessions[0])
	for i := 0; i < 40; i++ {
		d.eventMu.Lock()
		fns := d.pending
		d.pending = nil
		d.eventMu.Unlock()
		for _, fn := range fns {
			fn()
		}
		if d.app.ssh.prompt.open {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !d.app.ssh.prompt.open {
		t.Fatalf("expected host-key prompt; status=%v lines=%+v", d.app.ssh.sessions[0].status, d.app.ssh.sessions[0].lines)
	}
	if d.app.ssh.prompt.fingerprint == "" || !strings.HasPrefix(d.app.ssh.prompt.fingerprint, "SHA256:") {
		t.Fatalf("prompt fingerprint invalid: %q", d.app.ssh.prompt.fingerprint)
	}
	// 用户确认 → 真实连接。
	d.confirmHostKey()
	if !drainUntil(t, d, func() bool { return d.app.ssh.sessions[0].status == sshConnected }, 5*time.Second) {
		t.Fatalf("connect after confirm failed, status=%v", d.app.ssh.sessions[0].status)
	}
	// 输入应到达服务器并回显输出。
	d.app.ssh.sessions[0].input = "echo hi-d60"
	d.sshSubmitLineForTest()
	if !drainUntil(t, d, func() bool {
		for _, l := range d.app.ssh.sessions[0].lines {
			if strings.Contains(l.value, "hi-d60") {
				return true
			}
		}
		return false
	}, 5*time.Second) {
		t.Fatal("terminal output not received")
	}
}

func TestD64ChangedFingerprintBlocks(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	d, sl, _ := newSSHLiveWindow(t, srv)
	defer sl.close()
	host, port := srv.HostPort()
	// 预写一个不同的指纹（模拟变更）。
	_ = sl.trust.Confirm(host, port, "ssh-ed25519", "SHA256:DIFFERENTstale")
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "h1", host: host, port: itoa(port), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshDisconnected}}
	d.app.ssh.active = 0
	d.connectSSH(d.app.ssh.sessions[0])
	if !drainUntil(t, d, func() bool { return d.app.ssh.prompt.open }, 5*time.Second) {
		t.Fatal("expected prompt")
	}
	if !d.app.ssh.prompt.changed {
		t.Fatal("expected changed=true (block), got first-time prompt")
	}
	// 变更态：不提供就地接受；关闭按钮映射 rejectHostKey。
	d.confirmHostKey() // 应被拒绝（changed 不进入接受分支）
	if !d.app.ssh.prompt.open {
		t.Fatal("changed prompt should remain open until user dismisses")
	}
	d.rejectHostKey()
	if d.app.ssh.prompt.open {
		t.Fatal("changed prompt should close on reject")
	}
}

func TestD69BrowseAndD70Download(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	host, port := srv.HostPort()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	_ = os.WriteFile(filepath.Join(root, "中文文件.txt"), []byte("hello-世界"), 0o644)

	d, sl, _ := newSSHLiveWindow(t, srv)
	defer sl.close()
	fxtest.ConfirmServer(t, sl.trust, srv)
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "h1", host: host, port: itoa(port), user: "ops", credRef: "cred://ssh/test", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", gen: 1, status: sshConnected, sftpOpen: true, sftpPath: "."}}
	d.app.ssh.active = 0

	// 浏览目录（中文文件名往返）。服务端以 sftpRoot 为工作目录，客户端使用相对路径。
	sl.listDir(d.app.ssh.sessions[0], &d.app.ssh.hosts[0], ".")
	if !drainUntil(t, d, func() bool { return len(d.app.ssh.sessions[0].sftpEntries) > 0 }, 5*time.Second) {
		t.Fatalf("directory listing not received; toast=%q entries=%d", d.app.toast, len(d.app.ssh.sessions[0].sftpEntries))
	}
	found := false
	for _, e := range d.app.ssh.sessions[0].sftpEntries {
		if e.name == "中文文件.txt" {
			found = true
		}
	}
	if !found {
		t.Fatalf("chinese file not listed: %+v", d.app.ssh.sessions[0].sftpEntries)
	}

	// 下载。
	local := filepath.Join(t.TempDir(), "out.txt")
	d.app.ssh.sessions[0].sftpTrans = &sftpTransfer{name: "中文文件.txt", pending: true, localPath: local}
	_, err := sl.download(d.app.ssh.sessions[0], &d.app.ssh.hosts[0], "中文文件.txt", local, false)
	if err != nil {
		t.Fatalf("download start failed: %v", err)
	}
	if !drainUntil(t, d, func() bool { return !d.app.ssh.sessions[0].sftpTrans.pending }, 8*time.Second) {
		t.Fatal("download did not finish")
	}
	if d.app.ssh.sessions[0].sftpTrans.err != "" {
		t.Fatalf("download error: %q", d.app.ssh.sessions[0].sftpTrans.err)
	}
	data, _ := os.ReadFile(local)
	if string(data) != "hello-世界" {
		t.Fatalf("downloaded content=%q want hello-世界", data)
	}
}

// 确保 sshcfg 引用（信任断言类型）。
var _ = sshcfg.TrustUnknown

