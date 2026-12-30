package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV23ExplorerRightClickCustom(t *testing.T) {
	d, s, _ := completionTestWindow(t)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	n := &explorerNode{id: "t1", asset: "pg1", label: "biz_visit_info",
		entry: browseEntryTable()}
	d.showExplorerMenu(s, n, act("explorer-node", n.id, s.id), nil)
	if !d.explorerMenu.open {
		t.Fatal("对象树右键未使用自绘菜单")
	}
	var first explorerMenuEntry
	for _, it := range d.explorerMenu.items {
		if !it.sep && !it.section {
			first = it
			break
		}
	}
	if first.label != "预览前 100 行" || first.icon != menuIconPreview {
		t.Fatalf("表菜单首项=%q icon=%d", first.label, first.icon)
	}
	icons := map[int]bool{}
	for _, it := range d.explorerMenu.items {
		if it.icon != menuIconNone {
			icons[it.icon] = true
		}
	}
	if len(icons) < 5 {
		t.Fatalf("菜单图标过于单一: %v", icons)
	}
	d.explorerMenuClose()
}

func TestV23EditorMenuIconsDistinct(t *testing.T) {
	d, s, pane := completionTestWindow(t)
	s.assetID = "pg1"
	d.showEditorContextMenu(pane, 10, 10, false)
	icons := map[int]bool{}
	for _, it := range d.explorerMenu.items {
		if it.sep {
			continue
		}
		if it.icon == menuIconNone {
			t.Fatalf("菜单项 %q 缺少图标", it.label)
		}
		icons[it.icon] = true
	}
	if len(icons) < 8 {
		t.Fatalf("编辑器菜单图标重复过多: %d 种", len(icons))
	}
	d.explorerMenuClose()
}

func TestV23MenuFocusAutoScrollsIntoView(t *testing.T) {
	d := &nativeWindow{dpi: 96}
	d.explorerMenu = explorerMenuState{
		open: true, maxScroll: 120, focus: 1,
		rect:      wapi.RECT{Left: 0, Top: 0, Right: 200, Bottom: 100},
		itemRects: []wapi.RECT{{}, {Left: 4, Top: 130, Right: 196, Bottom: 160}},
	}
	d.explorerMenuRevealFocus()
	if d.explorerMenu.scroll == 0 {
		t.Fatal("focused off-screen item did not scroll the menu")
	}
	if d.explorerMenu.scroll > d.explorerMenu.maxScroll {
		t.Fatalf("scroll=%d beyond max=%d", d.explorerMenu.scroll, d.explorerMenu.maxScroll)
	}
}

func TestV23SubmenuScrollsWithFocus(t *testing.T) {
	d := &nativeWindow{dpi: 96}
	d.explorerMenu = explorerMenuState{
		subHwnd: 1, subMaxScroll: 208, subFocus: 9, subScroll: 0,
		subItems: []explorerMenuEntry{{label: "a"}, {label: "b"}, {label: "c"}, {label: "d"}, {label: "e"},
			{label: "f"}, {label: "g"}, {label: "h"}, {label: "i"}, {label: "j"}},
		subRect: wapi.RECT{Left: 0, Top: 0, Right: 200, Bottom: 100},
	}
	rects := d.subItemRects()
	if rects[9].Bottom <= 100 {
		t.Fatalf("test fixture should overflow: %+v", rects[9])
	}
	d.explorerSubRevealFocus()
	if d.explorerMenu.subScroll == 0 {
		t.Fatal("focused submenu item did not scroll into view")
	}
	rects = d.subItemRects()
	if rects[9].Bottom > 100 {
		t.Fatalf("focused item still below viewport: %+v", rects[9])
	}
}
