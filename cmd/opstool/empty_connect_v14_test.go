package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV14EmptyStateConnectsAndExpands(t *testing.T) {
	d, _ := v4TestSession()
	d.painter = newNativePainter(96, newTheme(false))
	d.app.theme = newTheme(false)
	d.explorerV4 = true
	d.app.sessions = nil
	d.app.active = -1
	d.emptyExplorer = nil
	d.explorerAction(act("explorer-select-conn", "pg1", -1))
	if len(d.app.sessions) != 0 {
		t.Fatal("空态建连不应创建标签")
	}
	if d.emptyExplorer == nil {
		t.Fatal("空态对象浏览器会话未建立")
	}
	root := d.emptyExplorer.explorer.nodes[explorerRootID("pg1")]
	if root == nil || !root.open {
		t.Fatalf("连接未被展开: %+v", root)
	}
	if d.explorerSelectedNode.ConnID != "pg1" {
		t.Fatalf("连接上下文未更新: %+v", d.explorerSelectedNode)
	}
	l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)})
	if !l.sqlEmpty {
		t.Fatal("空态被意外退出")
	}
}
