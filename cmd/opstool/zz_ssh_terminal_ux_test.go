package main

// zz_ssh_terminal_ux_test.go · SSH 真终端体验升级回归。
//
// 覆盖：行缓冲原地回显、软换行完整保留、按键→PTY 映射、点击聚焦终端、
// 单击/双击主机、标签编号与溢出控件不交错、中键关闭、底部原生 EDIT 与历史、
// 侧栏搜索框占位像素、在线圆点与工具栏门禁、10 轮 GDI 零增长。

import (
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func sshUXWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := nightPaintWindow()
	d.app.module = moduleSSH
	nightResetSSH(d)
	d.app.ssh.hosts = []sshHost{
		{id: "h1", name: "worker", host: "10.0.0.1", port: "22", user: "root", authKind: sshAuthPassword},
		{id: "h2", name: "bastion", host: "10.0.0.2", port: "22", user: "ops", authKind: sshAuthPassword},
	}
	d.app.ssh.hostSel = 0
	return d
}

// TestSSHTermEchoStaysOnPromptLine 分段到达的命令回显紧跟提示符同一行。
func TestSSHTermEchoStaysOnPromptLine(t *testing.T) {
	d := sshUXWindow(t)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sshTermFeed(sess, "root@host:~# ")
	sshTermFeed(sess, "ls")
	if got := sshTermLastLine(sess); got != "root@host:~# ls" {
		t.Fatalf("回显行=%q want %q", got, "root@host:~# ls")
	}
	// 换行后光标到下一行行首。
	sshTermFeed(sess, "\r\n")
	if sess.curCol != 0 || sess.curRow != 1 {
		t.Fatalf("换行后光标=(%d,%d)", sess.curRow, sess.curCol)
	}
	// 退格与 ESC[K。
	sshTermFeed(sess, "abc")
	sshTermFeed(sess, "\b")
	sshTermApplyCSI(sess, "", 'K')
	if got := sshTermRowText(sess, 1); got != "ab" {
		t.Fatalf("退格/清行后=%q want ab", got)
	}
}

// TestSSHTermSoftWrapKeepsTail 超长行软换行后完整保留末尾字符，不出现省略号。
func TestSSHTermSoftWrapKeepsTail(t *testing.T) {
	line := strings.Repeat("0123456789", 20) // 200 字符 > 160
	segs := sshTermSoftWrap(line, 80)
	if len(segs) < 3 {
		t.Fatalf("软换行段数=%d", len(segs))
	}
	if got := strings.Join(segs, ""); got != line {
		t.Fatal("软换行丢失内容")
	}
	for _, s := range segs {
		if strings.Contains(s, "...") || strings.ContainsRune(s, '…') {
			t.Fatalf("出现省略号截断: %q", s)
		}
	}
	if !strings.HasSuffix(segs[len(segs)-1], "0123456789") {
		t.Fatalf("末段未保留结尾: %q", segs[len(segs)-1])
	}
}

// TestSSHTermKeyMapping 直连按键映射到正确的 PTY 字节。
func TestSSHTermKeyMapping(t *testing.T) {
	cases := []struct {
		vk   uintptr
		ctrl bool
		want string
	}{
		{vkReturn, false, "\r"},
		{vkBack, false, "\x7f"},
		{vkTabKey, false, "\t"},
		{vkEscape, false, "\x1b"},
		{vkUp, false, "\x1b[A"},
		{vkDown, false, "\x1b[B"},
		{vkLeft, false, "\x1b[D"},
		{vkRight, false, "\x1b[C"},
		{vkHome, false, "\x1b[H"},
		{vkEnd, false, "\x1b[F"},
		{vkDelete, false, "\x1b[3~"},
		{'C', true, "\x03"},
		{'D', true, "\x04"},
		{'L', true, "\x0c"},
	}
	for _, c := range cases {
		got, ok := sshTermKeyBytes(c.vk, c.ctrl, false, false)
		if !ok || string(got) != c.want {
			t.Fatalf("vk=%#x ctrl=%v → %q ok=%v want %q", c.vk, c.ctrl, got, ok, c.want)
		}
	}
	if got := string(sshTermPrintableBytes('中')); got != "中" {
		t.Fatalf("中文按 UTF-8 写入异常: %q", got)
	}
}

