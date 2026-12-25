package main

import "github.com/twgh/xcgui/wapi"

// 工作区文档标签统一贴底；模块各自绘制状态点、未保存标记和关闭按钮。
func (d *nativeWindow) workspaceTabRect(bar wapi.RECT, x, width int32) wapi.RECT {
	h := d.px(WorkspaceTabHeight)
	return box(x, bar.Bottom-h, width, h)
}

func (d *nativeWindow) paintWorkspaceTab(dc uintptr, tab wapi.RECT, active bool) (font uintptr, ink uint32) {
	p, pal, px := d.painter, d.ws(), d.px
	tw, th := max(0, tab.Right-tab.Left), max(0, tab.Bottom-tab.Top)
	if active {
		// 槽底融入式激活态：激活标签使用与下方工作区一致的 WorkspaceSurface，
		// 顶部圆角、底部打通标签栏分隔线，并配 2px 圆角胶囊强调指示条。
		surface := d.painter.col().WorkspaceSurface
		if tw > 0 && th > 0 {
			aaFillRoundRect(dc, p, tab, px(7), surface)
		}
		bottom := px(4)
		if th > bottom && tw > 0 {
			p.fillRect(dc, box(tab.Left, tab.Bottom-bottom, tw, bottom), surface)
		}
		drawCrispHLine(p, dc, tab.Left+px(2), tab.Top, max(0, tw-px(4)), pal.Border)
		drawCrispVLine(p, dc, tab.Left, tab.Top+px(2), max(0, th-px(2)), pal.Border)
		drawCrispVLine(p, dc, tab.Right-1, tab.Top+px(2), max(0, th-px(2)), pal.Border)
		pillH := max(1, px(WorkspaceTabAccentHeight))
		pillW := max(0, tw-2*px(WorkspaceTabAccentInset))
		if pillW > 0 && pillH > 0 {
			aaFillRoundRect(dc, p, box(tab.Left+px(WorkspaceTabAccentInset), tab.Top+1, pillW, pillH), max(1, pillH/2), pal.Accent)
		}
		return p.bodyStrong, pal.Text
	} else if d.hoverIn(tab) {
		hoverH := th - px(4)
		if tw > 0 && hoverH > 0 {
			aaFillRoundRect(dc, p, box(tab.Left, tab.Top+px(4), tw, hoverH), px(6), pal.Surface3)
		}
	}

	return p.body, pal.Text2
}
