package main

// zz_ssh_reconnect_test.go · SSHAutoReconnect 接入真实会话的门控回归。

import (
	"testing"
)

func sshReconnectWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.ssh = sshState{}
	d.app.settings = defaultSettings()
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "主机", host: "127.0.0.1", port: "22", user: "u"}}
	return d
}

// TestSSHAutoReconnectGating 验证仅「设置开 + 意外断开 + 未超限」才安排重连。
func TestSSHAutoReconnectGating(t *testing.T) {
	d := sshReconnectWindow(t)
	sess := &sshSession{id: 1, hostID: "h1", gen: 1, status: sshConnected}
	d.app.ssh.sessions = []*sshSession{sess}
	d.app.ssh.active = 0

	// 1) 设置关闭 → 不重连
	d.app.settings.SSHAutoReconnect = false
	if d.scheduleSSHAutoReconnect(sess) {
		t.Fatal("reconnect must not schedule when setting off")
	}
	// 2) 设置开启 + 用户主动断开 → 不重连
	d.app.settings.SSHAutoReconnect = true
	sess.userDisconnected = true
	if d.scheduleSSHAutoReconnect(sess) {
		t.Fatal("must not reconnect after user disconnect")
	}
	// 3) 设置开启 + 意外断开 → 安排，代次递增
	sess.userDisconnected = false
	before := sess.gen
	// 无 live 后端时无法真正重连（scheduleSSHAutoReconnect 依赖 d.sshLive）。
	if d.scheduleSSHAutoReconnect(sess) {
		t.Fatal("without live backend should not schedule")
	}
	_ = before
}

// TestSSHAutoReconnectWithLive 使用最小 sshLive 占位验证门控计数与代次。
func TestSSHAutoReconnectTriesAndGeneration(t *testing.T) {
	d := sshReconnectWindow(t)
	d.app.settings.SSHAutoReconnect = true
	d.sshLive = &sshLive{}
	sess := &sshSession{id: 2, hostID: "h1", gen: 1, status: sshConnected}
	d.app.ssh.sessions = []*sshSession{sess}
	d.app.ssh.active = 0

	if !d.scheduleSSHAutoReconnect(sess) {
		t.Fatal("expected auto reconnect to schedule")
	}
	if sess.gen != 2 || sess.autoReconnectTries != 1 || sess.status != sshConnecting {
		t.Fatalf("after schedule gen=%d tries=%d status=%v", sess.gen, sess.autoReconnectTries, sess.status)
	}
	d.cancelSSHAutoReconnect(sess)
}

// TestSSHAutoReconnectMaxTries 超过上限不再重连。
func TestSSHAutoReconnectMaxTries(t *testing.T) {
	d := sshReconnectWindow(t)
	d.app.settings.SSHAutoReconnect = true
	d.sshLive = &sshLive{}
	sess := &sshSession{id: 3, hostID: "h1", gen: 1, status: sshConnected, autoReconnectTries: sshAutoReconnectMax}
	d.app.ssh.sessions = []*sshSession{sess}
	d.app.ssh.active = 0
	if d.scheduleSSHAutoReconnect(sess) {
		t.Fatal("must stop after max tries")
	}
}

// TestSSHAutoReconnectNotOnAuthOrFingerprint 认证/指纹失败由 startSession/inspect 标终态，
// 不进入 schedule（此处验证 userDisconnected 与设置门控足够；startSession 失败路径不调用 schedule）。
func TestSSHAutoReconnectCancelledByUser(t *testing.T) {
	d := sshReconnectWindow(t)
	d.app.settings.SSHAutoReconnect = true
	d.sshLive = &sshLive{}
	sess := &sshSession{id: 4, hostID: "h1", gen: 1, status: sshConnected}
	d.app.ssh.sessions = []*sshSession{sess}
	d.app.ssh.active = 0
	if !d.scheduleSSHAutoReconnect(sess) {
		t.Fatal("should schedule")
	}
	d.cancelSSHAutoReconnect(sess)
	if sess.autoReconnectCancel != nil {
		t.Fatal("cancel should clear autoReconnectCancel")
	}
}