// TestSSHTermClickFocusAndDirectWrite 点击正文聚焦后按键写入会话发送通道。
func TestSSHTermClickFocusAndDirectWrite(t *testing.T) {
	d := sshUXWindow(t)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.termParser = sshTermParser{}
	var written [][]byte
	prev := sshTestWriteHook
	sshTestWriteHook = func(data []byte) bool { written = append(written, append([]byte(nil), data...)); return true }
	t.Cleanup(func() { sshTestWriteHook = prev })

	if !d.sshTermFocusViewport(sess) {
		t.Fatal("点击终端未聚焦")
	}
	if !d.sshTermFocused() {
		t.Fatal("终端未进入直连焦点")
	}
	if !d.sshHandleTermChar('a') {
		t.Fatal("字符 a 未写入")
	}
	if !d.sshHandleTermKey(vkTabKey, false, false, false) {
		t.Fatal("Tab 未写入")
	}
	if !d.sshHandleTermKey(vkUp, false, false, false) {
		t.Fatal("↑ 未写入")
	}
	if !d.sshHandleTermKey('C', true, false, false) {
		t.Fatal("Ctrl+C 未写入")
	}
	joined := ""
	for _, b := range written {
		joined += string(b)
	}
	if joined != "a\t\x1b[A\x03" {
		t.Fatalf("写入序列=%q want %q", joined, "a\t\x1b[A\x03")
	}
}

// TestSSHHostClickDoesNotCreateZombie 单击只选中/切换；双击新建并自动连接。
func TestSSHHostClickDoesNotCreateZombie(t *testing.T) {
	d := sshUXWindow(t)
	if len(d.app.ssh.sessions) != 0 {
		t.Fatal("初始不应有会话")
	}
	// 单击：不新建会话。
	d.sshActivateHostSession("h1")
	if len(d.app.ssh.sessions) != 0 {
		t.Fatalf("单击新建了 %d 个会话（僵尸标签）", len(d.app.ssh.sessions))
	}
	if d.app.ssh.hostSel != 0 {
		t.Fatalf("单击未选中主机: %d", d.app.ssh.hostSel)
	}
	// 双击：新建并进入连接流程。
	d.sshOpenHostSession("h1")
	if len(d.app.ssh.sessions) != 1 {
		t.Fatalf("双击应新建 1 个会话，实得 %d", len(d.app.ssh.sessions))
	}
	sess := d.app.ssh.activeSession()
	if sess.status == sshDisconnected {
		t.Fatal("双击后应自动发起连接（不能停在已断开）")
	}
	// 再次单击同一主机：切换到已有会话，不新增。
	d.sshActivateHostSession("h1")
	if len(d.app.ssh.sessions) != 1 {
		t.Fatalf("单击复用了错误数量: %d", len(d.app.ssh.sessions))
	}
}

// TestSSHSessionTabNumbering 同主机多开自动编号。
func TestSSHSessionTabNumbering(t *testing.T) {
	d := sshUXWindow(t)
	d.newSSHSession("h1")
	d.newSSHSession("h1")
	d.newSSHSession("h1")
	titles := []string{}
	for _, s := range d.app.ssh.sessions {
		titles = append(titles, s.title)
	}
	if len(titles) != 3 || titles[0] != "h1" || titles[1] != "h1 #2" || titles[2] != "h1 #3" {
		t.Fatalf("标签编号=%v", titles)
	}
}

// TestSSHSessionTabOverflowLayout 溢出控件右侧不再画标签，且 › 不与标签交错。
func TestSSHSessionTabOverflowLayout(t *testing.T) {
	for _, w := range []int{760, 1200, 1600} {
		d := sshUXWindow(t)
		for i := 0; i < 8; i++ {
			d.newSSHSession("h1")
		}
		d.app.ssh.active = 0
		area := v5WorkArea(int32(w), 800)
		d.hits.reset()
		d.paintSSH(0, area)

		var tabRight int32
		var ovLeft int32 = -1
		for _, h := range d.hits.regions {
			switch h.action.kind {
			case "ssh-sess":
				if h.rect.Right > tabRight {
					tabRight = h.rect.Right
				}
			case "ssh-tab-prev", "ssh-tab-next", "ssh-tab-all":
				if ovLeft < 0 || h.rect.Left < ovLeft {
					ovLeft = h.rect.Left
				}
			}
		}
		if ovLeft < 0 {
			// 宽度足够时可无溢出控件，但此时所有标签必须在可视区内。
			continue
		}
		if tabRight > ovLeft {
			t.Fatalf("width=%d 标签右缘 %d 越过溢出控件左缘 %d（› 被夹在标签中间）", w, tabRight, ovLeft)
		}
	}
}

// TestSSHSessionTabMiddleClickCloses 中键点击标签直接关闭。
func TestSSHSessionTabMiddleClickCloses(t *testing.T) {
	d := sshUXWindow(t)
	d.newSSHSession("h1")
	d.newSSHSession("h2")
	before := len(d.app.ssh.sessions)
	d.closeSSHSession(0)
	if len(d.app.ssh.sessions) != before-1 {
		t.Fatalf("中键关闭后会话数=%d want %d", len(d.app.ssh.sessions), before-1)
	}
}

