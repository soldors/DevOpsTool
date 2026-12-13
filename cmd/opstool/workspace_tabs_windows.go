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
		aaFillRoundRect(dc, p, tab, px(7), pal.Surface)
		aaLine(dc, tab.Left, tab.Top+1, tab.Right, tab.Top+1, pal.Border, 1)
		aaLine(dc, tab.Left, tab.Top+1, tab.Left, tab.Bottom, pal.Border, 1)
		aaLine(dc, tab.Right-1, tab.Top+1, tab.Right-1, tab.Bottom, pal.Border, 1)
		aaFillRoundRect(dc, p, box(tab.Left+px(WorkspaceTabAccentInset), tab.Top+1, tab.Right-tab.Left-2*px(WorkspaceTabAccentInset), px(WorkspaceTabAccentHeight)), px(1), pal.Accent)
		return p.bodyStrong, pal.Text
	} else if d.hoverIn(tab) {
		aaFillRoundRect(dc, p, box(tab.Left, tab.Top+px(3), tab.Right-tab.Left, tab.Bottom-tab.Top-px(3)), px(6), pal.Surface3)
	}

	return p.body, pal.Text2
}
