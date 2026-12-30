package main

// ssh_term_color_windows_test.go · 终端文本色彩总开关、词级局部高亮、主题 ANSI
// 调色板接线与亮底灰阶回归。

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/twgh/xcgui/wapi"
)

// termTestContext 构造与 paintTermGridArea 相同的调色板，返回主题、令牌与调色板。
func termTestContext(d *nativeWindow, name string, appDark bool) (termTheme, colorToken, wsPalette) {
	theme := sshTermThemeFor(name, appDark)
	tok := sshTermPalette(d.painter.col(), theme)
	wp := d.ws()
	wp.Bg, wp.Surface = tok.WorkspaceSurface, tok.WorkspaceSurface
	wp.Text, wp.Text2, wp.Text3 = tok.Text, tok.Text, tok.Text3
	wp.Accent, wp.AccentSoft, wp.AccentText = tok.Accent, tok.AccentSoft, tok.AccentText
	wp.Dark = terminalIsDark(wp.Surface)
	return theme, tok, wp
}

func termSpanSummary(spans []termHighlightSpan) string {
	parts := make([]string, len(spans))
	for i, s := range spans {
		parts[i] = fmt.Sprintf("[%d,%d)@col[%d,%d)=#%06x", s.from, s.to, s.col, s.endCol, s.fg)
	}
	return strings.Join(parts, " ")
}

// TestTermColorOffMonochrome：关闭终端文本色彩后，16 色 / 256 色 / TrueColor 的
// 前景与背景一律解析为默认前景色与画布底色；反显对默认色互换，属性与选区、
// 查找命中语义不变。
func TestTermColorOffMonochrome(t *testing.T) {
	d := xshellWindow(t)
	theme, tok, wp := termTestContext(d, "dracula", false)
	color := termRenderModeFor(theme, wp.Surface, true)
	mono := termRenderModeFor(theme, wp.Surface, false)
	colored := []termCell{
		{ch: 'R', width: 1, fg: termIdx16(1)},
		{ch: 'x', width: 1, fg: termIdx256(1)},
		{ch: 'X', width: 1, fg: termIdx256(196), bg: termIdx256(17)},
		{ch: 'T', width: 1, fg: termRGB(12, 180, 90), bg: termRGB(250, 240, 10)},
		{ch: 'b', width: 1, fg: termIdx16(5), attr: termAttrBold | termAttrUnderline},
		{ch: 's', width: 1, bg: termIdx16(4), attr: termAttrStrike | termAttrHidden},
	}
	tinted := 0
	for i, cell := range colored {
		on := termStyleOf(cell, nil, nil, 0, i, wp, tok, color, nil)
		off := termStyleOf(cell, nil, nil, 0, i, wp, tok, mono, nil)
		if on.fg != tok.Text || on.bg != wp.Surface {
			tinted++
		}
		if off.fg != tok.Text || off.bg != wp.Surface {
			t.Fatalf("cell %d 关闭色彩后 fg=%#x bg=%#x，want Text=%#x Surface=%#x", i, off.fg, off.bg, tok.Text, wp.Surface)
		}
		if off.bold != on.bold || off.underline != on.underline || off.strike != on.strike || off.hidden != on.hidden {
			t.Fatalf("cell %d 属性语义被改变: on=%+v off=%+v", i, on, off)
		}
	}
	if tinted != len(colored) {
		t.Fatalf("开启色彩时带色单元格 %d/%d，测试前提不成立", tinted, len(colored))
	}
	// 暗淡：仍在（默认）前景与背景之间混合，与开启色彩时的默认色单元格一致。
	dim := termCell{ch: 'd', width: 1, attr: termAttrDim}
	onDim := termStyleOf(dim, nil, nil, 0, 0, wp, tok, color, nil)
	offDim := termStyleOf(dim, nil, nil, 0, 0, wp, tok, mono, nil)
	if !offDim.dim || offDim.fg != onDim.fg || offDim.fg != blendColor(tok.Text, wp.Surface, 0.45) {
		t.Fatalf("暗淡属性不符: on=%#x off=%#x", onDim.fg, offDim.fg)
	}
	// 反显：关闭色彩后对默认前景/背景互换；开启色彩时使用单元格颜色。
	rev := termCell{ch: 'V', width: 1, fg: termIdx16(2), bg: termIdx256(230), attr: termAttrReverse}
	if off := termStyleOf(rev, nil, nil, 0, 0, wp, tok, mono, nil); off.fg != wp.Surface || off.bg != tok.Text {
		t.Fatalf("关闭色彩后反显 fg=%#x bg=%#x", off.fg, off.bg)
	}
	if on := termStyleOf(rev, nil, nil, 0, 0, wp, tok, color, nil); on.fg == wp.Surface && on.bg == tok.Text {
		t.Fatal("开启色彩时反显未使用单元格颜色")
	}
	// 选区与查找命中：两种模式下完全一致。
	plain := termCell{ch: 'P', width: 1}
	sel := &sshTermSelection{active: true, anchor: sshTermSelPos{row: 0, col: 0}, caret: sshTermSelPos{row: 0, col: 4}}
	for _, m := range []termRenderMode{mono, color} {
		if st := termStyleOf(plain, nil, sel, 0, 2, wp, tok, m, nil); !st.selected || st.fg != tok.Text || st.bg != tok.AccentSoft {
			t.Fatalf("color=%v 选区样式 %+v", m.color, st)
		}
		if st := termStyleOf(plain, nil, sel, 0, 2, wp, tok, m, []termFindHit{{start: 1, end: 4, current: true}}); !st.selected || st.bg != tok.AccentSoft {
			t.Fatalf("color=%v 选区应优先于查找命中: %+v", m.color, st)
		}
		if st := termStyleOf(plain, nil, nil, 0, 2, wp, tok, m, []termFindHit{{start: 1, end: 4}}); st.fg != tok.Text || st.bg != tok.AccentSoft {
			t.Fatalf("color=%v 普通命中样式 %+v", m.color, st)
		}
		if st := termStyleOf(plain, nil, nil, 0, 2, wp, tok, m, []termFindHit{{start: 1, end: 4, current: true}}); st.fg != tok.PrimaryText || st.bg != tok.Accent {
			t.Fatalf("color=%v 当前命中样式 %+v", m.color, st)
		}
	}
}

