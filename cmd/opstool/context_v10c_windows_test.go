package main

// v10：新建查询必须同时带上连接与库（即使缓存未命中，也能从选中节点解析）。

import "testing"

func TestV10NewQueryResolvesSelectedNodeDirectly(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	root := s.explorer.nodes[explorerRootID("pg1")]
	dbID := root.children[0]
	dbLabel := s.explorer.nodes[dbID].label
	// 模拟“已点选库节点，但 explorerSelectedNode 缓存为空”。
	s.explorer.selected = dbID
	d.explorerSelectedNode = tabContext{}
	d.newQueryTab()
	ns := d.app.currentSession()
	if ns == nil || ns.id == s.id {
		t.Fatal("未创建新标签")
	}
	if ns.assetID != "pg1" {
		t.Fatalf("连接未带入: asset=%q want pg1", ns.assetID)
	}
	if ns.queryDatabase != dbLabel {
		t.Fatalf("库未带入: db=%q want %q", ns.queryDatabase, dbLabel)
	}
}
