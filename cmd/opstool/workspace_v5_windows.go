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

// wsToolbarStatus 返回 SQL 底栏编辑器状态文本（编码 · 换行 · 行列）。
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

// aaFillRoundRectGradient 纵向渐变填充圆角矩形（执行主按钮）。
func aaFillRoundRectGradient(dc uintptr, _ nativePainter, r wapi.RECT, radius int32, from, to uint32) {
	fillSDFRoundedGradient(dc, r, radius, from, to)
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
