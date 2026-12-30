package main

import "testing"

func TestV21ConnectionMenuItems(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	if s.assetID == "" {
		s.assetID = "pg1"
	}
	root := s.explorer.nodes[explorerRootID(s.assetID)]
	if root == nil {
		root = &explorerNode{id: explorerRootID("pg1"), asset: "pg1", label: "1"}
		s.explorer.nodes[root.id] = root
	}
	items := d.explorerMenuItems(s, root)
	want := map[string]bool{"编辑连接…": false, "删除连接…": false, "新建查询": false}
	for _, it := range items {
		if _, ok := want[it.label]; ok {
			want[it.label] = true
		}
		if it.label == "删除连接" && !it.danger {
			t.Fatal("删除连接应为危险项")
		}
	}
	for label, found := range want {
		if !found {
			t.Fatalf("连接菜单缺少 %q: %+v", label, items)
		}
	}
}
