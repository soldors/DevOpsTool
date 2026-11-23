package main

// V701 · 对象树局部刷新/分页恢复回归（身份键、页夹紧、去重、冻结、刷新入口命中）。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
)

func TestV701CatalogLayerKey(t *testing.T) {
	a := liveCatalogState{req: browse.BrowseRequest{Kind: browse.KindRelations, Database: "db1", Schema: "s1", Relation: "t1"}}
	if catalogLayerKey(a) != "relations|db1|s1|t1|0" {
		t.Fatalf("key=%q", catalogLayerKey(a))
	}
	b := liveCatalogState{req: browse.BrowseRequest{Kind: browse.KindSchemas, Database: "db1"}}
	if catalogLayerKey(b) != "schemas|db1|||0" {
		t.Fatalf("key=%q", catalogLayerKey(b))
	}
	// 偏移进入键，便于同层不同页区分。
	b.req.Page.Offset = 12
	if catalogLayerKey(b) != "schemas|db1|||12" {
		t.Fatalf("key=%q", catalogLayerKey(b))
	}
}

func TestV701ClampCatalogOffset(t *testing.T) {
	// 未越界保持不变。
	if got := clampCatalogOffset(100, 12, 6); got != 12 {
		t.Fatalf("13=%d", got)
	}
	// 数据减少：offset 96 但只剩 14 条 → 回退到最后一个有效页起始 (14-1)/6*6=12。
	if got := clampCatalogOffset(14, 96, 6); got != 12 {
		t.Fatalf("clamp=%d want 12", got)
	}
	// 空集合归零。
	if got := clampCatalogOffset(0, 30, 6); got != 0 {
		t.Fatalf("empty=%d want 0", got)
	}
	// 恰好整页边界：total=12 offset=12 → 回退到 6（最后满页起始）。
	if got := clampCatalogOffset(12, 12, 6); got != 6 {
		t.Fatalf("boundary=%d want 6", got)
	}
	// pageSize 1：夹到 total-1。
	if got := clampCatalogOffset(5, 9, 1); got != 4 {
		t.Fatalf("ps1=%d want 4", got)
	}
}

func TestV701RefreshDedup(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	// 同层在途（id 非空）：去重，不发起。
	s.catalog.id = "inflight"
	if catalogRefreshRequested(s) {
		t.Fatal("should dedup while inflight")
	}
	// 无在途：可发起。
	s.catalog.id = ""
	if !catalogRefreshRequested(s) {
		t.Fatal("should request when idle")
	}
}

func TestV701FreezePreservesIdentity(t *testing.T) {
	s := &session{}
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindRelations, Database: "db", Schema: "sch", Relation: ""}
	s.catalog.req.Page.Offset = 18
	f := freezeCatalogLevel(s)
	if f.req.Database != "db" || f.req.Schema != "sch" || f.req.Page.Offset != 18 {
		t.Fatalf("freeze=%+v", f.req)
	}
	// 键应包含偏移。
	if f.key != "relations|db|sch||18" {
		t.Fatalf("freeze key=%q", f.key)
	}
}

// TestV701RefreshEntryRenders 内存 DC 绘制 live catalog，断言空闲时登记 catalog-refresh 命中，
// 在途时不登记（忙态不重复触发）。
func TestV701RefreshEntryRenders(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(d.dpi, d.app.theme)
	d.paintHover = &d.windowHover
	defer d.painter.release()
	dc, _, _ := getDC.Call(0)
	if dc == 0 {
		t.Skip("no DC")
	}
	defer releaseDC.Call(0, dc)
	s := d.app.currentSession()
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindSchemas, Database: "db"}
	s.catalog.result = nil

	find := func() bool {
		for i := 0; i < d.hits.focusCount(); i++ {
			if r, ok := d.hits.focusRect(i); ok && r.action.kind == "catalog-refresh" {
				return true
			}
		}
		return false
	}
	paint := func() {
		d.hits.reset()
		d.paintLiveCatalog(dc, wapi.RECT{Left: 0, Top: 120, Right: d.px(268), Bottom: d.px(860)}, d.px(120), s)
	}
	// 空闲：有刷新入口。
	s.catalog.id = ""
	paint()
	if !find() {
		t.Fatal("catalog-refresh should be registered when idle")
	}
	// 在途：忙态，无刷新入口。
	s.catalog.id = "inflight"
	paint()
	if find() {
		t.Fatal("catalog-refresh should be hidden while loading")
	}
}