// TestTermHighlightSpansPrecise：词级切分只给命中的关键词 / IPv4 本身着色，
// 时间戳与普通词保持默认；独立词边界杜绝 TOKEN / BOOK 误命中 OK；严格 IPv4。
func TestTermHighlightSpansPrecise(t *testing.T) {
	theme := sshTermThemeFor("dracula", true)
	red, green, cyan, yellow := theme.ANSI[1], theme.ANSI[2], theme.ANSI[6], theme.ANSI[3]
	cases := []struct {
		text  string
		want  string
		label string
	}{
		{"2026-12-20 ERROR connect 10.0.0.1 failed",
			fmt.Sprintf("[11,16)@col[11,16)=#%06x [25,33)@col[25,33)=#%06x [34,40)@col[34,40)=#%06x", red, cyan, red),
			"仅 ERROR / IPv4 / failed 着色，时间戳与 connect 保持默认"},
		{"TOKEN BOOK LOOKUP v1.2.3.4.5", "", "TOKEN/BOOK/LOOKUP 与 v1.2.3.4.5 零误命中"},
		{"OKAY OKs aOK oKx _OK OK_", "", "非独立词不命中"},
		{"[FATAL] error. (panic) CRITICAL:EXCEPTION,FAILED;DENIED",
			fmt.Sprintf("[1,6)@col[1,6)=#%06x [8,13)@col[8,13)=#%06x [16,21)@col[16,21)=#%06x [23,31)@col[23,31)=#%06x [32,41)@col[32,41)=#%06x [42,48)@col[42,48)=#%06x [49,55)@col[49,55)=#%06x",
				red, red, red, red, red, red, red),
			"标点包裹的错误类关键词"},
		{"WARN WARNING TIMEOUT RETRY WARNINGS",
			fmt.Sprintf("[0,4)@col[0,4)=#%06x [5,12)@col[5,12)=#%06x [13,20)@col[13,20)=#%06x [21,26)@col[21,26)=#%06x", yellow, yellow, yellow, yellow),
			"警告类关键词，WARNINGS 不命中"},
		{"OK SUCCESS CONNECTED PASSED ACTIVE RUNNING",
			fmt.Sprintf("[0,2)@col[0,2)=#%06x [3,10)@col[3,10)=#%06x [11,20)@col[11,20)=#%06x [21,27)@col[21,27)=#%06x [28,34)@col[28,34)=#%06x [35,42)@col[35,42)=#%06x",
				green, green, green, green, green, green),
			"成功/状态类关键词"},
		{"10.0.0.1:8080 a=192.168.0.1,8.8.8.8)", fmt.Sprintf("[0,13)@col[0,13)=#%06x [16,27)@col[16,27)=#%06x [28,35)@col[28,35)=#%06x", cyan, cyan, cyan),
			"IPv4 含可选端口，前后为分隔符"},
		{"1.2.3.4.5 v1.2.3.4 256.1.1.1 1.2.3.4a 999.999.999.999 10.0.0.01.", "", "非法或紧邻字母/点的数字串不算 IPv4"},
		{"12:34:56 2026-12-20 3.14 0.0.0.0", fmt.Sprintf("[25,32)@col[25,32)=#%06x", cyan), "时间与小数不算地址"},
	}
	for _, tc := range cases {
		got := termSpanSummary(termHighlightSpans([]rune(tc.text), theme))
		if got != tc.want {
			t.Fatalf("%s\n text=%q\n got =%s\n want=%s", tc.label, tc.text, got, tc.want)
		}
	}
	// 中文宽字符：子段列偏移按显示列宽累计（每个汉字 2 列）。
	wide := "连接 192.168.1.10 SUCCESS 完成"
	got := termSpanSummary(termHighlightSpans([]rune(wide), theme))
	want := fmt.Sprintf("[3,15)@col[5,17)=#%06x [16,23)@col[18,25)=#%06x", cyan, green)
	if got != want {
		t.Fatalf("宽字符行列偏移\n got =%s\n want=%s", got, want)
	}
}

