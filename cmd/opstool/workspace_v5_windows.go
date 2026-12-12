package main

// workspace_v5_windows.go · SQL 右侧工作区（编辑器卡片 + 结果卡片）原型重构。
//
// 外层画布 bg + 12px 内边距、两张 10px 圆角卡片、12px 间隔与拖拽分隔条；
// 结果顶栏计数胶囊/摘要/复制、底部统计条、空状态垂直排版。
// 圆角与胶囊全部走 GDI+ 抗锯齿，卡片内容用圆角裁剪避免覆盖边框。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

// wsPalette 是工作区令牌（与对象浏览器 v4 同源，补充 bg / cyan）。
type wsPalette struct {
	Bg, Surface, Surface2, Surface3, Surface4 uint32
	Border, BorderStrong                      uint32
	Text, Text2, Text3                        uint32
	Disabled                                  uint32
	Accent, AccentHover, AccentPressed        uint32
	AccentSoft, AccentText, AccentOnFill      uint32
	Cyan, RedHard, Green                      uint32
	Dark                                      bool
}

func (d *nativeWindow) ws() wsPalette {
	var pal wsPalette
	if d.app != nil && d.app.theme.dark {
		pal = wsPalette{Bg: rgb(0x0E, 0x12, 0x18), Surface: rgb(0x16, 0x1B, 0x23),
			Surface2: rgb(0x1B, 0x21, 0x2A), Surface3: rgb(0x20, 0x27, 0x33), Surface4: rgb(0x26, 0x2E, 0x3B),
			Border: rgb(0x25, 0x2D, 0x3A), BorderStrong: rgb(0x33, 0x3D, 0x4D),
			Text: rgb(0xE4, 0xE9, 0xF1), Text2: rgb(0x9B, 0xA7, 0xB8), Text3: rgb(0x6B, 0x76, 0x88), Disabled: rgb(0x5A, 0x66, 0x7C),
			Cyan: rgb(0x4D, 0xD0, 0xE1), RedHard: rgb(0xF8, 0x51, 0x49), Green: rgb(0x3F, 0xB9, 0x50), Dark: true}
	} else {
		pal = wsPalette{Bg: rgb(0xEC, 0xEF, 0xF4), Surface: rgb(0xFF, 0xFF, 0xFF),
			Surface2: rgb(0xF8, 0xF9, 0xFB), Surface3: rgb(0xF1, 0xF3, 0xF7), Surface4: rgb(0xE9, 0xED, 0xF3),
			Border: rgb(0xD8, 0xDE, 0xE9), BorderStrong: rgb(0xCB, 0xD5, 0xE1),
			Text: rgb(0x11, 0x18, 0x27), Text2: rgb(0x4B, 0x55, 0x63), Text3: rgb(0x6B, 0x72, 0x80), Disabled: rgb(0x9C, 0xA3, 0xAF),
			Cyan: rgb(0x0E, 0x74, 0x90), RedHard: rgb(0xDC, 0x26, 0x26), Green: rgb(0x16, 0xA3, 0x4A)}
	}
	dark := d != nil && d.app != nil && d.app.theme.dark
	a := accentScaleFor(dark, AccentIndigo)
	pal.Accent, pal.AccentHover, pal.AccentPressed = a.accent, a.hover, a.pressed
	pal.AccentSoft, pal.AccentText, pal.AccentOnFill = a.soft, a.text, rgb(0xFF, 0xFF, 0xFF)
	if d != nil && d.app != nil {
		t := d.activeTheme()
		pal.Accent, pal.AccentHover, pal.AccentPressed = t.Accent, t.AccentHover, t.AccentPressed
		pal.AccentSoft, pal.AccentText, pal.AccentOnFill = t.AccentSoft, t.AccentText, t.AccentOnFill
	}
	return pal
}

// wsCard 填充工作区面板底色。外层容器贴边平铺，不再绘制圆角与描边。
func (d *nativeWindow) wsCard(dc uintptr, r wapi.RECT, pal wsPalette) {
	d.painter.fillRect(dc, r, pal.Surface)
}

