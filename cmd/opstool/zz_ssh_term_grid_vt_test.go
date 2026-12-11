package main

// zz_ssh_term_grid_vt_test.go · 2D 网格、备用屏幕、滚动区、行列编辑、SGR 彩色与鼠标上报回归。

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func gridWindow(t *testing.T) (*nativeWindow, *sshSession) {
	t.Helper()
	d := sshUXWindow(t)
	d.newSSHSession("h1")
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sshTermGridResize(sess, 20, 6) // 20 列 × 6 行，便于精确断言
	return d, sess
}

// feedVT 通过解析器投递一段带转义序列的输出（走生产路径）。
func feedVT(sess *sshSession, s string) {
	p := sshTermParser{}
	text := p.feedVT(s, func(params string, final byte) {
		sshTermVTDispatch(sess, params, final)
	}, func(ch byte) {
		sshTermESCDispatch(sess, ch)
	})
	if text != "" {
		sshTermFeed(sess, text)
	}
}

func gridRow(sess *sshSession, row int) string { return sess.grid.rowText(row) }

// TestSSHTermGridBasicWrite 网格写入与光标推进。
func TestSSHTermGridBasicWrite(t *testing.T) {
	_, sess := gridWindow(t)
	feedVT(sess, "abc")
	if got := gridRow(sess, 0); got != "abc" {
		t.Fatalf("row0=%q", got)
	}
	if sess.grid.curCol != 3 || sess.grid.curRow != 0 {
		t.Fatalf("光标=(%d,%d) want (0,3)", sess.grid.curRow, sess.grid.curCol)
	}
	// 回车 + 换行
	feedVT(sess, "\r\ndef")
	if got := gridRow(sess, 1); got != "def" {
		t.Fatalf("row1=%q", got)
	}
}

// TestSSHTermAltScreenRestores 备用屏幕进出后主屏内容与光标 100% 还原。
func TestSSHTermAltScreenRestores(t *testing.T) {
	_, sess := gridWindow(t)
	feedVT(sess, "root@host:~# ls\r\nfile1  file2")
	if got := gridRow(sess, 1); got != "file1  file2" {
		t.Fatalf("主屏第 2 行=%q", got)
	}
	mainRow, mainCol := sess.grid.curRow, sess.grid.curCol
	feedVT(sess, "\x1b[3;7H") // 主屏光标移动
	movedRow, movedCol := sess.grid.curRow, sess.grid.curCol

	feedVT(sess, "\x1b[?1049h") // 进入备用屏
	if sess.grid == sess.mainGrid {
		t.Fatal("未切到备用屏")
	}
	if got := gridRow(sess, 0); got != "" {
		t.Fatalf("备用屏应为空，实为 %q", got)
	}
	feedVT(sess, "vim 画面")
	feedVT(sess, "\x1b[?1049l") // 退出
	if sess.grid != sess.mainGrid {
		t.Fatal("未恢复主屏")
	}
	if got := gridRow(sess, 1); got != "file1  file2" {
		t.Fatalf("主屏内容未还原: %q", got)
	}
	if sess.grid.curRow != movedRow || sess.grid.curCol != movedCol {
		t.Fatalf("主屏光标未还原=(%d,%d) want (%d,%d)",
			sess.grid.curRow, sess.grid.curCol, movedRow, movedCol)
	}
	_ = mainRow
	_ = mainCol
	// 备用屏期间不应堆积历史。
	if len(sess.scrollback) != 0 {
		t.Fatalf("备用屏产生了历史 %d 行", len(sess.scrollback))
	}
	// ?47 / ?1047 同样兼容。
	feedVT(sess, "\x1b[?47h")
	if sess.grid == sess.mainGrid {
		t.Fatal("?47h 未进入备用屏")
	}
	feedVT(sess, "\x1b[?47l")
	if sess.grid != sess.mainGrid {
		t.Fatal("?47l 未恢复主屏")
	}
}

