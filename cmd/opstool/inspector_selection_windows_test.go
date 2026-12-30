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

func TestInspectorFollowsCatalogAndIgnoresPreviousColumnResponse(t *testing.T) {
	d, s := newConnBarWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(assets.Record{
		ID: "conn2", Name: "Warehouse", Driver: core.DriverPostgres, Environment: core.EnvTesting,
		Host: "localhost", Port: 5432, Database: "DBTEST", ReadOnly: true, CredentialRef: "fixture",
	}); err != nil {
		t.Fatal(err)
	}

	events := core.NewDispatcher()
	terminal := make(chan core.Event, 8)
	t.Cleanup(events.Subscribe(func(e core.Event) {
		if e.Kind == core.EventBrowse && core.BrowseState(e.State).Terminal() {
			terminal <- e
		}
	}))
	catalog := browse.NewService(events, v7CatalogCredentials{})
	t.Cleanup(catalog.Close)
	catalog.RegisterReader(core.DriverPostgres, explorerTestReader{})
	d.live = &liveWorkbench{ctx: context.Background(), assets: store, catalog: catalog}
	s.explorerState()
	db, table := addConn2ExplorerNodes(t, d, s)
	view := &explorerNode{id: table.id + "/view", asset: "conn2", label: "daily_orders",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerView, Database: "DBTEST", Schema: "public", Name: "daily_orders", RelationKind: browse.ObjectView}}
	s.explorer.nodes[view.id] = view

	d.app.inspector = true
	d.dispatch(d.explorerHit(s, "explorer-select-conn", "conn2"))
	if _, n := d.inspectedTreeNode(); n == nil || n.id != explorerRootID("conn2") || d.inspectorTitle() != "连接详情" {
		t.Fatal("connection click did not update the drawer")
	}
	d.dispatch(d.explorerHit(s, "explorer-select", db.id))
	if d.inspectorTitle() != "数据库详情" {
		t.Fatal("database click did not update the drawer")
	}
	d.dispatch(d.explorerHit(s, "explorer-select", table.id))
	oldID := s.catalog.columnID
	d.dispatch(d.explorerHit(s, "explorer-select", view.id))
	newID := s.catalog.columnID
	if oldID == "" || newID == "" || oldID == newID {
		t.Fatal("switching relations did not start separate read-only metadata requests")
	}
	deadline := time.After(4 * time.Second)
	for s.catalog.columnID != "" {
		select {
		case e := <-terminal:
			d.onLiveBrowse(e)
		case <-deadline:
			t.Fatal("metadata request did not finish")
		}
	}
	if d.inspectorTitle() != "视图详情" || s.object != "daily_orders" || len(s.catalog.columns) != 1 ||
		s.catalog.columnDetails[0].Object.Relation != "daily_orders" {
		t.Fatalf("view got another relation's metadata: %+v", s.catalog)
	}
	// Deliver the previous request after the new view is already visible.
	d.onLiveBrowse(core.Event{
		Kind: core.EventBrowse, ID: string(oldID), SessionID: "1", State: string(core.BrowseReady),
		Payload: &browse.ColumnPage{Columns: []browse.ColumnDetail{{ColumnInfo: core.ColumnInfo{Name: "stale"}}}},
	})
	if s.catalog.columns[0].Name != "id" || s.assetID != "conn1" || s.queryDatabase != "IcsHis6" {
		t.Fatal("details replaced the active view or mutated the query target")
	}
}

func TestInspectorResultReplacesObjectAndScrollsLongRecords(t *testing.T) {
	d, s := newConnBarWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	s.explorerState()
	_, table := addConn2ExplorerNodes(t, d, s)
	d.app.inspector = true
	d.followInspectorNode(s, table)
	s.result, s.status = d4WideResult(30, 3), statusDone
	s.result.nulls = []map[string]bool{nil, {s.result.columns[0].key: true}}
	s.result.rows[1][s.result.columns[1].key] = ""
	d.dispatch(action{kind: "grid-row", n: 1, resultRow: resultRowIdentity(s.result, s.id, 1)})
	if d.inspectorTitle() != "记录详情" {
		t.Fatal("the selected catalog object hid the result row")
	}
	content := inspectorRecordContent(d.inspectorRecord())
	if content.lines[2].value != nullMarker || content.lines[3].value != "（空字符串）" {
		t.Fatalf("NULL and empty values were conflated: %+v", content.lines[:4])
	}
	if got, want := len(content.lines), len(s.result.columns)+2; got != want {
		t.Fatalf("visible fields=%d want=%d", got-2, want-2)
	}
	l := layout{inspector: box(0, 0, 320, 520), inspectorOn: true}
	surface, _, ok := newIconBitmap(0, 560)
	if !ok {
		t.Fatal("could not create inspector bitmap")
	}
	defer surface.release()
	d.layout = l
	d.paintInspector(surface.dc, l)
	if d.inspectorSelection.scrollLimit <= 0 {
		t.Fatal("the record cannot scroll to its last fields")
	}
	d.scrollInspector(d.inspectorSelection.scrollLimit)
	d.hits.reset()
	d.paintInspector(surface.dc, l)
	found := false
	for _, h := range d.hits.regions {
		if h.rect.Bottom > l.inspector.Bottom {
			t.Fatalf("inspector hit extends outside the panel: %+v", h)
		}
		if h.action.kind == "inspector-copy-value" && h.action.a == s.result.columns[29].key {
			found = true
		}
	}
	if !found {
		t.Fatal("the last field is inaccessible after scrolling")
	}
	d.app.module = moduleSQL
	old := d.inspectorRecord()
	s.result = d4WideResult(2, 3)
	out, restore := captureClipboard(t)
	defer restore()
	d.dispatch(action{kind: "inspector-copy-value", a: s.result.columns[0].key, resultRow: old})
	if *out != "" {
		t.Fatal("a stale field action copied a value after replacement")
	}
	d.v4SelectNode(s, table.id)
	if _, node := d.inspectedTreeNode(); node != table || d.inspectorSelection.scroll != 0 {
		t.Fatal("switching to the table retained the record and its scroll offset")
	}
}

func TestInspectorConnectionWithoutQueryTab(t *testing.T) {
	d, _ := newConnBarWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.sessions, d.app.active = nil, -1
	d.app.inspector = true
	d.dispatch(act("explorer-select-conn", "conn2", 0))
	s, n := d.inspectedTreeNode()
	if s != d.emptyExplorer || n == nil || d.inspectorTitle() != "连接详情" || len(d.app.sessions) != 0 {
		t.Fatal("the empty workspace did not show the connection without creating a tab")
	}
	content := d.inspectorObjectContent(s, n)
	if content.name != "2" || content.lines[1].value != "127.0.0.1:5432" {
		t.Fatalf("wrong connection: %+v", content)
	}
}
