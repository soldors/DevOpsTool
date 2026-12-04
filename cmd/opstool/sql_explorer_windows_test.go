package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
	coreexec "opstool/internal/core/exec"
)

type explorerTestReader struct{ core.CatalogReader }

func (explorerTestReader) Explore(_ context.Context, target core.Target, _ core.Secrets, req browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	var rows []browse.ExplorerEntry
	switch req.Kind {
	case browse.ExplorerDatabase:
		rows = []browse.ExplorerEntry{{Kind: req.Kind, Name: string(target.AssetID) + "_db", Database: string(target.AssetID) + "_db"}}
	case browse.ExplorerSchema:
		rows = []browse.ExplorerEntry{{Kind: req.Kind, Name: "app", Database: req.Parent.Database, Schema: "app"}}
	case browse.ExplorerTable:
		page.Total = explorerPageSize + 1
		for i := page.Offset; i < min(page.Offset+page.Limit, int(page.Total)); i++ {
			rows = append(rows, browse.ExplorerEntry{Kind: req.Kind, Database: req.Parent.Database, Schema: req.Parent.Schema,
				Name: fmt.Sprintf("table_%02d", i), RelationKind: browse.ObjectTable, OID: uint32(i + 1)})
		}
		return rows, page, nil
	case browse.ExplorerSearch:
		rows = []browse.ExplorerEntry{{Kind: browse.ExplorerTable, Database: req.Parent.Database, Schema: req.Parent.Schema,
			Name: req.Search, RelationKind: browse.ObjectTable, OID: 100}}
	}
	page.Total = int64(len(rows))
	return rows, page, nil
}

func (explorerTestReader) ColumnsForRef(_ context.Context, _ core.Target, _ core.Secrets, ref browse.ObjectRef, page core.Paging) (browse.ColumnPage, error) {
	page.Total = 1
	return browse.ColumnPage{Object: ref, Page: page, Columns: []browse.ColumnDetail{{
		Object: ref, ColumnInfo: core.ColumnInfo{Name: "id", Position: 1},
	}}}, nil
}

