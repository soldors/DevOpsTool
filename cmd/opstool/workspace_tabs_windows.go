package main

import "github.com/twgh/xcgui/wapi"

// 工作区文档标签统一贴底；模块各自绘制状态点、未保存标记和关闭按钮。
func (d *nativeWindow) workspaceTabRect(bar wapi.RECT, x, width int32) wapi.RECT {
	h := d.px(WorkspaceTabHeight)
	return box(x, bar.Bottom-h, width, h)
}

func (d *nativeWindow) paintWorkspaceTab(dc uintptr, tab wapi.RECT, active bool) (font uintptr, ink uint32) {
	p, pal, px := d.painter, d.ws(), d.px
	if active {
		// 槽底融入式激活态：激活标签使用与下方工作区一致的 WorkspaceSurface，
		// 顶部圆角、底部打通标签栏分隔线，并配 2px 圆角胶囊强调指示条。
		surface := d.painter.col().WorkspaceSurface
		aaFillRoundRect(dc, p, tab, px(7), surface)
		bottom := px(4)
		if tab.Bottom-tab.Top > bottom {
			p.fillRect(dc, box(tab.Left, tab.Bottom-bottom, tab.Right-tab.Left, bottom), surface)
		}
		drawCrispHLine(p, dc, tab.Left+px(2), tab.Top, max(0, tab.Right-tab.Left-px(4)), pal.Border)
		drawCrispVLine(p, dc, tab.Left, tab.Top+px(2), max(0, tab.Bottom-tab.Top-px(2)), pal.Border)
		drawCrispVLine(p, dc, tab.Right-1, tab.Top+px(2), max(0, tab.Bottom-tab.Top-px(2)), pal.Border)
		pillH := px(WorkspaceTabAccentHeight)
		aaFillRoundRect(dc, p, box(tab.Left+px(WorkspaceTabAccentInset), tab.Top+1, max(0, tab.Right-tab.Left-2*px(WorkspaceTabAccentInset)), pillH), max(1, pillH/2), pal.Accent)
		return p.bodyStrong, pal.Text
	} else if d.hoverIn(tab) {
		aaFillRoundRect(dc, p, box(tab.Left, tab.Top+px(4), tab.Right-tab.Left, tab.Bottom-tab.Top-px(4)), px(6), pal.Surface3)
	}

	return p.body, pal.Text2
}