// TestTermPromptSpans：未配色的传统 Shell 提示符按段着色——root 身份用柔和红，
// 普通用户用绿，路径用蓝；命令正文保持默认；非提示符形态不命中。
func TestTermPromptSpans(t *testing.T) {
	theme := sshTermThemeFor("tokyo-night", true)
	softRed, green, blue := theme.ANSI[9], theme.ANSI[2], theme.ANSI[4]
	for _, tc := range []struct {
		text string
		want string
	}{
		{"root@debian:~# ls", fmt.Sprintf("[0,11)@col[0,11)=#%06x [12,13)@col[12,13)=#%06x", softRed, blue)},
		{"root@debian:~# ls -l /etc", fmt.Sprintf("[0,11)@col[0,11)=#%06x [12,13)@col[12,13)=#%06x", softRed, blue)},
		{"root@DESKTOP-7EB5T0D:~#", fmt.Sprintf("[0,20)@col[0,20)=#%06x [21,22)@col[21,22)=#%06x", softRed, blue)},
		{"ops@web01:/var/log$ tail -f a.log", fmt.Sprintf("[0,9)@col[0,9)=#%06x [10,18)@col[10,18)=#%06x", green, blue)},
	} {
		var buf [4]termHighlightSpan
		spans, end := termAppendPromptSpans([]rune(tc.text), theme, buf[:0])
		if end != strings.LastIndexAny(tc.text, "#$")+1 {
			t.Fatalf("%q 提示符结束下标=%d", tc.text, end)
		}
		if got := termSpanSummary(spans); got != tc.want {
			t.Fatalf("%q\n got =%s\n want=%s", tc.text, got, tc.want)
		}
	}
	for _, text := range []string{
		"ls root@debian:~#", "user@example.com:8000/path", "root@debian:~#no-space",
		"root@debian ~# ", "@host:~# ", "root@:~# ", "root@host:# ", "root@host:~ ",
	} {
		if end := termPromptEnd([]rune(text)); end >= 0 {
			t.Fatalf("%q 不应识别为提示符（end=%d）", text, end)
		}
	}
	// 提示符后的命令正文仍参与关键词 / IPv4 局部着色，且下标不偏移。
	var buf [8]termHighlightSpan
	prompt := []rune("ops@web01:/var/log$ ssh 10.0.0.5 failed")
	want := fmt.Sprintf("[0,9)@col[0,9)=#%06x [10,18)@col[10,18)=#%06x [24,32)@col[24,32)=#%06x [33,39)@col[33,39)=#%06x",
		green, blue, theme.ANSI[6], theme.ANSI[1])
	if got := termSpanSummary(termRunSpans(prompt, theme, true, buf[:0])); got != want {
		t.Fatalf("提示符 + 命令正文\n got =%s\n want=%s", got, want)
	}
	// 非行首（折行续行等）不识别提示符，正文照常补色。
	want = fmt.Sprintf("[24,32)@col[24,32)=#%06x [33,39)@col[33,39)=#%06x", theme.ANSI[6], theme.ANSI[1])
	if got := termSpanSummary(termRunSpans(prompt, theme, false, buf[:0])); got != want {
		t.Fatalf("非行首\n got =%s\n want=%s", got, want)
	}
	// 含宽字符的提示符：路径段与正文子段按显示列偏移（汉字占 2 列）。
	wide := []rune("root@主机:/数据/日志# ls 10.0.0.1 ERROR")
	want = fmt.Sprintf("[0,7)@col[0,9)=#%06x [8,14)@col[10,20)=#%06x [19,27)@col[25,33)=#%06x [28,33)@col[34,39)=#%06x",
		softRed, blue, theme.ANSI[6], theme.ANSI[1])
	if got := termSpanSummary(termRunSpans(wide, theme, true, buf[:0])); got != want {
		t.Fatalf("宽字符提示符\n got =%s\n want=%s", got, want)
	}
}

// TestTermUTF16：终端文本的 UTF-16 编码与标准库一致（含 BMP 外的代理对与 NUL
// 结尾）；缓冲足够时不分配，容量不足时自动扩容且结果不变。
func TestTermUTF16(t *testing.T) {
	for _, s := range []string{"", "ERROR 10.0.0.1", "连接完成", "emoji 😀 与汉字 𝟘𝟙", "a\tb"} {
		runes := []rune(s)
		want := append(utf16.Encode(runes), 0)
		buf := make([]uint16, 0, 2*len(runes)+1)
		if got := termUTF16(runes, buf[:0]); !slices.Equal(got, want) {
			t.Fatalf("%q 编码=% x，want % x", s, got, want)
		}
		if got := termUTF16(runes, nil); !slices.Equal(got, want) {
			t.Fatalf("%q 扩容编码=% x，want % x", s, got, want)
		}
	}
	runes := []rune("2026-12-20 ERROR 连接 😀 完成")
	buf := make([]uint16, 0, 2*len(runes)+1)
	var sink []uint16
	allocs := testing.AllocsPerRun(200, func() {
		sink = termUTF16(runes, buf[:0])
	})
	if allocs != 0 || len(sink) == 0 {
		t.Fatalf("termUTF16 分配 %.1f 次/调用（len=%d）", allocs, len(sink))
	}
}

// TestTermHighlightSpansNoAlloc：切分器位于逐帧绘制热路径——容量足够时不分配。
func TestTermHighlightSpansNoAlloc(t *testing.T) {
	theme := sshTermThemeFor("one-dark", true)
	runes := []rune("2026-12-20 ERROR connect 10.0.0.1:443 failed for ops@web01 WARN retry OK")
	var buf [16]termHighlightSpan
	var sink []termHighlightSpan
	allocs := testing.AllocsPerRun(200, func() {
		sink = termAppendHighlightSpans(runes, theme, buf[:0])
	})
	if allocs != 0 {
		t.Fatalf("termAppendHighlightSpans 分配 %.1f 次/调用", allocs)
	}
	if len(sink) != 6 {
		t.Fatalf("spans=%d: %s", len(sink), termSpanSummary(sink))
	}
	long := []rune(strings.Repeat("ERROR 10.0.0.1 OK ", 20))
	if spans := termHighlightSpans(long, theme); len(spans) != 60 {
		t.Fatalf("超出栈缓冲后仍应完整切分: %d", len(spans))
	}
}

