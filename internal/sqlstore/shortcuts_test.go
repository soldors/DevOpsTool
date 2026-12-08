package sqlstore

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestShortcutsMigrateOnceAndKeepFavoritesIndependent(t *testing.T) {
	dir := t.TempDir()
	favoritesPath := filepath.Join(dir, "favorites.json")
	shortcutPath := filepath.Join(dir, "sql_shortcuts.json")
	favorites := OpenFavorites(favoritesPath)
	shared := FavoriteItem{ID: "shared", Kind: FavoriteKindSnippet, Title: "分组计数", Trigger: "grp",
		Dialect: "mssql", SQL: "SELECT 1;", Path: filepath.Join(dir, "snippets", "saved.sql")}
	for _, item := range []FavoriteItem{
		shared, {ID: "snippet", Kind: FavoriteKindSnippet, SQL: "SELECT 2;"},
		{ID: "object", Kind: FavoriteKindObject, ConnID: "db", ObjectName: "orders", ObjectType: "table"},
	} {
		if err := favorites.Upsert(item); err != nil {
			t.Fatal(err)
		}
	}
	original, err := os.ReadFile(favoritesPath)
	if err != nil {
		t.Fatal(err)
	}
	shortcuts, err := OpenShortcuts(shortcutPath, favoritesPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	copied, ok := MatchSnippetByTrigger(shortcuts, "mssql", "GRP")
	if !ok || len(shortcuts.Items()) != 1 || copied.ID != shared.ID || copied.SQL != shared.SQL || copied.Path != "" {
		t.Fatalf("migration did not keep the trigger independent of the favorite file: %+v", shortcuts.Items())
	}
	unchanged, err := os.ReadFile(favoritesPath)
	if err != nil || !bytes.Equal(unchanged, original) {
		t.Fatalf("first open changed the legacy favorites: %v", err)
	}

	copied.SQL = "SELECT 3;"
	if err := shortcuts.Upsert(copied); err != nil {
		t.Fatal(err)
	}
	if got, _ := MatchSnippetByTrigger(OpenFavorites(favoritesPath), "mssql", "grp"); got.SQL != shared.SQL {
		t.Fatalf("shortcut edit changed favorite: %+v", got)
	}
	shared.SQL = "SELECT 4;"
	if err := favorites.Upsert(shared); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenShortcuts(shortcutPath, favoritesPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := MatchSnippetByTrigger(reopened, "mssql", "grp"); got.SQL != copied.SQL {
		t.Fatalf("favorite edit changed shortcut after restart: %+v", got)
	}
	if err := reopened.Remove(shared.ID); err != nil {
		t.Fatal(err)
	}
	reopened, err = OpenShortcuts(shortcutPath, favoritesPath, []FavoriteItem{copied})
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.Items()) != 0 || len(OpenFavorites(favoritesPath).Items()) != 3 {
		t.Fatal("deletion must persist without touching favorites or reimporting on restart")
	}
}

func TestShortcutsRetryMigrationAfterUnreadableLegacyData(t *testing.T) {
	dir := t.TempDir()
	favoritesPath := filepath.Join(dir, "favorites.json")
	shortcutPath := filepath.Join(dir, "sql_shortcuts.json")
	if err := os.WriteFile(favoritesPath, []byte("{invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenShortcuts(shortcutPath, favoritesPath, nil); err == nil {
		t.Fatal("unreadable favorites must not count as a successful migration")
	}
	if _, err := os.Stat(shortcutPath); !os.IsNotExist(err) {
		t.Fatalf("failed migration created a shortcut file: %v", err)
	}
	favorites := OpenFavorites(favoritesPath)
	if err := favorites.Upsert(FavoriteItem{Kind: FavoriteKindSnippet, Trigger: "retry", SQL: "SELECT 1;"}); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenShortcuts(shortcutPath, favoritesPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := MatchSnippetByTrigger(reopened, "", "retry"); !ok {
		t.Fatal("migration did not retry")
	}
}