// TestSSHTermScrollRegionOnly DECSTBM 只滚动区间，标题栏与状态栏不动。
func TestSSHTermScrollRegionOnly(t *testing.T) {
	_, sess := gridWindow(t)
	feedVT(sess, "\x1b[1;1HTITLE")
	feedVT(sess, "\x1b[2;4r") // 滚动区 2..4
	feedVT(sess, "\x1b[2;1Hbody1")
	feedVT(sess, "\x1b[3;1Hbody2")
	feedVT(sess, "\x1b[4;1Hbody3")
	feedVT(sess, "\x1b[6;1HSTATUS")
	// 在 bottom(4) 换行 → 区间上滚
	feedVT(sess, "\x1b[4;1H\r\n")
	if got := gridRow(sess, 1); got != "body2" {
		t.Fatalf("滚动后第 2 行=%q", got)
	}
	if got := gridRow(sess, 3); got != "" {
		t.Fatalf("滚动后第 4 行应为空，实为 %q", got)
	}
	if got := gridRow(sess, 0); got != "TITLE" {
		t.Fatalf("标题栏被滚走: %q", got)
	}
	if got := gridRow(sess, 5); got != "STATUS" {
		t.Fatalf("状态栏被滚走: %q", got)
	}
	// 顶部 ESC M 反向滚动：区间整体下移
	feedVT(sess, "\x1b[2;1H\x1bM")
	if got := gridRow(sess, 1); got != "" {
		t.Fatalf("反向滚动后第 2 行应为空: %q", got)
	}
	if got := gridRow(sess, 2); got != "body2" {
		t.Fatalf("反向滚动后第 3 行=%q", got)
	}
	if got := gridRow(sess, 0); got != "TITLE" {
		t.Fatalf("反向滚动冲出了滚动区: %q", got)
	}
	// 重置整屏
	feedVT(sess, "\x1b[r")
	if sess.grid.top != 0 || sess.grid.bottom != sess.grid.rows-1 {
		t.Fatalf("滚动区未重置: %d..%d", sess.grid.top, sess.grid.bottom)
	}
}

// TestSSHTermLineAndCharEditing 插入/删除行、插入/删除/擦除字符与宽字符半边覆写。
func TestSSHTermLineAndCharEditing(t *testing.T) {
	_, sess := gridWindow(t)
	feedVT(sess, "\x1b[1;1HAAA\r\nBBB\r\nCCC")
	// 在第 2 行插入 1 行
	feedVT(sess, "\x1b[2;1H\x1b[L")
	if got := gridRow(sess, 1); got != "" {
		t.Fatalf("插入行后第 2 行=%q", got)
	}
	if got := gridRow(sess, 2); got != "BBB" {
		t.Fatalf("插入行后第 3 行=%q", got)
	}
	// 删除插入的那一行
	feedVT(sess, "\x1b[2;1H\x1b[M")
	if got := gridRow(sess, 1); got != "BBB" {
		t.Fatalf("删除行后第 2 行=%q", got)
	}
	// 行内：插入 2 空白 / 删除 2 字符 / 擦除 3 字符
	feedVT(sess, "\x1b[2;1H\x1b[2@")
	if got := gridRow(sess, 1); got != "  BBB" {
		t.Fatalf("插入字符后=%q", got)
	}
	feedVT(sess, "\x1b[2;1H\x1b[2P")
	if got := gridRow(sess, 1); got != "BBB" {
		t.Fatalf("删除字符后=%q", got)
	}
	feedVT(sess, "\x1b[2;1H\x1b[3X")
	if got := gridRow(sess, 1); got != "" {
		t.Fatalf("擦除字符后=%q", got)
	}
	// 宽字符覆写任意一半不留残影
	feedVT(sess, "\x1b[3;1H中文")
	if got := gridRow(sess, 2); got != "中文" {
		t.Fatalf("宽字符写入=%q", got)
	}
	feedVT(sess, "\x1b[3;3Hx") // 覆盖「文」的左半
	got := gridRow(sess, 2)
	if strings.Contains(got, "文") {
		t.Fatalf("覆写宽字符后残留半个字符: %q", got)
	}
	if !strings.HasPrefix(got, "中") {
		t.Fatalf("不应破坏前一个宽字符: %q", got)
	}
}

