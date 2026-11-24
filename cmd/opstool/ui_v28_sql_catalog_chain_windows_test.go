package main

// ui_v28_sql_catalog_chain_windows_test.go · day-v28 D4: 真库目录到 SQL 对象树（UI 身份链路）。
//
// 复用产品 catalogAction 身份/作用域校验：换页/切 Schema 后旧(跨层/旧页)动作失效，同层同范围按名称打开；
// 对象详情回焦由 interaction inspector-close；执行目标/RunID 不漂移。真实 PG16 分页另见 LOOPBACK checks/D4-loopback.log。

import (
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func d28Rels(names ...string) *browse.BrowseResult {
	r := &browse.BrowseResult{Kind: browse.KindRelations}
	for _, n := range names {
		r.Relations = append(r.Relations, core.RelationInfo{Name: n})
	}
	return r
}

func d28CatWin(schema string, names ...string) (*nativeWindow, *session) {
	d := &nativeWindow{app: newAppState(), hwnd: 0}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.browse = "orders-prod"
	s.runID = "run-keep"
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindRelations, Database: "db", Schema: schema}
	s.catalog.result = d28Rels(names...)
	s.catalog.id = ""
	return d, s
}

func d28RelHit(s *session, name string, n int) action {
	a := act2("catalog-item", s.browse, name)
	a.n = n
	a.catalog = s.catalogRowScope()
	return a
}

// 换页/旧页：名称不在当前结果 → no-op。
func TestD28CatalogOldPageNoop(t *testing.T) {
	d, s := d28CatWin("public", "orders", "customers")
	d.app.inspector = false
	d.catalogAction(s, d28RelHit(s, "prev_page_tbl", 0))
	if d.app.inspector {
		t.Fatalf("old-page relation opened")
	}
}

// 切 Schema：作用域 schema 不符 → no-op（不串到别层同名）。
func TestD28CatalogCrossSchemaScopeNoop(t *testing.T) {
	d, s := d28CatWin("sales", "orders")
	a := d28RelHit(s, "orders", 0)
	a.catalog.schema = "other"
	d.app.inspector = false
	d.catalogAction(s, a)
	if d.app.inspector {
		t.Fatalf("cross-schema wrong scope opened")
	}
}

// 同层同范围按名称打开正确对象，目标/RunID 不变。
func TestD28CatalogSameScopeOpens(t *testing.T) {
	d, s := d28CatWin("sales", "orders", "customers")
	d.catalogAction(s, d28RelHit(s, "orders", 0))
	if !d.app.inspector || s.object != "orders" {
		t.Fatalf("same scope not opened: inspector=%v object=%q", d.app.inspector, s.object)
	}
	if s.assetID != "orders-prod" || s.runID != "run-keep" {
		t.Fatalf("target/RunID drifted")
	}
}
