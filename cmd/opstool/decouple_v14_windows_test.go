package main

// v14 浏览/查询解耦：点树不改标签、空态不建标签、工具栏独立拉库。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core/browse"
)

func TestV14TreeClickDoesNotMutateActiveTab(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	d.explorerV4 = true
	s.assetID, s.browse, s.queryDatabase = "pg1", "pg1", "IcsHis6"
	root := s.explorer.nodes[explorerRootID("pg1")]
	root.open = true
	if len(root.children) == 0 {
		t.Skip("no child node")
	}
	other := root.children[0]
	d.explorerAction(act("explorer-node", other, s.id))
	if s.assetID != "pg1" || s.queryDatabase != "IcsHis6" {
		t.Fatalf("单击对象树改动了活动标签上下文: asset=%q db=%q", s.assetID, s.queryDatabase)
	}
}

func TestV14EmptyTreeClickKeepsEmptyState(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	d.explorerV4 = true
	d.app.sessions = nil
	d.app.active = -1
	d.emptyExplorer = &session{id: -1, view: defaultView()}
	d.emptyExplorer.explorer.nodes = map[string]*explorerNode{}
	root := &explorerNode{id: explorerRootID("pg1"), asset: "pg1", label: "1", open: true}
	d.emptyExplorer.explorer.nodes[root.id] = root
	db := &explorerNode{id: root.id + "/db", asset: "pg1", parent: root.id, label: "IcsHis6",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerDatabase, Name: "IcsHis6"}}
	d.emptyExplorer.explorer.nodes[db.id] = db
	root.children = []string{db.id}
	d.dispatch(act("explorer-node", db.id, 0))
	if len(d.app.sessions) != 0 {
		t.Fatal("空态单击对象树不应自动创建标签")
	}
	l := d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)})
	if !l.sqlEmpty {
		t.Fatal("空态被破坏")
	}
	if d.explorerSelectedNode.ConnID != "pg1" || d.explorerSelectedNode.Database != "IcsHis6" {
		t.Fatalf("空态目标胶囊上下文未更新: %+v", d.explorerSelectedNode)
	}
}