// TestSSHTermSGRParsing 16/256/TrueColor/反显/下划线/Reset 与 BCE。
func TestSSHTermSGRParsing(t *testing.T) {
	_, sess := gridWindow(t)
	// 16 色红
	feedVT(sess, "\x1b[31mR")
	if c := sess.grid.cells[0][0]; c.fg.kind != termColorIdx16 || c.fg.idx != 1 {
		t.Fatalf("16 色前景=%+v", c.fg)
	}
	// 256 色
	feedVT(sess, "\x1b[38;5;196mX")
	if c := sess.grid.cells[0][1]; c.fg.kind != termColorIdx256 || c.fg.idx != 196 {
		t.Fatalf("256 色前景=%+v", c.fg)
	}
	// TrueColor
	feedVT(sess, "\x1b[38;2;12;180;90mT")
	if c := sess.grid.cells[0][2]; c.fg.kind != termColorRGB || c.fg.r != 12 || c.fg.g != 180 || c.fg.b != 90 {
		t.Fatalf("TrueColor=%+v", c.fg)
	}
	// TrueColor 冒号子参数
	feedVT(sess, "\x1b[38:2:1:2:3mC")
	if c := sess.grid.cells[0][3]; c.fg.kind != termColorRGB || c.fg.r != 1 || c.fg.b != 3 {
		t.Fatalf("冒号 TrueColor=%+v", c.fg)
	}
	// 反显 + 下划线
	feedVT(sess, "\x1b[7;4mV")
	if c := sess.grid.cells[0][4]; c.attr&termAttrReverse == 0 || c.attr&termAttrUnderline == 0 {
		t.Fatalf("属性=%b", c.attr)
	}
	// 背景色 + BCE 擦除继承背景
	feedVT(sess, "\x1b[44m\x1b[2;1H\x1b[K")
	cell := sess.grid.cells[1][0]
	if cell.bg.kind != termColorIdx16 || cell.bg.idx != 4 {
		t.Fatalf("BCE 背景色=%+v", cell.bg)
	}
	// Reset 后恢复默认
	feedVT(sess, "\x1b[0mZ")
	if c := sess.grid.cells[0][5]; c.fg.kind != termColorDefault && c.ch != 'Z' {
		t.Fatalf("Reset 后=%+v", c)
	}
	// 单项关闭
	feedVT(sess, "\x1b[1;4mA\x1b[22;24mB")
	if c := sess.grid.cells[0][6]; c.attr&termAttrBold != 0 || c.attr&termAttrUnderline != 0 {
		t.Fatalf("单项关闭失败: %b", c.attr)
	}
}

// TestSSHTermColoredPaintPixels 双主题下彩色/反显终端帧非单色底。
func TestSSHTermColoredPaintPixels(t *testing.T) {
	for _, dark := range []bool{false, true} {
		d, sess := gridWindow(t)
		d.app.theme = newTheme(dark)
		d.painter.release()
		d.painter = newNativePainter(d.dpi, d.app.theme)
		feedVT(sess, "\x1b[31mRED\x1b[0m \x1b[42mGRN\x1b[0m \x1b[7mREV\x1b[0m")
		feedVT(sess, "\x1b[2;1H\x1b[44;37mSTATUS BAR\x1b[0m")
		surface, pixels, ok := newIconBitmap(0, d.px(900))
		if !ok {
			t.Skip("no DIB")
		}
		area := v5WorkArea(900, 600)
		d.hits.reset()
		d.paintSSH(surface.dc, area)
		w := int(d.px(900))
		colors := map[uint32]bool{}
		for y := 0; y < 500; y++ {
			for x := 0; x < w; x++ {
				if y*w+x >= len(pixels) {
					break
				}
				colors[pixels[y*w+x]] = true
			}
		}
		surface.release()
		if len(colors) < 12 {
			t.Fatalf("dark=%v 彩色帧颜色数=%d（疑似单色底）", dark, len(colors))
		}
	}
}

