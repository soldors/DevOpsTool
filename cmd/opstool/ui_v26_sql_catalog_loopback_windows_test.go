package main

// ui_v26_sql_catalog_loopback_windows_test.go · day-v26 D3: 真库目录联验（UI 身份/作用域校验复核）。
//
// 产品 ec1a6e0 已实现 catalogAction 的稳定身份校验：a.a==browse、a.catalog==当前行作用域(session/kind/db/schema)、
// 名称仍在当前结果、且匹配 sidebarFilter。本项用多 Schema/同名/旧页/筛选缩短 复核该行为：
//  - 同范围重排仍按名称打开；旧页/筛选移除的对象 no-op；跨 Schema 同名按作用域打开本层对象。
// 真实回环 PG16 分页见 LOOPBACK checks/D3-loopback-catalog.log。

import (
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func d26Rels(names ...string) *browse.BrowseResult {
	r := &browse.BrowseResult{Kind: browse.KindRelations}
	for _, n := range names {
		r.Relations = append(r.Relations, core.RelationInfo{Name: n})
	}
	return r
}

func d26CatalogWin(schema string, names ...string) (*nativeWindow, *session) {
	d := &nativeWindow{app: newAppState(), hwnd: 0}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.browse = "orders-prod"
	s.runID = "run-keep"
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindRelations, Database: "db", Schema: schema}
	s.catalog.result = d26Rels(names...)
	s.catalog.id = ""
	return d, s
}

// 构造与当前作用域一致的行命中（模拟真实绘制帧）。
func d26RelationHit(s *session, name string, n int) action {
	a := act2("catalog-item", s.browse, name)
	a.n = n
	a.catalog = s.catalogRowScope()
	return a
}

// 同范围重排：旧行号 n 错位，名称仍存在 → 按名称打开正确对象。
func TestD26CatalogReorderByIdentity(t *testing.T) {
	d, s := d26CatalogWin("public", "customers", "orders", "items") // 重排后
	a := d26RelationHit(s, "orders", 0) // 旧行号 0 现指 customers，身份 orders
	d.catalogAction(s, a)
	if !d.app.inspector || s.object != "orders" {
		t.Fatalf("identity reorder open wrong: inspector=%v object=%q", d.app.inspector, s.object)
	}
	if s.assetID != "orders-prod" || s.runID != "run-keep" {
		t.Fatalf("target/RunID changed")
	}
}

// 旧页/筛选移除：名称不在当前结果 → no-op。
func TestD26CatalogStaleOldPageNoop(t *testing.T) {
	d, s := d26CatalogWin("public", "orders", "customers")
	d.app.inspector = false
	a := d26RelationHit(s, "old_page_tbl", 1) // 已移除
	d.catalogAction(s, a)
	if d.app.inspector || s.object != "" {
		t.Fatalf("stale old-page opened: inspector=%v object=%q", d.app.inspector, s.object)
	}
}

// 跨 Schema 同名：a.catalog 作用域=当前(sales)，名称 orders 在层内 → 打开本层。
func TestD26CatalogCrossSchemaSameName(t *testing.T) {
	d, s := d26CatalogWin("sales", "orders", "customers")
	a := d26RelationHit(s, "orders", 0)
	d.catalogAction(s, a)
	if !d.app.inspector || s.object != "orders" {
		t.Fatalf("cross-schema same-name not opened")
	}
	if s.catalog.req.Schema != "sales" {
		t.Fatalf("schema changed: %q", s.catalog.req.Schema)
	}
	// 错误作用域(不同 schema) → no-op（不串到别层同名）。
	d2, s2 := d26CatalogWin("sales", "orders")
	a2 := d26RelationHit(s2, "orders", 0)
	a2.catalog.schema = "other" // 伪造为别层作用域
	d2.app.inspector = false
	d2.catalogAction(s2, a2)
	if d2.app.inspector {
		t.Fatalf("wrong-scope same-name opened (cross-schema leak)")
	}
}

// 过滤缩短：sidebarFilter 使对象不匹配 → no-op。
func TestD26CatalogFilteredStaleNoop(t *testing.T) {
	d, s := d26CatalogWin("public", "orders", "customers")
	d.app.sidebarFilter = "orders" // 仅 orders 匹配
	a := d26RelationHit(s, "customers", 1) // 被筛除
	d.app.inspector = false
	d.catalogAction(s, a)
	if d.app.inspector || s.object != "" {
		t.Fatalf("filtered stale opened")
	}
}
