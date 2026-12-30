package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
)

type crossSearchCatalog struct{ explorerTestReader }

func (crossSearchCatalog) Explore(_ context.Context, target core.Target, _ core.Secrets, req browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	if req.Kind != browse.ExplorerSearch || req.Parent.Database != "" || !target.ReadOnly {
		return nil, page, fmt.Errorf("unexpected search scope: %+v", req)
	}
	if target.AssetID == "missing" {
		return nil, page, fmt.Errorf("unexpected search of unopened saved connection")
	}
	if target.AssetID == "offline" {
		return nil, page, fmt.Errorf("fixture unavailable")
	}
	page.Total = 1
	if target.AssetID == "pg" {
		page.Total = 2
	}
	return []browse.ExplorerEntry{{Kind: browse.ExplorerTable, RelationKind: browse.ObjectTable, Name: req.Search,
		Database: string(target.AssetID) + "_db", Schema: "app", OID: uint32(page.Offset + 1)}}, page, nil
}

func TestObjectSearchAcrossOpenConnections(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		id     string
		driver core.Driver
	}{
		{"pg", core.DriverPostgres}, {"ms", core.DriverMSSQL}, {"offline", core.DriverPostgres}, {"missing", core.DriverMSSQL},
	} {
		err := store.Save(assets.Record{ID: core.AssetID(item.id), Name: item.id, Driver: item.driver,
			Environment: core.EnvTesting, Host: "localhost", Port: 5432, Database: "configured", CredentialRef: "fixture"})
		if err != nil {
			t.Fatal(err)
		}
	}
	events := core.NewDispatcher()
	catalog := browse.NewService(events, v7CatalogCredentials{})
	defer catalog.Close()
	catalog.RegisterReader(core.DriverPostgres, crossSearchCatalog{})
	catalog.RegisterReader(core.DriverMSSQL, crossSearchCatalog{})
	completed := make(chan core.Event, 12)
	unsubscribe := events.Subscribe(func(event core.Event) {
		if core.BrowseState(event.State).Terminal() {
			completed <- event
		}
	})
	defer unsubscribe()
	d.live = &liveWorkbench{ctx: context.Background(), assets: store, catalog: catalog}
	s.assetID, s.queryDatabase = "pg", "current_query_db"
	d.reloadLiveAssets()
	e := s.explorerState()
	for _, id := range []string{"pg", "ms", "offline"} {
		root := &explorerNode{id: explorerRootID(id), asset: id, label: id, open: id != "ms",
			request: browse.ExplorerRequest{Kind: browse.ExplorerDatabase}}
		e.nodes[root.id] = root
	}
	// A healthy connection remains open when its tree is collapsed.
	e.status = map[string]explorerHealth{"ms": {ok: true, identity: d.connectionIdentity("ms")}}
	d.app.sidebarFilter = ""
	d.sqlObjSearchAppend("biz_visit_info")
	if len(e.pending) != 0 || e.nodes[explorerSearchID] != nil {
		t.Fatal("typing submitted remote search")
	}

	surface, _, ok := newIconBitmap(0, 800)
	if !ok {
		t.Fatal("unable to create test paint buffer")
	}
	defer surface.release()
	rect := box(0, 0, 360, 720)
	paint := func() {
		d.hits.reset()
		d.paintExplorerV4(surface.dc, rect, s)
	}
	paint()
	var button action
	for _, h := range d.hits.regions {
		if h.action.kind == "sql-obj-search-submit" {
			at, ok := d.hits.at(h.rect.Left, h.rect.Top)
			if !ok || at.action != h.action {
				t.Fatal("search icon could not be clicked")
			}
			button = h.action
		}
	}
	if button.kind == "" {
		t.Fatal("missing explicit search button")
	}
	d.dispatch(button)
	search := e.nodes[explorerSearchID]
	if search == nil || len(search.children) != 3 {
		t.Fatalf("wanted only open connections: %+v", search)
	}
	wait := func() core.Event {
		t.Helper()
		select {
		case event := <-completed:
			d.onLiveBrowse(event)
			return event
		case <-time.After(3 * time.Second):
			t.Fatal("missing search terminal")
			return core.Event{}
		}
	}
	late := wait()
	wait()
	wait()
	found, failed := 0, 0
	var pg *explorerNode
	for _, id := range search.children {
		group := e.nodes[id]
		if group.asset == "missing" {
			t.Fatal("unopened connection was searched")
		}
		if group.message != "" {
			failed++
			continue
		}
		if group.asset == "pg" {
			pg = group
		}
		if len(group.children) != 1 {
			t.Fatalf("missing match for %s: %+v", group.asset, group)
		}
		match := e.nodes[group.children[0]]
		if match.asset != group.asset || match.entry.Name != "biz_visit_info" || match.entry.Database != group.asset+"_db" {
			t.Fatalf("wrong connection or result: %+v", match)
		}
		found++
	}
	if found != 2 || failed != 1 || pg == nil {
		t.Fatalf("found=%d failed=%d pg=%+v", found, failed, pg)
	}
	paint()
	var more action
	for _, h := range d.hits.regions {
		if h.action.kind == "explorer-more" && h.action.a == pg.id {
			more = h.action
		}
	}
	if more.kind == "" {
		t.Fatal("results page control is missing from the production panel")
	}
	d.dispatch(more)
	wait()
	if len(pg.children) != 2 || pg.more || s.assetID != "pg" || s.queryDatabase != "current_query_db" {
		t.Fatal("search pagination lost results or altered the query context")
	}

	d.sqlObjSearchAppend("_next")
	d.onLiveBrowse(late)
	if d.activeExplorerSearch(s) != nil || len(e.pending) != 0 {
		t.Fatal("text edit or delayed reply left the previous search active")
	}
	paint()
	for i := 0; i < d.hits.focusCount(); i++ {
		if h, _ := d.hits.focusRect(i); h.action.kind == "sql-obj-search" {
			d.focusIndex = i
			break
		}
	}
	if !d.explorerKey(vkReturn) || d.activeExplorerSearch(s) == nil || !strings.HasSuffix(d.activeExplorerSearch(s).request.Search, "_next") {
		t.Fatal("Enter did not submit the edited query")
	}
	d.sqlObjSearchClear()
	if d.activeExplorerSearch(s) != nil || len(e.pending) != 0 {
		t.Fatal("clear did not cancel active search")
	}
}
