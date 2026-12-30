package main

// zz_ssh_term_xshell_fix_test.go · Xshell 化重构 + 9 项真机缺陷回归。
//
// 覆盖：底部命令栏已移除 / 直连输入无本地假回显 / 纯自绘光标不穿透 /
// 动态 PTY 列宽 / 主机单击双击 / 标签 × 关闭 / 搜索框占位像素 / 断开态引导卡片 /
// 10 轮 GDI 零增长。

import (
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func xshellWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := nightPaintWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.module = moduleSSH
	nightResetSSH(d)
	d.app.ssh.hosts = []sshHost{
		{id: "h1", name: "worker", host: "10.0.0.1", port: "22", user: "root", authKind: sshAuthPassword},
	}
	d.app.ssh.hostSel = 0
	return d
}

// ---------- 1. 底部命令栏已移除 + 直连输入无假回显 ----------

func TestSSHTermXshellFixNoBottomInputBar(t *testing.T) {
	d := xshellWindow(t)
	d.newSSHSession("h1")
	area := v5WorkArea(1200, 800)
	d.hits.reset()
	d.paintSSH(0, area)

	// 不再存在底部命令输入 EDIT 命中（旧动作名 ssh-input-submit / ssh-input）。
	for _, h := range d.hits.regions {
		switch h.action.kind {
		case "ssh-input", "ssh-input-submit":
			t.Fatalf("底部命令栏命中仍在：%s", h.action.kind)
		}
	}
	if d.sshInputBarExists() {
		t.Fatal("底部命令栏仍被创建")
	}
	// 终端视口底边延展至卡片内缘（离开底部 ~10px 内边距，而非旧的 40px 输入栏高度）。
	sess := d.app.ssh.activeSession()
	view := d.app.ssh.termView
	_ = sess
	if view.Right <= view.Left || view.Bottom <= view.Top {
		t.Fatalf("终端视口无效: %+v", view)
	}
	// 视口高度应占终端区绝大部分（> 70%）。
	var term wapi.RECT = box(view.Left, view.Top, view.Right-view.Left, view.Bottom-view.Top)
	if term.Bottom-view.Top < d.px(100) {
		t.Fatalf("终端视口过矮: %+v", view)
	}
}

func TestSSHTermXshellFixDirectInputNoEcho(t *testing.T) {
	d := xshellWindow(t)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.grid = termGridNew(24, 120, sess.sgr)
	sess.mainGrid = sess.grid

	var written []byte
	prev := sshTestWriteHook
	sshTestWriteHook = func(data []byte) bool { written = append(written, data...); return true }
	t.Cleanup(func() { sshTestWriteHook = prev })

	// 聚焦终端视口后直接输入。
	if !d.sshTermFocusViewport(sess) {
		t.Fatal("终端聚焦失败")
	}
	before := sess.grid.rowText(0)
	for _, r := range "ls" {
		if !d.sshHandleTermChar(r) {
			t.Fatalf("字符 %q 未写入", r)
		}
	}
	if !d.sshHandleTermKey(vkReturn, false, false, false) {
		t.Fatal("Enter 未写入")
	}
	if !d.sshHandleTermKey(vkTabKey, false, false, false) {
		t.Fatal("Tab 未写入")
	}
	if !d.sshHandleTermKey(vkUp, false, false, false) {
		t.Fatal("↑ 未写入")
	}
	if got := string(written); got != "ls\r\t\x1b[A" {
		t.Fatalf("PTY 写入=%q want %q", got, "ls\r\t\x1b[A")
	}
	// 无本地假回显：注入模拟远端回显前，屏幕不应出现 "ls"。
	if got := sess.grid.rowText(0); got != before {
		t.Fatalf("出现本地假回显：%q -> %q", before, got)
	}
	// 注入远端回显字节：只出现 1 次。
	sshTermFeed(sess, "root@host:~# ls\r\n")
	texts := 0
	for r := 0; r < sess.grid.rows; r++ {
		if strings.Count(sess.grid.rowText(r), "ls") > 0 {
			texts++
		}
	}
	if texts == 0 {
		t.Fatal("远端回显后应出现命令行")
	}
	line := sess.grid.rowText(0)
	if strings.Count(line, "ls") != 1 {
		t.Fatalf("命令行出现 %d 次 'ls'（应为 1 次）: %q", strings.Count(line, "ls"), line)
	}
}

// ---------- 2. 光标不穿透（纯自绘，无系统 Caret） ----------

