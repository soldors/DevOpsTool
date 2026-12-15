package main

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
)

type oracleSidebarSearchCall struct {
	target  core.Target
	request browse.ExplorerRequest
}

type oracleSidebarSearchReader struct {
	core.CatalogReader
	calls chan oracleSidebarSearchCall
}

func (r oracleSidebarSearchReader) Explore(_ context.Context, target core.Target, _ core.Secrets, req browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	select {
	case r.calls <- oracleSidebarSearchCall{target: target, request: req}:
	default:
	}
	if req.Kind != browse.ExplorerSearch {
		return nil, page, fmt.Errorf("unexpected explorer request: %+v", req)
	}
	page.Total = 1
	page.Limit = 50
	return []browse.ExplorerEntry{{
		Kind: browse.ExplorerTable, RelationKind: browse.ObjectTable,
		Database: target.Database, Schema: "BIZ", Name: "BIZ_VISIT_INFO", OID: 42,
	}}, page, nil
}

func TestOracleSidebarSearchFindsUppercaseObjectForLowercaseQueryWithoutExpandingTree(t *testing.T) {
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(assets.Record{
		ID: "ora", Name: "ora", Environment: core.EnvTesting, Driver: core.DriverOracle,
		Host: "127.0.0.1", Port: 1521, Database: "ORCLPDB1", CredentialRef: "fixture", ReadOnly: true,
	}); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	completed := make(chan core.Event, 4)
	defer events.Subscribe(func(event core.Event) {
		if event.Kind == core.EventBrowse && core.BrowseState(event.State).Terminal() {
			completed <- event
		}
	})()
	reader := oracleSidebarSearchReader{calls: make(chan oracleSidebarSearchCall, 4)}
	catalog := browse.NewService(events, v7CatalogCredentials{})
	defer catalog.Close()
	catalog.RegisterReader(core.DriverOracle, reader)
	d := &nativeWindow{dpi: 96, app: newAppState(), live: &liveWorkbench{
		ctx: context.Background(), assets: store, catalog: catalog,
	}}
	s := d.app.currentSession()
	d.app.module = moduleSQL
	s.explorer.tab = v4TabObjects
	d.reloadLiveAssets()
	e := s.explorerState()
	root := &explorerNode{
		id: explorerRootID("ora"), asset: "ora", label: "ora",
		request: browse.ExplorerRequest{Kind: browse.ExplorerDatabase},
	}
	e.nodes[root.id] = root
	// A connection that is known healthy remains searchable when its tree is collapsed.
	e.status = map[string]explorerHealth{"ora": {ok: true, identity: d.connectionIdentity("ora")}}
	d.app.sidebarFilter = "biz_visit_info"
	if !d.submitExplorerSearch() {
		t.Fatal("lowercase object search was not submitted")
	}
	search := e.nodes[explorerSearchID]
	if search == nil || len(search.children) != 1 {
		t.Fatalf("search root=%+v", search)
	}
	group := e.nodes[search.children[0]]
	if group == nil || group.asset != "ora" {
		t.Fatalf("search group=%+v", group)
	}
	var call oracleSidebarSearchCall
	select {
	case call = <-reader.calls:
	case <-time.After(3 * time.Second):
		t.Fatal("catalog search request was not issued")
	}
	if call.target.AssetID != "ora" || call.target.Database != "ORCLPDB1" || !call.target.ReadOnly ||
		call.request.Kind != browse.ExplorerSearch || call.request.Search != "biz_visit_info" ||
		call.request.Parent.Database != "" || call.request.Parent.Schema != "" {
		t.Fatalf("unexpected search request: target=%+v request=%+v", call.target, call.request)
	}
	select {
	case event := <-completed:
		d.onLiveBrowse(event)
		if event.Err != nil {
			t.Fatal(event.Err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("missing search terminal event")
	}
	if len(group.children) != 1 {
		t.Fatalf("search group results=%+v", group)
	}
	match := e.nodes[group.children[0]]
	if match == nil || match.asset != "ora" || match.entry.Name != "BIZ_VISIT_INFO" ||
		match.entry.Schema != "BIZ" || match.entry.Database != "ORCLPDB1" {
		t.Fatalf("search result=%+v", match)
	}
}
