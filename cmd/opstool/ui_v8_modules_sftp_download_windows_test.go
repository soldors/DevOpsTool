package main

// V804 · G591–G620 SSH/SFTP 原生另存为与确认闭环（R04/R10；真实回环下载）。
//
// 原生另存为对话框需要前台；本线通过「可注入选择器 + 传输层真实回环」覆盖：
// 文件字节、覆盖语义、取消相位与目标文件保护。UI 弹窗接线见 INTEGRATION。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

func sshcfgOpen(t *testing.T) (*sshcfg.Store, error) {
	t.Helper()
	return sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
}

func osMkdirAll(dir string) error { return os.MkdirAll(dir, 0o755) }

// v8SFTPFixture 独立回环夹具：fxtest 服务器 + 预写信任 + 传输管理器。
func v8SFTPFixture(t *testing.T) (*fxtest.SSHServer, *ssh.TransferManager, *core.Dispatcher, string) {
	t.Helper()
	srv := fxtest.NewSSHServer(t, "ops", "pw-secret")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	store, err := sshcfgOpen(t)
	if err != nil {
		t.Fatal(err)
	}
	host, port := srv.HostPort()
	if err := store.Confirm(host, port, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	m := ssh.NewTransferManager(store, events)
	t.Cleanup(m.Close)
	return srv, m, events, root
}

func v8Target(srv *fxtest.SSHServer) core.Target {
	host, port := srv.HostPort()
	return core.Target{Host: host, Port: port, ConnectUser: "ops"}
}

func v8WaitTerminal(t *testing.T, mu *sync.Mutex, snapshot func() []core.Event, id string, timeout time.Duration) core.Event {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		mu.Lock()
		evs := append([]core.Event(nil), snapshot()...)
		mu.Unlock()
		for _, ev := range evs {
			if ev.ID == id && (ev.State == "succeeded" || ev.State == "failed" || ev.State == "canceled") {
				return ev
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("传输 %s 未到终态", id)
	return core.Event{}
}

// TestV804G614LoopbackBytesAndHash：中文/空白远端名 + 中文本地路径，字节与哈希一致。
func TestV804G614LoopbackBytesAndHash(t *testing.T) {
	srv, m, events, root := v8SFTPFixture(t)
	content := strings.Repeat("中文内容ABC\n", 100)
	remote := "配置 文件.json" // 含空格与中文
	if err := os.WriteFile(filepath.Join(root, remote), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "输出 目录", "配置 文件.json")
	if err := osMkdirAll(filepath.Dir(local)); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) {
		mu.Lock()
		got = append(got, ev)
		mu.Unlock()
	})
	id, err := m.Download(context.Background(), v8Target(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, remote, local, nil)
	if err != nil {
		t.Fatal(err)
	}
	terminal := v8WaitTerminal(t, &mu, func() []core.Event { return got }, string(id), 10*time.Second)
	if terminal.State != "succeeded" {
		t.Fatalf("应成功 %+v", terminal)
	}
	data, err := os.ReadFile(local)
	if err != nil || string(data) != content {
		t.Fatalf("字节不匹配 %v", err)
	}
	sum := sha256.Sum256(data)
	t.Log("sha256:", hex.EncodeToString(sum[:]))
}

// TestV804G601OverwriteStates：显式覆盖 / 拒绝覆盖 / 原文件保留。
func TestV804G601OverwriteStates(t *testing.T) {
	srv, m, events, root := v8SFTPFixture(t)
	if err := os.WriteFile(filepath.Join(root, "a.log"), []byte("remote-v2"), 0o600); err != nil {
		t.Fatal(err)
	}
	local := filepath.Join(t.TempDir(), "a.log")
	if err := os.WriteFile(local, []byte("local-v1"), 0o600); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) { mu.Lock(); got = append(got, ev); mu.Unlock() })
	secrets := core.Secrets{"username": "ops", "password": "pw-secret"}
	// 拒绝覆盖：失败且原文件保留。
	id, err := m.DownloadOpts(context.Background(), v8Target(srv), secrets, "a.log", local, ssh.DownloadOptions{Overwrite: false}, nil)
	if err != nil {
		t.Fatal(err)
	}
	terminal := v8WaitTerminal(t, &mu, func() []core.Event { return got }, string(id), 10*time.Second)
	if terminal.State != "failed" {
		t.Fatalf("拒绝覆盖应失败 %+v", terminal)
	}
	if b, _ := os.ReadFile(local); string(b) != "local-v1" {
		t.Fatal("原文件被改")
	}
	// 允许覆盖：成功且内容替换。
	id2, err := m.DownloadOpts(context.Background(), v8Target(srv), secrets, "a.log", local, ssh.DownloadOptions{Overwrite: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	terminal = v8WaitTerminal(t, &mu, func() []core.Event { return got }, string(id2), 10*time.Second)
	if terminal.State != "succeeded" {
		t.Fatalf("覆盖应成功 %+v", terminal)
	}
	if b, _ := os.ReadFile(local); string(b) != "remote-v2" {
		t.Fatal("覆盖后内容不符")
	}
}

// TestV804G607G599CancelPhasesAndNoTarget covers cancellation while the subsystem is opening.
func TestV804G607G599CancelPhasesAndNoTarget(t *testing.T) {
	srv, m, events, root := v8SFTPFixture(t)
	if err := os.WriteFile(filepath.Join(root, "big.log"), []byte(strings.Repeat("x", 1<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	srv.SetStallSFTP(true)
	local := filepath.Join(t.TempDir(), "big.log")
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(ev core.Event) { mu.Lock(); got = append(got, ev); mu.Unlock() })
	id, err := m.Download(context.Background(), v8Target(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, "big.log", local, nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && srv.SFTPRequests() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	if srv.SFTPRequests() == 0 {
		t.Fatal("未进入 SFTP 子系统")
	}
	m.Cancel(id)
	terminal := v8WaitTerminal(t, &mu, func() []core.Event { return got }, string(id), 10*time.Second)
	if terminal.State != "canceled" {
		t.Fatalf("取消终态 %+v", terminal)
	}
	if _, err := os.Stat(local); !os.IsNotExist(err) {
		t.Fatal("取消后不应生成目标文件")
	}
	srv.SetStallSFTP(false)
	// 重试（新代）成功。
	id2, err := m.Download(context.Background(), v8Target(srv), core.Secrets{"username": "ops", "password": "pw-secret"}, "big.log", local, nil)
	if err != nil {
		t.Fatal(err)
	}
	terminal = v8WaitTerminal(t, &mu, func() []core.Event { return got }, string(id2), 15*time.Second)
	if terminal.State != "succeeded" {
		t.Fatalf("重试失败 %+v", terminal)
	}
}

// TestV804G453StaleTransferEvents：旧代/错 ID 的传输事件不进入新会话状态。
func TestV804G453StaleTransferEvents(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.sessions[0]
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpTrans = &sftpTransfer{name: "a.log", pending: true, id: "t-live"}
	// 错 ID 终态 → 丢弃。
	d.onLiveTransferState(sess.id, "t-old", "succeeded", &ssh.TransferOutcome{LocalPath: "C:\\late"}, nil, nil)
	if sess.sftpTrans.progress == 1 {
		t.Fatal("错 ID 终态被应用")
	}
	// 匹配 ID 终态 → 应用。
	d.onLiveTransferState(sess.id, "t-live", "succeeded", &ssh.TransferOutcome{LocalPath: "C:\\ok"}, nil, nil)
	if sess.sftpTrans.progress != 1 || sess.sftpTrans.pending {
		t.Fatal("匹配终态未应用")
	}
}

func TestV8DownloadUIEntryValidatesDialogAndOverwritesOnConfirmation(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	host, port := srv.HostPort()
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	name := "中文 文件.txt"
	if err := os.WriteFile(filepath.Join(root, name), []byte("新的文件"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, b, _ := newSSHLiveWindow(t, srv)
	defer b.close()
	fxtest.ConfirmServer(t, b.trust, srv)
	d.app.module = moduleSSH
	d.app.ssh.hosts = []sshHost{{id: "test", name: "测试主机", host: host, port: itoa(port), user: "ops", credRef: "cred://ssh/test"}}
	s := &sshSession{id: 1, hostID: "test", gen: 1, status: sshConnected, sftpOpen: true, sftpPath: "."}
	d.app.ssh.sessions, d.app.ssh.active = []*sshSession{s}, 0

	d.downloadDialogTarget = func(_, _ string) string { return "" }
	d.dispatch(act("sftp-download", name, 0))
	if s.sftpTrans != nil {
		t.Fatal("cancelled dialog started a transfer")
	}
	target := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.downloadDialogTarget = func(_, _ string) string {
		s.sftpGen++
		return target
	}
	d.dispatch(act("sftp-download", name, 0))
	if s.sftpTrans != nil {
		t.Fatal("stale dialog started a transfer")
	}

	d.downloadDialogTarget = func(_, _ string) string { return target }
	d.downloadConfirmOverwrite = func() bool { return false }
	d.dispatch(act("sftp-download", name, 0))
	if content, err := os.ReadFile(target); err != nil || string(content) != "old" || s.sftpTrans != nil {
		t.Fatal("declining overwrite altered the original file")
	}
	d.downloadConfirmOverwrite = func() bool { return true }
	d.dispatch(act("sftp-download", name, 0))
	if s.sftpTrans == nil || !drainUntil(t, d, func() bool { return !s.sftpTrans.pending }, 10*time.Second) {
		t.Fatal("download did not finish")
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "新的文件" || s.sftpTrans.err != "" {
		t.Fatalf("overwrite failed: data=%q, read=%v, transfer=%q", got, err, s.sftpTrans.err)
	}
}
