package main

// V1004 · G1011–G1060 SSH/SFTP 会话、原生另存为与退出终验。

import (
	"context"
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

func v10SSH() *nativeWindow {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleSSH
	return d
}

func v10SSHSetup(d *nativeWindow, n int) []*sshSession {
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: "worker.example", port: "22", env: envTest}, {id: "h2", name: "bastion", host: "bastion.example", port: "22", env: envProd}}
	nightResetSSH(d)
	var out []*sshSession
	for i := 0; i < n; i++ {
		d.newSSHSession("h1")
		s := d.app.ssh.activeSession()
		s.status = sshConnected
		out = append(out, s)
	}
	return out
}

// TestV1004G1011DualServerBytes：双回环主机 + 字节/哈希验证。
func TestV1004G1011DualServerBytes(t *testing.T) {
	srv1 := fxtest.NewSSHServer(t, "ops", "pw")
	root1 := t.TempDir()
	srv1.SetSFTPRoot(root1)
	if err := os.WriteFile(filepath.Join(root1, "data.txt"), []byte("host1-data"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv2 := fxtest.NewSSHServer(t, "ops", "pw")
	root2 := t.TempDir()
	srv2.SetSFTPRoot(root2)
	if err := os.WriteFile(filepath.Join(root2, "data.txt"), []byte("host2-data"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, srv := range []*fxtest.SSHServer{srv1, srv2} {
		h, p := srv.HostPort()
		if err := store.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
			t.Fatal(err)
		}
	}
	events := core.NewDispatcher()
	m := ssh.NewTransferManager(store, events)
	t.Cleanup(m.Close)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(e core.Event) { mu.Lock(); got = append(got, e); mu.Unlock() })
	dir := t.TempDir()
	for i, srv := range []*fxtest.SSHServer{srv1, srv2} {
		want := "host" + string(rune('1'+i)) + "-data"
		host, port := srv.HostPort()
		target := core.Target{Host: host, Port: port, ConnectUser: "ops"}
		id, err := m.Download(context.Background(), target, core.Secrets{"username": "ops", "password": "pw"}, "data.txt", filepath.Join(dir, want), nil)
		if err != nil {
			t.Fatal(err)
		}
		term := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id), 10*time.Second)
		if term.State != "succeeded" {
			t.Fatalf("srv%d 下载失败 %+v", i+1, term)
		}
		b, err := os.ReadFile(filepath.Join(dir, want))
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != want {
			t.Fatalf("srv%d 字节不符 %q", i+1, b)
		}
	}
}

// TestV1004G1015CancelNoTarget：取消后不生成目标文件。
func TestV1004G1015CancelNoTarget(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "pw")
	root := t.TempDir()
	srv.SetSFTPRoot(root)
	if err := os.WriteFile(filepath.Join(root, "big.log"), []byte(strings.Repeat("x", 1<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	srv.SetStallSFTP(true)
	store, err := sshcfg.Open(filepath.Join(t.TempDir(), "trust.json"))
	if err != nil {
		t.Fatal(err)
	}
	h, p := srv.HostPort()
	if err := store.Confirm(h, p, srv.KeyAlgorithm(), srv.Fingerprint()); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	m := ssh.NewTransferManager(store, events)
	t.Cleanup(m.Close)
	var mu sync.Mutex
	var got []core.Event
	events.Subscribe(func(e core.Event) { mu.Lock(); got = append(got, e); mu.Unlock() })
	local := filepath.Join(t.TempDir(), "big.log")
	id, err := m.Download(context.Background(), core.Target{Host: h, Port: p, ConnectUser: "ops"}, core.Secrets{"username": "ops", "password": "pw"}, "big.log", local, nil)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for srv.SFTPRequests() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if srv.SFTPRequests() == 0 {
		t.Fatal("下载未进入 SFTP 子系统阶段")
	}
	m.Cancel(id)
	term := v9WaitTerm(t, &mu, func() []core.Event { return got }, string(id), 10*time.Second)
	if term.State != "canceled" {
		t.Fatalf("取消终态 %+v", term)
	}
	if _, err := os.Stat(local); !os.IsNotExist(err) {
		t.Fatal("取消后目标文件存在")
	}
}

// TestV1004G1020MultiSessionAttribution：多会话传输归属。
func TestV1004G1020MultiSessionAttribution(t *testing.T) {
	d := v10SSH()
	defer p17ReleaseWindowGDI(d, d.painter)
	ss := v10SSHSetup(d, 2)
	s0, s1 := ss[0], ss[1]
	s0.sftpOpen = true
	s0.sftpTrans = &sftpTransfer{name: "a.log", pending: true, id: "t-a"}
	s1.sftpOpen = true
	s1.sftpTrans = &sftpTransfer{name: "b.log", pending: true, id: "t-b"}
	// s0 的成功终态不影响 s1。
	d.onLiveTransferState(s0.id, "t-a", "succeeded", &ssh.TransferOutcome{LocalPath: "C:\\a"}, nil, nil)
	if s0.sftpTrans.pending {
		t.Fatal("s0 成功未应用")
	}
	if s1.sftpTrans.pending != true {
		t.Fatal("s1 被波及")
	}
	// 关闭 s0：s1 不受影响。
	d.closeSSHSession(0)
	if d.app.ssh.activeSession() != s1 {
		t.Fatal("活动会话漂移")
	}
	if s1.sftpOpen != true {
		t.Fatal("s1 抽屉被波及")
	}
}

// TestV1004G1030TrustAndGate：信任/门禁终验（复跑）。
func TestV1004G1030TrustAndGate(t *testing.T) {
	d := v10SSH()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: "worker.example", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	p := &d.app.ssh.prompt
	p.open, p.changed = true, false
	p.fingerprint = "SHA256:FINAL"
	area := v5WorkArea(1000, 720)
	d.paintHostKeyPromptForTest()
	if len(nightHits(d)["hostkey-confirm"]) != 1 {
		t.Fatal("首次确认入口缺失")
	}
	d.rejectHostKey()
	// 门禁：live 态撤下全部动作。
	d.live = &liveWorkbench{}
	d.hits.reset()
	d.paintSSH(0, area)
	if len(d.hits.regions) != 0 {
		t.Fatal("门禁未撤下")
	}
	d.live = nil
}

// TestV1004G1040ResourceRelease：会话关闭资源释放终验。
func TestV1004G1040ResourceRelease(t *testing.T) {
	d := v10SSH()
	defer p17ReleaseWindowGDI(d, d.painter)
	ss := v10SSHSetup(d, 2)
	s0 := ss[0]
	s0.sftpOpen = true
	s0.sftpTrans = &sftpTransfer{name: "a", pending: true, id: "t1"}
	calls := 0
	s0.sftpCancel = func() { calls++ }
	d.closeSSHSession(0)
	if calls != 1 || s0.sftpCancel != nil {
		t.Fatalf("目录任务取消次数 %d，或取消句柄未清理", calls)
	}
	if len(d.app.ssh.sessions) != 1 {
		t.Fatal("剩余会话数异常")
	}
	if d.app.ssh.sessions[0] != ss[1] {
		t.Fatal("剩余会话身份异常")
	}
}