// idePaneFill 填充无外框分栏面板；side=true 使用侧栏底色，false 使用主工作区底色。
func (d *nativeWindow) idePaneFill(dc uintptr, r wapi.RECT, pal wsPalette, side bool) {
	if side {
		d.painter.fillRect(dc, r, d.ideSideBg())
		return
	}
	d.painter.fillRect(dc, r, d.ideMainBg())
}

// ideSideBg 返回左侧浏览器面板底色：亮色为极浅中性灰，暗色比主区更深一阶。
func (d *nativeWindow) ideSideBg() uint32 {
	if d != nil && d.app != nil && d.app.theme.dark {
		return rgb(0x11, 0x15, 0x1C)
	}
	return rgb(0xF7, 0xF8, 0xFA)
}

// ideMainBg 返回右侧主工作区底色：亮色纯白，暗色为编辑器主底色。
func (d *nativeWindow) ideMainBg() uint32 {
	if d != nil && d.app != nil && d.app.theme.dark {
		return rgb(0x16, 0x1B, 0x23)
	}
	return rgb(0xFF, 0xFF, 0xFF)
}

// ideSidePanel 返回左侧浏览器面板调色板：Surface 取侧栏底色，行底色与面板保持一致。
func (d *nativeWindow) ideSidePanel() v4Palette {
	pal := d.v4Panel()
	pal.Surface = d.ideSideBg()
	return pal
}

// ideSearchFill 返回侧栏搜索框内底色：亮色为纯白（与浅灰侧栏形成内凹层次），
// 暗色沿用 Surface3。自绘外壳与原生 EDIT 背景必须消费同一入口。
func (d *nativeWindow) ideSearchFill() uint32 {
	if d != nil && d.app != nil && d.app.theme.dark {
		return d.v4Panel().Surface3
	}
	return rgb(0xFF, 0xFF, 0xFF)
}

// ideDividerHitHalf 返回分割线不可见命中热区的半宽（逻辑像素）。
func ideDividerHitHalf() int32 { return 4 }

// ideSidebarDefaultWidth 返回 SQL / API / SSH 共用的侧栏默认宽度（逻辑像素）。
func (d *nativeWindow) ideSidebarDefaultWidth(body wapi.RECT) int32 {
	if d.unpx(body.Right-body.Left) < sidebarCompactAt {
		return sidebarCompact
	}
	return sidebarDefault
}

// ideDividerHitRect 以分割线位置 pos 为中心返回热区矩形。
// vertical=true 时 pos 为 x、from/to 为 y 范围；否则 pos 为 y、from/to 为 x 范围。
func (d *nativeWindow) ideDividerHitRect(pos, from, to int32, vertical bool) wapi.RECT {
	half := d.px(ideDividerHitHalf())
	if vertical {
		return wapi.RECT{Left: pos - half + 1, Top: from, Right: pos + half + 1, Bottom: to}
	}
	return wapi.RECT{Left: from, Top: pos - half + 1, Right: to, Bottom: pos + half + 1}
}

// paintIDEDivider 绘制 1px 中性分割线；悬停或拖拽时高亮为 2~3px 主题色线。
func (d *nativeWindow) paintIDEDivider(dc uintptr, pos, from, to int32, vertical, active bool) {
	if to <= from || dc == 0 {
		return
	}
	p := d.painter
	pal := d.ws()
	if !active {
		if vertical {
			p.vLine(dc, pos, from, to-from, pal.Border)
		} else {
			p.hLine(dc, from, pos, to-from, pal.Border)
		}
		return
	}
	width := max32(2, d.px(2))
	if d.px(3) > width && d.dpi >= 144 {
		width = d.px(3)
	}
	if vertical {
		p.fillRect(dc, wapi.RECT{Left: pos - width/2 + 1, Top: from, Right: pos - width/2 + 1 + width, Bottom: to}, pal.Accent)
		return
	}
	p.fillRect(dc, wapi.RECT{Left: from, Top: pos - width/2 + 1, Right: to, Bottom: pos - width/2 + 1 + width}, pal.Accent)
}

