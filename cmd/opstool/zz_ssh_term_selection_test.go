package main

// zz_ssh_term_selection_test.go · 终端 VT 光标寻址/清屏/宽字符与鼠标选区复制回归。

import (
	"testing"
)

func sshSelWindow(t *testing.T) (*nativeWindow, *sshSession) {
	t.Helper()
	d := sshUXWindow(t)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	return d, sess
}

// TestSSHTermWideCharColumns 中文占 2 列：光标按显示列推进，按列切片不切坏字符。
func TestSSHTermWideCharColumns(t *testing.T) {
	if w := sshTermRuneWidth('中'); w != 2 {
		t.Fatalf("中文列宽=%d want 2", w)
	}
	if w := sshTermRuneWidth('a'); w != 1 {
		t.Fatalf("ASCII 列宽=%d want 1", w)
	}
	if w := sshTermTextWidth("a中b"); w != 4 {
		t.Fatalf("混合宽度=%d want 4", w)
	}
	// 软换行按显示列：4 列容量下「中中中」应折成 2+1。
	segs := sshTermSoftWrap("中中中", 4)
	if len(segs) != 2 || segs[0] != "中中" || segs[1] != "中" {
		t.Fatalf("宽字符软换行=%v", segs)
	}
}

// TestSSHTermCursorAddressing ESC[row;colH 定位与绝对行列。
func TestSSHTermCursorAddressing(t *testing.T) {
	_, sess := sshSelWindow(t)
	sshTermApplyCSIEx(sess, "3;5", 'H')
	if sess.curRow != 2 || sess.curCol != 4 {
		t.Fatalf("光标定位=(%d,%d) want (2,4)", sess.curRow, sess.curCol)
	}
	sshTermFeed(sess, "X")
	if got := sshTermRowText(sess, 2); got != "    X" {
		t.Fatalf("定位写入=%q", got)
	}
	sshTermApplyCSIEx(sess, "10", 'G') // 绝对列（1-based）
	if sess.curCol != 9 {
		t.Fatalf("绝对列=%d want 9", sess.curCol)
	}
	sshTermApplyCSIEx(sess, "2", 'd') // 绝对行
	if sess.curRow != 1 {
		t.Fatalf("绝对行=%d want 1", sess.curRow)
	}
	sshTermApplyCSIEx(sess, "2", 'C')
	if sess.curCol != 11 {
		t.Fatalf("右移=%d want 11", sess.curCol)
	}
	sshTermApplyCSIEx(sess, "5", 'D')
	if sess.curCol != 6 {
		t.Fatalf("左移=%d want 6", sess.curCol)
	}
}

// TestSSHTermClearScreen ESC[2J 清空并回到原点。
func TestSSHTermClearScreen(t *testing.T) {
	_, sess := sshSelWindow(t)
	sshTermFeed(sess, "line1\r\nline2\r\nline3")
	if len(sess.lines) < 3 {
		t.Fatalf("前置行数=%d", len(sess.lines))
	}
	sshTermApplyCSIEx(sess, "2", 'J')
	// 网格语义：清屏后仍是 rows 行空网格（文本投影全为空）。
	for r := 0; r < sess.grid.rows; r++ {
		if got := sess.grid.rowText(r); got != "" {
			t.Fatalf("清屏后第 %d 行残留 %q", r+1, got)
		}
	}
	if sess.curRow != 0 || sess.curCol != 0 {
		t.Fatalf("清屏后光标=(%d,%d)", sess.curRow, sess.curCol)
	}
	// 清屏后仍可继续写。
	sshTermFeed(sess, "fresh")
	if got := sshTermRowText(sess, 0); got != "fresh" {
		t.Fatalf("清屏后写入=%q", got)
	}
}

// TestSSHTermEraseInLine ESC[K 三种模式。
func TestSSHTermEraseInLine(t *testing.T) {
	_, sess := sshSelWindow(t)
	sshTermFeed(sess, "abcdef")
	sess.curCol = 3
	sshTermApplyCSIEx(sess, "", 'K') // 光标到行尾
	if got := sshTermRowText(sess, 0); got != "abc" {
		t.Fatalf("EL0=%q", got)
	}
	sshTermFeed(sess, "def")
	sess.curCol = 3
	sshTermApplyCSIEx(sess, "1", 'K') // 行首到光标
	if got := sshTermRowText(sess, 0); got != "    ef" {
		t.Fatalf("EL1=%q", got)
	}
	sshTermApplyCSIEx(sess, "2", 'K') // 整行
	if got := sshTermRowText(sess, 0); got != "" {
		t.Fatalf("EL2=%q", got)
	}
}

