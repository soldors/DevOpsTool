package main

import (
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/sqlstore"
)

func TestIntegrationHistoryOpenNoAutorun(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	s.assetID, s.queryDatabase = "pg1", "orders"
	d.app.runningSession = -1
	s.explorer.hist = []explorerHistoryEntry{{label: "old", sql: "SELECT 42;", at: time.Now(), connID: "pg1", database: "orders"}}
	before := len(d.app.sessions)
	d.v4OpenHistory(s, 0)
	if len(d.app.sessions) != before+1 {
		t.Fatalf("new tab not opened: %d -> %d", before, len(d.app.sessions))
	}
	cur := d.app.currentSession()
	if cur == nil || cur.text != "SELECT 42;" || cur.assetID != "pg1" || cur.queryDatabase != "orders" {
		t.Fatalf("history fill mismatch: %+v", cur)
	}
	if d.app.runningSession != -1 || cur.runSQL != "" || cur.runID != "" {
		t.Fatalf("history open autoran: running=%d runSQL=%q runID=%q", d.app.runningSession, cur.runSQL, cur.runID)
	}
}

func TestIntegrationStoresColdReload(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	favPath, histPath := sqlStorePath("favorites.json"), sqlStorePath("sql_history.jsonl")
	fav := sqlstore.OpenFavorites(favPath)
	if err := fav.Upsert(sqlstore.FavoriteItem{
		ID: "cold-object", Kind: sqlstore.FavoriteKindObject, Title: "orders", ConnID: "pg1",
		Database: "orders", Schema: "public", ObjectName: "orders", ObjectType: "table",
	}); err != nil {
		t.Fatal(err)
	}
	if err := fav.Upsert(sqlstore.FavoriteItem{
		ID: "cold-snippet", Kind: sqlstore.FavoriteKindSnippet, Title: "legacy shortcut", Trigger: "grp", SQL: "SELECT 1;",
	}); err != nil {
		t.Fatal(err)
	}
	hist := sqlstore.OpenHistory(histPath)
	if err := hist.Append(sqlstore.SQLHistoryEntry{ID: "cold-history", SQL: "SELECT 7;", Status: sqlstore.HistorySuccess}); err != nil {
		t.Fatal(err)
	}
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme)}
	defer p17ReleaseWindowGDI(d, d.painter)
	d.loadSQLStores()
	if len(d.app.sessions) == 0 || len(d.app.sessions[0].explorer.hist) != 1 ||
		d.app.sessions[0].explorer.hist[0].sql != "SELECT 7;" {
		t.Fatalf("history cold reload failed: %+v", d.app.sessions)
	}
	if !d.app.sessions[0].explorer.fav["cold-object"] {
		t.Fatalf("favorite cold reload failed: %+v", d.app.sessions[0].explorer.fav)
	}
	if d.shortcutStoreErr != nil {
		t.Fatal(d.shortcutStoreErr)
	}
	if item, ok := sqlstore.MatchSnippetByTrigger(d.shortcutStore, "", "grp"); !ok || item.ID != "cold-snippet" {
		t.Fatal("startup did not load the migrated trigger")
	}
	if len(d.favoritesStore.Items()) != 2 || len(d.snippetManagerVisibleItems()) != 1 {
		t.Fatal("startup did not separate the two lists")
	}
}

