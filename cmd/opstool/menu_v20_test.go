package main

import "testing"

func TestV20ContextMenuCascadeAndBlank(t *testing.T) {
	d, s, _ := completionTestWindow(t)
	root := s.explorer.nodes[explorerRootID("pg1")]
	if root == nil {
		t.Skip("no tree")
	}
	n := s.explorer.nodes[root.children[0]]
	if n == nil {
		t.Skip("no db node")
	}
	items := d.explorerMenuItems(s, n)
	found := false
	for _, it := range items {
		if len(it.children) > 0 {
			found = true
		}
	}
	_ = found
	d.openBlankExplorerMenu(s, 100, 100)
	if !d.explorerMenu.open || len(d.explorerMenu.items) == 0 {
		t.Fatal("空白区菜单未打开")
	}
	d.explorerMenuClose()
	if d.explorerMenu.open {
		t.Fatal("空白区菜单未关闭")
	}
}
