package main

// V701 · 对象树局部刷新/分页恢复回归（身份键、页夹紧、去重、冻结、刷新入口命中）。

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
)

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

type v7CatalogCredentials struct{}

func (v7CatalogCredentials) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return core.Secrets{}, nil
}

type v7ShrunkenDirectory struct{ core.CatalogReader }

func (v7ShrunkenDirectory) Relations(_ context.Context, _ core.Target, _ core.Secrets, _, _ string, p core.Paging) ([]core.RelationInfo, core.Paging, error) {
	p.Total = 7
	if p.Offset >= 7 {
		return nil, p, nil
	}
	return []core.RelationInfo{{Name: "剩余对象"}}, p, nil
}

func TestV7CatalogRefreshReadsLastValidPage(t *testing.T) {
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	err = store.Save(assets.Record{ID: "browser", Name: "Local", Environment: core.EnvTesting, Driver: core.DriverPostgres,
		Host: "localhost", Port: 5432, Database: "local", CredentialRef: "fixture", ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	terminals := make(chan core.Event, 8)
	defer events.Subscribe(func(e core.Event) {
		if core.BrowseState(e.State).Terminal() {
			terminals <- e
		}
	})()
	catalog := browse.NewService(events, v7CatalogCredentials{})
	defer catalog.Close()
	catalog.RegisterReader(core.DriverPostgres, v7ShrunkenDirectory{})
	d := &nativeWindow{app: newAppState(), live: &liveWorkbench{ctx: context.Background(), assets: store, catalog: catalog}}
	s := d.app.currentSession()
	s.browse = "browser"
	target := s.assetID
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindRelations, Database: "local", Schema: "public", Page: core.Paging{Offset: 18}}
	original := &browse.BrowseResult{Kind: browse.KindRelations, Page: core.Paging{Offset: 18, Total: 22}}
	s.catalog.result = original
	d.dispatch(act("catalog-refresh", "", 0))
	if s.catalog.id == "" || s.catalog.result != original {
		t.Fatal("refresh did not keep last page while loading")
	}
	for i := 0; i < 2; i++ {
		select {
		case e := <-terminals:
			d.onLiveBrowse(e)
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for catalog result")
		}
	}
	if s.assetID != target || s.catalog.req.Page.Offset != 6 || s.catalog.result == nil || len(s.catalog.result.Relations) != 1 {
		t.Fatalf("did not retrieve last nonempty page: %+v", s.catalog)
	}
}
