package main

// zz_edit_data_entry_test.go · 入口收口回归：
// 工具栏不再有「安全编辑」按钮；表右键菜单只保留「按条件批量更新…」并带入表名。

import (
	"testing"

	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

// ① 工具栏绘制不再注册 safe-update 命中（避免无表上下文直接报红）。
func TestToolbarHasNoSafeUpdateAction(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.dpi = 96
	d.layout = d.computeLayout(box(0, 0, d.px(1280), d.px(860)))
	surface, _, ok := newIconBitmap(0, d.px(1100))
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintToolbar(surface.dc, d.layout)
	for _, hit := range d.hits.regions {
		if hit.action.kind == "safe-update" {
			t.Fatalf("toolbar must not expose safe-update any more: %+v", hit.action)
		}
	}
}

// 表节点右键不再提供旧批量更新或安全编辑。
func TestTableMenuHasNoLegacyUpdate(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	node := &explorerNode{id: "t1", asset: "pg1", label: "biz_visit",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "orders",
			Schema: "public", Name: "biz_visit"}}
	items := d.explorerMenuItems(s, node)
	hasBatch, hasOld := false, false
	for _, it := range items {
		switch it.kind {
		case "safe-update-node":
			hasBatch = it.label == "按条件批量更新…"
		}
		if it.label == "安全编辑数据…" {
			hasOld = true
		}
	}
	if hasBatch {
		t.Fatalf("table menu still offers 按条件批量更新…: %+v", items)
	}
	if hasOld {
		t.Fatal("table menu must not keep the old 安全编辑数据… label")
	}
	_ = sqlident.Postgres
}