// clipRoundRect 把后续绘制裁剪到圆角矩形内，返回恢复函数。
func clipRoundRect(dc uintptr, r wapi.RECT, radius int32) func() {
	saved, _, _ := gdiSaveDC.Call(dc)
	if saved == 0 {
		return func() {}
	}
	if region, _, _ := popupCreateRoundRgn.Call(uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom),
		uintptr(radius*2), uintptr(radius*2)); region != 0 {
		gdiExtSelectClipRgn.Call(dc, region, 5 /*RGN_COPY*/)
		deleteObject.Call(region)
	}
	return func() { gdiRestoreDC.Call(dc, saved) }
}

// wsPill 绘制圆角计数胶囊。
func (d *nativeWindow) wsPill(dc uintptr, r wapi.RECT, bg, fg uint32, text string) {
	p := d.painter
	aaFillRoundRect(dc, p, r, (r.Bottom-r.Top)/2, bg)
	p.textCenter(dc, r, p.status, fg, text)
}

// wsGhostButton 绘制工具栏幽灵按钮（无背景，Hover 才出现底色与细边框）。
func (d *nativeWindow) wsGhostButton(dc uintptr, r wapi.RECT, label string, enabled bool, danger bool, pal wsPalette) {
	p := d.painter
	fg := pal.Text2
	if !enabled {
		fg = pal.Text3
	}
	if d.hoverIn(r) && enabled {
		bg := pal.Surface3
		if danger {
			bg = rgb(0xFC, 0xE9, 0xEC)
			fg = rgb(0xDC, 0x26, 0x26)
		}
		aaFillRoundRect(dc, p, r, d.px(6), bg)
		aaStrokeRoundRect(dc, p, r, d.px(6), pal.Border, 1)
	}
	p.textCenter(dc, r, p.table, fg, label)
}

// paintSQLSplitterHandle 仅保留给仍使用宽间隙的 SFTP 抽屉内部分隔。
func (d *nativeWindow) paintSQLSplitterHandle(dc uintptr, gap wapi.RECT, pal wsPalette, vertical, dragging bool) {
	color := pal.BorderStrong
	w, h := d.px(32), d.px(3)
	if d.hoverIn(gap) || dragging {
		color = pal.Accent
		w, h = d.px(40), d.px(4)
	}
	if vertical {
		w, h = h, w
	}
	w, h = min(w, gap.Right-gap.Left), min(h, gap.Bottom-gap.Top)
	if w <= 0 || h <= 0 {
		return
	}
	cx, cy := (gap.Left+gap.Right)/2, (gap.Top+gap.Bottom)/2
	aaFillRoundRect(dc, d.painter, box(cx-w/2, cy-h/2, w, h), d.px(2), color)
}

// wsFooter 绘制结果面板底部统计条。
func (d *nativeWindow) wsFooter(dc uintptr, r wapi.RECT, s *session, pal wsPalette) {
	p := d.painter
	p.fillRect(dc, r, pal.Surface2)
	p.hLine(dc, r.Left, r.Top, r.Right-r.Left, pal.Border)
	left := "就绪 · 暂无结果"
	rows, pages, page := 0, 1, 1
	if s != nil && s.result != nil && s.result.status == statusDone {
		rows = s.result.eivedRows
		per := resultPageSize
		pages = max(1, (rows+per-1)/per)
		page = min(pages, max(1, s.view.page+1))
		left = fmt.Sprintf("共 %s 行 · 第 %d 页 / 共 %d 页 · 每页 %d 行",
			formatCount(int64(rows)), page, pages, per)
	}
	p.textLeft(dc, box(r.Left+d.px(16), r.Top, (r.Right-r.Left)/2, r.Bottom-r.Top), p.status, pal.Text3, left)
	label := "只读保护："
	lw := textWidth(dc, p.status, label)
	x := r.Right - d.px(16) - lw - textWidth(dc, p.bodyStrong, "开启")
	p.textLeft(dc, box(x, r.Top, lw, r.Bottom-r.Top), p.status, pal.Text3, label)
	p.textLeft(dc, box(x+lw, r.Top, d.px(40), r.Bottom-r.Top), p.bodyStrong, pal.Text3, "开启")
}

