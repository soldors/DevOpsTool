package main

// 无标签页时仍展示 v4 对象浏览器（连接列表）。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV10ExplorerV4WithoutSessions(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	d.explorerV4 = true
	d.app.sessions = nil
	d.app.active = -1
	edge := d.px(268)
	height := d.px(760)
	surface, _, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)})
	d.hits.reset()
	d.paintSidebar(surface.dc, d.layout)
	connHits := 0
	for _, h := range d.hits.regions {
		if h.action.kind == "explorer-select-conn" {
			connHits++
		}
	}
	if connHits == 0 {
		t.Fatal("无标签页时对象浏览器未展示连接列表")
	}
	// 点击连接只更新上下文，不自动新建标签（浏览/查询解耦）。
	d.explorerAction(act("explorer-select-conn", "pg1", -1))
	if len(d.app.sessions) != 0 {
		t.Fatalf("空态点击连接不应新建标签: sessions=%d", len(d.app.sessions))
	}
	if d.explorerSelectedNode.ConnID != "pg1" {
		t.Fatalf("空态点击连接未更新上下文: %+v", d.explorerSelectedNode)
	}
	_ = height
}
