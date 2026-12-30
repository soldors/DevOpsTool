package main

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core/browse"
)

func TestV26SubmenuScreenRect(t *testing.T) {
	work := wapi.RECT{Left: 0, Top: 0, Right: 1000, Bottom: 700}
	menu := wapi.RECT{Left: 100, Top: 300, Right: 300, Bottom: 500}
	item := wapi.RECT{Left: 0, Top: 60, Right: 196, Bottom: 90}
	sub := submenuScreenRect(menu, item, 200, 120, work, 2)
	if sub.Left != menu.Right-2 || sub.Top != menu.Top+item.Top {
		t.Fatalf("正常展开位置错误: %+v", sub)
	}
	// 右越界：翻转到父菜单左侧。
	menu2 := wapi.RECT{Left: 850, Top: 300, Right: 990, Bottom: 500}
	sub2 := submenuScreenRect(menu2, item, 200, 120, work, 2)
	if sub2.Right > work.Right || sub2.Left >= menu2.Left {
		t.Fatalf("右越界未翻转: %+v", sub2)
	}
	// 底越界：贴底显示。
	menu3 := wapi.RECT{Left: 100, Top: 500, Right: 300, Bottom: 680}
	item3 := wapi.RECT{Left: 0, Top: 150, Right: 196, Bottom: 180}
	sub3 := submenuScreenRect(menu3, item3, 200, 160, work, 2)
	if sub3.Bottom > work.Bottom || sub3.Top != work.Bottom-160 {
		t.Fatalf("底越界未贴底: %+v", sub3)
	}
}

func flattenKinds(items []explorerMenuEntry) []string {
	var out []string
	for _, it := range items {
		if it.sep {
			continue
		}
		out = append(out, it.kind)
		out = append(out, flattenKinds(it.children)...)
	}
	return out
}

func TestV26TableMenuNoDuplicates(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	n := &explorerNode{id: "t", asset: "pg1", label: "biz_visit_info",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Schema: "dbo", Name: "biz_visit_info"}}
	items := d.explorerMenuItems(s, n)
	if len(items) == 0 {
		t.Fatal("空菜单")
	}
	// 顶层动作（排除分组标题与分割线）按分组排列且无重复。
	tops := 0
	for _, it := range items {
		if !it.sep && !it.section {
			tops++
		}
	}
	if tops < 10 {
		t.Fatalf("一级动作过少: %d", tops)
	}
	kinds := flattenKinds(items)
	seen := map[string]bool{}
	for _, k := range kinds {
		if k == "" {
			continue
		}
		if seen[k] {
			t.Fatalf("菜单动作重复 %q: %v", k, kinds)
		}
		seen[k] = true
	}
	for _, want := range []string{"preview100", "count", "table-details", "gen-update", "view-ddl", "copy-columns", "refresh-parent", "clone-table", "rename-table", "truncate-table", "drop-table"} {
		if !seen[want] {
			t.Fatalf("缺少动作 %q", want)
		}
	}
	first := ""
	for _, it := range items {
		if !it.sep && !it.section {
			first = it.label
			break
		}
	}
	if !strings.Contains(first, "预览前 100 行") {
		t.Fatal("预览项未置顶")
	}
}

func TestV26ColumnGroupMenu(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	n := &explorerNode{id: "cols", asset: "pg1", label: "列", entry: browse.ExplorerEntry{Name: "列"}}
	items := d.explorerMenuItems(s, n)
	for _, it := range items {
		if it.kind == "expand-all" || it.kind == "collapse-subtree" || it.kind == "collapse-all" {
			t.Fatalf("列目录不应包含展开/折叠项: %+v", items)
		}
	}
	if len(items) != 3 || items[0].kind != "copy-columns" || items[2].kind != "refresh" {
		t.Fatalf("列目录菜单不符: %+v", items)
	}
}

func TestV26CollapseSubtreeKeepsAncestors(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	root := &explorerNode{id: "root", asset: "pg1", open: true}
	db := &explorerNode{id: "db", asset: "pg1", parent: "root", open: true}
	tbl := &explorerNode{id: "tbl", asset: "pg1", parent: "db", open: true}
	other := &explorerNode{id: "other", asset: "pg1", parent: "root", open: true}
	root.children = []string{"db", "other"}
	db.children = []string{"tbl"}
	s.explorer.nodes = map[string]*explorerNode{"root": root, "db": db, "tbl": tbl, "other": other}
	d.collapseSubtree(s, db)
	if root.open != true {
		t.Fatal("祖先节点被误折叠")
	}
	if other.open != true {
		t.Fatal("兄弟节点被误折叠")
	}
	if db.open || tbl.open {
		t.Fatal("命中节点/子节点未折叠")
	}
}
