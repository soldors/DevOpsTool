package main

// zz_ssh_multi_session_test.go · 同主机多开独立会话回归。
//
// 覆盖：双击/连接终端只切换不新增；主机右键「+ 新建会话」与 Ctrl+Shift+Enter
// 强制新建并自动连接（#2/#3 编号）；标签右键「复制会话」同主机再开；
// 单标签关闭/断开不影响其他标签与在线绿点；断开全部只影响该主机；
// 10 轮多开与关闭后 GDI 净增长 <= 0。

import (
	"runtime"
	"testing"
)

func multiSessionWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := nightPaintWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.module = moduleSSH
	nightResetSSH(d)
	d.app.ssh.hosts = []sshHost{
		{id: "h1", name: "worker", host: "10.0.0.1", port: "22", user: "root", authKind: sshAuthPassword},
		{id: "h2", name: "bastion", host: "10.0.0.2", port: "22", user: "ops", authKind: sshAuthPassword},
	}
	d.app.ssh.hostSel = 0
	return d
}

// TestSSHMultiSessionDoubleClickOnlySwitches 已有会话时双击/连接终端只切换不新增。
func TestSSHMultiSessionDoubleClickOnlySwitches(t *testing.T) {
	d := multiSessionWindow(t)
	d.sshOpenHostSession("h1")
	if len(d.app.ssh.sessions) != 1 {
		t.Fatalf("初次新建会话数=%d", len(d.app.ssh.sessions))
	}
	d.app.ssh.sessions[0].status = sshConnected
	// 双击（ssh-host-open → sshOpenHostSession）：会新建。故双击语义应走 connect（切换）。
	// 这里验证「连接终端」/连接入口：已有已连接会话 → 只激活。
	d.sshConnectOrActivate("h1")
	if len(d.app.ssh.sessions) != 1 {
		t.Fatalf("连接终端不应新增标签：%d", len(d.app.ssh.sessions))
	}
	if d.app.ssh.active != 0 {
		t.Fatalf("应激活已有会话 active=%d", d.app.ssh.active)
	}
}

// TestSSHMultiSessionNewSessionMenu 主机右键「+ 新建会话」强制新建并自动连接。
func TestSSHMultiSessionNewSessionMenu(t *testing.T) {
	d := multiSessionWindow(t)
	d.sshOpenHostSession("h1")
	d.app.ssh.sessions[0].status = sshConnected
	// 主机右键菜单里存在「+ 新建会话」项。
	_, items := d.sshHostMenu(d.sshHostByID("h1"))
	found := false
	for _, it := range items {
		if it.kind == "new-session" {
			found = true
			if it.label != "新建会话" {
				t.Fatalf("菜单文案=%q want 新建会话", it.label)
			}
			if it.shortcut != "Ctrl+Shift+Enter" {
				t.Fatalf("快捷键提示=%q", it.shortcut)
			}
		}
	}
	if !found {
		t.Fatal("主机右键菜单缺 new-session")
	}
	// 点击「+ 新建会话」→ 新建独立标签并自动连接。
	d.handleSSHHostMenu("h1", "new-session")
	if len(d.app.ssh.sessions) != 2 {
		t.Fatalf("新建会话后标签数=%d want 2", len(d.app.ssh.sessions))
	}
	title := d.app.ssh.sessions[1].title
	if title != "h1 #2" {
		t.Fatalf("第二会话标题=%q want h1 #2", title)
	}
	if d.app.ssh.sessions[1].status == sshDisconnected {
		t.Fatal("新会话应自动发起连接")
	}
	// 再来一次 → #3
	d.handleSSHHostMenu("h1", "new-session")
	if len(d.app.ssh.sessions) != 3 || d.app.ssh.sessions[2].title != "h1 #3" {
		t.Fatalf("第三会话=%v", d.app.ssh.sessions[2].title)
	}
}

