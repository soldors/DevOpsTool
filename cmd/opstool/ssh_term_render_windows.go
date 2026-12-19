package main

// ssh_term_render_windows.go · 网格渲染：ANSI 16/256/TrueColor 调色板 + Run 批量绘制。
//
// 每行把 (FG,BG,Attr,Selected) 相同的相邻单元格合并为连续 Run，先整段填背景，
// 再用一次 DrawTextW 画整段文本；不创建任何临时 GDI 对象（复用 painter 的画笔与字体）。

import (
	"strings"
)

// termTheme 是终端独立配色方案（浅色应用壳 + 深色终端画布）。
// 所有裸 RGB 只集中在本文件，业务 UI 通过 sshTermThemeFor 读取语义字段。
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

// sshTermThemeFor 解析终端主题；follow 跟随应用明暗，未知值回退 follow。
func sshTermThemeFor(name string, appDark bool) termTheme {
	if name != "" && name != "follow" {
		if t, ok := sshTermThemes[name]; ok {
			return t
		}
	}
	bg, fg := uint32(0xFFFFFF), uint32(0x111827)
	if appDark {
		bg, fg = 0x161B23, 0xE6ECF8
	}
	return termTheme{Name: "follow", Dark: appDark, Bg: bg, Fg: fg, SelBg: 0xEDEEFF, Cursor: 0x4F46E5,
		ANSI: [16]uint32{0x242A33, 0xB31E1E, 0x1E6B2E, 0x8A5A00, 0x1C4E9A, 0x6A2E9A, 0x0F5E66, 0x4A525E,
			0x5A6470, 0xA51A1A, 0x175C26, 0x7A4E00, 0x164486, 0x5A2686, 0x0B5259, 0x000000}}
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

// termANSI16 返回暗底/亮底两套 16 色调色板（亮底压深亮度，保证白底可读）。
func termANSI16(dark bool, idx int) uint32 {
	type rgb3 struct{ r, g, b uint8 }
	darkTable := [16]rgb3{
		{0x12, 0x16, 0x1C}, {0xE0, 0x5A, 0x5A}, {0x6A, 0xCB, 0x77}, {0xE5, 0xC0, 0x6B},
		{0x6C, 0xA8, 0xE8}, {0xC8, 0x8B, 0xE8}, {0x62, 0xD0, 0xD4}, {0xD8, 0xDE, 0xE8},
		{0x7A, 0x84, 0x92}, {0xFF, 0x84, 0x84}, {0x9C, 0xE8, 0xA5}, {0xFF, 0xE0, 0x92},
		{0x96, 0xC8, 0xFF}, {0xE6, 0xB0, 0xFF}, {0x8C, 0xEE, 0xF2}, {0xFF, 0xFF, 0xFF},
	}
	lightTable := [16]rgb3{
		{0x24, 0x2A, 0x33}, {0xB3, 0x1E, 0x1E}, {0x1E, 0x6B, 0x2E}, {0x8A, 0x5A, 0x00},
		{0x1C, 0x4E, 0x9A}, {0x6A, 0x2E, 0x9A}, {0x0F, 0x5E, 0x66}, {0x4A, 0x52, 0x5E},
		{0x5A, 0x64, 0x70}, {0xA5, 0x1A, 0x1A}, {0x17, 0x5C, 0x26}, {0x7A, 0x4E, 0x00},
		{0x16, 0x44, 0x86}, {0x5A, 0x26, 0x86}, {0x0B, 0x52, 0x59}, {0x00, 0x00, 0x00},
	}
	t := darkTable
	if !dark {
		t = lightTable
	}
	if idx < 0 {
		idx = 0
	}
	idx &= 0x0f
	return rgb(uint32(t[idx].r), uint32(t[idx].g), uint32(t[idx].b))
}

// termANSI256 计算 xterm 256 色调色板对应 RGB。
func termANSI256(dark bool, idx int) uint32 {
	if idx < 16 {
		return termANSI16(dark, idx)
	}
	if idx >= 232 { // 灰阶 232..255
		v := uint8(8 + (idx-232)*10)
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
	if !dark {
		// 亮底：整体压深，避免浅黄/浅青在白底上不可读。
		cr, cg, cb = darkenForLight(cr), darkenForLight(cg), darkenForLight(cb)
	}
	return rgb(uint32(cr), uint32(cg), uint32(cb))
}

// darkenForLight 把颜色压向深色（亮底主题可读性）。
func darkenForLight(v uint8) uint8 {
	return uint8(int(v) * 62 / 100)
}

// termResolveColor 把单元格颜色解析为实际 RGB（跟随主题与调色板）。
func termResolveColor(col termColor, pal wsPalette, c colorToken, dark bool) uint32 {
	switch col.kind {
	case termColorIdx16:
		return termANSI16(dark, int(col.idx))
	case termColorIdx256:
		return termANSI256(dark, int(col.idx))
	case termColorRGB:
		if dark {
			return rgb(uint32(col.r), uint32(col.g), uint32(col.b))
		}
		return rgb(uint32(darkenForLight(col.r)), uint32(darkenForLight(col.g)), uint32(darkenForLight(col.b)))
	}
	_ = pal
	return c.Text
}

// termCellStyle 是渲染用的已解析样式（用于 Run 合并比较）。
type termCellStyle struct {
	fg, bg    uint32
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

// termStyleOf 解析某单元格的最终样式（处理反显/选区/查找高亮/主题对比）。
func termStyleOf(cell termCell, sess *sshSession, sel *sshTermSelection, row int, col int,
	pal wsPalette, tok colorToken, dark bool, hits []termFindHit) termCellStyle {
	fg := termResolveColor(cell.fg, pal, tok, dark)
	bg := pal.Surface
	if cell.bg.kind != termColorDefault {
		bg = termResolveColor(cell.bg, pal, tok, dark)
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
		bold:      cell.attr&termAttrBold != 0,
		underline: cell.attr&termAttrUnderline != 0,
		strike:    cell.attr&termAttrStrike != 0,
		hidden:    cell.attr&termAttrHidden != 0,
		dim:       cell.attr&termAttrDim != 0,
		selected:  selected,
	}
}

// termKeywordColor 对默认前景色的普通文本 Run 应用运维关键词着色。
// 仅处理 ERROR/FATAL/PANIC/EXCEPTION/FAILED（红）、WARN/WARNING/TIMEOUT（黄）、
// OK/SUCCESS/CONNECTED/PASSED（绿）与 IPv4（青）；不编译正则。
func termKeywordColor(text string, pal wsPalette, dark bool) (uint32, bool) {
	upper := strings.ToUpper(text)
	for _, w := range []string{"ERROR", "FATAL", "PANIC", "EXCEPTION", "FAILED"} {
		if strings.Contains(upper, w) {
			return termANSI16(dark, 1), true
		}
	}
	for _, w := range []string{"WARN", "WARNING", "TIMEOUT"} {
		if strings.Contains(upper, w) {
			return termANSI16(dark, 3), true
		}
	}
	for _, w := range []string{"OK", "SUCCESS", "CONNECTED", "PASSED"} {
		if strings.Contains(upper, w) {
			return termANSI16(dark, 2), true
		}
	}
	if hasIPv4Token(text) {
		return termANSI16(dark, 6), true
	}
	return 0, false
}

// hasIPv4Token 线性扫描四段 0-255 数字与点号组成的地址，避免热路径正则/分配。
func hasIPv4Token(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			continue
		}
		j, parts, val, digits := i, 0, 0, 0
		for j < len(s) {
			c := s[j]
			if c >= '0' && c <= '9' {
				val = val*10 + int(c-'0')
				digits++
				if val > 255 || digits > 3 {
					break
				}
				j++
				continue
			}
			if c == '.' && digits > 0 {
				parts++
				val, digits = 0, 0
				j++
				continue
			}
			break
		}
		if parts == 3 && digits > 0 && val <= 255 && j > i {
			return true
		}
		i = j
	}
	return false
}

// runKey 是 Run 合并的比较键。
type runKey struct {
	fg, bg                          uint32
	bold, underline, strike, hidden bool
	selected                        bool
}

func (s termCellStyle) key() runKey {
	return runKey{fg: s.fg, bg: s.bg, bold: s.bold, underline: s.underline,
		strike: s.strike, hidden: s.hidden, selected: s.selected}
}

// paintTermGridArea 渲染网格区域；返回光标所在的客户区矩形。
func (d *nativeWindow) paintTermGridArea(dc uintptr, sess *sshSession, textX, termTop, lineH, charW int32,
	cols, rows int, tok colorToken, font uintptr) {
	if sess == nil || sess.grid == nil || cols <= 0 || rows <= 0 {
		return
	}
	p, px := d.painter, d.px
	wp := d.ws()
	wp.Bg, wp.Surface = tok.WorkspaceSurface, tok.WorkspaceSurface
	wp.Text, wp.Text2, wp.Text3 = tok.Text, tok.Text, tok.Text3
	wp.Accent, wp.AccentSoft, wp.AccentText = tok.Accent, tok.AccentSoft, tok.AccentText
	dark := terminalIsDark(wp.Surface)
	wp.Dark = dark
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
			st := termStyleOf(cell, sess, sel, row.row, c, wp, tok, dark, hits)
			key := st.key()
			start := c
			text := make([]rune, 0, 16)
			text = append(text, cell.ch)
			wsum := int(cell.width)
			c++
			for c < cols && c < len(cells) {
				nx := cells[c]
				if nx.width == 0 {
					c++
					continue
				}
				nst := termStyleOf(nx, sess, sel, row.row, c, wp, tok, dark, hits)
				if !nx.widthEqual(key, nst) {
					break
				}
				text = append(text, nx.ch)
				wsum += int(nx.width)
				c++
			}
			runW := int32(wsum) * charW
			rect := box(textX+int32(start)*charW, ly, runW, lineH)
			if d.app.settings.SSHKeywordHighlight && sess.altGrid == nil && !st.selected {
				defaultFg := termResolveColor(termColor{}, wp, tok, dark)
				if st.fg == defaultFg {
					if kc, ok := termKeywordColor(string(text), wp, dark); ok {
						st.fg = kc
					}
				}
			}
			if st.bg != wp.Surface || st.selected {
				p.fillRect(dc, rect, st.bg)
			}
			if !st.hidden && strings.TrimSpace(string(text)) != "" {
				drawNativeText(dc, rect, font, st.fg, string(text), dtNoPrefix)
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
				// 失焦但会话已连接：画常亮实心方块提示位置。
				d.paintTermCursor(dc, rect, tok.Accent)
			}
		}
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