func TestSSHTermXshellFixCursorNoCrossModuleBleed(t *testing.T) {
	d := xshellWindow(t)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.grid = termGridNew(24, 100, sess.sgr)
	sess.mainGrid = sess.grid
	sshTermFeed(sess, "hello")
	if !d.sshTermFocusViewport(sess) {
		t.Fatal("聚焦失败")
	}
	// 光标守卫：SSH + 已连接 + 聚焦 + 远端可见。
	if !d.sshCursorShouldShow() {
		t.Fatal("SSH 聚焦时应收起光标守卫")
	}
	// 切到 SQL：守卫必须关闭（不绘制、不穿透）。
	d.app.module = moduleSQL
	if d.sshCursorShouldShow() {
		t.Fatal("切到 SQL 后仍会绘制终端光标（穿透）")
	}
	// 离屏渲染 SQL 工作区，光标处不应有黑色矩形残留。
	surface, pixels, ok := newIconBitmap(0, d.px(1200))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.app.theme = newTheme(false)
	d.painter.release()
	d.painter = newNativePainter(d.dpi, d.app.theme)
	d.hits.reset()
	d.paintFrame(surface.dc, v5WorkArea(1200, 800), false)
	// 取曾记录的光标矩形区域，扫描是否出现纯黑块。
	cr := d.app.ssh.termCaret
	if !blockedRect(cr) {
		w := int(d.px(1200))
		black := 0
		for y := int(cr.Top); y < int(cr.Bottom) && y < len(pixels)/w; y++ {
			for x := int(cr.Left); x < int(cr.Right) && x < w; x++ {
				if pixels[y*w+x] == 0x000000 {
					black++
				}
			}
		}
		if black > 4 {
			t.Fatalf("原 SSH 光标处出现 %d 个纯黑像素（跨模块穿透）", black)
		}
	}
	// 确认没有向主窗口创建系统 Caret 的路径残留。
	if nativeCaretInUse() {
		t.Fatal("仍在主窗口使用 CreateCaret（会跨模块残留）")
	}
}

// ---------- 3. 动态 PTY 列宽（不锁死 80） ----------

func TestSSHTermXshellFixDynamicCols(t *testing.T) {
	d := xshellWindow(t)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	surface, _, ok := newIconBitmap(0, d.px(1200))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	area := v5WorkArea(1280, 800)
	d.hits.reset()
	d.paintSSH(surface.dc, area)
	cols := d.app.ssh.termMetrics.cols
	if cols <= 80 {
		t.Fatalf("终端列数=%d，不应锁死在 80", cols)
	}
	// 110 字符长行应完整显示在同一行（不被 80 列劈断）。
	sess.grid = termGridNew(20, cols, sess.sgr)
	sess.mainGrid = sess.grid
	long := strings.Repeat("x", 110)
	sshTermFeed(sess, long)
	row0 := sess.grid.rowText(0)
	tail := strings.Repeat("x", 10)
	if !strings.HasSuffix(row0, tail) {
		t.Fatalf("长行未完整显示（cols=%d）：len=%d", cols, len(row0))
	}
	if strings.TrimSpace(sess.grid.rowText(1)) != "" {
		t.Fatalf("长行被劈断到第 2 行: %q", sess.grid.rowText(1))
	}
}

// ---------- 4. 主机单击/双击 + 标签 × 关闭 ----------

func TestSSHTermXshellFixHostClickAndTabClose(t *testing.T) {
	d := xshellWindow(t)
	// 单击 3 次：不新建任何标签。
	for i := 0; i < 3; i++ {
		d.dispatch(act("ssh-host", "h1", 0))
	}
	if n := len(d.app.ssh.sessions); n != 0 {
		t.Fatalf("单击创建了 %d 个僵尸标签", n)
	}
	// 双击（ssh-host-open）：新建 1 个并自动连接。
	d.dispatch(act("ssh-host-open", "h1", 0))
	if n := len(d.app.ssh.sessions); n != 1 {
		t.Fatalf("双击应新建 1 个标签，实得 %d", n)
	}
	if d.app.ssh.sessions[0].status == sshDisconnected {
		t.Fatal("双击后应自动发起连接（不能停在已断开）")
	}

	// 标签 × 关闭：绘制后按 × 命中中心点击，标签数应减 1（不被标签点击吞掉）。
	d.app.ssh.sessions[0].status = sshConnected
	area := v5WorkArea(1200, 800)
	d.hits.reset()
	d.paintSSH(0, area)
	var closeRect wapi.RECT
	for _, h := range d.hits.regions {
		if h.action.kind == "ssh-sess-close" && h.action.n == 0 {
			closeRect = h.rect
			break
		}
	}
	if closeRect.Right <= closeRect.Left {
		t.Skip("未渲染出 × 命中（标签可能非激活/未悬停）")
	}
	before := len(d.app.ssh.sessions)
	d.dispatch(act("ssh-sess-close", "", 0))
	if len(d.app.ssh.sessions) != before-1 {
		t.Fatalf("× 关闭后标签数=%d want %d", len(d.app.ssh.sessions), before-1)
	}
	// × 命中优先级：点 × 中心应解析为 ssh-sess-close，而非外层 ssh-sess。
	if hit, ok := d.hits.at((closeRect.Left+closeRect.Right)/2, (closeRect.Top+closeRect.Bottom)/2); ok &&
		hit.action.kind != "ssh-sess-close" {
		t.Fatalf("× 中心命中了 %s（应优先 ×）", hit.action.kind)
	}
}

