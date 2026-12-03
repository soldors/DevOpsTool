package main

// explorer_panel_layout_windows.go · 左侧对象浏览器顶/底栏与树区的单一布局真源。

import "github.com/twgh/xcgui/wapi"

type explorerPanelRects struct {
	header, search, tree, tabbar        wapi.RECT
	refresh, add                        wapi.RECT
	tabObject, tabFavorites, tabHistory wapi.RECT
}

func (d *nativeWindow) explorerPanelRects(rect wapi.RECT, s *session) explorerPanelRects {
	header, search, _, tabbar := d.v4Geometry(rect)
	p := d.px
	iconSize := p(24)
	newR := box(header.Right-p(10)-iconSize, header.Top+(header.Bottom-header.Top-iconSize)/2, iconSize, iconSize)
	refR := box(newR.Left-p(6)-iconSize, newR.Top, iconSize, iconSize)
	return explorerPanelRects{
		header: header, search: search, tabbar: tabbar,
		tree:         d.v4VisibleContent(rect, s),
		refresh:      refR,
		add:          newR,
		tabObject:    d.v4TabRect(rect, 0),
		tabFavorites: d.v4TabRect(rect, 1),
		tabHistory:   d.v4TabRect(rect, 2),
	}
}
