package main

// paint_sidebar_badge_windows.go · 侧栏行内驱动/协议徽标的唯一绘制入口。
//
// 与 SSH 主机行 1:1 同款：24px、圆角 RadiusControl、徽标字号、按整行高度垂直居中，
// 并在徽标右下角叠加在线状态点；状态点外圈用「当前行实际背景色」镂空描边，
// 因此在常态 / 悬停 / 选中三态与 Light / Dark 双主题下都不会露脏边。
//
// SQL 对象浏览器连接节点、SSH 主机行、追踪模块左侧连接行共用本函数，保证全应用一致。

import (
	"github.com/twgh/xcgui/wapi"
)

// sidebarBadgeRect 返回徽标矩形：按整行高度垂直居中（几何单测直接复用）。
func (d *nativeWindow) sidebarBadgeRect(row wapi.RECT, left int32) wapi.RECT {
	size := d.px(BadgeSize)
	return box(left, row.Top+(row.Bottom-row.Top-size)/2, size, size)
}

// paintSidebarBadge 绘制侧栏徽标（+ 可选右下角在线状态点），返回徽标矩形。
//
// ring 必须是该行此刻的真实底色（常态 pal.Surface / 悬停 pal.Surface3 /
// 选中 pal.AccentSoft），这样状态点的镂空描边与行背景严丝合缝。
func (d *nativeWindow) paintSidebarBadge(dc uintptr, row wapi.RECT, left int32, label string,
	color uint32, ring uint32, dot uint32, dotOn bool) wapi.RECT {
	px, p := d.px, d.painter
	r := d.sidebarBadgeRect(row, left)
	aaFillRoundRect(dc, p, r, px(RadiusControl), color)
	p.textCenter(dc, r, p.badge, themeWhite, label)
	if dotOn && dot != 0 {
		// 1:1 复用 SSH：外圈 5px 行底色镂空，内圈 3px 状态色。
		cx, cy := r.Right-px(1), r.Bottom-px(1)
		aaCircleFill(dc, cx, cy, px(5), ring)
		aaCircleFill(dc, cx, cy, px(3), dot)
	}
	return r
}

// paintSidebarBadgeOnly 只画徽标本体（无状态点），供不需要在线指示的行使用。
func (d *nativeWindow) paintSidebarBadgeOnly(dc uintptr, row wapi.RECT, left int32, label string, color uint32) wapi.RECT {
	return d.paintSidebarBadge(dc, row, left, label, color, 0, 0, false)
}

func (d *nativeWindow) paintSidebarMore(dc uintptr, row wapi.RECT, fill uint32, pal v4Palette) wapi.RECT {
	p, px := d.painter, d.px
	more := box(row.Right-px(31), (row.Top+row.Bottom-px(22))/2, px(23), px(22))
	moreFill := blendColor(fill, pal.Text3, 0.08)
	if d.hoverIn(more) {
		moreFill = blendColor(fill, pal.Text3, 0.19)
	}
	aaFillRoundRect(dc, p, more, px(5), moreFill)
	for offset := int32(-4); offset <= 4; offset += 4 {
		aaCircleFill(dc, (more.Left+more.Right)/2+px(offset), (more.Top+more.Bottom)/2, px(1), pal.Text3)
	}
	return more
}
