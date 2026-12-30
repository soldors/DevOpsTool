package main

// v10 新建查询上下文/对象树状态保持回归。

import (
	"testing"

	"opstool/internal/core/browse"
)

func TestV10NewQueryKeepsExplorerState(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	root := s.explorer.nodes[explorerRootID("pg1")]
	dbID := root.children[0]
	dbLabel := s.explorer.nodes[dbID].label
	root.open = true
	root.loaded = true
	s.explorer.selected = dbID
	s.explorer.status = map[string]explorerHealth{"pg1": {ok: true, ms: 42}}
	d.v4SelectNode(s, dbID)
	if d.explorerSelectedNode.Database != dbLabel {
		t.Fatalf("选中库未写入共享上下文: %q want %q", d.explorerSelectedNode.Database, dbLabel)
	}
	beforeStatus := s.explorer.status["pg1"]
	d.newQueryTab()
	ns := d.app.currentSession()
	if ns == nil || ns.id == s.id {
		t.Fatal("未创建新标签")
	}
	if ns.queryDatabase != dbLabel {
		t.Fatalf("新标签绑定库错误: %q want %q", ns.queryDatabase, dbLabel)
	}
	if !ns.explorer.nodes[explorerRootID("pg1")].open {
		t.Fatal("新标签重置了对象树展开状态")
	}
	if ns.explorer.selected != dbID {
		t.Fatalf("新标签重置了选中节点: %q", ns.explorer.selected)
	}
	if h := ns.explorer.status["pg1"]; h.ms != beforeStatus.ms || !h.ok {
		t.Fatalf("新标签丢失健康状态: %+v", h)
	}
}

func TestV10DatabaseDropdownUsesCache(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.rememberDatabase("pg1", "IcsHis6")
	d.rememberDatabase("pg1", "DBTEST")
	d.rememberDatabase("pg1", "master")
	s.assetID = "pg1"
	s.queryDatabase = "IcsHis6"
	d.app.assets = append(d.app.assets, asset{id: "pg1", name: "1", driver: "SQL Server", db: "master", kind: moduleSQL})
	items := d.toolPopupItems("db")
	seen := map[string]bool{}
	for _, it := range items {
		seen[it.title] = true
	}
	for _, want := range []string{"IcsHis6", "DBTEST", "master"} {
		if !seen[want] {
			t.Fatalf("数据库下拉缺少 %s: %+v", want, items)
		}
	}
}

func TestV10FirstBindSyncsDatabase(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	s.assetID = ""
	s.queryDatabase = ""
	s.assetID = "pg1"
	want := d.app.assetFor("pg1").db
	d.syncEditorHeaderFromTab(s)
	if want == "" || s.queryDatabase != want {
		t.Fatalf("首次绑定未同步默认库: %q want %q", s.queryDatabase, want)
	}
	_ = browse.ExplorerDatabase
}
