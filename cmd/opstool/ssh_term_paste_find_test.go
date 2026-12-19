package main

import (
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

// ---------- P0-3 Bracketed Paste 与多行粘贴确认 ----------

func TestTermBracketedPasteStateAndPayload(t *testing.T) {
	d := xshellWindow(t)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sshTermFeedVT(sess, "\x1b[?2004h")
	if !sess.bracketedPaste {
		t.Fatal("?2004h 未记录 bracketedPaste=true")
	}
	sshTermFeedVT(sess, "\x1b[?2004l")
	if sess.bracketedPaste {
		t.Fatal("?2004l 未记录 bracketedPaste=false")
	}
	// 换行规范化 + 剥离内部 Bracketed Paste 标记，防止逃逸注入。
	got := string(sshTermPastePayload("a\r\nb\x1b[201~c\nd", true))
	want := "\x1b[200~a\rbc\rd\x1b[201~"
	if got != want {
		t.Fatalf("payload=%q want %q", got, want)
	}
	if raw := string(sshTermPastePayload("x\r\ny", false)); raw != "x\ry" {
		t.Fatalf("非 bracketed payload=%q", raw)
	}
	if !sshTermPasteHasLineBreak("a\nb") || sshTermPasteHasLineBreak("abc") {
		t.Fatal("多行判定错误")
	}
	if n := sshTermPasteLineCount("a\nb\r\nc"); n != 3 {
		t.Fatalf("行数=%d", n)
	}
	msg, lines := sshTermPastePreview("echo one\r\necho two\r\necho three\r\necho four")
	if lines != 4 || !strings.Contains(msg, "4 行") || !strings.Contains(msg, "echo one") ||
		!strings.Contains(msg, "echo two") || strings.Contains(msg, "echo four") {
		t.Fatalf("预览不合规: lines=%d msg=%q", lines, msg)
	}
}

func TestTermPasteSingleLineDirectAndClipboardEntry(t *testing.T) {
	d := xshellWindow(t)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.bracketedPaste = true
	if !d.sshTermFocusViewport(sess) {
		t.Fatal("终端聚焦失败")
	}
	var writes []string
	prevHook := sshTestWriteHook
	sshTestWriteHook = func(b []byte) bool { writes = append(writes, string(b)); return true }
	t.Cleanup(func() { sshTestWriteHook = prevHook })
	prevClip := clipboardTextReader
	clip := "echo hi"
	clipboardTextReader = func(uintptr) string { return clip }
	t.Cleanup(func() { clipboardTextReader = prevClip })

	if !d.sshTermPasteText("ls -la") {
		t.Fatal("单行粘贴返回失败")
	}
	if d.confirm.open {
		t.Fatal("单行粘贴不应弹确认框")
	}
	if len(writes) != 1 || writes[0] != "\x1b[200~ls -la\x1b[201~" {
		t.Fatalf("单行粘贴写入=%q", writes)
	}
	// Ctrl+Shift+V 与右键无选区共用同一管线。
	if !d.sshHandleTermKey('V', true, true, false) {
		t.Fatal("Ctrl+Shift+V 未消费")
	}
	if len(writes) != 2 || writes[1] != "\x1b[200~echo hi\x1b[201~" {
		t.Fatalf("Ctrl+Shift+V 写入=%q", writes)
	}
	if !d.sshTermRightClick(0, 0) {
		t.Fatal("右键粘贴未生效")
	}
	if len(writes) != 3 || writes[2] != "\x1b[200~echo hi\x1b[201~" {
		t.Fatalf("右键粘贴写入=%q", writes)
	}
}

func TestTermPasteMultilineConfirmCancelStaleAndAccept(t *testing.T) {
	d := sshP0HostWindow(t)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.bracketedPaste = true
	if !d.sshTermFocusViewport(sess) {
		t.Fatal("终端聚焦失败")
	}
	var writes []string
	prevHook := sshTestWriteHook
	sshTestWriteHook = func(b []byte) bool { writes = append(writes, string(b)); return true }
	t.Cleanup(func() { sshTestWriteHook = prevHook })

	text := "rm -rf /tmp\r\nreboot"
	if !d.sshTermPasteText(text) {
		t.Fatal("多行粘贴未进入确认流程")
	}
	if !d.confirm.open || d.confirm.title != "确认粘贴多行文本" || d.confirm.okLabel != "粘贴并发送" {
		t.Fatalf("确认框状态不符: %+v", d.confirm)
	}
	if !strings.Contains(d.confirm.message, "将粘贴 2 行") || !strings.Contains(d.confirm.message, "rm -rf /tmp") {
		t.Fatalf("确认框正文=%q", d.confirm.message)
	}
	if len(writes) != 0 {
		t.Fatalf("确认前不得发送: %q", writes)
	}
	// Esc 取消：不发送任何字节，焦点回到终端视口。
	wapi.SendMessageW(d.confirm.hwnd, 0x0100, vkEscape, 0)
	if d.confirm.open {
		t.Fatal("Esc 未关闭确认框")
	}
	if len(writes) != 0 {
		t.Fatalf("Esc 取消后仍发送: %q", writes)
	}
	if d.app.ssh.termFocus != sess.id || !d.sshTermFocused() {
		t.Fatalf("取消后焦点未回终端: focus=%d", d.app.ssh.termFocus)
	}
	// 过期代次：确认回调校验 uiID + gen，代次变化后丢弃。
	d.sshTermPasteText(text)
	if !d.confirm.open {
		t.Fatal("第二次多行粘贴未弹确认框")
	}
	sess.gen++
	d.confirmAccepted()
	if len(writes) != 0 {
		t.Fatalf("代次变化后仍发送过期粘贴: %q", writes)
	}
	sess.gen--
	// 正常确认：Bracketed Paste 包裹后发送并还原焦点。
	d.sshTermPasteText(text)
	if !d.confirm.open {
		t.Fatal("第三次多行粘贴未弹确认框")
	}
	d.confirmAccepted()
	if len(writes) != 1 || writes[0] != "\x1b[200~rm -rf /tmp\rreboot\x1b[201~" {
		t.Fatalf("确认后写入=%q", writes)
	}
	if d.app.ssh.termFocus != sess.id {
		t.Fatalf("确认后焦点未回终端: %d", d.app.ssh.termFocus)
	}
}

// ---------- P0-4 终端内容查找 ----------

func TestTermFindEngineWideCharsAndScrollbackGrid(t *testing.T) {
	// 宽字符列坐标：A 占列 0；中文占列 1..4（两端各 2 列）；B 在列 5。
	sess := &sshSession{cols: 20, rows: 3}
	sshTermGridInit(sess)
	sshTermFeedVT(sess, "A中文B")
	ms := sshTermFindMatches(sess, "中文")
	if len(ms) != 1 || ms[0].AbsRow != 0 || ms[0].StartCol != 1 || ms[0].EndCol != 5 {
		t.Fatalf("宽字符匹配=%+v", ms)
	}
	// 不区分大小写。
	sess2 := &sshSession{cols: 20, rows: 3}
	sshTermGridInit(sess2)
	sshTermFeedVT(sess2, "AbC dEf")
	if ms := sshTermFindMatches(sess2, "abc"); len(ms) != 1 || ms[0].StartCol != 0 || ms[0].EndCol != 3 {
		t.Fatalf("大小写不敏感匹配=%+v", ms)
	}
	if ms := sshTermFindMatches(sess2, "DEF"); len(ms) != 1 || ms[0].StartCol != 4 || ms[0].EndCol != 7 {
		t.Fatalf("DEF 匹配=%+v", ms)
	}
	// 跨 scrollback + grid。
	sess3 := &sshSession{cols: 24, rows: 4}
	sshTermGridInit(sess3)
	sshTermFeedVT(sess3, "roll one needle\r\nline2\r\nline3\r\nline4\r\nline5\r\nline6\r\nline7 needle\r\n")
	if len(sess3.scrollback) == 0 {
		t.Fatal("未生成 scrollback")
	}
	ms = sshTermFindMatches(sess3, "needle")
	if len(ms) != 2 {
		t.Fatalf("跨区匹配数=%d want 2: %+v (sb=%d)", len(ms), ms, len(sess3.scrollback))
	}
	hist, grid := 0, 0
	for _, m := range ms {
		if m.AbsRow < len(sess3.scrollback) {
			hist++
		} else {
			grid++
		}
	}
	if hist == 0 || grid == 0 {
		t.Fatalf("匹配未覆盖历史与网格: hist=%d grid=%d ms=%+v sb=%d", hist, grid, ms, len(sess3.scrollback))
	}
	// 备用屏：仅检索当前 altGrid。
	sess4 := &sshSession{cols: 24, rows: 4}
	sshTermGridInit(sess4)
	sshTermFeedVT(sess4, "mainneedle")
	sshTermFeedVT(sess4, "\x1b[?1049h")
	if sess4.altGrid == nil {
		t.Fatal("未进入备用屏")
	}
	sshTermFeedVT(sess4, "altneedle")
	if ms := sshTermFindMatches(sess4, "mainneedle"); len(ms) != 0 {
		t.Fatalf("备用屏不应命中主屏历史: %+v", ms)
	}
	if ms := sshTermFindMatches(sess4, "altneedle"); len(ms) != 1 {
		t.Fatalf("备用屏应命中 altGrid: %+v", ms)
	}
	sshTermFeedVT(sess4, "\x1b[?1049l")
	if ms := sshTermFindMatches(sess4, "mainneedle"); len(ms) != 1 {
		t.Fatalf("退出备用屏应恢复主屏匹配: %+v", ms)
	}
}

func TestTermFindNavigationWrapScrollAndHighlightStyle(t *testing.T) {
	d := xshellWindow(t)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.cols, sess.rows = 30, 5
	sshTermGridInit(sess)
	var sb strings.Builder
	sb.WriteString("hit first\r\n")
	for i := 0; i < 9; i++ {
		sb.WriteString("filler\r\n")
	}
	sb.WriteString("hit last\r\n")
	sshTermFeedVT(sess, sb.String())
	d.app.ssh.termMetrics = sshTermMetrics{rows: 5, cols: 30}
	f := &d.app.ssh.find
	f.open = true
	f.query = "hit"
	d.sshTermFindRefresh(sess)
	if len(f.matches) != 2 {
		t.Fatalf("命中数=%d want 2: %+v", len(f.matches), f.matches)
	}
	d.sshTermFindScrollToCurrent(sess)
	if got := d.sshTermFindStatus(); got != "1 / 2" {
		t.Fatalf("状态=%q", got)
	}
	visible := func(absRow int) bool {
		rows, start := sshTermViewRows(sess, 5)
		_ = rows
		return absRow >= start && absRow < start+5
	}
	if !visible(f.matches[0].AbsRow) {
		t.Fatalf("首个命中未滚入视口: match=%+v scrollBack=%d sb=%d", f.matches[0], sess.scrollBack, len(sess.scrollback))
	}
	// 下一个：切到最后一处并自动滚动；再下一个循环回第一个。
	prevScroll := sess.scrollBack
	d.sshTermFindMove(1)
	if f.current != 1 || !visible(f.matches[1].AbsRow) {
		t.Fatalf("下一个跳转异常: current=%d match=%+v scroll=%d prev=%d", f.current, f.matches[1], sess.scrollBack, prevScroll)
	}
	if got := d.sshTermFindStatus(); got != "2 / 2" {
		t.Fatalf("状态=%q", got)
	}
	d.sshTermFindMove(1)
	if f.current != 0 || !visible(f.matches[0].AbsRow) {
		t.Fatalf("循环回到首个失败: current=%d", f.current)
	}
	d.sshTermFindMove(-1)
	if f.current != 1 {
		t.Fatalf("上一个失败: current=%d", f.current)
	}
	// 命中高亮样式：普通=AccentSoft/Text；当前=Accent/PrimaryText。
	tok := newThemeAccent(false, AccentIndigo).color
	wp := d.ws()
	cell := termBlankCell(termDefaultColor(), termDefaultColor(), 0)
	st := termStyleOf(cell, sess, nil, 0, 2, wp, tok, termRenderModeFor(sshTermThemeFor("follow", false), wp.Surface, true), []termFindHit{{start: 1, end: 4}})
	if st.bg != tok.AccentSoft || st.fg != tok.Text {
		t.Fatalf("普通命中样式 bg=%#x fg=%#x", st.bg, st.fg)
	}
	cur := termStyleOf(cell, sess, nil, 0, 2, wp, tok, termRenderModeFor(sshTermThemeFor("follow", false), wp.Surface, true), []termFindHit{{start: 1, end: 4, current: true}})
	if cur.bg != tok.Accent || cur.fg != tok.PrimaryText {
		t.Fatalf("当前命中样式 bg=%#x fg=%#x", cur.bg, cur.fg)
	}
	if got := sshTermHistorySubstring("A中文B", 1, 5); got != "中文" {
		t.Fatalf("历史行宽字符截取=%q", got)
	}
}

func TestTermFindOverlayLifecycleAndCleanup(t *testing.T) {
	d := sshP0HostWindow(t)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.cols, sess.rows = 30, 5
	sshTermGridInit(sess)
	sshTermFeedVT(sess, "line one\r\nline two\r\nline three\r\n")
	d.layout.workArea = v5WorkArea(1280, 800)
	d.app.ssh.termMetrics = sshTermMetrics{rows: 5, cols: 30}
	if !d.sshTermFocusViewport(sess) {
		t.Fatal("终端聚焦失败")
	}
	oldCtrl, oldShiftKey := ctrlDownOverride, shiftDownOverride
	yes := true
	ctrlDownOverride, shiftDownOverride = &yes, &yes
	opened := d.onKeyDown('F')
	ctrlDownOverride, shiftDownOverride = oldCtrl, oldShiftKey
	if !opened {
		t.Fatal("Ctrl+Shift+F 未打开查找条")
	}
	f := &d.app.ssh.find
	hwnd := f.hwnd
	if hwnd == 0 || !wapi.IsWindowVisible(hwnd) || blockedRect(f.rect) {
		t.Fatalf("查找输入框/矩形未就绪: hwnd=%v rect=%+v", hwnd, f.rect)
	}
	if d.app.ssh.termMetrics.rows != 5 || sess.grid.rows != 5 {
		t.Fatalf("查找条不应改变终端行数: metrics=%+v grid=%d", d.app.ssh.termMetrics, sess.grid.rows)
	}
	d.sshTermFindSetQuery("line")
	if len(f.matches) != 3 || f.current != 0 || d.sshTermFindStatus() != "1 / 3" {
		t.Fatalf("查找结果=%d current=%d status=%q", len(f.matches), f.current, d.sshTermFindStatus())
	}
	// 输入框内 Enter 下一个；Shift+Enter 上一个。
	wapi.SendMessageW(hwnd, 0x0100, vkReturn, 0)
	if f.current != 1 {
		t.Fatalf("Enter 未跳到下一个: %d", f.current)
	}
	oldShift := shiftDownOverride
	v := true
	shiftDownOverride = &v
	wapi.SendMessageW(hwnd, 0x0100, vkReturn, 0)
	shiftDownOverride = oldShift
	if f.current != 0 {
		t.Fatalf("Shift+Enter 未回到上一个: %d", f.current)
	}
	// 查找条按钮命中在主窗绘制后注册。
	d.hits.reset()
	d.paintSSH(0, d.layout.workArea)
	for _, kind := range []string{"ssh-find-prev", "ssh-find-next", "ssh-find-close"} {
		found := false
		for _, h := range d.hits.regions {
			if h.action.kind == kind {
				found = true
			}
		}
		if !found {
			t.Fatalf("查找条缺少命中 %s", kind)
		}
	}
	// Esc 关闭：销毁输入框并还原终端焦点。
	wapi.SendMessageW(hwnd, 0x0100, vkEscape, 0)
	if f.open || f.hwnd != 0 || wapi.IsWindow(hwnd) {
		t.Fatalf("Esc 未关闭/销毁查找框: open=%v hwnd=%v alive=%v", f.open, f.hwnd, wapi.IsWindow(hwnd))
	}
	if d.app.ssh.termFocus != sess.id {
		t.Fatalf("关闭后焦点未回终端: %d", d.app.ssh.termFocus)
	}
	// 再次打开（已打开时再次触发应全选）：输入框重建。
	if !d.sshTermFindOpen() {
		t.Fatal("重新打开失败")
	}
	hwnd = f.hwnd
	if hwnd == 0 || !wapi.IsWindowVisible(hwnd) {
		t.Fatal("输入框未重建")
	}
	// 打开模态弹窗：输入子窗隐藏销毁，不残留。
	d.modal.open = true
	d.syncSidebarFilterEdits()
	d.modal.open = false
	if f.hwnd != 0 || wapi.IsWindow(hwnd) {
		t.Fatal("打开弹窗后查找输入框残留")
	}
	// 切换模块：状态关闭 + 输入框销毁，绝不干扰 SQL 查找状态。
	_ = d.sshTermFindOpen()
	hwnd = f.hwnd
	d.find.open = false
	d.app.module = moduleSQL
	d.syncSidebarFilterEdits()
	if f.open || f.hwnd != 0 || wapi.IsWindow(hwnd) {
		t.Fatalf("切模块后查找状态/子窗残留: open=%v hwnd=%v alive=%v", f.open, f.hwnd, wapi.IsWindow(hwnd))
	}
	if d.find.open {
		t.Fatal("SSH 查找不应修改 SQL 查找状态")
	}
	_ = time.Now
}

func TestTermPasteSwitch(t *testing.T) {
	d := sshP0HostWindow(t)
	d.newSSHSession("h1")
	a := d.app.ssh.activeSession()
	a.status = sshConnected
	d.newSSHSession("h1")
	b := d.app.ssh.activeSession()
	b.status = sshConnected
	if a == b {
		t.Fatal("fixture needs two sessions")
	}
	old := sshTestWriteHook
	defer func() { sshTestWriteHook = old }()
	var sent int
	sshTestWriteHook = func([]byte) bool { sent = d.app.ssh.activeSession().id; return true }
	d.sshTermFocusViewport(b)
	d.sshTermPasteText("echo first\necho second")
	if !d.confirm.open {
		t.Fatal("no confirm")
	}
	for i, s := range d.app.ssh.sessions {
		if s == a {
			d.app.ssh.active = i
		}
	}
	d.confirmAccepted()
	if sent == a.id {
		t.Fatalf("original session=%d, wrote to changed session=%d", b.id, sent)
	}
}
func TestTermPreview(t *testing.T) {
	s, _ := sshTermPastePreview("TOKEN=demo_only_123\necho ok")
	if strings.Contains(s, "demo_only_123") {
		t.Error("token visible in preview")
	}
}

func TestTermFindSoftWrap(t *testing.T) {
	s := &sshSession{cols: 5, rows: 2}
	sshTermGridInit(s)
	sshTermFeedVT(s, "abcd中文X\r\nnext")
	f := sshTermFindState{open: true, matches: sshTermFindMatches(s, "D中文")}
	if len(f.matches) != 1 || len(s.scrollback) != 1 {
		t.Fatalf("soft wrap %+v %v", f.matches, s.scrollback)
	}
	for i, want := range []termFindHit{{3, 4, true}, {0, 4, true}} {
		if got := f.rowHits(i); len(got) != 1 || got[0] != want {
			t.Fatalf("row %d: %v", i, got)
		}
	}
	if len(sshTermFindMatches(s, "Xnext")) != 0 {
		t.Fatal("hard break matched")
	}
}
