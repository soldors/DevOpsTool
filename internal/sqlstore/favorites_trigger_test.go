package sqlstore

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFavoriteTriggerBackwardCompatibleJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "favorites.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"items":[{"id":"old","kind":"snippet","title":"旧片段","sql":"select 1"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	store := OpenFavorites(path)
	items := store.Items()
	if len(items) != 1 || items[0].Trigger != "" || items[0].SQL != "select 1" {
		t.Fatalf("legacy favorite=%+v", items)
	}
	if err := store.Upsert(FavoriteItem{
		ID: "old", Kind: FavoriteKindSnippet, Title: "旧片段", SQL: "select 1", Trigger: " v100 ",
	}); err != nil {
		t.Fatal(err)
	}
	reloaded := OpenFavorites(path).Items()
	if len(reloaded) != 1 || reloaded[0].Trigger != "v100" {
		t.Fatalf("trigger round trip=%+v", reloaded)
	}
	if ValidTrigger("bad trigger") || !ValidTrigger("top-100_x") {
		t.Fatal("trigger validation mismatch")
	}
}
