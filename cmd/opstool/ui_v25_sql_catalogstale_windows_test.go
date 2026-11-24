package main

// ui_v25_catalog_stale_windows_test.go · day-v25 D3: 真库资源树过期行动作与回焦。
//
// 复现并修复 catalogAction 按旧行号解析的过期行问题：异步分页/筛选/刷新重排后，若用户点到
// 旧绘制帧的行号（指向已变化列表），应按资产/对象身份(名称)匹配当前结果——仍匹配才打开详情，
// 不匹配(过期)则不打开错误对象。并核对不改变执行目标/RunID。

import (
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func d25Relations(names ...string) *browse.BrowseResult {
	r := &browse.BrowseResult{Kind: browse.KindRelations}
	for _, n := range names {
		r.Relations = append(r.Relations, core.RelationInfo{Name: n})
	}
	return r
}

func d25CatalogWindow(names ...string) *nativeWindow {
	d := &nativeWindow{app: newAppState(), hwnd: 0}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.browse = "orders-prod"
	s.runID = "run-keep"
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindRelations, Database: "db", Schema: "public"}
	s.catalog.result = d25Relations(names...)
	s.catalog.id = "" // 非加载中，可动作
	return d
}

// 过期行：动作携带的旧行号 a.n 指向已变化列表，但身份 a.b 不在当前结果 → 不打开错误对象。
func TestD25StaleRowNoWrongOpen(t *testing.T) {
	d := d25CatalogWindow("orders", "customers", "items")
	s := d.app.currentSession()
	// 旧绘制帧：a.n=2 曾指向 "items"，但身份 a.b="removed_table"（已从结果移除）。
	a := act2("catalog-item", "orders-prod", "removed_table")
	a.n = 2
	d.catalogAction(s, a)
	if d.app.inspector {
		t.Fatalf("stale row opened detail for removed object")
	}
	if s.object != "" {
		t.Fatalf("stale row set object=%q", s.object)
	}
}

// 身份匹配：列表重排后，命中携带身份 a.b="customers"，旧行号 n=0(原 orders)，应打开 customers。
func TestD25IdentityResolvesAfterReorder(t *testing.T) {
	d := d25CatalogWindow("customers", "orders", "items") // 现顺序 customers 在 0
	s := d.app.currentSession()
	a := act2("catalog-item", "orders-prod", "orders") // 身份 orders，旧行号 n=0 现在指 customers
	a.n = 0
	d.catalogAction(s, a)
	if !d.app.inspector || s.object != "orders" {
		t.Fatalf("identity not resolved: inspector=%v object=%q (want orders)", d.app.inspector, s.object)
	}
	if s.assetID != "orders-prod" || s.runID != "run-keep" {
		t.Fatalf("exec target/RunID changed: asset=%q runID=%q", s.assetID, s.runID)
	}
}

// 正常命中（身份在结果中）打开正确对象；旧行号错误仍按身份修正。
func TestD25NormalHitByLine(t *testing.T) {
	d := d25CatalogWindow("orders", "customers")
	s := d.app.currentSession()
	a := act("catalog-item", "", 0) // 无身份（回退行号）：指 orders
	d.catalogAction(s, a)
	if !d.app.inspector || s.object != "orders" {
		t.Fatalf("line fallback wrong: inspector=%v object=%q", d.app.inspector, s.object)
	}
}