// TestSSHTermSelectionText 选区文本按行列正确截取（含跨行与宽字符）。
func TestSSHTermSelectionText(t *testing.T) {
	_, sess := sshSelWindow(t)
	sshTermFeed(sess, "root@host:~# ls\r\nfile1 file2\r\n中文ab")
	sel := sshTermSelection{
		active: true,
		anchor: sshTermSelPos{row: 0, col: 13}, // 跳过提示符后的空格
		caret:  sshTermSelPos{row: 1, col: 5},
	}
	got := sshTermSelText(sess, sel)
	want := "ls\nfile1"
	if got != want {
		t.Fatalf("选区文本=%q want %q", got, want)
	}
	// 宽字符：从第 1 列到第 3 列取「文a」。
	sel2 := sshTermSelection{active: true,
		anchor: sshTermSelPos{row: 2, col: 2},
		caret:  sshTermSelPos{row: 2, col: 5}}
	if got := sshTermSelText(sess, sel2); got != "文a" {
		t.Fatalf("宽字符选区=%q want 文a", got)
	}
	// 反向拖动等价。
	sel3 := sshTermSelection{active: true,
		anchor: sel.caret, caret: sel.anchor}
	if got := sshTermSelText(sess, sel3); got != want {
		t.Fatalf("反向选区=%q", got)
	}
}

// TestSSHTermMouseSelectionAndCopy 鼠标按下/拖动/抬起 + Ctrl+C 复制。
func TestSSHTermMouseSelectionAndCopy(t *testing.T) {
	d, sess := sshSelWindow(t)
	sshTermFeed(sess, "hello world")
	// 模拟绘制写入的几何：charW=8, lineH=16, 视口从 (100,200) 开始。
	d.app.ssh.termMetrics = sshTermMetrics{
		textX: 100, textY: 200, charW: 8, lineH: 16, cols: 80, rows: 10,
	}
	if !d.sshTermSelBegin(100+0*8, 200+2) { // 第 4 列
		t.Fatal("按下未开始选区")
	}
	if !d.app.ssh.selDragging || !d.app.ssh.termSel.active {
		t.Fatal("选区状态未建立")
	}
	if !d.sshTermSelDrag(100+5*8, 200+2) { // 拖到第 9 列
		t.Fatal("拖动失败")
	}
	d.sshTermSelEnd()
	if got := d.sshTermSelectedText(); got != "hello" {
		t.Fatalf("选区文本=%q want hello", got)
	}
	// Ctrl+C：有选区时复制且不发 SIGINT。
	var copied string
	prevClip := clipboardWriter
	clipboardWriter = func(_ uintptr, text string) bool { copied = text; return true }
	t.Cleanup(func() { clipboardWriter = prevClip })
	var written int
	prevHook := sshTestWriteHook
	sshTestWriteHook = func(data []byte) bool { written += len(data); return true }
	t.Cleanup(func() { sshTestWriteHook = prevHook })

	if !d.sshHandleTermKey('C', true, false, false) {
		t.Fatal("Ctrl+C 未处理")
	}
	if copied != "hello" {
		t.Fatalf("复制内容=%q", copied)
	}
	if written != 0 {
		t.Fatalf("有选区时不应发送 SIGINT（写入 %d 字节）", written)
	}
	// 清选区后 Ctrl+C 应发送 \x03。
	written = 0
	d.sshTermClearSelection()
	if !d.sshHandleTermKey('C', true, false, false) {
		t.Fatal("Ctrl+C 未处理")
	}
	if written != 1 {
		t.Fatalf("无选区时应发 SIGINT，实写 %d 字节", written)
	}
}

// TestSSHTermSelectionPaintingNoLeak 带选区绘制多轮不泄漏 GDI。
func TestSSHTermSelectionPaintingNoLeak(t *testing.T) {
	d, sess := sshSelWindow(t)
	surface, _, ok := newIconBitmap(0, d.px(1000))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	area := v5WorkArea(1000, 700)
	sshTermFeed(sess, "root@host:~# ls -la\r\ntotal 8\r\ndrwxr-xr-x  2 root root 4096 Jan 1 00:00 .")
	d.app.ssh.termSel = sshTermSelection{active: true,
		anchor: sshTermSelPos{row: 0, col: 0}, caret: sshTermSelPos{row: 2, col: 10}}
	for i := 0; i < 5; i++ {
		d.hits.reset()
		d.paintSSH(surface.dc, area)
	}
	if got := d.sshTermSelectedText(); got == "" {
		t.Fatal("选区文本为空")
	}
}

// sshSubmitLineForTest 兼容旧用例：把当前 sess.input 作为一行写入 PTY（无本地假回显）。
func (d *nativeWindow) sshSubmitLineForTest() {
	sess := d.app.ssh.activeSession()
	if sess == nil || sess.status != sshConnected {
		return
	}
	line := trimSpace(sess.input)
	if line == "" {
		return
	}
	sess.input = ""
	d.sshWriteTermBytes([]byte(line + "\r"))
	d.invalidate()
}