// TestSSHTermMouseReporting 开启上报后点击/拖/滚轮编码为 SGR，Shift 走本地选区。
func TestSSHTermMouseReporting(t *testing.T) {
	d, sess := gridWindow(t)
	d.app.ssh.termMetrics = sshTermMetrics{textX: 100, textY: 200, charW: 8, lineH: 16, cols: 20, rows: 6}
	var out []byte
	prev := sshTestWriteHook
	sshTestWriteHook = func(data []byte) bool { out = append(out, data...); return true }
	t.Cleanup(func() { sshTestWriteHook = prev })

	feedVT(sess, "\x1b[?1000h\x1b[?1006h")
	if !d.sshTermMouseEnabled() {
		t.Fatal("鼠标上报未开启")
	}
	// 点击 (col=4,row=2) 0-based → 上报 5;3
	if !d.sshTermMouseBegin(100+4*8, 200+2*16, false, 0) {
		t.Fatal("点击未上报")
	}
	if got := string(out); got != "\x1b[<0;5;3M" {
		t.Fatalf("点击上报=%q want %q", got, "\x1b[<0;5;3M")
	}
	out = out[:0]
	if !d.sshTermMouseEnd(100+4*8, 200+2*16, 0) {
		t.Fatal("抬起未上报")
	}
	if got := string(out); got != "\x1b[<0;5;3m" {
		t.Fatalf("抬起上报=%q", got)
	}
	// Shift 强制本地选区：不上报，产生选区
	out = out[:0]
	feedVT(sess, "\x1b[3;1Habcdef") // 第 3 行写入内容供本地选区
	if !d.sshTermMouseBegin(100+0*8, 200+2*16, true, 0) {
		t.Fatal("Shift 按下未走本地选区")
	}
	if len(out) != 0 {
		t.Fatalf("Shift 不应上报: %q", out)
	}
	if !d.app.ssh.termSel.active {
		t.Fatal("Shift 未开始本地选区")
	}
	d.sshTermMouseDragHandler(100+3*8, 200+2*16, true)
	d.sshTermMouseEnd(100+3*8, 200+2*16, 0)
	if got := d.sshTermSelectedText(); got != "abc" {
		t.Fatalf("Shift 本地选区文本=%q want abc", got)
	}
	// 关闭上报后恢复普通本地拖选
	feedVT(sess, "\x1b[?1000l")
	if d.sshTermMouseEnabled() {
		t.Fatal("关闭上报失败")
	}
	out = out[:0]
	d.sshTermMouseBegin(100, 200, false, 0)
	if len(out) != 0 {
		t.Fatalf("关闭后仍在上报: %q", out)
	}
}

// TestSSHTermGridGDINoLeak 10 轮彩色满屏 + 备用屏进出 + 滚区重绘 + 主题切换。
func TestSSHTermGridGDINoLeak(t *testing.T) {
	d, sess := gridWindow(t)
	surface, _, ok := newIconBitmap(0, d.px(900))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	area := v5WorkArea(900, 600)
	round := func(i int) {
		d.app.theme.dark = i%2 == 0
		d.painter.release()
		d.painter = newNativePainter(d.dpi, d.app.theme)
		feedVT(sess, "\x1b[2J\x1b[H")
		for row := 1; row <= 6; row++ {
			for _, color := range []string{"31", "32", "33", "34", "35", "36", "38;5;196", "38;2;12;180;90"} {
				feedVT(sess, "\x1b["+color+"m█\x1b[0m")
			}
		}
		feedVT(sess, "\x1b[2;4r\x1b[4;1H\r\n")
		d.hits.reset()
		d.paintSSH(surface.dc, area)
		feedVT(sess, "\x1b[?1049h")
		d.paintSSH(surface.dc, area)
		feedVT(sess, "\x1b[?1049l")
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
	t.Logf("SSH 网格彩色 10 轮 GDI: before=%d after=%d delta=%d", before, after, after-before)
	if after > before {
		t.Fatalf("GDI 句柄泄漏：delta=%d", after-before)
	}
}

var _ = wapi.RECT{}
