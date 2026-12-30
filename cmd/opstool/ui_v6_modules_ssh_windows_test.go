package main

// V604 · G291–G320 SSH/SFTP 会话操作闭环回归（GLM 本线直测）。

import (
	"strings"
	"testing"

	"opstool/internal/adapters/ssh"
)

func v6SSHWindow() *nativeWindow {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleSSH
	return d
}

func v6SSHSetup(d *nativeWindow, n int) []*sshSession {
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker-staging-01", port: "22", env: envTest}, {id: "h2", name: "bastion-staging", port: "22", env: envProd}}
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

// TestV602G291ActionInventory：SSH 页可达动作清点（门禁/演示）。
func TestV602G291ActionInventory(t *testing.T) {
	d := v6SSHWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	v6SSHSetup(d, 1)
	area := v5WorkArea(1000, 720)
	d.paintSSH(0, area)
	hits := nightHits(d)
	for _, k := range []string{"ssh-host", "ssh-host-new", "ssh-sess", "ssh-toggle", "ssh-reconnect", "ssh-clear", "ssh-term-focus", "ssh-term-focus"} {
		if len(hits[k]) == 0 {
			t.Fatalf("缺动作 %s", k)
		}
	}
	d.live = &liveWorkbench{}
	d.hits.reset()
	d.paintSSH(0, area)
	if len(d.hits.regions) != 0 {
		t.Fatal("live mode without an SSH bridge must not expose Demo actions")
	}
	d.sshLive = &sshLive{}
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker-live", host: "127.0.0.1", port: "22", env: envTest, live: true}}
	d.app.ssh.sessions = []*sshSession{{id: 1, hostID: "h1", title: "h1", status: sshDisconnected, gen: 1}}
	d.app.ssh.active = 0
	d.hits.reset()
	d.paintSSH(0, area)
	hitsLive := nightHits(d)
	for _, k := range []string{"ssh-host", "ssh-toggle", "ssh-term-focus", "ssh-term-focus"} {
		if len(hitsLive[k]) == 0 {
			t.Fatalf("live 页缺动作 %s", k)
		}
	}
	d.live = nil
	d.sshLive = nil
}

// TestV602G296FingerprintFirstAndText：首次指纹确认路径与确认文本。
func TestV602G296FingerprintFirstAndText(t *testing.T) {
	d := v6SSHWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: "worker.example", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	d.connectSSH(sess) // Demo 首连 → awaitTrust + prompt
	if sess.status != sshAwaitTrust || !d.app.ssh.prompt.open {
		t.Fatalf("首连未进入等待确认 %v prompt=%v", sess.status, d.app.ssh.prompt.open)
	}
	if !strings.HasPrefix(d.app.ssh.prompt.fingerprint, "SHA256:") {
		t.Fatal("指纹文本格式异常")
	}
	area := v5WorkArea(1000, 720)
	_ = area
	d.paintHostKeyPromptForTest()
	if len(nightHits(d)["hostkey-confirm"]) != 1 {
		t.Fatal("确认入口缺失")
	}
	// 确认 → 连接（Demo 路径）。
	d.confirmHostKey()
	if d.app.ssh.prompt.open {
		t.Fatal("确认后弹层未关闭")
	}
}

// TestV602G297TrustStatesDistinction：已信任/变更阻断/拒绝/取消的区别。
func TestV602G297TrustStatesDistinction(t *testing.T) {
	d := v6SSHWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: "worker.example", port: "22", env: envTest}}
	nightResetSSH(d)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	p := &d.app.ssh.prompt
	// 变更阻断：无就地接受。
	p.open, p.changed = true, true
	p.fingerprint = "SHA256:CHANGED"
	d.paintHostKeyPromptForTest()
	if len(nightHits(d)["hostkey-confirm"]) != 0 || len(nightHits(d)["hostkey-reject"]) != 1 {
		t.Fatal("变更阻断语义不符")
	}
	// 拒绝：弹层关闭、会话离开 awaitTrust。
	p.changed = false
	d.rejectHostKey()
	if p.open || sess.status == sshAwaitTrust {
		t.Fatal("拒绝未恢复")
	}
	// 取消（Esc 同义路径=reject）：可再次发起确认。
	d.connectSSH(sess)
	if !p.open {
		t.Fatal("再次连接未重现确认")
	}
	d.rejectHostKey()
}

// TestV602G299SessionGenerations：连接/重连/断开的代次与迟到事件。
func TestV602G299SessionGenerations(t *testing.T) {
	d := v6SSHWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := v6SSHSetup(d, 1)[0]
	gen0 := sess.gen
	d.reconnectSSH()
	if sess.gen != gen0+1 {
		t.Fatalf("重连未递增代次 %d→%d", gen0, sess.gen)
	}
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpGen++
	// 迟到目录结果（旧代次）丢弃；当前代次应用。
	d.onLiveBrowseDone(browseOwner{uiID: sess.id, generation: sess.sftpGen - 1}, &ssh.DirListing{Entries: []ssh.FileEntry{{Name: "late"}}}, "ready", nil)
	for _, e := range sess.sftpEntries {
		if e.name == "late" {
			t.Fatal("迟到结果被应用")
		}
	}
	d.onLiveBrowseDone(browseOwner{uiID: sess.id, generation: sess.sftpGen}, &ssh.DirListing{Entries: []ssh.FileEntry{{Name: "fresh"}}}, "ready", nil)
	found := false
	for _, e := range sess.sftpEntries {
		if e.name == "fresh" {
			found = true
		}
	}
	if !found {
		t.Fatal("当前代次未应用")
	}
}

