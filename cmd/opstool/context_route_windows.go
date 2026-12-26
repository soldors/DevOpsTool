package main

// context_route_windows.go · 右键统一坐标转换与互斥面板路由。

import (
	"github.com/twgh/xcgui/wapi"
)

// unpackPointInt16 按有符号 16 位解包 Win32 POINT，兼容负坐标多显示器。
func unpackPointInt16(v uintptr) wapi.POINT {
	return wapi.POINT{
		X: int32(int16(v & 0xFFFF)),
		Y: int32(int16((v >> 16) & 0xFFFF)),
	}
}

func packPoint16(p wapi.POINT) uintptr {
	return uintptr(uint16(p.X)) | uintptr(uint16(p.Y))<<16
}

func (d *nativeWindow) gridSelectionClientPoint() (wapi.POINT, bool) {
	s := d.app.currentSession()
	if s == nil || s.result == nil || s.view.selMode == selNone || s.view.selRow < 0 || s.view.selCol < 0 ||
		s.view.selCol >= len(s.result.active().columns) {
		return wapi.POINT{}, false
	}
	key := s.result.active().columns[s.view.selCol].key
	for _, h := range d.hits.regions {
		if h.action.kind == "cell" && h.action.a == key && h.action.n == s.view.selRow {
			return wapi.POINT{X: (h.rect.Left + h.rect.Right) / 2, Y: (h.rect.Top + h.rect.Bottom) / 2}, true
		}
	}
	return wapi.POINT{}, false
}

func (d *nativeWindow) contextPointFromFocus() wapi.POINT {
	if d.gridFocused {
		if p, ok := d.gridSelectionClientPoint(); ok {
			return p
		}
	}
	if r, ok := d.hits.focusRect(d.focusIndex); ok {
		return wapi.POINT{X: (r.rect.Left + r.rect.Right) / 2, Y: (r.rect.Top + r.rect.Bottom) / 2}
	}
	if d.gridFocused {
		r := d.layout.results
		return wapi.POINT{X: (r.Left + r.Right) / 2, Y: (r.Top + r.Bottom) / 2}
	}
	if s := d.app.currentSession(); s != nil {
		if pane, ok := d.panes[s.id]; ok && pane != nil {
			r := pane.Bounds()
			return wapi.POINT{X: r.Left + d.px(30), Y: r.Top + d.px(30)}
		}
	}
	r := d.layout.client
	return wapi.POINT{X: (r.Left + r.Right) / 2, Y: (r.Top + r.Bottom) / 2}
}

// contextPanel 是右键互斥命中的面板。
type contextPanel int

const (
	contextPanelNone contextPanel = iota
	contextPanelResult
	contextPanelExplorer
	contextPanelEditor
	contextPanelTabs
	contextPanelInspector
)

func (d *nativeWindow) contextPanelAt(p wapi.POINT) contextPanel {
	s := d.app.currentSession()
	if s != nil && s.result != nil && s.view.resultTab == 0 &&
		inside(resultBodyRect(d.layout.results, d.px), p.X, p.Y) {
		return contextPanelResult
	}
	if (d.hasSQLExplorer() || d.explorerV4) && inside(d.v4VisibleContent(d.layout.sidebar, s), p.X, p.Y) {
		return contextPanelExplorer
	}
	if s != nil && !d.layout.sqlEmpty && inside(d.editorPaneInner(d.layout), p.X, p.Y) {
		return contextPanelEditor
	}
	if inside(d.layout.sessionBar, p.X, p.Y) {
		return contextPanelTabs
	}
	if d.layout.inspectorOn && inside(d.layout.inspector, p.X, p.Y) {
		return contextPanelInspector
	}
	return contextPanelNone
}

// routeContextMenu 仅在 mainHWND 客户区坐标系内做一次互斥分发。
// 返回 true 表示本次右键已消费，不再交给 DefWindowProc 冒泡。
func (d *nativeWindow) routeContextMenu(clientPt, screenPt wapi.POINT) bool {
	return d.routeContextMenuSource(clientPt, screenPt, false)
}

func (d *nativeWindow) routeContextMenuSource(clientPt, screenPt wapi.POINT, keyboard bool) bool {
	if d == nil || d.hwnd == 0 {
		return false
	}
	if d.app.module == moduleAPI {
		d.closeContextMenu()
		d.closeToolPopup()
		return d.showAPITabContextMenu(clientPt.X, clientPt.Y)
	}
	if d.app.module != moduleSQL {
		return false
	}
	d.closeContextMenu()
	d.closeToolPopup()

	s := d.app.currentSession()
	switch d.contextPanelAt(clientPt) {
	case contextPanelResult:
		if s == nil || s.result == nil {
			return true
		}
		if d.gridScrollbarArea(s, clientPt.X, clientPt.Y) {
			return true
		}
		if hit, ok := d.hits.at(clientPt.X, clientPt.Y); ok && hit.action.kind == "grid-col" {
			d.showColumnContextMenu(clientPt.X, clientPt.Y)
		} else if keyboard && d.gridFocused && s.view.selMode != selNone {
			// 键盘菜单键保留当前选区，只把菜单锚定在选区内。
			d.showResultContextMenuPreserveSelection(clientPt.X, clientPt.Y, true)
		} else {
			d.showResultContextMenu(clientPt.X, clientPt.Y)
		}
		return true
	case contextPanelExplorer:
		d.onExplorerMouse(packPoint16(clientPt), true)
		return true
	case contextPanelEditor:
		if s != nil {
			if pane, ok := d.panes[s.id]; ok && pane != nil {
				d.showEditorContextMenu(pane, clientPt.X, clientPt.Y, false)
			}
		}
		return true
	case contextPanelTabs:
		d.showTabContextMenu(clientPt.X, clientPt.Y)
		return true
	case contextPanelInspector:
		return true
	}
	// 面板缝隙、分割条、工具栏、状态栏等：只关闭旧菜单，绝不兜底给对象树。
	return true
}