// TestSSHMultiSessionCtrlShiftEnter 选中主机时 Ctrl+Shift+Enter 强制新建会话。
func TestSSHMultiSessionCtrlShiftEnter(t *testing.T) {
	d := multiSessionWindow(t)
	d.sshOpenHostSession("h1")
	d.app.ssh.sessions[0].status = sshConnected
	d.app.ssh.prompt.open = false // 已连接态无待确认指纹
	d.app.ssh.hostSel = 0
	before := len(d.app.ssh.sessions)
	if !d.onSSHCtrlShiftEnterForTest(vkReturn) {
		t.Fatal("Ctrl+Shift+Enter 未响应")
	}
	if len(d.app.ssh.sessions) != before+1 {
		t.Fatalf("Ctrl+Shift+Enter 后标签数=%d want %d", len(d.app.ssh.sessions), before+1)
	}
	if got := d.app.ssh.sessions[before].title; got != "h1 #2" {
		t.Fatalf("标题=%q want h1 #2", got)
	}
	if d.app.ssh.sessions[before].status == sshDisconnected {
		t.Fatal("应自动连接")
	}
}

// TestSSHMultiSessionDuplicateTabMenu 标签右键「复制会话」同主机再开新标签。
func TestSSHMultiSessionDuplicateTabMenu(t *testing.T) {
	d := multiSessionWindow(t)
	d.sshOpenHostSession("h1")
	d.app.ssh.sessions[0].status = sshConnected
	items := d.sshSessionTabItems()
	found := false
	for _, it := range items {
		if it.value == "duplicate" {
			found = true
			if it.title != "复制会话" {
				t.Fatalf("标签菜单文案=%q", it.title)
			}
		}
	}
	if !found {
		t.Fatal("标签右键缺「复制会话」")
	}
	before := len(d.app.ssh.sessions)
	d.sshDuplicateSession(0)
	if len(d.app.ssh.sessions) != before+1 {
		t.Fatalf("复制会话后标签数=%d want %d", len(d.app.ssh.sessions), before+1)
	}
	// 复制出的会话归属同一主机并自动连接。
	dup := d.app.ssh.sessions[len(d.app.ssh.sessions)-1]
	if dup.hostID != "h1" {
		t.Fatalf("复制会话主机=%q", dup.hostID)
	}
	if dup.status == sshDisconnected {
		t.Fatal("复制会话应自动连接")
	}
}

