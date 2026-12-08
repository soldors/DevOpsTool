package main

import (
	"testing"
	"time"

	"opstool/internal/sqlstore"
)

func TestIntegrationHistoryOpenNoAutorun(t *testing.T) {
	d, s := v4TestSession()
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