func TestSQLExplorerSidebarPagingSearchAndIsolation(t *testing.T) {
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"first", "second"} {
		if err := store.Save(assets.Record{ID: core.AssetID(name), Name: name, Environment: core.EnvTesting, Driver: core.DriverPostgres,
			Host: "localhost", Port: 5432, Database: "default_db", CredentialRef: "fixture", ReadOnly: true}); err != nil {
			t.Fatal(err)
		}
	}
	events := core.NewDispatcher()
	terminal := make(chan core.Event, 16)
	defer events.Subscribe(func(e core.Event) {
		if e.Kind == core.EventBrowse && core.BrowseState(e.State).Terminal() {
			terminal <- e
		}
	})()
	catalog := browse.NewService(events, v7CatalogCredentials{})
	defer catalog.Close()
	catalog.RegisterReader(core.DriverPostgres, explorerTestReader{})
	d := &nativeWindow{dpi: 96, app: newAppState(), live: &liveWorkbench{ctx: context.Background(), assets: store, catalog: catalog}}
	s := d.app.currentSession()
	s.assetID = "first"
	d.reloadLiveAssets()
	wait := func() {
		t.Helper()
		select {
		case event := <-terminal:
			d.onLiveBrowse(event)
			if event.Err != nil {
				t.Fatal(event.Err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("missing browser terminal event")
		}
	}
	d.dispatch(act("browse", "first", 0))
	d.dispatch(act("browse", "second", 0))
	wait()
	wait()
	first, second := s.explorer.nodes[explorerRootID("first")], s.explorer.nodes[explorerRootID("second")]
	if !first.open || !second.open || len(first.children) != 1 || len(second.children) != 1 {
		t.Fatal("expanding another connection replaced the first branch")
	}
	dispatch := func(kind, key string) { d.dispatch(d.explorerHit(s, kind, key)) }
	// 新交互：展开走左侧箭头（explorer-toggle）；单击只选中。
	dispatch("explorer-toggle", second.children[0])
	wait()
	database := s.explorer.nodes[second.children[0]]
	dispatch("explorer-toggle", database.children[0])
	schema := s.explorer.nodes[database.children[0]]
	dispatch("explorer-toggle", schema.children[0])
	wait()
	tables := s.explorer.nodes[schema.children[0]]
	if len(tables.children) != explorerPageSize || !tables.more {
		t.Fatalf("first page: %+v", tables)
	}
	dispatch("explorer-more", tables.id)
	wait()
	if len(tables.children) != explorerPageSize+1 || tables.more {
		t.Fatalf("second page: %+v", tables)
	}
	dispatch("explorer-node", tables.children[0])
	wait()
	if s.assetID != "first" || s.objectAsset != "second" || s.catalog.req.Database != "second_db" {
		t.Fatal("viewing an object modified the existing query target or lost its database")
	}
	if sql := d.v34PreviewSQLFor(v34ObjectMetaFor(d)); !strings.Contains(sql, `FROM "app"."table_00"`) {
		t.Fatalf("unexpected preview: %q", sql)
	}
	s.explorer.scope = 2
	d.sqlObjSearchAppend("not_loaded")
	dispatch("explorer-search", "")
	wait()
	search := s.explorer.nodes[explorerSearchID]
	if len(search.children) != 1 {
		t.Fatal("server-side object did not reach search results")
	}
	found := s.explorer.nodes[search.children[0]]
	if found.entry.Name != "not_loaded" || found.entry.Database != "second_db" || found.entry.Schema != "app" {
		t.Fatalf("result used wrong scope: %+v", found.entry)
	}

	d.painter = newNativePainter(d.dpi, d.app.theme)
	defer d.painter.release()
	d.paintHover = &d.windowHover
	dc, _, _ := getDC.Call(0)
	if dc == 0 {
		t.Fatal("no desktop DC for the paint entry point")
	}
	defer releaseDC.Call(0, dc)
	d.paintSidebar(dc, layout{sidebar: wapi.RECT{Left: 0, Top: 0, Right: 290, Bottom: 720}})
	painted := false
	for _, region := range d.hits.regions {
		if region.action == d.explorerHit(s, "explorer-node", found.id) && region.focus {
			painted = true
		}
	}
	if !painted {
		t.Fatal("search result had no painted keyboard/mouse entry")
	}
	d.sqlObjSearchClear()
	if s.explorer.nodes[explorerSearchID] != nil || !tables.open || len(tables.children) != explorerPageSize+1 {
		t.Fatal("clear search discarded the open directory")
	}
	runner := d24RecordingQueryAdapter{sql: make(chan string, 1)}
	queries := coreexec.NewService(events, runner)
	defer queries.Close()
	queries.RegisterRunner(core.DriverPostgres, runner)
	d.live.queries = queries
	d.hits.reset()
	d.hits.addFocus(wapi.RECT{Left: 0, Top: 0, Right: 25, Bottom: 25}, d.explorerHit(s, "explorer-node", tables.children[0]), "table")
	const point = 10 | 10<<16
	if !d.onExplorerMouse(point, false) {
		t.Fatal("double-click did not reach the relation")
	}
	d.onMouseUp(point)
	wait()
	select {
	case sql := <-runner.sql:
		if !strings.Contains(sql, `FROM "app"."table_00"`) {
			t.Fatalf("double-click preview SQL: %q", sql)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("second mouse-up swallowed the double-click preview")
	}
	if d.app.currentSession().queryDatabase != "second_db" {
		t.Fatal("double-click preview did not bind the selected database")
	}
	d.activateSession(0)
	d.explorerCommand(s, database, "new-query")
	if tab := d.app.currentSession(); tab == s || tab.assetID != "second" || tab.queryDatabase != "second_db" || s.assetID != "first" {
		t.Fatal("new query tab did not freeze the selected database independently")
	}
}
