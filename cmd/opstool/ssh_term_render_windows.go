package main

// ssh_term_render_windows.go · 网格渲染：主题 ANSI 16/256/TrueColor 调色板 + Run 批量绘制
// + 词级局部高亮。
//
// 每行把 (FG,BG,Attr,Selected) 相同的相邻单元格合并为连续 Run，先整段填背景，
// 再用 DrawTextW 画整段文本；命中运维关键词 / IPv4 / Shell 提示符的 Run 按词拆成
// 若干子段分别着色（列偏移按显示列宽累计，与未着色时的字符间距、选区坐标一致）。
// 不创建任何临时 GDI 对象（复用 painter 的画笔与字体）；切分器为纯线性扫描，
// 不编译正则；Run 文本 / UTF-16 / 子段矩形缓冲整帧复用，逐行逐段绘制不分配。
//
// 所有裸 RGB 只集中在本文件（终端色板白名单），业务 UI 通过 sshTermThemeFor
// 读取语义字段。

import (
	"strings"
	"syscall"
	"unicode"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

// termTheme 是终端独立配色方案（浅色应用壳 + 深色终端画布）。
type termTheme struct {
	Name   string
	Dark   bool
	Bg     uint32
	Fg     uint32
	SelBg  uint32
	Cursor uint32
	ANSI   [16]uint32
}

var sshTermThemes = map[string]termTheme{
	"one-dark": {Name: "one-dark", Dark: true, Bg: 0x282C34, Fg: 0xABB2BF, SelBg: 0x3E4451, Cursor: 0x528BFF,
		ANSI: [16]uint32{0x282C34, 0xE06C75, 0x98C379, 0xE5C07B, 0x61AFEF, 0xC678DD, 0x56B6C2, 0xABB2BF,
			0x5C6370, 0xFF7B86, 0xB5E890, 0xFFD68A, 0x7CC4FF, 0xD99BEA, 0x6FD6E1, 0xFFFFFF}},
	"dracula": {Name: "dracula", Dark: true, Bg: 0x282A36, Fg: 0xF8F8F2, SelBg: 0x44475A, Cursor: 0xBD93F9,
		ANSI: [16]uint32{0x21222C, 0xFF5555, 0x50FA7B, 0xF1FA8C, 0xBD93F9, 0xFF79C6, 0x8BE9FD, 0xF8F8F2,
			0x6272A4, 0xFF6E6E, 0x69FF94, 0xFFFFA5, 0xD6ACFF, 0xFF92D0, 0xA4FFFF, 0xFFFFFF}},
	"tokyo-night": {Name: "tokyo-night", Dark: true, Bg: 0x1A1B26, Fg: 0xC0CAF5, SelBg: 0x33467C, Cursor: 0x7AA2F7,
		ANSI: [16]uint32{0x15161E, 0xF7768E, 0x9ECE6A, 0xE0AF68, 0x7AA2F7, 0xBB9AF7, 0x7DCFFF, 0xA9B1D6,
			0x414868, 0xF7768E, 0x9ECE6A, 0xE0AF68, 0x7AA2F7, 0xBB9AF7, 0x7DCFFF, 0xC0CAF5}},
	"solarized-dark": {Name: "solarized-dark", Dark: true, Bg: 0x002B36, Fg: 0x839496, SelBg: 0x073642, Cursor: 0x93A1A1,
		ANSI: [16]uint32{0x073642, 0xDC322F, 0x859900, 0xB58900, 0x268BD2, 0xD33682, 0x2AA198, 0xEEE8D5,
			0x002B36, 0xCB4B16, 0x586E75, 0x657B83, 0x839496, 0x6C71C4, 0x93A1A1, 0xFDF6E3}},
	"light-classic": {Name: "light-classic", Dark: false, Bg: 0xFDFDFD, Fg: 0x1F2328, SelBg: 0xDDE7FF, Cursor: 0x1F6FEB,
		ANSI: [16]uint32{0x24292F, 0xCF222E, 0x116329, 0x4D2D00, 0x0969DA, 0x8250DF, 0x1B7C83, 0x6E7781,
			0x57606A, 0xA40E26, 0x1A7F37, 0x633C01, 0x218BFF, 0xA475F9, 0x3192AA, 0x8C959F}},
}

// sshTermFollowDark / sshTermFollowLight 是「跟随应用」的暗底 / 亮底两套终端配色：
// 各自携带与画布明暗对应的 ANSI 16 色表、选区底色与光标色。
var sshTermFollowDark = termTheme{Name: "follow", Dark: true, Bg: 0x161B23, Fg: 0xE6ECF8, SelBg: 0x222643, Cursor: 0x7C78F8,
	ANSI: [16]uint32{0x12161C, 0xE05A5A, 0x6ACB77, 0xE5C06B, 0x6CA8E8, 0xC88BE8, 0x62D0D4, 0xD8DEE8,
		0x7A8492, 0xFF8484, 0x9CE8A5, 0xFFE092, 0x96C8FF, 0xE6B0FF, 0x8CEEF2, 0xFFFFFF}}

var sshTermFollowLight = termTheme{Name: "follow", Dark: false, Bg: 0xFFFFFF, Fg: 0x111827, SelBg: 0xEDEEFF, Cursor: 0x4F46E5,
	ANSI: [16]uint32{0x242A33, 0xB31E1E, 0x1E6B2E, 0x8A5A00, 0x1C4E9A, 0x6A2E9A, 0x0F5E66, 0x4A525E,
		0x5A6470, 0xA51A1A, 0x175C26, 0x7A4E00, 0x164486, 0x5A2686, 0x0B5259, 0x000000}}

// sshTermThemeFor 解析终端主题；follow 跟随应用明暗并返回对应明暗的调色板，
// 未知值回退 follow。
func sshTermThemeFor(name string, appDark bool) termTheme {
	if name != "" && name != "follow" {
		if t, ok := sshTermThemes[name]; ok {
			return t
		}
	}
	if appDark {
		return sshTermFollowDark
	}
	return sshTermFollowLight
}

// sshTermPalette 返回带终端主题前景/背景/选区的绘制调色板。
func sshTermPalette(base colorToken, t termTheme) colorToken {
	if t.Name == "follow" {
		return base
	}
	base.WorkspaceSurface = t.Bg
	base.Canvas = t.Bg
	base.Text = t.Fg
	base.Text3 = blendColor(t.Fg, t.Bg, 0.45)
	base.Accent = t.Cursor
	base.AccentSoft = t.SelBg
	base.Selected = t.SelBg
	return base
}

// terminalIsDark 依据背景亮度判断终端画布明暗（浅色壳 + 深色终端可混搭）。
func terminalIsDark(bg uint32) bool {
	r := float64((bg >> 16) & 0xFF)
	g := float64((bg >> 8) & 0xFF)
	b := float64(bg & 0xFF)
	return 0.299*r+0.587*g+0.114*b < 128
}

// termRenderMode 是逐帧的终端着色参数：主题调色板、画布明暗与色彩总开关。
type termRenderMode struct {
	theme termTheme
	dark  bool // 画布实际明暗（按背景亮度判断）
	color bool // false = 纯单色：忽略 ANSI 前/背景色与客户端补色
}

// termRenderModeFor 按主题与实际画布背景构造渲染参数。
func termRenderModeFor(theme termTheme, surface uint32, color bool) termRenderMode {
	return termRenderMode{theme: theme, dark: terminalIsDark(surface), color: color}
}

// termANSI256 计算 xterm 256 色调色板对应 RGB：0–15 取当前主题的 ANSI 16 色，
// 其余按画布明暗做可读性压深。
func termANSI256(m termRenderMode, idx int) uint32 {
	if idx < 16 {
		return m.theme.ANSI[idx&0x0f]
	}
	if idx >= 232 { // 灰阶 232..255
		v := uint8(8 + (idx-232)*10)
		if !m.dark {
			// 亮底：灰阶整体压深，避免浅灰字在白底上隐身。
			v = darkenGrayForLight(v)
		}
		return rgb(uint32(v), uint32(v), uint32(v))
	}
	n := idx - 16
	r := uint8((n / 36) % 6)
	g := uint8((n / 6) % 6)
	b := uint8(n % 6)
	level := func(v uint8) uint8 {
		if v == 0 {
			return 0
		}
		return uint8(55 + int(v)*40)
	}
	cr, cg, cb := level(r), level(g), level(b)
	if !m.dark {
		// 亮底：整体压深，避免浅黄/浅青在白底上不可读。
		cr, cg, cb = darkenForLight(cr), darkenForLight(cg), darkenForLight(cb)
	}
	return rgb(uint32(cr), uint32(cg), uint32(cb))
}

// darkenForLight 把颜色压向深色（亮底主题可读性）。
func darkenForLight(v uint8) uint8 {
	return uint8(int(v) * 62 / 100)
}

// darkenGrayForLight 把 256 色灰阶压到亮底可读的范围：保持明暗次序，最亮一级
// 落在中灰（白底对比度 ≥ 4.5:1）。
func darkenGrayForLight(v uint8) uint8 {
	return uint8(int(v) * 48 / 100)
}

// termResolveColor 把单元格颜色解析为实际 RGB：16 色（含 256 色中的 0–15）直接取
// 当前终端主题的 ANSI 调色板，使 One Dark / Dracula / Tokyo Night 等预设真正生效；
// TrueColor 与其余 256 色按画布明暗做可读性压深。
func termResolveColor(col termColor, m termRenderMode, tok colorToken) uint32 {
	switch col.kind {
	case termColorIdx16:
		return m.theme.ANSI[int(col.idx)&0x0f]
	case termColorIdx256:
		return termANSI256(m, int(col.idx))
	case termColorRGB:
		if m.dark {
			return rgb(uint32(col.r), uint32(col.g), uint32(col.b))
		}
		return rgb(uint32(darkenForLight(col.r)), uint32(darkenForLight(col.g)), uint32(darkenForLight(col.b)))
	}
	return tok.Text
}

// termCellStyle 是渲染用的已解析样式（用于 Run 合并比较）。
type termCellStyle struct {
	fg, bg uint32
	plain  bool // 单元格前景/背景均为默认色（未带远端 ANSI 颜色）；参与 Run 合并，
	// 使显式 ANSI 色（即使恰好等于默认前景色）不会与默认色单元格并入同一 Run。
	bold      bool
	underline bool
	strike    bool
	hidden    bool
	dim       bool
	selected  bool
}

// termFindHit 是某一行内的查找命中（显示列区间；current=当前活动命中）。
type termFindHit struct {
	start, end int
	current    bool
}

// termStyleOf 解析某单元格的最终样式（色彩总开关 / 反显 / 选区 / 查找高亮 / 主题对比）。
// m.color 为 false 时进入纯单色：无论单元格是 16 色、256 色还是 TrueColor，前景一律
// 为主题默认前景色、背景一律为画布底色；反显对这对默认色互换，粗体/下划线/删除线/
// 隐藏/暗淡属性与选区、查找高亮保持原样。
func termStyleOf(cell termCell, sess *sshSession, sel *sshTermSelection, row int, col int,
	pal wsPalette, tok colorToken, m termRenderMode, hits []termFindHit) termCellStyle {
	fg, bg := tok.Text, pal.Surface
	if m.color {
		fg = termResolveColor(cell.fg, m, tok)
		if cell.bg.kind != termColorDefault {
			bg = termResolveColor(cell.bg, m, tok)
		}
	}
	if cell.attr&termAttrReverse != 0 {
		fg, bg = bg, fg
	}
	selected := false
	if sel != nil && sel.active {
		if from, to, hit := sshTermSelectionSpans(*sel, row); hit && col >= from && col < to {
			selected = true
			fg, bg = tok.Text, tok.AccentSoft
		}
	}
	// 查找命中高亮：普通命中用柔和主题底色，当前活动命中用强调色区分。
	if !selected {
		for _, h := range hits {
			if col >= h.start && col < h.end {
				if h.current {
					fg, bg = tok.PrimaryText, tok.Accent
				} else {
					fg, bg = tok.Text, tok.AccentSoft
				}
				break
			}
		}
	}
	if cell.attr&termAttrDim != 0 {
		fg = blendColor(fg, bg, 0.45)
	}
	return termCellStyle{
		fg: fg, bg: bg,
		plain:     cell.fg.kind == termColorDefault && cell.bg.kind == termColorDefault,
		bold:      cell.attr&termAttrBold != 0,
		underline: cell.attr&termAttrUnderline != 0,
		strike:    cell.attr&termAttrStrike != 0,
		hidden:    cell.attr&termAttrHidden != 0,
		dim:       cell.attr&termAttrDim != 0,
		selected:  selected,
	}
}

// ---------- 词级局部高亮（纯线性扫描，不编译正则） ----------

// termHighlightSpan 是一段需要局部着色的连续子段（半开区间）。
type termHighlightSpan struct {
	from, to    int    // rune 下标区间 [from, to)
	col, endCol int    // 对应的显示列区间（宽字符占 2 列）
	fg          uint32 // 子段前景色（取自当前终端主题的 ANSI 调色板）
}

// 运维关键词（小写）：错误类 → ANSI 红，警告类 → ANSI 黄，成功/状态类 → ANSI 绿。
// 全部按独立词边界匹配，TOKEN / BOOK / LOOKUP 不会命中 OK。
var termKeywordError = []string{"error", "fatal", "panic", "critical", "exception", "failed", "denied"}
var termKeywordWarn = []string{"warn", "warning", "timeout", "retry"}
var termKeywordOK = []string{"ok", "success", "connected", "passed", "active", "running"}

// termKeywordANSI 返回关键词对应的主题 ANSI 色索引；不是关键词返回 -1。
func termKeywordANSI(word []rune) int {
	if termWordIn(word, termKeywordError) {
		return 1
	}
	if termWordIn(word, termKeywordWarn) {
		return 3
	}
	if termWordIn(word, termKeywordOK) {
		return 2
	}
	return -1
}

func termWordIn(word []rune, list []string) bool {
	for _, cand := range list {
		if len(word) == len(cand) && termWordEqualFold(word, cand) {
			return true
		}
	}
	return false
}

func termWordEqualFold(word []rune, lower string) bool {
	for i := 0; i < len(lower); i++ {
		c := word[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != rune(lower[i]) {
			return false
		}
	}
	return true
}

// isTermWordRune 报告是否为单词字符（字母 / 数字 / 下划线，含非 ASCII 字母）：
// 关键词只在前后都不是单词字符时才算独立词。
func isTermWordRune(r rune) bool {
	if r < 0x80 {
		return r == '_' || r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z'
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

// isTermAddrRune 报告是否为禁止与 IPv4 紧邻的字符（字母 / 数字 / 下划线 / 点）。
func isTermAddrRune(r rune) bool {
	return r == '.' || isTermWordRune(r)
}

// termRuneCol 返回字符占用的显示列数（与网格单元格宽度同源）。
func termRuneCol(r rune) int {
	return max(1, sshTermRuneWidth(r))
}

// termAppendSpan 追加一段子段并累加其显示宽度。
func termAppendSpan(dst []termHighlightSpan, runes []rune, from, to, col int, fg uint32) []termHighlightSpan {
	end := col
	for i := from; i < to; i++ {
		end += termRuneCol(runes[i])
	}
	return append(dst, termHighlightSpan{from: from, to: to, col: col, endCol: end, fg: fg})
}

// termIPv4End 返回从 i 起始的严格 IPv4（及可选 :port）的结束下标；不合法返回 -1。
// 四段均为 1–3 位且 ≤ 255，前后不得紧邻数字、字母、下划线或点。
func termIPv4End(runes []rune, i int) int {
	n := len(runes)
	pos := i
	for part := 0; part < 4; part++ {
		start, val := pos, 0
		for pos < n && runes[pos] >= '0' && runes[pos] <= '9' {
			val = val*10 + int(runes[pos]-'0')
			pos++
			if pos-start > 3 || val > 255 {
				return -1
			}
		}
		if pos == start {
			return -1
		}
		if part < 3 {
			if pos >= n || runes[pos] != '.' {
				return -1
			}
			pos++
		}
	}
	// 1.2.3.4.5 / 10.0.0.1a 这类不算地址。
	if pos < n && isTermAddrRune(runes[pos]) {
		return -1
	}
	if pos < n && runes[pos] == ':' {
		q := pos + 1
		for q < n && runes[q] >= '0' && runes[q] <= '9' {
			q++
		}
		if q > pos+1 && (q >= n || !isTermAddrRune(runes[q])) {
			return q
		}
	}
	return pos
}

// termHighlightSpans 返回文本中需要局部着色的子段：运维关键词与严格 IPv4。
// 未返回的区间使用默认前景色。内部调用请用 termAppendHighlightSpans 以复用缓冲。
func termHighlightSpans(runes []rune, theme termTheme) []termHighlightSpan {
	return termAppendHighlightSpans(runes, theme, nil)
}

// termAppendHighlightSpans 是 termHighlightSpans 的追加版本：纯线性扫描，容量足够时
// 不分配（渲染热路径传入栈上缓冲）。
func termAppendHighlightSpans(runes []rune, theme termTheme, dst []termHighlightSpan) []termHighlightSpan {
	n := len(runes)
	col := 0 // 当前 rune 的显示列
	for i := 0; i < n; {
		if !isTermWordRune(runes[i]) {
			col += termRuneCol(runes[i])
			i++
			continue
		}
		j := i
		for j < n && isTermWordRune(runes[j]) {
			j++
		}
		if runes[i] >= '0' && runes[i] <= '9' && (i == 0 || !isTermAddrRune(runes[i-1])) {
			if end := termIPv4End(runes, i); end > i {
				dst = termAppendSpan(dst, runes, i, end, col, theme.ANSI[6])
				for ; i < end; i++ {
					col += termRuneCol(runes[i])
				}
				continue
			}
		}
		if ansi := termKeywordANSI(runes[i:j]); ansi >= 0 {
			dst = termAppendSpan(dst, runes, i, j, col, theme.ANSI[ansi])
		}
		for ; i < j; i++ {
			col += termRuneCol(runes[i])
		}
	}
	return dst
}

// isTermPromptNameRune 报告是否为提示符 user / host 段允许的字符。
func isTermPromptNameRune(r rune) bool {
	return isTermWordRune(r) || r == '-' || r == '.'
}

// termPromptEnd 识别未配色的传统 Shell 提示符 user@host:path# / user@host:path$，
// 返回提示符（含 # 或 $）的结束下标；不匹配返回 -1。
func termPromptEnd(runes []rune) int {
	n := len(runes)
	at := 0
	for at < n && isTermPromptNameRune(runes[at]) {
		at++
	}
	if at == 0 || at > 32 || at >= n || runes[at] != '@' {
		return -1
	}
	host := at + 1
	k := host
	for k < n && isTermPromptNameRune(runes[k]) {
		k++
	}
	if k == host || k-host > 63 || k >= n || runes[k] != ':' {
		return -1
	}
	path := k + 1
	k = path
	for k < n && runes[k] != ' ' && runes[k] != '#' && runes[k] != '$' {
		k++
	}
	if k == path || k-path > 128 || k >= n || (runes[k] != '#' && runes[k] != '$') {
		return -1
	}
	if k+1 < n && runes[k+1] != ' ' {
		return -1
	}
	return k + 1
}

// termAppendPromptSpans 对位于行首的文本识别 Shell 提示符并追加两段：user@host
// （root 身份用柔和红提醒，其余用绿）与冒号后的路径（蓝）。# / $ 及其后的命令
// 正文保持默认前景色。返回追加后的切片与提示符结束下标（未命中返回 -1）。
func termAppendPromptSpans(runes []rune, theme termTheme, dst []termHighlightSpan) ([]termHighlightSpan, int) {
	end := termPromptEnd(runes)
	if end < 0 {
		return dst, -1
	}
	at := 0
	for runes[at] != '@' {
		at++
	}
	colon := at + 1
	for runes[colon] != ':' {
		colon++
	}
	// root 身份用柔和红提醒，其余用户用绿；路径段用蓝。# / $ 与命令正文保持默认色。
	hostColor := theme.ANSI[2]
	if at == 4 && termWordEqualFold(runes[:at], "root") {
		hostColor = theme.ANSI[9]
	}
	dst = termAppendSpan(dst, runes, 0, colon, 0, hostColor)
	// 路径段起始显示列 = user@host 段结束列 + 冒号（用户名 / 主机名可能是宽字符）。
	dst = termAppendSpan(dst, runes, colon+1, end-1, dst[len(dst)-1].endCol+termRuneCol(':'), theme.ANSI[4])
	return dst, end
}

// termRunesCol 返回 runes[:end] 占用的显示列数。
func termRunesCol(runes []rune, end int) int {
	col := 0
	for i := 0; i < end && i < len(runes); i++ {
		col += termRuneCol(runes[i])
	}
	return col
}

// runKey 是 Run 合并的比较键。
type runKey struct {
	fg, bg                          uint32
	plain                           bool
	bold, underline, strike, hidden bool
	selected                        bool
}

func (s termCellStyle) key() runKey {
	return runKey{fg: s.fg, bg: s.bg, plain: s.plain, bold: s.bold, underline: s.underline,
		strike: s.strike, hidden: s.hidden, selected: s.selected}
}

// paintTermGridArea 渲染网格区域；返回光标所在的客户区矩形。
func (d *nativeWindow) paintTermGridArea(dc uintptr, sess *sshSession, textX, termTop, lineH, charW int32,
	cols, rows int, tok colorToken, font uintptr, theme termTheme) {
	if sess == nil || sess.grid == nil || cols <= 0 || rows <= 0 {
		return
	}
	p, px := d.painter, d.px
	wp := d.ws()
	wp.Bg, wp.Surface = tok.WorkspaceSurface, tok.WorkspaceSurface
	wp.Text, wp.Text2, wp.Text3 = tok.Text, tok.Text, tok.Text3
	wp.Accent, wp.AccentSoft, wp.AccentText = tok.Accent, tok.AccentSoft, tok.AccentText
	mode := termRenderModeFor(theme, wp.Surface, d.app.settings.SSHTermColor)
	dark := mode.dark
	wp.Dark = dark
	// 词级补色仅在色彩总开关与关键词开关同时开启时生效；备用屏（vim/htop/tmux）不补色。
	highlight := mode.color && d.app.settings.SSHKeywordHighlight && sess.altGrid == nil
	sums, start := sshTermViewRows(sess, rows)
	tag := d.app.ssh.paintPaneTag
	focused := tag == 0 || tag-1 == d.app.ssh.splitFocus
	var sel *sshTermSelection
	if focused {
		sel = &d.app.ssh.termSel
	}
	find := &d.app.ssh.find
	if find.open && find.dirty && d.app.ssh.activeSession() == sess {
		d.sshTermFindRefresh(sess)
	}

	// Run 文本 / UTF-16 / 子段矩形缓冲按列数定容、整帧复用：逐行逐段绘制不再分配。
	brush := &termRunBrush{dc: dc, lineH: lineH, charW: charW, font: font,
		text: make([]rune, 0, cols+1), utf16: make([]uint16, 0, 2*cols+1)}

	for i := 0; i < rows && i < len(sums); i++ {
		row := sums[i]
		ly := termTop + int32(i)*lineH
		var hits []termFindHit
		if focused && find.open {
			hits = find.rowHits(row.abs)
		}
		cells := row.cells
		c := 0
		for c < cols && c < len(cells) {
			cell := cells[c]
			if cell.width == 0 { // 宽字符续格，已随前一格输出
				c++
				continue
			}
			st := termStyleOf(cell, sess, sel, row.row, c, wp, tok, mode, hits)
			key := st.key()
			start := c
			text := append(brush.text[:0], cell.ch)
			wsum := int(cell.width)
			c++
			for c < cols && c < len(cells) {
				nx := cells[c]
				if nx.width == 0 {
					c++
					continue
				}
				nst := termStyleOf(nx, sess, sel, row.row, c, wp, tok, mode, hits)
				if !nx.widthEqual(key, nst) {
					break
				}
				text = append(text, nx.ch)
				wsum += int(nx.width)
				c++
			}
			runW := int32(wsum) * charW
			rect := box(textX+int32(start)*charW, ly, runW, lineH)
			if st.bg != wp.Surface || st.selected {
				p.fillRect(dc, rect, st.bg)
			}
			if !st.hidden {
				brush.rect = rect
				brush.paint(text, wsum, st.fg, theme,
					start == 0, highlight && termHighlightable(st, wp, tok))
			}
			if st.underline {
				p.fillRect(dc, box(rect.Left, rect.Bottom-px(2), runW, max(1, px(1))), st.fg)
			}
			if st.strike {
				p.fillRect(dc, box(rect.Left, (rect.Top+rect.Bottom)/2, runW, max(1, px(1))), st.fg)
			}
		}
	}

	// Text and caret share the absolute index of the first displayed row.
	if focused && sess.cursorVisible && sess.scrollBack == 0 {
		row := len(sess.scrollback) + sess.grid.curRow - start
		col := sess.grid.curCol
		if row >= 0 && row < rows && col >= 0 && col < cols {
			rect := box(textX+int32(col)*charW, termTop+int32(row)*lineH, charW, lineH)
			d.app.ssh.termCaret = rect
			if d.sshCursorVisibleNow() {
				d.paintTermCursor(dc, rect, tok.Accent)
			} else if !d.sshTermFocused() && sess.status == sshConnected && d.app.module == moduleSSH {
				// 失焦但会话已连接：按失焦样式常亮。
				d.paintTermCursor(dc, rect, tok.Accent)
			}
		}
	}
}

// termHighlightable 报告 Run 是否可做客户端补色：整段都是默认前景/背景的普通文本
// （未带远端 ANSI 颜色、未选中），且未被查找高亮改写。绝不覆盖远端原生 ANSI 颜色。
func termHighlightable(st termCellStyle, wp wsPalette, tok colorToken) bool {
	return st.plain && !st.selected && st.fg == tok.Text && st.bg == wp.Surface
}

// termRunBrush 是逐 Run / 逐子段绘制的参数与整帧复用的缓冲：Run 文本、UTF-16
// 编码与子段矩形都放在同一堆对象上复用，逐行逐段绘制不再分配。
type termRunBrush struct {
	dc    uintptr
	rect  wapi.RECT // 当前 Run 的矩形
	sub   wapi.RECT // 当前子段的矩形
	lineH int32
	charW int32
	font  uintptr
	text  []rune
	utf16 []uint16
}

// paint 绘制一个 Run 的文本：无需局部着色时整段一次绘制；否则按子段分别绘制——
// 子段矩形按显示列偏移计算，与整段绘制共用同一等宽列网格，字符间距、选区坐标
// 与光标定位保持一致。
func (b *termRunBrush) paint(text []rune, wsum int, color uint32, theme termTheme, lineStart, highlight bool) {
	blank := true
	for _, r := range text {
		if !unicode.IsSpace(r) {
			blank = false
			break
		}
	}
	if blank {
		return
	}
	if !highlight {
		b.draw(text, 0, wsum, color)
		return
	}
	// 栈上缓冲：常规行（几个命中）不触发分配。
	var buf [16]termHighlightSpan
	spans := termRunSpans(text, theme, lineStart, buf[:0])
	segFrom, segCol := 0, 0
	for _, sp := range spans {
		if sp.from > segFrom {
			b.draw(text[segFrom:sp.from], segCol, sp.col, color)
		}
		b.draw(text[sp.from:sp.to], sp.col, sp.endCol, sp.fg)
		segFrom, segCol = sp.to, sp.endCol
	}
	if segFrom < len(text) {
		b.draw(text[segFrom:], segCol, wsum, color)
	}
}

// termRunSpans 返回一个 Run 内需要局部着色的子段：位于行首时先识别 Shell 提示符，
// 其后的正文再做关键词 / IPv4 命中；未覆盖的区间保持默认前景色。
func termRunSpans(text []rune, theme termTheme, lineStart bool, spans []termHighlightSpan) []termHighlightSpan {
	offset, offsetCol := 0, 0
	if lineStart {
		if rest, end := termAppendPromptSpans(text, theme, spans); end >= 0 {
			spans, offset, offsetCol = rest, end, termRunesCol(text, end)
		}
	}
	mark := len(spans)
	spans = termAppendHighlightSpans(text[offset:], theme, spans)
	for k := mark; k < len(spans); k++ {
		spans[k].from += offset
		spans[k].to += offset
		spans[k].col += offsetCol
		spans[k].endCol += offsetCol
	}
	return spans
}

// draw 在 Run 内按显示列区间 [col,endCol) 用指定前景色绘制一段文本。
func (b *termRunBrush) draw(text []rune, col, endCol int, color uint32) {
	if len(text) == 0 || endCol <= col {
		return
	}
	b.sub = box(b.rect.Left+int32(col)*b.charW, b.rect.Top, int32(endCol-col)*b.charW, b.lineH)
	drawTermText(b.dc, &b.sub, b.font, color, termUTF16(text, b.utf16[:0]))
}

// termUTF16 把 rune 片段编码为以 NUL 结尾的 UTF-16（BMP 之外的字符展开为代理对）；
// 容量足够时直接写入调用方缓冲，不分配。
func termUTF16(text []rune, buf []uint16) []uint16 {
	n := 1
	for _, r := range text {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	out := buf
	if cap(out) < n {
		out = make([]uint16, n)
	}
	out = out[:n]
	i := 0
	for _, r := range text {
		if r > 0xFFFF {
			r -= 0x10000
			out[i], out[i+1] = uint16(0xD800+r>>10), uint16(0xDC00+r&0x3FF)
			i += 2
		} else {
			out[i] = uint16(r)
			i++
		}
	}
	out[i] = 0
	return out[:i+1]
}

// 终端文本绘制用到的 API 地址。直接走 syscall.SyscallN：LazyProc.Call 标注了
// uintptrescapes，每次调用都会把 GetLastError 的残留值装箱成 error（逐段绘制
// 热路径上每次 GDI 调用一次分配）；这里地址只解析一次，调用本身不分配。
var (
	termSelectObjectAddr = procSelectObject.Addr()
	termSetBkModeAddr    = setBkMode.Addr()
	termSetTextColorAddr = setTextColor.Addr()
	termDrawTextAddr     = drawClientText.Addr()
)

// drawTermText 用 DrawTextW 绘制一段 UTF-16 文本（终端网格专用）。矩形就是该段的
// 等宽列区间：宽字形步进略超出网格时只裁掉溢出的边缘；不启用省略号，避免把行中
// 的字符替换成“…”。chars 与 rect 都指向整帧复用的堆上缓冲。
func drawTermText(dc uintptr, rect *wapi.RECT, font uintptr, color uint32, chars []uint16) {
	if len(chars) <= 1 {
		return
	}
	previous, _, _ := syscall.SyscallN(termSelectObjectAddr, dc, font)
	syscall.SyscallN(termSetBkModeAddr, dc, 1) // TRANSPARENT
	syscall.SyscallN(termSetTextColorAddr, dc, colorRef(color))
	syscall.SyscallN(termDrawTextAddr, dc, uintptr(unsafe.Pointer(&chars[0])), uintptr(len(chars)-1),
		uintptr(unsafe.Pointer(rect)), dtSingleLine|dtVCenter|dtNoPrefix)
	if previous != 0 {
		syscall.SyscallN(termSelectObjectAddr, dc, previous)
	}
}

// widthEqual 比较两个样式是否可合并为同一 Run（dim 不参与，因已折算进 fg）。
func (c termCell) widthEqual(key runKey, s termCellStyle) bool {
	return s.key() == key
}

// sshTermClipDisplay 按显示列截断文本（超出部分丢弃）。
func sshTermClipDisplay(text string, cols int) string {
	if cols <= 0 {
		return ""
	}
	w := 0
	for i, r := range text {
		rw := sshTermRuneWidth(r)
		if rw == 0 {
			continue
		}
		if w+rw > cols {
			return text[:i]
		}
		w += rw
	}
	return text
}

// sshTermHistorySubstring 按显示列区间 [startCol,endCol) 提取文本片段。
func sshTermHistorySubstring(text string, startCol, endCol int) string {
	if endCol <= startCol {
		return ""
	}
	col := 0
	var b strings.Builder
	for _, r := range text {
		w := sshTermRuneWidth(r)
		if w == 0 {
			if col >= startCol && col+w <= endCol {
				b.WriteRune(r)
			}
			continue
		}
		if col >= startCol && col+w <= endCol {
			b.WriteRune(r)
		}
		col += w
		if col >= endCol {
			break
		}
	}
	return b.String()
}

// paintTermHistoryFindBg 在历史行文本下方绘制普通命中底色（先于文字绘制）。
func (d *nativeWindow) paintTermHistoryFindBg(dc uintptr, absRow int, textX, ly, charW, lineH int32, tok colorToken) {
	f := &d.app.ssh.find
	hits := f.rowHits(absRow)
	if len(hits) == 0 {
		return
	}
	p, px := d.painter, d.px
	for _, h := range hits {
		rect := box(textX+int32(h.start)*charW, ly, int32(h.end-h.start)*charW, lineH)
		if h.current {
			p.fillRect(dc, rect, tok.Accent)
		} else {
			p.fillRect(dc, rect, tok.AccentSoft)
		}
	}
	_ = px
}

// paintTermHistoryFindCurrent 在历史行文本之上重绘当前命中片段（强调色底+反白字）。
func (d *nativeWindow) paintTermHistoryFindCurrent(dc uintptr, text string, absRow int, textX, ly, charW, lineH int32, tok colorToken, font uintptr) {
	f := &d.app.ssh.find
	hits := f.rowHits(absRow)
	if len(hits) == 0 {
		return
	}
	p := d.painter
	for _, h := range hits {
		if !h.current {
			continue
		}
		sub := sshTermHistorySubstring(text, h.start, h.end)
		if sub == "" {
			continue
		}
		rect := box(textX+int32(h.start)*charW, ly, int32(h.end-h.start)*charW, lineH)
		p.textLeft(dc, rect, font, tok.PrimaryText, sub)
	}
}
