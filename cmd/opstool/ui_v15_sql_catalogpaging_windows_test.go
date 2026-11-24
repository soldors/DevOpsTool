package main

// ui_v15_sql_catalogpaging_windows_test.go · night-v15 D1: 对象树分页 / 搜索 / 局部刷新边界。
//
// 参考 DevTools R01（schema_refresh.go startNodeRefresh/resumeSchemaReexpand、
// schema_paging.go trimSchemaPage、schema_search.go clipSearchUpdates）。
// 驱动既有入口（onLiveBrowse / refreshCatalogLevel / clampCatalogOffset / sqlObjObjectMatches），
// 不改共享路由：验证 (1) 目录翻页到末页并回退；(2) 局部刷新去重且执行目标不变；
// (3) 中文名搜索过滤；(4) 分页期间切执行目标后，旧 BrowseID 迟到响应被丢弃不覆盖新层。

import (
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func d1Session() *session {
	return &session{id: 7, assetID: "orders-prod", browse: "orders-prod"}
}

// (1)(2) 局部刷新：冻结执行目标、去重、末页回退夹取。
func TestD1PagingRefreshKeepsExecTargetAndClamps(t *testing.T) {
	// 末页回退：total=100→14，offset=96 应夹回最后一页起点 12（pageSize 6）。
	if got := clampCatalogOffset(14, 96, catalogPageSize); got != 12 {
		t.Fatalf("shrink clamp: got %d want 12", got)
	}
	if got := clampCatalogOffset(0, 30, catalogPageSize); got != 0 {
		t.Fatalf("empty clamp: got %d want 0", got)
	}
	// 局部刷新：无在途请求→发起；在途(id 非空)→去重跳过。
	s := d1Session()
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindRelations, Page: core.Paging{Offset: 12, Limit: catalogPageSize}}
	s.catalog.result = &browse.BrowseResult{Page: core.Paging{Total: 14}}
	if !catalogRefreshRequested(s) {
		t.Fatal("expected refresh allowed when idle")
	}
	s.catalog.id = "inflight"
	if catalogRefreshRequested(s) {
		t.Fatal("expected refresh deduped while one in-flight")
	}
	// 复述：refreshCatalogLevel 不改变执行目标与浏览上下文（纯状态判定，不触发网络）。
	s2 := d1Session()
	beforeAsset, beforeBrowse := s2.assetID, s2.browse
	// d.live == nil 时 refreshCatalogLevel 返回 false 且不改状态（安全）。
	d := &nativeWindow{app: newAppState()}
	_ = d.refreshCatalogLevel(s2)
	if s2.assetID != beforeAsset || s2.browse != beforeBrowse {
		t.Fatalf("refresh changed exec target/browse: %q/%q", s2.assetID, s2.browse)
	}
}

// (3) 中文名搜索过滤（大小写不敏感子串）。
func TestD1SearchFilterChineseAndCase(t *testing.T) {
	cases := []struct {
		obj, filter string
		want        bool
	}{
		{"订单表", "订单", true},
		{"订单表", "客户", false},
		{"Orders", "orders", true},
		{"sales_order_items", "ORDER", true},
		{"任意", "", true},
	}
	for _, c := range cases {
		if got := sqlObjObjectMatches(c.obj, c.filter); got != c.want {
			t.Fatalf("match(%q,%q)=%v want %v", c.obj, c.filter, got, c.want)
		}
	}
}

// (4) 分页期间切执行目标：旧 BrowseID 迟到响应被 onLiveBrowse 丢弃（default: return，不覆盖）。
func TestD1LateBrowseResponseDropped(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	s := d1Session()
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindRelations}
	s.catalog.id = "live-2" // 当前在途请求
	d.app.sessions = []*session{s}

	// 构造一条属于旧 BrowseID "live-1" 的迟到终态：不应匹配 s.catalog.id，故被丢弃。
	stale := core.Event{ID: "live-1", SessionID: core.SessionID("7"), State: string(core.BrowseReady),
		Payload: &browse.BrowseResult{Relations: []core.RelationInfo{{Name: "STALE"}}, Page: core.Paging{Total: 99}}}
	d.onLiveBrowse(stale)
	if s.catalog.result != nil {
		t.Fatalf("stale browse id overwrote catalog result")
	}
	if s.catalog.id != "live-2" {
		t.Fatalf("stale event cleared current in-flight id: %q", s.catalog.id)
	}

	// 匹配当前 BrowseID 的终态才应用。
	live := core.Event{ID: "live-2", SessionID: core.SessionID("7"), State: string(core.BrowseReady),
		Payload: &browse.BrowseResult{Relations: []core.RelationInfo{{Name: "FRESH"}}, Page: core.Paging{Total: 3}}}
	d.onLiveBrowse(live)
	if s.catalog.result == nil || len(s.catalog.result.Relations) != 1 || s.catalog.result.Relations[0].Name != "FRESH" {
		t.Fatalf("matching event not applied")
	}
	if s.catalog.id != "" {
		t.Fatalf("applied event should clear in-flight id")
	}
}
