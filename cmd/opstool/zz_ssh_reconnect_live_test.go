package main

// zz_ssh_reconnect_live_test.go · 阶段二修复：通过真实会话入口验证关闭分类与自动重连。
//
// 远端正常退出（服务器 exit-status=0）→ 零自动重连；
// 意外中断（断开传输）→ 确实进入自动重连（autoReconnectTries 递增、状态=连接中）。

import (
	"testing"
	"time"

	"opstool/internal/adapters/fxtest"
)

func connectRealSSH(t *testing.T, srv *fxtest.SSHServer, autoReconnect bool) (*nativeWindow, *sshLive, *sshSession) {
	t.Helper()
	host, port := srv.HostPort()
	d, sl, _ := newSSHLiveWindow(t, srv)
	d.app.settings = defaultSettings()
	d.app.settings.SSHAutoReconnect = autoReconnect
	fxtest.ConfirmServer(t, sl.trust, srv)
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "h1", host: host, port: itoa(port), user: "ops",
		credRef: "cred://ssh/test", env: envTest, live: true}}
	sess := &sshSession{id: 1, hostID: "h1", gen: 1, cols: 80, rows: 24}
	d.app.ssh.sessions = []*sshSession{sess}
	d.app.ssh.active = 0
	d.finishInspectConnect(sess, &d.app.ssh.hosts[0])
	if !drainUntil(t, d, func() bool { return sess.status == sshConnected }, 6*time.Second) {
		t.Fatalf("session did not connect; status=%v toast=%q", sess.status, d.app.toast)
	}
	return d, sl, sess
}

func TestSSHReconnectLiveRemoteExitNoReconnect(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	d, sl, sess := connectRealSSH(t, srv, true)
	defer sl.close()
	// 远端正常退出：写 exit，服务器发 exit-status=0 后关闭 → ErrRemoteExit
	if err := sl.writeInput(sess.id, []byte("exit\n")); err != nil {
		t.Fatalf("write exit: %v", err)
	}
	if !drainUntil(t, d, func() bool { return sess.status == sshDisconnected }, 6*time.Second) {
		t.Fatalf("session not disconnected; status=%v", sess.status)
	}
	if sess.autoReconnectTries != 0 {
		t.Fatalf("remote exit must NOT trigger reconnect, tries=%d", sess.autoReconnectTries)
	}
}

func TestSSHReconnectLiveInterruptReconnects(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	d, sl, sess := connectRealSSH(t, srv, true)
	defer sl.close()
	// 意外中断：断开底层传输
	srv.CloseConns()
	if !drainUntil(t, d, func() bool { return sess.autoReconnectTries >= 1 }, 6*time.Second) {
		t.Fatalf("interrupt must trigger reconnect attempt; status=%v tries=%d", sess.status, sess.autoReconnectTries)
	}
	if sess.status != sshConnecting {
		t.Fatalf("reconnecting session status=%v want connecting", sess.status)
	}
	// 取消进行中的重连
	d.cancelSSHAutoReconnect(sess)
}

func TestSSHReconnectLiveSettingOffNoReconnect(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	d, sl, sess := connectRealSSH(t, srv, false) // 设置关闭
	defer sl.close()
	srv.CloseConns()
	if !drainUntil(t, d, func() bool { return sess.status == sshDisconnected }, 6*time.Second) {
		t.Fatalf("session not disconnected; status=%v", sess.status)
	}
	if sess.autoReconnectTries != 0 {
		t.Fatal("setting off must not reconnect")
	}
}

func TestSSHReconnectLiveUserDisconnectNoReconnect(t *testing.T) {
	srv := fxtest.NewSSHServer(t, "ops", "secret")
	defer srv.Close()
	d, sl, sess := connectRealSSH(t, srv, true)
	defer sl.close()
	d.disconnectSSH(sess) // 本地主动断开
	if !drainUntil(t, d, func() bool { return sess.status == sshDisconnected }, 5*time.Second) {
		t.Fatalf("disconnect not applied; status=%v", sess.status)
	}
	if sess.autoReconnectTries != 0 {
		t.Fatal("user disconnect must not reconnect")
	}
}