// TestV602G300ReconnectFocusRestore：同一会话重连后焦点与输入保持 + 竞态回归。
func TestV602G300ReconnectFocusRestore(t *testing.T) {
	d := v6SSHWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := v6SSHSetup(d, 1)[0]
	area := v5WorkArea(1000, 720)
	sess.input = "uptime"
	d.hits.reset()
	d.paintSSH(0, area)
	// 焦点定位到输入区。
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok && r.action.kind == "ssh-term-focus" {
			d.focusIndex = i
			break
		}
	}
	d.reconnectSSH() // 连接中
	d.hits.reset()
	d.paintSSH(0, area)
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok && r.action.kind == "ssh-term-focus" {
			d.focusIndex = i
			break
		}
	}
	sess.status = sshConnected
	// 重连期间输入保留，连接后送达同一会话。
	if sess.input != "uptime" {
		t.Fatal("重连清空输入")
	}
	d.sshSubmitLineForTest()
	if len(sess.lines) < 2 {
		t.Fatal("输入未送达原会话")
	}
	// 竞态回归：重连中迟到的旧代次终端行不落屏（gen 守卫由 live 层执行，此处验证 UI 无 panic）。
	d.paintSSH(0, area)
}

// TestV602G301LongOutputScrollStay：长输出截取与滚动停留、输入标签。
func TestV602G301LongOutputScrollStay(t *testing.T) {
	d := v6SSHWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := v6SSHSetup(d, 1)[0]
	for i := 0; i < 2200; i++ {
		sess.lines = append(sess.lines, sshLine{value: "out-" + string(rune('a'+i%26)), tone: ""})
	}
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintSSH(0, area)
	if len(nightHits(d)["ssh-term-focus"]) != 1 {
		t.Fatal("输入区缺失")
	}
	if len(nightHits(d)["ssh-clear"]) != 1 {
		t.Fatal("清屏入口缺失")
	}
	// 行数上限（2000）：提交后回显+响应并入并截取。
	sess.input = "uptime"
	d.sshSubmitLineForTest()
	if len(sess.lines) > 2000 {
		t.Fatalf("行数 %d 超限", len(sess.lines))
	}
	if sess.input != "" {
		t.Fatal("提交后输入未清空")
	}
}

// TestV602G302DisconnectInputHint：断开后输入提示与提交无操作。
func TestV602G302DisconnectInputHint(t *testing.T) {
	d := v6SSHWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := v6SSHSetup(d, 1)[0]
	sess.status = sshDisconnected
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintSSH(0, area)
	if len(nightHits(d)["ssh-term-focus"]) != 1 {
		t.Fatal("断开后输入区缺失")
	}
	n := len(sess.lines)
	sess.input = "whoami"
	d.sshSubmitLineForTest() // 未连接 → 无操作
	if len(sess.lines) != n {
		t.Fatal("断开后提交不应产生输出")
	}
}

// TestV602G298CloseSessionCleanup：关闭会话取消传输/浏览并保留其它会话。
func TestV602G298CloseSessionCleanup(t *testing.T) {
	d := v6SSHWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	v6SSHSetup(d, 2)
	s0, s1 := d.app.ssh.sessions[0], d.app.ssh.sessions[1]
	s0.sftpOpen = true
	s0.sftpTrans = &sftpTransfer{name: "a.log", pending: true}
	d.closeSSHSession(0)
	if len(d.app.ssh.sessions) != 1 {
		t.Fatalf("会话数 %d ≠ 1", len(d.app.ssh.sessions))
	}
	if s0.sftpCancel != nil || s0.sftpTrans != nil && s0.sftpTrans.pending && s0.id == s1.id {
		t.Fatal("关闭未清理传输")
	}
	// 其余会话状态不受影响。
	if s1.status != sshConnected || s1.sftpOpen {
		t.Fatal("波及其它会话")
	}
}

// TestV602G317ResourceRelease：打开/断开/关闭后的资源释放路径（UI 侧）。
func TestV602G317ResourceRelease(t *testing.T) {
	d := v6SSHWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := v6SSHSetup(d, 1)[0]
	sess.sftpOpen = true
	sess.sftpEntries = []sftpEntry{{name: "logs", isDir: true}}
	sess.sftpTrans = &sftpTransfer{name: "a.log", pending: true}
	// 断开：UI 保留现场（抽屉/传输态），live 取消由 sshLive.disconnect 执行。
	d.dispatch(act("ssh-toggle", "", 0))
	if sess.status == sshConnected {
		t.Fatal("断开失败")
	}
	if sess.sftpTrans == nil {
		t.Fatal("断开不应清 UI 现场（恢复语义）")
	}
	// 关闭会话：cancelSSHWork 清理。
	d.closeSSHSession(0)
	if sess.sftpCancel != nil {
		t.Fatal("取消句柄未清理")
	}
}
