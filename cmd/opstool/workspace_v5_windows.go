package main

// workspace_v5_windows.go · SQL 右侧工作区（编辑器卡片 + 结果卡片）原型重构。
//
// 外层画布 bg + 12px 内边距、两张 10px 圆角卡片、12px 间隔与拖拽分隔条；
// 结果顶栏计数胶囊/摘要/复制、底部统计条、空状态垂直排版。
// 圆角与胶囊全部走 GDI+ 抗锯齿，卡片内容用圆角裁剪避免覆盖边框。

import (
	"fmt"
	"math"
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
	pal := workspacePalette(d.app != nil && d.app.theme.dark)
	t := d.activeTheme()
	pal.Accent, pal.AccentHover, pal.AccentPressed = t.Accent, t.AccentHover, t.AccentPressed
	pal.AccentSoft, pal.AccentText, pal.AccentOnFill = t.AccentSoft, t.AccentText, t.AccentOnFill
	return pal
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
func (d *nativeWindow) ideSideBg() uint32 { return d.activeTheme().SidebarSurface }

// ideMainBg 返回右侧主工作区底色：亮色纯白，暗色为编辑器主底色。
func (d *nativeWindow) ideMainBg() uint32 { return d.activeTheme().WorkspaceSurface }

// ideSidePanel 返回左侧浏览器面板调色板：Surface 取侧栏底色，行底色与面板保持一致。
func (d *nativeWindow) ideSidePanel() v4Palette {
	pal := d.v4Panel()
	pal.Surface = d.ideSideBg()
	return pal
}

// ideSearchFill 返回侧栏搜索框内底色：亮色为纯白（与浅灰侧栏形成内凹层次），
// 暗色沿用 Surface3。自绘外壳与原生 EDIT 背景必须消费同一入口。
func (d *nativeWindow) ideSearchFill() uint32 { return d.activeTheme().Search }

type sidebarSegment struct {
	label string
	icon  func(uintptr, wapi.RECT, uint32)
	act   action
}

func v4FavoriteSegmentIcon(dc uintptr, r wapi.RECT, ink uint32) {
	v4StarIcon(dc, r, ink, false)
}

func (d *nativeWindow) paintSidebarSegments(dc uintptr, side, footer wapi.RECT, pal v4Palette, active int, tabs [3]sidebarSegment) {
	p, px := d.painter, d.px
	p.fillRect(dc, footer, pal.Surface2)
	p.hLine(dc, footer.Left, footer.Top, footer.Right-footer.Left, d.activeTheme().Border)
	outer := d.v4TabRect(side, 0)
	outer.Right = d.v4TabRect(side, len(tabs)-1).Right
	aaFillRoundRect(dc, p, outer, px(RadiusMenu), pal.Surface3)
	aaStrokeRoundRect(dc, p, outer, px(RadiusMenu), pal.BorderStrong, HairlineWidth)
	font := p.font(FontBody)
	for i, tab := range tabs {
		segment := d.v4TabRect(side, i)
		fg := pal.Text2
		pill := insetRect(segment, px(2), px(2))
		if i == active {
			fg = pal.AccentText
			surface := d.activeTheme().SegmentActive
			aaFillRoundRect(dc, p, box(pill.Left, pill.Top+1, pill.Right-pill.Left, pill.Bottom-pill.Top), px(RadiusControl), pal.Border)
			aaFillRoundRect(dc, p, pill, px(RadiusControl), surface)
		} else if d.hoverIn(segment) {
			aaFillRoundRect(dc, p, pill, px(RadiusControl), pal.Surface4)
		}
		textW := textWidth(dc, font, tab.label)
		iconW, gap := px(IconGridSize), px(5)
		contentW := textW + iconW + gap
		if contentW+px(8) <= segment.Right-segment.Left {
			x := (segment.Left + segment.Right - contentW) / 2
			icon := box(x, (segment.Top+segment.Bottom-iconW)/2, iconW, iconW)
			tab.icon(dc, icon, fg)
			p.textLeft(dc, box(icon.Right+gap, segment.Top, segment.Right-icon.Right-gap, segment.Bottom-segment.Top), font, fg, tab.label)
		} else {
			p.textCenter(dc, segment, font, fg, tab.label)
		}
		d.hits.addFocus(segment, tab.act, tab.label)
	}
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

// paintIDEDivider 绘制 1px 中性分割线；悬停或拖拽时高亮为 3px 主题色线。
func (d *nativeWindow) paintIDEDivider(dc uintptr, pos, from, to int32, vertical, active bool) {
	if to <= from || dc == 0 {
		return
	}
	p := d.painter
	pal := d.activeTheme()
	if !active {
		if vertical {
			p.vLine(dc, pos, from, to-from, pal.PaneDivider)
		} else {
			p.hLine(dc, from, pos, to-from, pal.PaneDivider)
		}
		return
	}
	const width = PaneHoverWidth
	if vertical {
		p.fillRect(dc, box(pos-(width-1)/2, from, width, to-from), pal.PaneDividerHover)
		return
	}
	p.fillRect(dc, box(from, pos-(width-1)/2, to-from, width), pal.PaneDividerHover)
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
		procDeleteObject.Call(region)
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
			bg = d.activeTheme().DangerBg
			fg = pal.RedHard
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

// aaStrokeDashedRoundRect paints the dashed outline with the same round caps as icon strokes.
func aaStrokeDashedRoundRect(dc uintptr, _ nativePainter, r wapi.RECT, radius int32, stroke uint32, width int32) {
	if dc == 0 || blockedRect(r) || width <= 0 {
		return
	}
	inset := float64(width) / 2
	path := iconRoundedOutline(float64(r.Left)+inset, float64(r.Top)+inset,
		float64(r.Right-r.Left)-2*inset, float64(r.Bottom-r.Top)-2*inset, float64(radius))
	path = append(path, path[0])
	dashLength := float64(width) * 3
	remaining := dashLength
	draw := true
	var dash []iconPoint
	for i := 1; i < len(path); i++ {
		a, b := path[i-1], path[i]
		length := math.Hypot(b.x-a.x, b.y-a.y)
		if length == 0 {
			continue
		}
		for offset := 0.0; offset < length; {
			take := min(remaining, length-offset)
			if draw {
				dash = append(dash,
					iconPoint{a.x + (b.x-a.x)*offset/length, a.y + (b.y-a.y)*offset/length},
					iconPoint{a.x + (b.x-a.x)*(offset+take)/length, a.y + (b.y-a.y)*(offset+take)/length})
			}
			offset += take
			remaining -= take
			if remaining <= 0.0001 {
				drawSDFPath(dc, dash, stroke, float64(width), false, false)
				dash = dash[:0]
				draw = !draw
				remaining = dashLength
			}
		}
	}
	drawSDFPath(dc, dash, stroke, float64(width), false, false)
}

// aaFillRoundRectGradient 纵向渐变填充圆角矩形（执行主按钮）。
func aaFillRoundRectGradient(dc uintptr, _ nativePainter, r wapi.RECT, radius int32, from, to uint32) {
	fillSDFRoundedGradient(dc, r, radius, from, to)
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
	aaStrokeRoundRect(dc, p, runR, px(7), blendColor(fill, themeShadow, 0.22), 1)
	ink := themeWhite
	label := "执行"
	if s.status == statusRunning || s.status == statusConnecting {
		label, ink = "执行中…", themeWhite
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
	fillSDFRoundedGradient(dc, r, 0, from, to)
}

// wsTableHeadColors 返回表头渐变两端色（浅/深主题）。
func (d *nativeWindow) wsTableHeadColors() (from, to uint32) {
	if d.app.theme.dark {
		return darkWorkspace.Surface2, themeDarkTargetBottom
	}
	return themeLightTargetTop, lightWorkspace.Surface2
}
