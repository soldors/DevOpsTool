package main

import (
	"strings"
	"testing"

	"opstool/internal/core/browse"
)

func TestV27MenuHeaderAndSections(t *testing.T) {
	d, s, _ := completionTestWindow(t)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	n := &explorerNode{id: "t", asset: "pg1", label: "2023年明细1",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Schema: "dbo", Name: "2023年明细1"}}
	d.showExplorerMenu(s, n, act("explorer-node", n.id, s.id), nil)
	if !strings.Contains(d.explorerMenu.header, "表 · 2023年明细1") {
		t.Fatalf("缺少顶部目标标题: %q", d.explorerMenu.header)
	}
	sections := 0
	for _, it := range d.explorerMenu.items {
		if it.section {
			sections++
		}
	}
	if sections < 3 {
		t.Fatalf("分组小标题过少: %d", sections)
	}
	d.explorerMenuClose()
}

func TestV27KeyboardSkipsSectionRows(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.explorerMenu = explorerMenuState{open: true, focus: -1, hover: -1, items: []explorerMenuEntry{
		{section: true, label: "分组"},
		{label: "预览前 100 行", kind: "preview100"},
		{sep: true},
		{label: "刷新", kind: "refresh"},
	}}
	d.explorerMenuKey(vkDown)
	if d.explorerMenu.focus != 1 {
		t.Fatalf("键盘导航未跳过分组标题: focus=%d", d.explorerMenu.focus)
	}
	d.explorerMenu = explorerMenuState{}
}
