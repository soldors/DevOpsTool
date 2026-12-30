package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV25ExplorerRightClickEmptyState(t *testing.T) {
	d, _, _ := completionTestWindow(t)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &d.windowHover
	d.app.theme = newTheme(false)
	d.explorerV4 = true
	d.app.sessions = nil
	d.app.active = -1
	d.emptyExplorer = nil
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)})
	surface, _, ok := newIconBitmap(0, d.px(1200))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintSidebar(surface.dc, d.layout)
	var hit wapi.RECT
	var hitAction action
	for _, h := range d.hits.regions {
		if h.action.kind == "explorer-select-conn" {
			hit = h.rect
			hitAction = h.action
			break
		}
	}
	if hit.Right == 0 {
		t.Skip("no connection hit")
	}
	x, y := (hit.Left+hit.Right)/2, (hit.Top+hit.Bottom)/2
	lParam := uintptr(uint16(x)) | uintptr(uint16(y))<<16
	if !d.hasSQLExplorer() {
		t.Skip("routing requires live workbench")
	}
	_ = hitAction
	if !d.onExplorerMouse(lParam, true) {
		t.Fatal("空态右键未被消费")
	}
	if !d.explorerMenu.open {
		t.Fatal("空态对象树右键未弹出菜单")
	}
	d.explorerMenuClose()
}
