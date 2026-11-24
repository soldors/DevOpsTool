package main

// ui_night30_sql_catalog_refresh_windows_test.go · night-v30 D14: 资源树刷新与详情失效。
//
// catalogAction 身份/作用域校验：分页/重排同名按名称打开；旧页/对象消失/schema 切换后旧命中 no-op；
// 执行目标不漂移。真实回环分页见 LOOPBACK checks/D14-loopback.log。
import (
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func n30Rels(names ...string) *browse.BrowseResult {
	r := &browse.BrowseResult{Kind: browse.KindRelations}
	for _, n := range names { r.Relations = append(r.Relations, core.RelationInfo{Name: n}) }
	return r
}

func n30CatWin(schema string, names ...string) (*nativeWindow, *session) {
	d := &nativeWindow{app: newAppState(), hwnd: 0}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"; s.browse = "orders-prod"; s.runID = "run-keep"
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindRelations, Database: "db", Schema: schema}
	s.catalog.result = n30Rels(names...)
	s.catalog.id = ""
	return d, s
}

func n30RelHit(s *session, name string, n int) action {
	a := act2("catalog-item", s.browse, name)
	a.n = n
	a.catalog = s.catalogRowScope()
	return a
}

func TestN30CatalogRefreshIdentity(t *testing.T) {
	// 同范围重排：名称在 → 打开
	d, s := n30CatWin("public", "customers", "orders", "items")
	d.catalogAction(s, n30RelHit(s, "orders", 0))
	if !d.app.inspector || s.object != "orders" { t.Fatalf("reorder identity open wrong: %q", s.object) }
	if s.assetID != "orders-prod" || s.runID != "run-keep" { t.Fatalf("target drifted") }
}

func TestN30CatalogOldPageNoop(t *testing.T) {
	d, s := n30CatWin("public", "orders", "customers")
	d.app.inspector = false
	d.catalogAction(s, n30RelHit(s, "prev_page_tbl", 1))
	if d.app.inspector { t.Fatalf("old-page opened") }
}

func TestN30CatalogSchemaSwitchNoop(t *testing.T) {
	d, s := n30CatWin("sales", "orders")
	a := n30RelHit(s, "orders", 0)
	a.catalog.schema = "other" // 旧 schema 命中
	d.catalogAction(s, a)
	if d.app.inspector { t.Fatalf("schema-switch stale opened") }
}