// TestTermThemePaletteWiring：预设主题切换时 ANSI 16 色真实切换（16 色与 256 色
// 中的 0–15 都取当前主题调色板）；follow 暗色返回暗底调色板。
func TestTermThemePaletteWiring(t *testing.T) {
	d := xshellWindow(t)
	for _, name := range []string{"dracula", "tokyo-night", "one-dark", "solarized-dark", "light-classic", "follow"} {
		theme, tok, wp := termTestContext(d, name, name != "light-classic" && name != "follow")
		m := termRenderModeFor(theme, wp.Surface, true)
		for idx := 0; idx < 16; idx++ {
			if got := termResolveColor(termIdx16(idx), m, tok); got != theme.ANSI[idx] {
				t.Fatalf("%s ANSI[%d]=%#x，解析得到 %#x", name, idx, theme.ANSI[idx], got)
			}
			if got := termResolveColor(termIdx256(idx), m, tok); got != theme.ANSI[idx] {
				t.Fatalf("%s 256 色 %d 应取主题 ANSI[%d]: %#x", name, idx, idx, got)
			}
		}
		// 256 色立方体与 TrueColor 不受 16 色表影响，且与默认前景色不同。
		if termResolveColor(termIdx256(196), m, tok) == theme.ANSI[1] || termResolveColor(termIdx256(196), m, tok) == tok.Text {
			t.Fatalf("%s 256 色 196 解析异常", name)
		}
		if termResolveColor(termRGB(250, 240, 10), m, tok) == tok.Text {
			t.Fatalf("%s TrueColor 解析异常", name)
		}
	}
	dark, light := sshTermThemeFor("follow", true), sshTermThemeFor("follow", false)
	if !dark.Dark || light.Dark || dark.Bg == light.Bg || dark.ANSI[1] == light.ANSI[1] ||
		dark.SelBg == light.SelBg || dark.Cursor == light.Cursor || dark.Fg == light.Fg {
		t.Fatalf("follow 暗色仍返回亮底调色板: dark=%+v light=%+v", dark, light)
	}
	// 亮度：暗底表的「白色」是亮色，亮底表的「白色」是深色。
	if lum := termLuminance(dark.ANSI[7]); lum < 0.5 {
		t.Fatalf("follow 暗底 ANSI[7] 亮度 %.2f", lum)
	}
	if lum := termLuminance(light.ANSI[7]); lum > 0.5 {
		t.Fatalf("follow 亮底 ANSI[7] 亮度 %.2f", lum)
	}
}

