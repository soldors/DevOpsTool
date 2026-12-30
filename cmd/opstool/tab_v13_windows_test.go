package main

// v13 标签命名 / 脏状态 / 上下文原子绑定 / 工具栏连接切换不回退。

import (
	"testing"

	"opstool/internal/core/browse"
)

func TestV13NextQueryTabTitle(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.sessions = []*session{{id: 1, name: "查询 1.sql"}, {id: 2, name: "查询 3.sql"}, s}
	if got := d.nextQueryTabTitle(); got != "查询 4" {
		t.Fatalf("命名=%q want 查询 4", got)
	}
}

func TestV13SessionDirtyBaseline(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	s.text, s.savedHash = "SELECT 1", sessionTextHash("SELECT 1")
	if d.sessionDirty(s) {
		t.Fatal("未修改不应为脏")
	}
	s.text = "SELECT 2"
	if !d.sessionDirty(s) {
		t.Fatal("修改后应判定为脏")
	}
	s.savedHash = sessionTextHash("SELECT 2")
	if d.sessionDirty(s) {
		t.Fatal("保存后应恢复干净")
	}
}

func TestV13BlankTabBindsTreeContextAtomically(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	s.assetID, s.browse, s.queryDatabase, s.ctxSchema = "", "", "", ""
	dbID := s.explorer.nodes[explorerRootID("pg1")].children[0]
	n := s.explorer.nodes[dbID]
	n.entry.Kind = browse.ExplorerDatabase
	d.rememberNodeContext(s, n)
	// 浏览只更新共享上下文；标签保持未绑定。
	if d.explorerSelectedNode.ConnID != "pg1" || d.explorerSelectedNode.Database == "" {
		t.Fatalf("共享上下文未解析: %+v", d.explorerSelectedNode)
	}
	if s.assetID != "" {
		t.Fatalf("单击对象树不应改写标签连接: %q", s.assetID)
	}
}

func TestV13ToolbarConnKeepsDatabaseAndTree(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	s.assetID, s.browse, s.queryDatabase = "pg1", "pg1", "IcsHis6"
	root := s.explorer.nodes[explorerRootID("pg1")]
	root.open = true
	beforeNodes := len(s.explorer.nodes)
	beforeOpen := root.open
	d.applyToolbarConnection(s, "pg1", "master")
	if s.queryDatabase != "IcsHis6" {
		t.Fatalf("同连接切库被 master 覆盖: %q", s.queryDatabase)
	}
	if len(s.explorer.nodes) != beforeNodes || root.open != beforeOpen {
		t.Fatal("工具栏切换连接不应重载/折叠对象树")
	}
}