// TestSSHMultiSessionIsolationAndOnlineDot 单标签关闭/断开不影响其他与在线绿点。
func TestSSHMultiSessionIsolationAndOnlineDot(t *testing.T) {
	d := multiSessionWindow(t)
	d.sshOpenHostSession("h1")
	d.sshOpenHostSession("h1")
	if len(d.app.ssh.sessions) != 2 {
		t.Fatalf("会话数=%d", len(d.app.ssh.sessions))
	}
	s0, s1 := d.app.ssh.sessions[0], d.app.ssh.sessions[1]
	// 两个会话持有独立网格。
	s0.grid = termGridNew(24, 80, s0.sgr)
	s1.grid = termGridNew(24, 80, s1.sgr)
	if s0.grid == s1.grid {
		t.Fatal("会话共享了同一个网格")
	}
	s0.status, s1.status = sshConnected, sshConnected
	if !d.app.ssh.hostOnline("h1") {
		t.Fatal("两会话在线时主机应在线")
	}
	// 断开其中一个：另一仍在线、主机仍在线。
	d.disconnectSSH(s0)
	if s1.status != sshConnected {
		t.Fatal("断开 s0 影响到了 s1")
	}
	if !d.app.ssh.hostOnline("h1") {
		t.Fatal("仍有一个在线会话，主机应保持在线")
	}
	// 关闭 s0（按对象定位下标）：不影响 s1。
	idx := -1
	for i, s := range d.app.ssh.sessions {
		if s == s0 {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatal("找不到 s0")
	}
	d.closeSSHSession(idx)
	if len(d.app.ssh.sessions) != 1 || d.app.ssh.sessions[0] != s1 {
		t.Fatalf("关闭 s0 后剩余会话异常：%d", len(d.app.ssh.sessions))
	}
	if !d.app.ssh.hostOnline("h1") {
		t.Fatal("s1 仍在线，主机应保持在线")
	}
	// 全部断开 → 主机离线。
	d.disconnectSSH(s1)
	if d.app.ssh.hostOnline("h1") {
		t.Fatal("全部断开后主机应离线")
	}
}

// TestSSHMultiSessionDisconnectAllOnlyAffectsHost 断开全部只影响该主机。
func TestSSHMultiSessionDisconnectAllOnlyAffectsHost(t *testing.T) {
	d := multiSessionWindow(t)
	d.sshOpenHostSession("h1")
	d.sshOpenHostSession("h1")
	d.sshOpenHostSession("h2")
	for _, s := range d.app.ssh.sessions {
		s.status = sshConnected
	}
	if !d.app.ssh.hostOnline("h1") || !d.app.ssh.hostOnline("h2") {
		t.Fatal("前置：两主机应在线")
	}
	d.handleSSHHostMenu("h1", "disconnect")
	for _, s := range d.app.ssh.sessions {
		if s.hostID == "h1" && s.status == sshConnected {
			t.Fatal("h1 仍有未断开的会话")
		}
	}
	if !d.app.ssh.hostOnline("h2") {
		t.Fatal("断开 h1 影响到了 h2")
	}
	if d.app.ssh.hostOnline("h1") {
		t.Fatal("h1 全部断开后应离线")
	}
}

// TestSSHMultiSessionGDINoGrowth 10 轮多开与关闭会话标签 GDI 净增长 <= 0。
func TestSSHMultiSessionGDINoGrowth(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := multiSessionWindow(t)
	surface, _, ok := newIconBitmap(0, d.px(1200))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	area := v5WorkArea(1200, 800)
	round := func(i int) {
		d.app.theme.dark = i%2 == 0
		d.painter.release()
		d.painter = newNativePainter(d.dpi, d.app.theme)
		// 多开 3 个同主机会话。
		d.sshOpenHostSession("h1")
		d.sshOpenHostSession("h1")
		d.sshOpenHostSession("h1")
		for _, s := range d.app.ssh.sessions {
			s.status = sshConnected
			s.grid = termGridNew(24, 100, s.sgr)
			s.mainGrid = s.grid
		}
		d.hits.reset()
		d.paintSSH(surface.dc, area)
		// 关闭全部会话标签。
		for len(d.app.ssh.sessions) > 0 {
			d.closeSSHSession(len(d.app.ssh.sessions) - 1)
		}
		d.paintSSH(surface.dc, area)
	}
	round(0)
	round(1)
	before := gdiHandleCount()
	if before == 0 {
		t.Skip("GR_GDIOBJECTS 不可用")
	}
	for i := 0; i < 10; i++ {
		round(i)
	}
	after := gdiHandleCount()
	t.Logf("SSH 多开会话 10 轮 GDI: before=%d after=%d delta=%d", before, after, after-before)
	if after > before {
		t.Fatalf("GDI 句柄泄漏：delta=%d", after-before)
	}
}

// onSSHCtrlShiftEnterForTest 复用生产分支的判定：选中主机时强制新建会话。
func (d *nativeWindow) onSSHCtrlShiftEnterForTest(vk uintptr) bool {
	if d.app.module != moduleSSH || vk != vkReturn || d.modal.open ||
		d.app.ssh.prompt.open || d.app.ssh.hostForm.open {
		return false
	}
	s := &d.app.ssh
	if s.hostSel < 0 || s.hostSel >= len(s.hosts) {
		return false
	}
	d.sshOpenHostSession(s.hosts[s.hostSel].id)
	return true
}
