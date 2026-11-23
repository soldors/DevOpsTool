package main

// V601 · 对象浏览搜索/连接选择的本地处理器与绘制回归（可直接测试）。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV601SearchAppendBackspaceClear(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.app.sidebarFilter = ""
	d.sqlObjSearchAppend("ord")
	if d.app.sidebarFilter != "ord" {
		t.Fatalf("append=%q", d.app.sidebarFilter)
	}
	d.sqlObjSearchAppend("ers")
	if d.app.sidebarFilter != "orders" {
		t.Fatalf("append2=%q", d.app.sidebarFilter)
	}
	d.sqlObjSearchBackspace()
	if d.app.sidebarFilter != "order" {
		t.Fatalf("backspace=%q", d.app.sidebarFilter)
	}
	d.sqlObjSearchClear()
	if d.app.sidebarFilter != "" {
		t.Fatalf("clear=%q", d.app.sidebarFilter)
	}
}

func TestV601SearchFilteringAndNoMatch(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	// 有匹配：orders 命中 orders-prod。
	d.app.sidebarFilter = "orders"
	if !d.sqlObjSearchHasResults() {
		t.Fatal("orders should match")
	}
	// 无匹配。
	d.app.sidebarFilter = "zzz-none"
	if d.sqlObjSearchHasResults() {
		t.Fatal("zzz-none should not match")
	}
	// 清除后恢复全部。
	d.sqlObjSearchClear()
	if !d.sqlObjSearchHasResults() {
		t.Fatal("after clear should have results")
	}
}

func TestV601ObjectMatchIncludesCatalog(t *testing.T) {
	if !sqlObjObjectMatches("sales.orders", "orders") {
		t.Fatal("catalog item should match substring")
	}
	if !sqlObjObjectMatches("anything", "") {
		t.Fatal("empty filter matches all")
	}
	if sqlObjObjectMatches("sales.orders", "inventory") {
		t.Fatal("should not match")
	}
}

func TestV601SearchScopeNote(t *testing.T) {
	if sqlObjSearchScopeNote("") != "" {
		t.Fatal("empty filter should have no scope note")
	}
	if sqlObjSearchScopeNote("x") == "" {
		t.Fatal("non-empty filter should have scope note")
	}
}

// TestV601SidebarRegistersSearchHits 用内存 DC 绘制侧栏，断言搜索框与清除按钮登记了
// sql-obj-search / sql-obj-search-clear 焦点动作（供 Codex 接线输入）。
func TestV601SidebarRegistersSearchHits(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(d.dpi, d.app.theme)
	d.paintHover = &d.windowHover
	defer d.painter.release()
	dc, _, _ := getDC.Call(0)
	if dc == 0 {
		t.Skip("no DC")
	}
	defer releaseDC.Call(0, dc)

	find := func(kind string) bool {
		for i := 0; i < d.hits.focusCount(); i++ {
			if r, ok := d.hits.focusRect(i); ok && r.action.kind == kind {
				return true
			}
		}
		return false
	}
	paint := func() {
		d.hits.reset()
		l := layout{sidebar: wapi.RECT{Left: 0, Top: 46, Right: d.px(268), Bottom: d.px(860)}}
		d.paintSidebar(dc, l)
	}
	// 空搜索：有搜索框，无清除按钮。
	d.app.sidebarFilter = ""
	paint()
	if !find("sql-obj-search") {
		t.Fatal("search box not registered")
	}
	if find("sql-obj-search-clear") {
		t.Fatal("clear should be hidden when empty")
	}
	// 有搜索：出现清除按钮。
	d.app.sidebarFilter = "ord"
	paint()
	if !find("sql-obj-search-clear") {
		t.Fatal("clear should show when text present")
	}
	// 无匹配：不 panic 且仍有搜索框（空态绘制路径覆盖）。
	d.app.sidebarFilter = "zzz-none"
	paint()
	if !find("sql-obj-search") {
		t.Fatal("search box should still register on no-match")
	}
}