// wsToolbarStatus 返回工具栏右侧状态文本（编码 · 换行 · 行列）。
func (d *nativeWindow) wsToolbarStatus() string {
	eol := "LF"
	ln, col := 1, 1
	if pane, ok := d.panes[d.sessionID()]; ok && pane != nil {
		ln, col = pane.CaretLineCol()
		if pane.EOLMode() == 0 { // SC_EOL_CRLF
			eol = "CRLF"
		}
	}
	return strings.Join([]string{"UTF-8", eol, fmt.Sprintf("第 %d 行, 第 %d 列", ln, col)}, " · ")
}

// GDI 路径裁剪入口（SelectClipPath 后的填充会落在圆角内）。
var (
	gdiBeginPath  = gdi32.NewProc("BeginPath")
	gdiEndPath    = gdi32.NewProc("EndPath")
	gdiSelectClip = gdi32.NewProc("SelectClipPath")
)

// aaStrokeDashedRoundRect 虚线圆角描边（新建页签的 + 按钮）。
func aaStrokeDashedRoundRect(dc uintptr, p nativePainter, r wapi.RECT, radius int32, stroke uint32, width int32) {
	g, release := aaGraphics(dc)
	if g == 0 {
		p.roundFrame(dc, r, radius, stroke, width)
		return
	}
	defer release()
	path := aaRoundRectPath(float32(r.Left)+0.5, float32(r.Top)+0.5, float32(r.Right-r.Left)-1, float32(r.Bottom-r.Top)-1, float32(radius))
	if path == 0 {
		p.roundFrame(dc, r, radius, stroke, width)
		return
	}
	defer gdipDeletePath.Call(path)
	var pen uintptr
	if ok, _, _ := gdipCreatePen1.Call(uintptr(argb(stroke)), uintptrOfFloat(float32(width)), 2, uintptrOfPtr(&pen)); ok != 0 || pen == 0 {
		p.roundFrame(dc, r, radius, stroke, width)
		return
	}
	defer gdipDeletePen.Call(pen)
	gdipSetPenDashStyle.Call(pen, 1) // DashStyleDash
	gdipDrawPath.Call(g, pen, path)
}

// aaFillRoundRectGradient 纵向渐变填充圆角矩形（执行主按钮）。
func aaFillRoundRectGradient(dc uintptr, p nativePainter, r wapi.RECT, radius int32, from, to uint32) {
	g, release := aaGraphics(dc)
	if g == 0 {
		p.roundRect(dc, r, radius, from)
		return
	}
	defer release()
	path := aaRoundRectPath(float32(r.Left)+0.5, float32(r.Top)+0.5, float32(r.Right-r.Left)-1, float32(r.Bottom-r.Top)-1, float32(radius))
	if path == 0 {
		p.roundRect(dc, r, radius, from)
		return
	}
	defer gdipDeletePath.Call(path)
	var brush uintptr
	// 竖直渐变：起点 (0,Top)、终点 (0,Bottom)。
	pt1 := [2]float32{0, float32(r.Top)}
	pt2 := [2]float32{0, float32(r.Bottom)}
	if ok, _, _ := gdipCreateLineBrush.Call(uintptrOfPtr(&pt1[0]), uintptrOfPtr(&pt2[0]),
		uintptr(argb(from)), uintptr(argb(to)), 0 /*WrapModeTile*/, uintptrOfPtr(&brush)); ok != 0 || brush == 0 {
		p.roundRect(dc, r, radius, from)
		return
	}
	defer gdipDeleteBrush.Call(brush)
	gdipFillPath.Call(g, brush, path)
}

