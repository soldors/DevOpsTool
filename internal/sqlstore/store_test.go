package sqlstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFavoritesPersistDedupAndOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "favorites.json")
	s := OpenFavorites(path)
	it := FavoriteItem{Kind: FavoriteKindObject, ConnID: "c1", Database: "db", Schema: "public", ObjectName: "orders", ObjectType: "table"}
	on, err := s.ToggleObjectFavorite(it)
	if err != nil || !on {
		t.Fatalf("toggle on=%v err=%v", on, err)
	}
	if _, err := s.ToggleObjectFavorite(it); err != nil {
		t.Fatal(err)
	}
	if s.IsObjectFavorited("c1", "db", "public", "orders", "table") {
		t.Fatal("object not removed")
	}
	on, _ = s.ToggleObjectFavorite(it)
	if !on {
		t.Fatal("object not re-added")
	}
	items := s.Items()
	if len(items) != 1 || items[0].ID == "" {
		t.Fatalf("items=%+v", items)
	}
	if err := s.Upsert(FavoriteItem{Kind: FavoriteKindSnippet, Title: "q", SQL: "select 1", Group: "g"}); err != nil {
		t.Fatal(err)
	}
	loaded := OpenFavorites(path)
	if got := loaded.Items(); len(got) != 2 {
		t.Fatalf("reload=%d", len(got))
	}
	if err := loaded.RemoveObject("c1", "db", "public", "orders", "table"); err != nil {
		t.Fatal(err)
	}
	if loaded.IsObjectFavorited("c1", "db", "public", "orders", "table") {
		t.Fatal("RemoveObject did not remove by natural key")
	}
}

func TestHistoryAppendBadLineAndTruncate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sql_history.jsonl")
	if err := os.WriteFile(path, []byte("{bad json}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := OpenHistory(path)
	if h.Count() != 0 {
		t.Fatalf("bad line count=%d", h.Count())
	}
	long := strings.Repeat("x", historyMaxSQLBytes+10)
	if err := h.Append(SQLHistoryEntry{SQL: long, Status: HistorySuccess}); err != nil {
		t.Fatal(err)
	}
	es := h.Entries()
	if len(es) != 1 || !es[0].Truncated {
		t.Fatalf("truncate entry=%+v", es)
	}
	if len(es[0].SQL) > historyMaxSQLBytes {
		t.Fatalf("sql too long: %d", len(es[0].SQL))
	}
	reloaded := OpenHistory(path)
	if reloaded.Count() != 1 {
		t.Fatalf("reload count=%d", reloaded.Count())
	}
}

func TestHistoryCompactAt2500(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sql_history.jsonl")
	h := OpenHistory(path)
	for i := 0; i < historyCompactAt; i++ {
		if err := h.Append(SQLHistoryEntry{SQL: "select 1", ExecutedAt: time.Unix(int64(i), 0), Status: HistorySuccess}); err != nil {
			t.Fatal(err)
		}
	}
	if got := h.Count(); got != historyLimit {
		t.Fatalf("count=%d want=%d", got, historyLimit)
	}
	reloaded := OpenHistory(path)
	if got := reloaded.Count(); got > historyLimit {
		t.Fatalf("reloaded=%d", got)
	}
	if err := h.Clear(); err != nil || h.Count() != 0 {
		t.Fatalf("clear err=%v count=%d", err, h.Count())
	}
}