func TestIntegrationSidebarHistoryWithoutQueryTabs(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	hist := sqlstore.OpenHistory(sqlStorePath("sql_history.jsonl"))
	for _, entry := range []sqlstore.SQLHistoryEntry{
		{ID: "ok", SQL: "SELECT 42;", ConnID: "pg1", Database: "orders", Status: sqlstore.HistorySuccess},
		{ID: "failed", SQL: "SELECT missing;", ConnID: "pg1", Database: "orders", Status: sqlstore.HistoryError},
	} {
		if err := hist.Append(entry); err != nil {
			t.Fatal(err)
		}
	}

	d := &nativeWindow{app: newWorkbenchState(), dpi: 96, explorerV4: true}
	d.loadSQLStores()
	d.dispatch(act("explorer-tab", "历史", -1))
	rows := func() []v4Row {
		var entries []v4Row
		for _, row := range d.v4BuildRows(d.explorerSearchSession(), wapi.RECT{}) {
			if row.kind == v4RowHist {
				entries = append(entries, row)
			}
		}
		return entries
	}
	t.Run("shows saved entries at startup", func(t *testing.T) {
		if got := rows(); len(got) != 2 {
			t.Fatalf("sidebar history at startup has %d rows, want 2", len(got))
		}
	})
	t.Run("filters and opens a saved query", func(t *testing.T) {
		d.explorerSelectedNode = tabContext{ConnID: "other", Database: "orders"}
		d.dispatch(act("explorer-hist-scope", "", -1))
		if got := rows(); len(got) != 0 {
			t.Fatalf("current database filter included another connection: %+v", got)
		}
		d.dispatch(act("explorer-hist-scope", "", -1))
		d.dispatch(act("explorer-hist-filter", "success", -1))
		got := rows()
		if len(got) != 1 || got[0].status != sqlstore.HistorySuccess {
			t.Fatalf("success filter returned %+v", got)
		}
		rowRect := box(20, 160, 240, 48)
		d.hits.addFocus(rowRect, act("explorer-hist", favKey(got[0]), -1), got[0].label)
		point := packPoint(rowRect.Left+12, rowRect.Top+12)
		d.onMouseDown(point)
		d.onMouseUp(point)
		if d.app.currentSession() != nil {
			t.Fatal("single click opened a history tab")
		}
		row, ok := d.hits.at(rowRect.Left+12, rowRect.Top+12)
		if !ok || !d.explorerDoubleClickHit(row, d.explorerSearchSession()) {
			t.Fatal("double click was not handled by the history row")
		}
		d.onMouseUp(point)
		if len(d.app.sessions) != 1 {
			t.Fatalf("double click opened %d tabs, want one", len(d.app.sessions))
		}
		s := d.app.currentSession()
		if s == nil || s.text != "SELECT 42;" || s.assetID != "pg1" || s.queryDatabase != "orders" || s.runID != "" {
			t.Fatal("history row did not reopen the query without running it")
		}
		s.runID = "third"
		d.beginSQLHistory(s, "SELECT 43;")
		d.onRunEvent(runEvent{kind: evtResult, sessionID: s.id, runID: s.runID, status: statusDone})
		d.removeQuerySession(0)
		if d.app.currentSession() != nil || len(rows()) != 2 {
			t.Fatal("closing the only query tab lost history")
		}
		d.dispatch(act("tab-new", "", 0))
		s = d.app.currentSession()
		d.v4SetTab(s, "历史")
		d.dispatch(act("explorer-hist-filter", "all", s.id))
		if d.historyStore.Count() != 3 || len(rows()) != 3 {
			t.Fatal("new query tab did not show all stored history")
		}
		d.removeQuerySession(0)
		d.dispatch(act("explorer-hist-filter", "failed", -1))
		failed := rows()
		if len(failed) != 1 || failed[0].status != sqlstore.HistoryError {
			t.Fatalf("failure filter returned %+v", failed)
		}
		d.deleteExplorerHistory(d.explorerSearchSession(), failed[0].hist)
		if d.historyStore.Count() != 2 || len(rows()) != 0 {
			t.Fatal("deleting a record from the empty workspace did not update history")
		}
		d.confirm = confirmPopup{kind: 5, sessionID: -1}
		d.confirmAccepted()
		if len(rows()) != 0 || sqlstore.OpenHistory(sqlStorePath("sql_history.jsonl")).Count() != 0 {
			t.Fatal("confirmed clear did not remove saved history")
		}
	})
}
