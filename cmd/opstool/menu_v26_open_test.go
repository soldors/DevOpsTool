package main

import (
	"testing"

	"opstool/internal/core/browse"
)

func TestV26RightClickKeepsNodeExpanded(t *testing.T) {
	d, s, _ := completionTestWindow(t)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	n := &explorerNode{id: "t1", asset: "pg1", label: "biz", open: true,
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Schema: "dbo", Name: "biz"}}
	d.showExplorerMenu(s, n, act("explorer-node", n.id, s.id), nil)
	if !n.open {
		t.Fatal("右键改变了节点展开状态")
	}
	if !d.explorerMenu.open {
		t.Fatal("右键未弹出菜单")
	}
	d.explorerMenuClose()
}