// copyResultTSV 把当前结果首页复制为 TSV（表头 + 当前页行）。
func (d *nativeWindow) copyResultTSV() {
	s := d.app.currentSession()
	if s == nil || s.result == nil || s.result.raw == nil {
		d.setToast("暂无可复制的结果")
		return
	}
	res := s.result.raw
	var b strings.Builder
	labels := make([]string, len(res.Columns))
	for i, col := range res.Columns {
		labels[i] = col.Name
	}
	b.WriteString(strings.Join(labels, "\t"))
	b.WriteByte('\n')
	limit := min(len(res.Rows), resultPageSize)
	for i := 0; i < limit; i++ {
		row := res.Rows[i]
		fields := make([]string, len(res.Columns))
		for j := range res.Columns {
			if j < len(row) {
				fields[j] = strings.ReplaceAll(row[j].Text, "\t", " ")
			}
		}
		b.WriteString(strings.Join(fields, "\t"))
		b.WriteByte('\n')
	}
	if clipboardWriter(d.hwnd, b.String()) {
		d.setToast(fmt.Sprintf("已复制 %d 行", limit))
	} else {
		d.setToast("无法写入剪贴板，请重试")
	}
}

// paintRunButtonFinal 在整帧末尾重绘执行主按钮，避免被后续历史路径覆盖。
func (d *nativeWindow) paintRunButtonFinal(dc uintptr, l layout) {
	s := d.app.currentSession()
	if s == nil {
		return
	}
	pal := d.ws()
	p, px := d.painter, d.px
	bar := l.sessionBar
	runH := px(28)
	runW := px(78)
	runR := box(bar.Right-px(10)-runW, bar.Top+(bar.Bottom-bar.Top-runH)/2, runW, runH)
	enabled := d.app.runningSession == -1
	fill := pal.Accent
	if d.mouseDown && d.hoverIn(runR) {
		fill = pal.AccentPressed
	} else if d.hoverIn(runR) {
		fill = pal.AccentHover
	}
	if !enabled {
		fill = pal.Surface3
	}
	aaFillRoundRect(dc, p, runR, px(7), fill)
	aaStrokeRoundRect(dc, p, runR, px(7), blendColor(fill, rgb(0, 0, 0), 0.22), 1)
	ink := rgb(0xFF, 0xFF, 0xFF)
	label := "执行"
	if s.status == statusRunning || s.status == statusConnecting {
		label, ink = "执行中…", rgb(0xFF, 0xFF, 0xFF)
	}
	if !enabled {
		ink = pal.Text3
	}
	tri := box(runR.Left+px(13), (runR.Top+runR.Bottom)/2-px(5), px(10), px(10))
	aaFillPolygon(dc, []wapi.POINT{{X: tri.Left, Y: tri.Top}, {X: tri.Left, Y: tri.Bottom}, {X: tri.Right, Y: (tri.Top + tri.Bottom) / 2}}, ink)
	p.textLeft(dc, box(tri.Right+px(6), runR.Top, runR.Right-tri.Right-px(8), runH), p.bodyStrong, ink, label)
	if enabled {
		d.hits.addFocus(runR, act("run", "", 0), "执行查询")
	}
	d.uiaSQL.run = runR
}

// aaFillRectGradient 纵向渐变填充直角矩形（表头 thead-bg）。
func aaFillRectGradient(dc uintptr, r wapi.RECT, from, to uint32) {
	g, release := aaGraphics(dc)
	if g == 0 {
		return
	}
	defer release()
	path := aaRoundRectPath(float32(r.Left), float32(r.Top), float32(r.Right-r.Left), float32(r.Bottom-r.Top), 0)
	if path == 0 {
		return
	}
	defer gdipDeletePath.Call(path)
	var brush uintptr
	pt1 := [2]float32{0, float32(r.Top)}
	pt2 := [2]float32{0, float32(r.Bottom)}
	if ok, _, _ := gdipCreateLineBrush.Call(uintptrOfPtr(&pt1[0]), uintptrOfPtr(&pt2[0]),
		uintptr(argb(from)), uintptr(argb(to)), 0, uintptrOfPtr(&brush)); ok != 0 || brush == 0 {
		return
	}
	defer gdipDeleteBrush.Call(brush)
	gdipFillPath.Call(g, brush, path)
}

// wsTableHeadColors 返回表头渐变两端色（浅/深主题）。
func (d *nativeWindow) wsTableHeadColors() (from, to uint32) {
	if d.app.theme.dark {
		return rgb(0x1B, 0x21, 0x2A), rgb(0x18, 0x1E, 0x26)
	}
	return rgb(0xFA, 0xFB, 0xFD), rgb(0xF8, 0xF9, 0xFB)
}