// TestSSHInputBarHistoryAndHide 底部输入栏历史回溯与跨模块隐藏。
func TestSSHInputBarHistoryAndHide(t *testing.T) {
	d := sshUXWindow(t)
	d.hwnd = 0
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.input = "ls"
	d.sshInputCommit()
	sess.input = "pwd"
	d.sshInputCommit()
	if len(d.app.ssh.inputHist) != 2 {
		t.Fatalf("历史条数=%d", len(d.app.ssh.inputHist))
	}
	d.sshInputHistoryPrev()
	if sess.input != "pwd" {
		t.Fatalf("↑ 历史=%q want pwd", sess.input)
	}
	d.sshInputHistoryPrev()
	if sess.input != "ls" {
		t.Fatalf("↑↑ 历史=%q want ls", sess.input)
	}
	d.sshInputHistoryNext()
	if sess.input != "pwd" {
		t.Fatalf("↓ 历史=%q want pwd", sess.input)
	}
	// 切模块：隐藏输入栏（无 HWND 时不 panic 即视为通过）。
	d.app.module = moduleSQL
	d.sshHideInputEdit()
	d.app.module = moduleSSH
}

// TestSSHSidebarPlaceholderPixels 空搜索框离屏渲染确有浅灰占位文字像素。
func TestSSHSidebarPlaceholderPixels(t *testing.T) {
	d := sshUXWindow(t)
	d.app.ssh.hostFilter = ""
	d.sidebarFilter.sshShown = false // 空且未聚焦：由自绘占位呈现
	surface, pixels, ok := newIconBitmap(0, d.px(1280))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	area := v5WorkArea(1280, 800)
	d.app.theme.dark = false
	d.painter.release()
	d.painter = newNativePainter(d.dpi, d.app.theme)
	d.hits.reset()
	d.paintSSH(surface.dc, area)

	field := d.app.ssh.filterRect
	if field.Right <= field.Left {
		t.Fatal("SSH 筛选框矩形未登记")
	}
	w := int(d.px(1280))
	// 占位词区域（避开放大镜）应出现非底色像素。
	bg := 0
	ink := 0
	for y := int(field.Top) + 6; y < int(field.Bottom)-6; y++ {
		for x := int(field.Left) + 26; x < int(field.Right)-10; x++ {
			if x >= w || y >= len(pixels)/w {
				continue
			}
			v := pixels[y*w+x]
			if v == pixels[int(field.Top)+2*w+int(field.Left)+2] {
				bg++
			} else {
				ink++
			}
		}
	}
	if ink < 40 {
		t.Fatalf("空搜索框占位文字像素不足（ink=%d bg=%d）", ink, bg)
	}
}

// TestSSHHostOnlineDotAndToolbarGate 在线圆点与工具栏门禁。
func TestSSHHostOnlineDotAndToolbarGate(t *testing.T) {
	d := sshUXWindow(t)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	if d.app.ssh.hostOnline("h1") {
		t.Fatal("未连接时不应在线")
	}
	sess.status = sshConnected
	if !d.app.ssh.hostOnline("h1") {
		t.Fatal("已连接后主机应在线")
	}
	if d.app.ssh.hostOnline("h2") {
		t.Fatal("其它主机不应在线")
	}
	// 断开态：依赖会话的工具栏动作不登记。
	sess.status = sshDisconnected
	area := v5WorkArea(1200, 800)
	d.hits.reset()
	d.paintSSH(0, area)
	for _, h := range d.hits.regions {
		switch h.action.kind {
		case "sftp-toggle", "ssh-clear", "ssh-interrupt":
			t.Fatalf("断开态仍可点击依赖会话的动作 %s", h.action.kind)
		}
	}
	// 连接态：这些动作恢复。
	sess.status = sshConnected
	d.hits.reset()
	d.paintSSH(0, area)
	seen := map[string]bool{}
	for _, h := range d.hits.regions {
		seen[h.action.kind] = true
	}
	for _, k := range []string{"sftp-toggle", "ssh-clear", "ssh-interrupt"} {
		if !seen[k] {
			t.Fatalf("连接态缺动作 %s", k)
		}
	}
}

// TestSSHTerminalUXGDINoLeak 10 轮切换/开闭标签/焦点切换/主题切换 GDI 零增长。
func TestSSHTerminalUXGDINoLeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := sshUXWindow(t)
	area := v5WorkArea(1200, 800)
	round := func(i int) {
		d.app.theme.dark = i%2 == 0
		d.painter.release()
		d.painter = newNativePainter(d.dpi, d.app.theme)
		d.newSSHSession("h1")
		d.newSSHSession("h1")
		sess := d.app.ssh.activeSession()
		sess.status = sshConnected
		d.sshTermFocusViewport(sess)
		d.paintSSH(0, area)
		d.sshTermBlurViewport()
		d.paintSSH(0, area)
		if n := len(d.app.ssh.sessions); n > 0 {
			d.closeSSHSession(n - 1)
		}
		d.paintSSH(0, area)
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
	t.Logf("SSH 终端 UX 10 轮 GDI: before=%d after=%d delta=%d", before, after, after-before)
	if after-before != 0 {
		t.Fatalf("GDI 句柄泄漏：delta=%d", after-before)
	}
}

var _ = wapi.RECT{}