// termLuminance 返回 sRGB 相对亮度。
func termLuminance(c uint32) float64 {
	channel := func(v float64) float64 {
		v /= 255
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(float64(c>>16&0xff)) + 0.7152*channel(float64(c>>8&0xff)) + 0.0722*channel(float64(c&0xff))
}

// TestTermLightGrayscaleReadable：亮底模式下 256 色灰阶（232–255）被压深，最亮一级
// 在白色画布上的对比度 ≥ 4.5:1；暗底模式保持原有灰阶。
func TestTermLightGrayscaleReadable(t *testing.T) {
	white := uint32(0xFFFFFF)
	for _, name := range []string{"light-classic", "follow"} {
		theme := sshTermThemeFor(name, false)
		m := termRenderModeFor(theme, theme.Bg, true)
		if m.dark {
			t.Fatalf("%s 应为亮底", name)
		}
		prev := -1
		for idx := 232; idx < 256; idx++ {
			c := termANSI256(m, idx)
			lum := termLuminance(c)
			contrast := 1.05 / (lum + 0.05)
			if contrast < 4.5 {
				t.Fatalf("%s 灰阶 %d=%#x 在亮底对比度 %.2f", name, idx, c, contrast)
			}
			v := int(c & 0xff)
			if c>>16&0xff != c&0xff || c>>8&0xff != c&0xff {
				t.Fatalf("%s 灰阶 %d=%#x 不是灰色", name, idx, c)
			}
			if v < prev {
				t.Fatalf("%s 灰阶次序被打乱: %d 在 %d 之后", name, v, prev)
			}
			prev = v
		}
		if last := termANSI256(m, 255); last == white || termLuminance(last) > 0.25 {
			t.Fatalf("%s 灰阶 255=%#x 仍接近纯白", name, last)
		}
	}
	dark := termRenderModeFor(sshTermThemeFor("dracula", true), 0x282A36, true)
	if got := termANSI256(dark, 255); got&0xff != 0xEE {
		t.Fatalf("暗底灰阶 255 应保持 %#x，实际 %#x", uint32(0xEEEEEE), got)
	}
}

// ---------- 像素级：渲染路径的补色门槛与列对齐 ----------

const (
	termProbeCols  = 56
	termProbeRows  = 3
	termProbeLineH = 20
	termProbeEdge  = 512
)

// termProbe 是一次离屏渲染的结果：像素快照、画布底色、行矩形与字体实际步进。
type termProbe struct {
	pixels []uint32
	bg     uint32
	row    wapi.RECT
	charW  int32
}

// termPaintRow 把文本写入会话首行（先清行并回到行首）并在离屏位图上渲染。
// 光标隐藏，避免污染墨色统计；字符宽取字体真实步进，与生产绘制一致。
func termPaintRow(t *testing.T, d *nativeWindow, sess *sshSession, theme termTheme, line string) termProbe {
	t.Helper()
	surface, pixels, ok := newIconBitmap(0, termProbeEdge)
	if !ok {
		t.Fatal("allocate terminal bitmap")
	}
	defer surface.release()
	_, tok, _ := termTestContext(d, theme.Name, theme.Dark)
	// 渲染区显示网格的最后几行：把光标定位到末行后再清行写文本。
	sshTermFeedVT(sess, fmt.Sprintf("\x1b[0m\x1b[%d;1H\x1b[2K", sess.grid.rows)+line)
	sess.cursorVisible = false
	charW := textWidth(surface.dc, d.painter.code, "M")
	if charW <= 0 {
		t.Fatal("terminal font has no advance")
	}
	d.painter.fillRect(surface.dc, box(0, 0, termProbeEdge, termProbeEdge), tok.WorkspaceSurface)
	d.paintTermGridArea(surface.dc, sess, 10, 10, termProbeLineH, charW, termProbeCols, termProbeRows, tok, d.painter.code, theme)
	return termProbe{pixels: append([]uint32(nil), pixels...), bg: tok.WorkspaceSurface,
		row: box(10, 10+(termProbeRows-1)*termProbeLineH, termProbeCols*charW, termProbeLineH), charW: charW}
}

// termInkVector 累加矩形内像素相对背景的有符号通道偏移；抗锯齿与 ClearType 彩色
// 边缘在整段上平均抵消，向量的方向由墨色决定、与覆盖率无关。
func termInkVector(p *termProbe, r wapi.RECT) (vx, vy, vz float64) {
	for y := r.Top; y < r.Bottom; y++ {
		for x := r.Left; x < r.Right; x++ {
			px := p.pixels[y*termProbeEdge+x]
			vx += float64(px>>16&0xff) - float64(p.bg>>16&0xff)
			vy += float64(px>>8&0xff) - float64(p.bg>>8&0xff)
			vz += float64(px&0xff) - float64(p.bg&0xff)
		}
	}
	return
}

// termInkChroma 返回墨色向量的强度、色度占比（0 = 纯中性灰）与色度方向。
func termInkChroma(vx, vy, vz float64) (mag, chroma, dx, dy, dz float64) {
	mag = math.Sqrt(vx*vx + vy*vy + vz*vz)
	mean := (vx + vy + vz) / 3
	cx, cy, cz := vx-mean, vy-mean, vz-mean
	n := math.Sqrt(cx*cx + cy*cy + cz*cz)
	if n > 0 {
		dx, dy, dz = cx/n, cy/n, cz/n
	}
	return mag, n / math.Max(1, mag), dx, dy, dz
}

// termInkCos 返回像素墨色方向与「指定墨色相对背景」色度方向的余弦相似度。
func termInkCos(vx, vy, vz float64, ink, bg uint32) float64 {
	ix := float64(ink>>16&0xff) - float64(bg>>16&0xff)
	iy := float64(ink>>8&0xff) - float64(bg>>8&0xff)
	iz := float64(ink&0xff) - float64(bg&0xff)
	im := (ix + iy + iz) / 3
	ix, iy, iz = ix-im, iy-im, iz-im
	n := math.Sqrt(ix*ix + iy*iy + iz*iz)
	if n == 0 {
		return 0
	}
	_, _, dx, dy, dz := termInkChroma(vx, vy, vz)
	return (dx*ix + dy*iy + dz*iz) / n
}

// termRegion 是一段显示列区间 [colFrom,colTo)。
type termRegion struct {
	colFrom, colTo int
}

func (p *termProbe) region(reg termRegion) (vx, vy, vz float64) {
	r := box(p.row.Left+int32(reg.colFrom)*p.charW, p.row.Top, int32(reg.colTo-reg.colFrom)*p.charW, p.row.Bottom-p.row.Top)
	return termInkVector(p, r)
}

func termRequireInk(t *testing.T, label string, vx, vy, vz float64) {
	t.Helper()
	if mag, _, _, _, _ := termInkChroma(vx, vy, vz); mag < 4000 {
		t.Fatalf("%s 没有绘制文字（墨量 %.0f）", label, mag)
	}
}

func termRequireNeutral(t *testing.T, label string, vx, vy, vz float64) {
	t.Helper()
	_, chroma, _, _, _ := termInkChroma(vx, vy, vz)
	t.Logf("[ink] %-24s 色度占比 %.3f（中性阈值 0.12）", label, chroma)
	if chroma > 0.12 {
		t.Fatalf("%s 应为默认前景色，色度占比 %.3f", label, chroma)
	}
}

func termRequireColor(t *testing.T, label string, vx, vy, vz float64, ink, bg uint32) {
	t.Helper()
	_, chroma, _, _, _ := termInkChroma(vx, vy, vz)
	cos := termInkCos(vx, vy, vz, ink, bg)
	t.Logf("[ink] %-24s 色度占比 %.3f（下限 0.17） 方向余弦 %.3f（下限 0.80）", label, chroma, cos)
	if chroma < 0.17 || cos < 0.8 {
		t.Fatalf("%s 墨色不符: 色度占比 %.3f，与目标色方向的余弦 %.2f", label, chroma, cos)
	}
}

// TestTermPainterHighlightGating：逐帧渲染路径——词级补色只给命中的词着色；远端
// ANSI 颜色、备用屏（全屏 TUI）、关闭关键词开关时不补色；关闭终端文本色彩后
// 远端 16 色 / 256 色 / TrueColor 与关键词全部退回单色，反显块仍然互换默认色。
func TestTermPainterHighlightGating(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, sess := sshViewportTestWindow(t)
	theme := sshTermThemeFor("dracula", true)
	settings := func(color, highlight bool) {
		d.app.settings.SSHTermColor = color
		d.app.settings.SSHKeywordHighlight = highlight
	}
	const line = "ERROR ok 10.0.0.1 plain"
	regError, regOK, regIP, regPlain := termRegion{0, 5}, termRegion{6, 8}, termRegion{9, 17}, termRegion{18, 23}
	regions := []struct {
		label string
		reg   termRegion
		ink   uint32
	}{{"ERROR", regError, theme.ANSI[1]}, {"ok", regOK, theme.ANSI[2]}, {"10.0.0.1", regIP, theme.ANSI[6]}}

	settings(true, true)
	p := termPaintRow(t, d, sess, theme, line)
	for _, tc := range regions {
		vx, vy, vz := p.region(tc.reg)
		termRequireInk(t, tc.label, vx, vy, vz)
		termRequireColor(t, tc.label, vx, vy, vz, tc.ink, p.bg)
	}
	vx, vy, vz := p.region(regPlain)
	termRequireNeutral(t, "plain", vx, vy, vz)

	// 关闭关键词开关：整行默认前景色。
	settings(true, false)
	p = termPaintRow(t, d, sess, theme, line)
	for _, tc := range []struct {
		label string
		reg   termRegion
	}{{"ERROR", regError}, {"ok", regOK}, {"10.0.0.1", regIP}, {"plain", regPlain}} {
		vx, vy, vz := p.region(tc.reg)
		termRequireInk(t, tc.label, vx, vy, vz)
		termRequireNeutral(t, "关键词关闭 "+tc.label, vx, vy, vz)
	}

	// 远端原生 ANSI 颜色的单元格绝不补色：绿色 ERROR 保持绿色。
	settings(true, true)
	p = termPaintRow(t, d, sess, theme, "\x1b[32mERROR\x1b[0m ok")
	vx, vy, vz = p.region(regError)
	termRequireColor(t, "远端绿色 ERROR", vx, vy, vz, theme.ANSI[2], p.bg)
	vx, vy, vz = p.region(regOK)
	termRequireColor(t, "同行默认色 ok 仍补色", vx, vy, vz, theme.ANSI[2], p.bg)

	// 远端显式 ANSI 色即使恰好等于默认前景色（Dracula 的白 = 默认前景色）也不补色，
	// 同行其余默认色文本照常补色：Run 合并按颜色来源拆分，逐格遵守边界。
	if theme.ANSI[7] != theme.Fg {
		t.Fatalf("测试前提不成立: ANSI[7]=%#x Fg=%#x", theme.ANSI[7], theme.Fg)
	}
	for _, tc := range []struct {
		label    string
		line     string
		regError termRegion
		regOK    termRegion
	}{
		{"显式白在前", "\x1b[37mERROR\x1b[0m ok", regError, regOK},
		{"显式白在后", "ok \x1b[37mERROR\x1b[0m", termRegion{3, 8}, termRegion{0, 2}},
	} {
		p = termPaintRow(t, d, sess, theme, tc.line)
		vx, vy, vz = p.region(tc.regError)
		termRequireInk(t, tc.label+" 显式白色 ERROR", vx, vy, vz)
		termRequireNeutral(t, tc.label+" 显式白色 ERROR", vx, vy, vz)
		vx, vy, vz = p.region(tc.regOK)
		termRequireColor(t, tc.label+" 同行默认色 ok", vx, vy, vz, theme.ANSI[2], p.bg)
	}

	// 备用屏（vim/htop/tmux）：不补色。
	sshTermGridInit(sess)
	sshTermEnterAltScreen(sess)
	if sess.altGrid == nil {
		t.Fatal("未能进入备用屏")
	}
	p = termPaintRow(t, d, sess, theme, "ERROR ok 10.0.0.1")
	for _, tc := range regions {
		vx, vy, vz := p.region(tc.reg)
		termRequireInk(t, "备用屏 "+tc.label, vx, vy, vz)
		termRequireNeutral(t, "备用屏 "+tc.label, vx, vy, vz)
	}
	sshTermLeaveAltScreen(sess)

	// 关闭终端文本色彩：远端 16 色 / 256 色 / TrueColor 与关键词一律单色，
	// 远端背景色同样被屏蔽。
	settings(true, true)
	p = termPaintRow(t, d, sess, theme, "\x1b[44mXXXX\x1b[0m")
	if fill := p.pixels[int(p.row.Top+4)*termProbeEdge+int(p.row.Left+2)]; fill != theme.ANSI[4] {
		t.Fatalf("开启色彩时蓝色背景=%#x，want %#x", fill, theme.ANSI[4])
	}
	settings(false, true)
	p = termPaintRow(t, d, sess, theme, "\x1b[44mXXXX\x1b[0m")
	if fill := p.pixels[int(p.row.Top+4)*termProbeEdge+int(p.row.Left+2)]; fill != p.bg {
		t.Fatalf("关闭色彩后远端背景色未屏蔽: %#x，want 画布底色 %#x", fill, p.bg)
	}
	settings(false, true)
	p = termPaintRow(t, d, sess, theme, "\x1b[31mERROR\x1b[0m \x1b[38;5;196mok\x1b[0m \x1b[38;2;255;80;80m10.0.0.1\x1b[0m \x1b[1;4mplain\x1b[0m")
	for _, tc := range []struct {
		label string
		reg   termRegion
	}{{"16 色 ERROR", regError}, {"256 色 ok", regOK}, {"TrueColor IP", regIP}, {"粗体下划线 plain", regPlain}} {
		vx, vy, vz := p.region(tc.reg)
		termRequireInk(t, tc.label, vx, vy, vz)
		termRequireNeutral(t, "关闭色彩 "+tc.label, vx, vy, vz)
	}
	// 反显块仍然互换默认前景/背景。
	p = termPaintRow(t, d, sess, theme, "\x1b[7mXXXX\x1b[0m")
	fill := p.pixels[int(p.row.Top+4)*termProbeEdge+int(p.row.Left+2)]
	if fill != theme.Fg {
		t.Fatalf("关闭色彩后反显块=%#x，want 默认前景色 %#x", fill, theme.Fg)
	}
}

// termInkColumns 返回行内每一像素列是否有墨迹。
func termInkColumns(p *termProbe) []bool {
	cols := make([]bool, p.row.Right-p.row.Left)
	for x := p.row.Left; x < p.row.Right; x++ {
		sum := 0.0
		for y := p.row.Top; y < p.row.Bottom; y++ {
			px := p.pixels[y*termProbeEdge+x]
			sum += math.Abs(float64(px>>16&0xff)-float64(p.bg>>16&0xff)) +
				math.Abs(float64(px>>8&0xff)-float64(p.bg>>8&0xff)) + math.Abs(float64(px&0xff)-float64(p.bg&0xff))
		}
		cols[x-p.row.Left] = sum > 24
	}
	return cols
}

// termInkBounds 返回显示列区间内首个与末个有墨迹的像素列（相对行左缘）。
func termInkBounds(p *termProbe, cols []bool, reg termRegion) (int, int) {
	first, last := -1, -1
	for x := int(p.charW) * reg.colFrom; x < int(p.charW)*reg.colTo && x < len(cols); x++ {
		if !cols[x] {
			continue
		}
		if first < 0 {
			first = x
		}
		last = x
	}
	return first, last
}

// TestTermHighlightKeepsColumnGrid：逐段绘制与整段绘制共用同一等宽列网格。
// 纯 ASCII 行：局部着色开关前后，每个子段的首末墨迹像素列完全一致；
// 含中文宽字符的行：着色后的子段从各自网格列起始，与整段绘制的偏差不超过
// 字体宽字符步进与 2 倍字符宽的差异。
func TestTermHighlightKeepsColumnGrid(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, name := range []string{"dracula", "follow"} {
		d, sess := sshViewportTestWindow(t)
		theme := sshTermThemeFor(name, name != "follow")
		paint := func(line string, highlight bool) termProbe {
			d.app.settings.SSHTermColor = true
			d.app.settings.SSHKeywordHighlight = highlight
			return termPaintRow(t, d, sess, theme, line)
		}
		line := "ERROR connect 10.0.0.1 tail"
		regions := []termRegion{{0, 5}, {6, 13}, {14, 22}, {23, 27}}
		whole, split := paint(line, false), paint(line, true)
		if whole.charW != split.charW {
			t.Fatalf("%s 字符步进变化", name)
		}
		cw, sw := termInkColumns(&whole), termInkColumns(&split)
		for _, reg := range regions {
			wf, wl := termInkBounds(&whole, cw, reg)
			sf, sl := termInkBounds(&split, sw, reg)
			if wf < 0 || sf < 0 || wf != sf || wl != sl {
				t.Fatalf("%s 区间 %+v 着色前后墨迹列不一致: 整段=[%d,%d] 分段=[%d,%d]", name, reg, wf, wl, sf, sl)
			}
		}
		diff := 0
		for x := range cw {
			if cw[x] != sw[x] {
				diff++
			}
		}
		if diff > 2 {
			t.Fatalf("%s 着色前后有墨迹的像素列差异 %d 列", name, diff)
		}

		wide := "连接192.168.1.10 SUCCESS 完成"
		whole, split = paint(wide, false), paint(wide, true)
		cw, sw = termInkColumns(&whole), termInkColumns(&split)
		for _, reg := range []termRegion{{4, 16}, {17, 24}} {
			sf, sl := termInkBounds(&split, sw, reg)
			wf, wl := termInkBounds(&whole, cw, reg)
			cell := int(split.charW)
			if sf < cell*reg.colFrom || sf >= cell*(reg.colFrom+1) {
				t.Fatalf("%s 区间 %+v 着色后未从网格列起始: first=%d cell=[%d,%d)", name, reg, sf, cell*reg.colFrom, cell*(reg.colFrom+1))
			}
			if termAbsInt(sf-wf) > 3 || termAbsInt(sl-wl) > 3 {
				t.Fatalf("%s 区间 %+v 着色前后偏差过大: 整段=[%d,%d] 分段=[%d,%d]", name, reg, wf, wl, sf, sl)
			}
		}
		// 行尾宽字符「成」（第 27–28 列）必须完整绘制：上部有笔画，说明没有被
		// 子段矩形的省略号替换成“…”。
		for _, mode := range []struct {
			label string
			p     *termProbe
		}{{"整段", &whole}, {"分段", &split}} {
			if top := termInkTopRow(mode.p, termRegion{27, 29}); top < 0 || top > termProbeLineH/3 {
				t.Fatalf("%s %s 行尾宽字符最高墨迹行=%d（可能被省略号替换）", name, mode.label, top)
			}
		}
	}
}

// termInkTopRow 返回显示列区间内最高的有墨迹像素行（相对行顶）；无墨迹返回 -1。
func termInkTopRow(p *termProbe, reg termRegion) int {
	for y := int(p.row.Top); y < int(p.row.Bottom); y++ {
		for x := int(p.row.Left) + int(p.charW)*reg.colFrom; x < int(p.row.Left)+int(p.charW)*reg.colTo; x++ {
			px := p.pixels[y*termProbeEdge+x]
			diff := math.Abs(float64(px>>16&0xff)-float64(p.bg>>16&0xff)) +
				math.Abs(float64(px>>8&0xff)-float64(p.bg>>8&0xff)) +
				math.Abs(float64(px&0xff)-float64(p.bg&0xff))
			if diff > 24 {
				return y - int(p.row.Top)
			}
		}
	}
	return -1
}

// TestTermGridPaintRunAllocFree：逐帧网格绘制的分配次数不随 Run / 子段数量增长——
// 含关键词、宽字符、提示符与多段的网格，整帧分配次数与空白网格相同。
func TestTermGridPaintRunAllocFree(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, sess := sshViewportTestWindow(t)
	theme := sshTermThemeFor("dracula", true)
	_, tok, _ := termTestContext(d, "dracula", true)
	surface, _, ok := newIconBitmap(0, termProbeEdge)
	if !ok {
		t.Fatal("allocate terminal bitmap")
	}
	defer surface.release()
	charW := textWidth(surface.dc, d.painter.code, "M")
	d.app.settings.SSHTermColor = true
	d.app.settings.SSHKeywordHighlight = true
	sess.cursorVisible = false
	paint := func() {
		d.paintTermGridArea(surface.dc, sess, 10, 10, termProbeLineH, charW, termProbeCols, termProbeRows, tok, d.painter.code, theme)
	}
	paint()
	blank := testing.AllocsPerRun(50, paint)
	lines := []string{
		"root@debian:~# systemctl status nginx",
		"2026-12-20 ERROR connect 10.0.0.1:443 failed 连接完成",
		"ok SUCCESS WARN retry 中文 😀 done",
	}
	for i, line := range lines {
		sshTermFeedVT(sess, fmt.Sprintf("\x1b[%d;1H\x1b[2K%s", sess.grid.rows-len(lines)+i+1, line))
	}
	paint()
	loaded := testing.AllocsPerRun(50, paint)
	t.Logf("[alloc] 整帧分配次数: 空白网格 %.1f，关键词/宽字符/提示符网格 %.1f", blank, loaded)
	if loaded > blank {
		t.Fatalf("逐行逐段绘制产生分配: 空白 %.1f → 有内容 %.1f", blank, loaded)
	}
}

func termAbsInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// ---------- 设置：版本迁移、持久化与弹窗开关 ----------

// TestSettingsTermColorMigration：v1–v3 配置（没有 sshTermColor 字段）升级后默认
// 开启终端文本色彩，不会因 JSON 反序列化得到 false 而失色；v4 显式关闭在规范化、
// 写盘与读回全程保持 false；偏好投影透传该开关。
func TestSettingsTermColorMigration(t *testing.T) {
	if settingsVersion != 4 {
		t.Fatalf("settingsVersion=%d", settingsVersion)
	}
	def := defaultSettings()
	if !def.SSHTermColor || !def.SSHKeywordHighlight || def.Version != 4 {
		t.Fatalf("defaults=%+v", def)
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, version := range []int{0, 1, 2, 3} {
		raw, err := json.Marshal(map[string]any{"version": version, "theme": "light"})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := loadSettingsFile(path); !got.SSHTermColor || got.Version != 4 {
			t.Fatalf("v%d 配置升级后 SSHTermColor=%v version=%d", version, got.SSHTermColor, got.Version)
		}
		if got := (AppSettings{Version: version}).normalized(); !got.SSHTermColor {
			t.Fatalf("v%d 规范化后 SSHTermColor=false", version)
		}
	}
	// v4 显式关闭：规范化、写盘、读回全程保持 false。
	off := defaultSettings()
	off.SSHTermColor = false
	if off.normalized().SSHTermColor {
		t.Fatal("v4 显式关闭被规范化改写")
	}
	if err := saveSettingsFile(path, off); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"sshTermColor": false`) {
		t.Fatalf("关闭状态未写盘: %s", raw)
	}
	if got := loadSettingsFile(path); got.SSHTermColor || got.Version != 4 {
		t.Fatalf("读回后 SSHTermColor=%v version=%d", got.SSHTermColor, got.Version)
	}
	// v3 及更旧文件里即使出现该字段，也按迁移规则开启。
	if err := os.WriteFile(path, []byte(`{"version":3,"sshTermColor":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := loadSettingsFile(path); !got.SSHTermColor {
		t.Fatal("v3 文件中的 sshTermColor=false 未被迁移为开启")
	}
	// 偏好投影透传。
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.settings = off
	if prefs := d.preferences(); prefs.SSHTermColor || prefs.SSHHighlight != off.SSHKeywordHighlight {
		t.Fatalf("偏好投影 color=%v highlight=%v", prefs.SSHTermColor, prefs.SSHHighlight)
	}
}

// TestSettingsTermColorTogglePaint：SSH 设置页登记「启用终端文本色彩」开关且位于
// 关键词开关上方；总开关关闭后关键词行保持原位并以弱化文字提示需先启用终端色彩。
func TestSettingsTermColorTogglePaint(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := sshViewportTestWindow(t)
	const stride = 1000
	buf, pixels, ok := newIconBitmap(0, stride)
	if !ok {
		t.Fatal("allocate settings bitmap")
	}
	defer buf.release()
	find := func(id string) (settingsHit, bool) {
		for _, h := range d.settingsDlg.hits {
			if h.id == id {
				return h, true
			}
		}
		return settingsHit{}, false
	}
	// labelInk 返回关键词开关行标签区域核心字形像素的平均暗度（相对弹窗底色）。
	labelInk := func() float64 {
		h, ok := find("toggle:sshhighlight")
		if !ok {
			t.Fatal("关键词开关缺失")
		}
		bg := pixels[int(h.rect.Top+h.rect.Bottom)/2*stride+int(h.rect.Left)+2]
		var sum float64
		n := 0
		for y := int(h.rect.Top); y < int(h.rect.Bottom); y++ {
			for x := int(d.settingsDlg.content.Left); x < int(h.rect.Left); x++ {
				p := pixels[y*stride+x]
				dark := math.Abs(float64(p>>16&0xff)-float64(bg>>16&0xff)) +
					math.Abs(float64(p>>8&0xff)-float64(bg>>8&0xff)) +
					math.Abs(float64(p&0xff)-float64(bg&0xff))
				if dark > 180 {
					sum += dark
					n++
				}
			}
		}
		if n < 40 {
			t.Fatalf("关键词开关标签文字过少: %d", n)
		}
		return sum / float64(n)
	}
	d.settingsDlg.working = defaultSettings()
	d.settingsDlg.page = 3
	d.settingsDlg.scroll = d.px(330)
	d.settingsModalPaint(buf.dc, stride, 900)
	colorHit, okColor := find("toggle:sshtermcolor")
	keyHit, okKey := find("toggle:sshhighlight")
	if !okColor || !okKey {
		t.Fatalf("SSH 设置页缺少开关: color=%v highlight=%v", okColor, okKey)
	}
	if colorHit.rect.Bottom > keyHit.rect.Top {
		t.Fatalf("终端文本色彩开关应位于关键词开关上方: %+v %+v", colorHit.rect, keyHit.rect)
	}
	if hit := d.settingsModalHitAt((colorHit.rect.Left+colorHit.rect.Right)/2, (colorHit.rect.Top+colorHit.rect.Bottom)/2); hit.id != "toggle:sshtermcolor" {
		t.Fatalf("点击命中 %q", hit.id)
	}
	normal := labelInk()

	d.settingsModalToggle("sshtermcolor")
	d.settingsModalPaint(buf.dc, stride, 900)
	dimHit, ok := find("toggle:sshhighlight")
	if !ok || dimHit.rect != keyHit.rect {
		t.Fatalf("总开关关闭后关键词开关行位置变化: %+v vs %+v", dimHit.rect, keyHit.rect)
	}
	dim := labelInk()
	t.Logf("[settings] 关键词开关标签核心字形平均暗度: 正常 %.0f，弱化 %.0f", normal, dim)
	if dim >= normal*0.88 {
		t.Fatalf("关闭终端文本色彩后关键词行未弱化: 正常暗度 %.0f，弱化 %.0f", normal, dim)
	}
}
