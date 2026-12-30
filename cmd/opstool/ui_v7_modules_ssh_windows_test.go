package main

// V704 · G441–G470 SSH 会话退出与 SFTP 下载回收回归（R04 采纳）。

import (
	"testing"

	"opstool/internal/adapters/ssh"
)

func v704SSH() *nativeWindow {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleSSH
	return d
}

func v704Sessions(d *nativeWindow, n int) []*sshSession {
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

// TestV704G441Inventory：双会话 + 抽屉 + 门禁清点（基线记录）。
func TestV704G441Inventory(t *testing.T) {
	d := v704SSH()
	defer p17ReleaseWindowGDI(d, d.painter)
	v704Sessions(d, 2)
	area := v5WorkArea(1000, 720)
	d.paintSSH(0, area)
	if len(nightHits(d)["ssh-sess"]) != 2 || len(nightHits(d)["ssh-toggle"]) != 1 {
		t.Fatal("基线命中不符")
	}
	live := &liveWorkbench{}
	d.live = live
	d.hits.reset()
	d.paintSSH(0, area)
	if len(d.hits.regions) != 0 {
		t.Fatal("门禁未撤下")
	}
	d.live = nil
}

// TestV704G446CloseActiveNeighborFocus：关闭当前会话 → 焦点按有效邻居回落，失效动作撤下。
func TestV704G446CloseActiveNeighborFocus(t *testing.T) {
	d := v704SSH()
	defer p17ReleaseWindowGDI(d, d.painter)
	v704Sessions(d, 3)
	d.app.ssh.active = 2 // 关闭最后一个
	d.closeSSHSession(2)
	if len(d.app.ssh.sessions) != 2 || d.app.ssh.active != 1 {
		t.Fatalf("邻居回落 active=%d", d.app.ssh.active)
	}
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintSSH(0, area)
	if len(nightHits(d)["ssh-term-focus"]) != 1 {
		t.Fatal("回落会话输入缺失")
	}
	// 关中间会话：后段前移，active 不越界。
	d.closeSSHSession(0)
	if len(d.app.ssh.sessions) != 1 || d.app.ssh.active != 0 {
		t.Fatalf("前段关闭 active=%d", d.app.ssh.active)
	}
}

// TestV704G447CloseBackgroundKeepsActive：关闭后台会话不动活动页并取消其目录请求。
func TestV704G447CloseBackgroundKeepsActive(t *testing.T) {
	d := v704SSH()
	defer p17ReleaseWindowGDI(d, d.painter)
	v704Sessions(d, 2)
	d.app.ssh.active = 0
	bg := d.app.ssh.sessions[1]
	bg.sftpOpen = true
	bg.sftpGen = 3
	d.closeSSHSession(1)
	if d.app.ssh.active != 0 {
		t.Fatal("活动页被移动")
	}
	if bg.sftpGen != 4 {
		t.Fatalf("后台目录请求未取消 gen=%d", bg.sftpGen)
	}
	if len(d.app.ssh.sessions) != 1 {
		t.Fatal("后台会话未移除")
	}
}

// TestV704G448IdempotentDisconnect：连点断开/关闭幂等，状态不翻转。
func TestV704G448IdempotentDisconnect(t *testing.T) {
	d := v704SSH()
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := v704Sessions(d, 1)[0]
	d.dispatch(act("ssh-toggle", "", 0)) // 断开
	first := sess.status
	d.dispatch(act("ssh-toggle", "", 0)) // 语义=连接（切换按钮），非重复断开
	if first == sshConnected && sess.status == sshConnected {
		t.Fatal("断开按钮未生效")
	}
	// 关闭按钮连点：第二次越界安全（V610 复验）。
	d.closeSSHSession(0)
	d.closeSSHSession(0)
	if len(d.app.ssh.sessions) != 0 {
		t.Fatal("重复关闭异常")
	}
}

// TestV704G453StaleConfirmCannotStart：失效确认（会话关闭/代次过期）不得开始下载。
func TestV704G453StaleConfirmCannotStart(t *testing.T) {
	d := v704SSH()
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := v704Sessions(d, 1)[0]
	sess.sftpOpen = true
	sess.sftpTrans = &sftpTransfer{name: "a.log", pending: true, id: "t-old"}
	// 会话已关闭（sessions 移除）→ 迟到传输事件被归属守卫丢弃。
	d.closeSSHSession(0)
	d.onLiveTransferState(sess.id, "t-old", "succeeded", &ssh.TransferOutcome{LocalPath: "C:\\x"}, nil, nil)
	if sess.sftpTrans.progress == 1 {
		t.Fatal("已关闭会话收到成功终态")
	}
	// 代次过期 + 传输 ID 不匹配 → 丢弃。
	s2 := v704Sessions(d, 1)[0]
	s2.sftpTrans = &sftpTransfer{name: "b.log", pending: true, id: "t-live"}
	d.onLiveTransferState(s2.id, "t-old", "succeeded", &ssh.TransferOutcome{LocalPath: "C:\\y"}, nil, nil)
	if s2.sftpTrans.progress == 1 {
		t.Fatal("过期传输 ID 被应用")
	}
}

// TestV704G457ProgressSemantics：0 字节与未知总长的进度语义。
func TestV704G457ProgressSemantics(t *testing.T) {
	d := v704SSH()
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := v704Sessions(d, 1)[0]
	sess.sftpOpen = true
	sess.sftpTrans = &sftpTransfer{name: "a", pending: true, id: "t1", progress: 0}
	// 未知总长（Total=0）：进度不动（不定长）。
	d.onLiveTransferState(sess.id, "t1", "running", nil, &ssh.TransferProgress{Bytes: 100, Total: 0}, nil)
	if sess.sftpTrans.progress != 0 {
		t.Fatalf("未知总长被换算 %v", sess.sftpTrans.progress)
	}
	// 已知总长：按比例。
	d.onLiveTransferState(sess.id, "t1", "running", nil, &ssh.TransferProgress{Bytes: 25, Total: 100}, nil)
	if sess.sftpTrans.progress < 0.24 || sess.sftpTrans.progress > 0.26 {
		t.Fatalf("比例进度 %v", sess.sftpTrans.progress)
	}
	// 0 字节下载：完成即 1。
	d.onLiveTransferState(sess.id, "t1", "succeeded", &ssh.TransferOutcome{LocalPath: "C:\\a"}, nil, nil)
	if sess.sftpTrans.progress != 1 || sess.sftpTrans.pending {
		t.Fatal("0 字节完成语义不符")
	}
}

// TestV704G458DisconnectTerminalStates：断线后浏览与进度保留终态、新代可重试。
func TestV704G458DisconnectTerminalStates(t *testing.T) {
	d := v704SSH()
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := v704Sessions(d, 1)[0]
	sess.sftpOpen = true
	sess.sftpEntries = []sftpEntry{{name: "logs", isDir: true}}
	sess.sftpTrans = &sftpTransfer{name: "a", pending: true, id: "t1", err: ""}
	d.dispatch(act("ssh-toggle", "", 0)) // 断开
	if sess.status == sshConnected {
		t.Fatal("断开失败")
	}
	// 断开不清理 UI 现场（恢复语义）。
	if sess.sftpTrans == nil || sess.sftpEntries == nil {
		t.Fatal("断开清理了现场")
	}
	// 新代显式重试：重连后再次传输可启动（状态机）。
	d.reconnectSSH()
	if sess.gen == 0 {
		t.Fatal("重连未递增代次")
	}
}

// TestV604G459CNPaths：中文与含空白合法路径的导航（复跑）。
func TestV604G459CNPaths(t *testing.T) {
	d := v704SSH()
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := v704Sessions(d, 1)[0]
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpEntries = []sftpEntry{{name: "日志 目录", isDir: true}}
	sess.sftpPath = "/home/ops"
	// 单击仅选中；Enter 进入含空白的中文目录。
	d.hits.reset()
	d.paintSSH(0, v5WorkArea(1000, 720))
	d.dispatch(act("sftp-dir", "日志 目录", 0))
	if sess.sftpPath != "/home/ops" || sess.sftpSelected != "日志 目录" {
		t.Fatalf("单击目录行应仅选中：path=%q selected=%q", sess.sftpPath, sess.sftpSelected)
	}
	x, y := sftpHitCenter(t, d, "sftp-dir", "日志 目录")
	d.focusIndex = d.hits.focusIndex(x, y)
	if !d.onKeyDown(vkReturn) || sess.sftpPath != "/home/ops/日志 目录" {
		t.Fatalf("含空白中文导航失败 %q", sess.sftpPath)
	}
	d.dispatch(act("sftp-up", "", 0))
	if sess.sftpPath != "/home/ops" {
		t.Fatal("回退失败")
	}
}

// TestV704G460DoubleClickSingleTransfer：连续双击下载保持单传输归属。
func TestV704G460DoubleClickSingleTransfer(t *testing.T) {
	d := v704SSH()
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := v704Sessions(d, 1)[0]
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpTrans = &sftpTransfer{name: "a.log", pending: true, id: "t1"}
	// 第二次下载在 pending 时被 startDownload 拒绝（既有守卫），此处验证状态机：
	// pending + 不同 id 事件不会覆盖归属。
	d.onLiveTransferState(sess.id, "t-other", "succeeded", &ssh.TransferOutcome{LocalPath: "C:\\x"}, nil, nil)
	if sess.sftpTrans.progress == 1 {
		t.Fatal("错会话/错传输事件覆盖归属")
	}
}

// TestV704G462DrawerWithTransfer：有下载时开合抽屉，隐藏后取消/重开控制可恢复。
func TestV704G462DrawerWithTransfer(t *testing.T) {
	d := v704SSH()
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := v704Sessions(d, 1)[0]
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpTrans = &sftpTransfer{name: "a", pending: true, id: "t1"}
	area := v5WorkArea(1000, 720)
	d.dispatch(act("sftp-toggle", "", 0)) // 收起
	if sess.sftpOpen {
		t.Fatal("未收起")
	}
	d.dispatch(act("sftp-toggle", "", 0)) // 重开
	if !sess.sftpOpen || sess.sftpTrans == nil {
		t.Fatal("重开丢失传输状态")
	}
	sess.sftpEntries = []sftpEntry{{name: "a.log", size: 1}}
	d.hits.reset()
	d.paintSSH(0, area)
	if len(nightHits(d)["sftp-download"]) == 0 {
		t.Fatal("重开后下载控制缺失")
	}
}

// TestV704G463NarrowMinimums：窄窗终端最小输入空间、主机列表与下载按钮。
func TestV704G463NarrowMinimums(t *testing.T) {
	d := v704SSH()
	defer p17ReleaseWindowGDI(d, d.painter)
	sess := v704Sessions(d, 1)[0]
	sess.status = sshConnected
	sess.sftpOpen = true
	sess.sftpEntries = []sftpEntry{{name: "a.log", size: 1}}
	area := v5WorkArea(800, 600)
	d.hits.reset()
	d.paintSSH(0, area)
	for _, k := range []string{"ssh-term-focus", "sftp-download", "sftp-toggle"} {
		if len(nightHits(d)[k]) != 1 {
			t.Fatalf("窄窗缺 %s", k)
		}
	}
	if len(nightHits(d)["ssh-host"]) < 1 {
		t.Fatal("窄窗缺主机列表")
	}
}
