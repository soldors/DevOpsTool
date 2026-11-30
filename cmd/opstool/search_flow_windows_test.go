package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
)

func TestSearchNavigationLoadsPagedTableAndSelects(t *testing.T) {
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(assets.Record{ID: "first", Name: "first", Environment: core.EnvTesting, Driver: core.DriverPostgres,
		Host: "localhost", Port: 5432, Database: "default_db", CredentialRef: "fixture", ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	terminal := make(chan core.Event, 32)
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
	s.assetID, s.browse = "first", "first"
	d.reloadLiveAssets()
	d.openSearchHit(searchHit{Kind: "TABLE", Qualified: "app.table_50", Name: "table_50"})
	deadline := time.Now().Add(5 * time.Second)
	for d.searchNav.active && time.Now().Before(deadline) {
		select {
		case event := <-terminal:
			d.onLiveBrowse(event)
		case <-time.After(5 * time.Millisecond):
		}
	}
	if d.searchNav.active {
		t.Fatalf("search navigation did not finish: %+v", d.searchNav)
	}
	selected := s.explorer.nodes[s.explorer.selected]
	if selected == nil || selected.entry.Name != "table_50" {
		t.Fatalf("selected=%+v", selected)
	}
}

func TestFindLoadedSearchNodeUsesSchemaAndOID(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	s := d.app.currentSession()
	s.explorerState()
	first := &explorerNode{id: "a", asset: "imp", entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Schema: "sales", Name: "orders", OID: 1}}
	second := &explorerNode{id: "b", asset: "imp", entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Schema: "hr", Name: "orders", OID: 2}}
	s.explorer.nodes["a"], s.explorer.nodes["b"] = first, second
	if got := d.findLoadedSearchNode(s, "imp", "", "hr", "orders", 2); got != second {
		t.Fatalf("got %+v", got)
	}
	if got := d.findLoadedSearchNode(s, "imp", "", "sales", "orders", 0); got != first {
		t.Fatalf("got %+v", got)
	}
	if got := d.findLoadedSearchNode(s, "imp", "", "sales", "orders", 2); got != nil {
		t.Fatalf("OID mismatch must not fall back: %+v", got)
	}
}
