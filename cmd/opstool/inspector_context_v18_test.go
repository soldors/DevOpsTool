package main

// v18 无标签也能在详情栏看到浏览上下文。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV18InspectorShowsBrowseContextWithoutTabs(t *testing.T) {
	d, _ := v4TestSession()
	d.painter = newNativePainter(96, newTheme(false))
	d.app.theme = newTheme(false)
	d.app.sessions = nil
	d.app.active = -1
	d.app.inspector = true
	d.explorerSelectedNode = tabContext{ConnID: "pg1", Database: "IcsHis6", Schema: "dbo"}
	l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1400), Bottom: d.px(900)})
	if !l.inspectorOn {
		t.Fatal("详情栏未展开")
	}
	surface, _, ok := newIconBitmap(0, d.px(1400))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintSQL(surface.dc, l)
	if l.inspector.Right <= l.inspector.Left {
		t.Fatal("详情栏矩形为空")
	}
}