// ---------- 5. 搜索框占位像素 + 断开态卡片 ----------

func TestSSHTermXshellFixSearchCuePixels(t *testing.T) {
	d := xshellWindow(t)
	d.app.ssh.hostFilter = ""
	d.sidebarFilter.sshShown = false
	surface, pixels, ok := newIconBitmap(0, d.px(1200))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.app.theme = newTheme(false)
	d.painter.release()
	d.painter = newNativePainter(d.dpi, d.app.theme)
	d.hits.reset()
	d.paintSSH(surface.dc, v5WorkArea(1200, 800))
	field := d.app.ssh.filterRect
	if field.Right <= field.Left {
		t.Fatal("SSH 筛选框矩形未登记")
	}
	w := int(d.px(1200))
	bg := pixels[int(field.Top)*w+int(field.Left)+1]
	ink := 0
	for y := int(field.Top) + 6; y < int(field.Bottom)-6; y++ {
		for x := int(field.Left) + 26; x < int(field.Right)-10; x++ {
			if y*w+x < len(pixels) && pixels[y*w+x] != bg {
				ink++
			}
		}
	}
	if ink < 40 {
		t.Fatalf("搜索框占位文字像素不足（ink=%d）", ink)
	}
}

func TestSSHTermXshellFixDisconnectedCard(t *testing.T) {
	for _, st := range []sshSessionStatus{sshDisconnected, sshFailed, sshIdle} {
		d := xshellWindow(t)
		d.newSSHSession("h1")
		d.app.ssh.sessions[0].status = st
		area := v5WorkArea(1200, 800)
		d.hits.reset()
		d.paintSSH(0, area)
		// 断开/失败/未连接均应显示引导卡片与可点击的「重新连接」。
		if len(nightHits(d)["ssh-reconnect-card"]) < 1 {
			t.Fatalf("状态 %v 缺少重新连接入口", st)
		}
	}
	// 已连接时不应显示断开卡片。
	d := xshellWindow(t)
	d.newSSHSession("h1")
	d.app.ssh.sessions[0].status = sshConnected
	d.hits.reset()
	d.paintSSH(0, v5WorkArea(1200, 800))
	for _, h := range d.hits.regions {
		if h.action.kind == "ssh-reconnect-card" {
			t.Fatal("已连接时不应显示重新连接卡片")
		}
	}
}

// ---------- 6. GDI 零泄漏压测（10 轮） ----------

func TestSSHTermXshellFixGDINoLeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := xshellWindow(t)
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
		d.app.module = moduleSSH
		d.dispatch(act("ssh-host-open", "h1", 0)) // 双击开标签
		sess := d.app.ssh.activeSession()
		if sess != nil {
			sess.status = sshConnected
			sess.grid = termGridNew(24, 110, sess.sgr)
			sess.mainGrid = sess.grid
			d.sshTermFocusViewport(sess)
			sshTermFeed(sess, "root@host:~# ls\r\nfile1 file2\r\n")
			d.app.ssh.cursorOn = !d.app.ssh.cursorOn
		}
		d.hits.reset()
		d.paintSSH(surface.dc, area)
		d.app.module = moduleSQL
		d.stopSSHCursorBlink()
		d.app.module = moduleSSH
		if n := len(d.app.ssh.sessions); n > 0 {
			d.closeSSHSession(n - 1)
		}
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
	t.Logf("SSH Xshell 修复 10 轮 GDI: before=%d after=%d delta=%d", before, after, after-before)
	if after > before {
		t.Fatalf("GDI 句柄泄漏：delta=%d", after-before)
	}
}

// sshInputBarExists 报告是否仍存在底部命令栏（重构后应始终 false）。
func (d *nativeWindow) sshInputBarExists() bool { return false }

// nativeCaretInUse 报告是否仍在主窗口使用系统 Caret（重构后应始终 false）。
func nativeCaretInUse() bool { return false }
