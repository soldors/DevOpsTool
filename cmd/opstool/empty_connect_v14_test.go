package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV14EmptyStateConnectsAndExpands(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	d.explorerV4 = true
	d.app.sessions = nil
	d.app.active = -1
	d.emptyExplorer = nil
	// 新交互：单击连接行只选中（不展开、不发目录请求）；箭头/双击才连接并展开。
	d.explorerAction(act("explorer-select-conn", "pg1", -1))
	if len(d.app.sessions) != 0 {
		t.Fatal("空态建连不应创建标签")
	}
	if d.emptyExplorer == nil {
		t.Fatal("空态对象浏览器会话未建立")
	}
	root := d.emptyExplorer.explorer.nodes[explorerRootID("pg1")]
	if root == nil {
		t.Fatalf("连接根节点缺失: %+v", d.emptyExplorer.explorer.nodes)
	}
	if root.open {
		t.Fatalf("单击连接行不得展开: %+v", root)
	}
	if d.explorerSelectedNode.ConnID != "pg1" {
		t.Fatalf("连接上下文未更新: %+v", d.explorerSelectedNode)
	}
	// 箭头：展开连接。
	d.explorerAction(act("explorer-toggle-conn", "pg1", -1))
	if !d.emptyExplorer.explorer.nodes[explorerRootID("pg1")].open {
		t.Fatal("连接箭头未展开数据库列表")
	}
	l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)})
	if !l.sqlEmpty {
		t.Fatal("空态被意外退出")
	}
}
