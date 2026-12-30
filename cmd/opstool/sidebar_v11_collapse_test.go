package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV11CollapsedSidebarFreesWidth(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)}
	d.explorerCollapsed = false
	open := d.computeLayout(rect)
	d.explorerCollapsed = true
	closed := d.computeLayout(rect)
	if closed.sidebar.Right != closed.sidebar.Left {
		t.Fatalf("收起后侧栏宽度应归零: %+v", closed.sidebar)
	}
	if closed.sessionBar.Left >= open.sessionBar.Left {
		t.Fatalf("收起后工作区未左移: open=%d closed=%d", open.sessionBar.Left, closed.sessionBar.Left)
	}
}
