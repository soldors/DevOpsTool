package sqlstore

// snippet_test.go · 快捷输入：短语校验、冲突检测、精确匹配与模板展开。

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func snippetStore(t *testing.T, items ...FavoriteItem) *FavoritesStore {
	t.Helper()
	store := OpenFavorites(filepath.Join(t.TempDir(), "favorites.json"))
	for _, it := range items {
		it.Kind = FavoriteKindSnippet
		if err := store.Upsert(it); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func TestValidateSnippetTrigger(t *testing.T) {
	valid := []string{"bvi", "sel_1", "user-list", "A1", strings.Repeat("a", 32)}
	for _, v := range valid {
		if err := ValidateSnippetTrigger(v); err != nil {
			t.Fatalf("%q should be valid: %v", v, err)
		}
	}
	invalid := []string{"", "a b", "中文", "a.b", "a/b", "a;b", strings.Repeat("a", 33)}
	for _, v := range invalid {
		if err := ValidateSnippetTrigger(v); err == nil {
			t.Fatalf("%q should be rejected", v)
		}
	}
}

func TestSnippetTriggerConflictScopes(t *testing.T) {
	store := snippetStore(t,
		FavoriteItem{ID: "1", Trigger: "bvi", SQL: "select 1", Dialect: "postgres"},
		FavoriteItem{ID: "2", Trigger: "cnt", SQL: "select count(*)", Dialect: SnippetDialectAny},
		FavoriteItem{ID: "3", Trigger: "ora", SQL: "select 3", Dialect: "oracle"},
	)
	// 同方言重名（大小写不敏感）
	if _, ok := store.FindSnippetTriggerConflict("BVI", "postgres", ""); !ok {
		t.Fatal("same dialect duplicate must conflict")
	}
	// any 与具体方言交叉冲突
	if _, ok := store.FindSnippetTriggerConflict("cnt", "mysql", ""); !ok {
		t.Fatal("any vs dialect must conflict")
	}
	if _, ok := store.FindSnippetTriggerConflict("ora", "", ""); !ok {
		t.Fatal("dialect vs any scope must conflict")
	}
	// 不同具体方言不冲突
	if _, ok := store.FindSnippetTriggerConflict("bvi", "mysql", ""); ok {
		t.Fatal("different concrete dialects must not conflict")
	}
	// 编辑自身排除
	if _, ok := store.FindSnippetTriggerConflict("bvi", "postgres", "1"); ok {
		t.Fatal("editing self must be excluded")
	}
}

func TestMatchSnippetByTrigger(t *testing.T) {
	store := snippetStore(t,
		FavoriteItem{ID: "pg", Trigger: "bvi", SQL: "PG", Dialect: "postgres"},
		FavoriteItem{ID: "any", Trigger: "bvi", SQL: "ANY", Dialect: SnippetDialectAny},
		FavoriteItem{ID: "ora", Trigger: "bvi", SQL: "ORA", Dialect: "oracle"},
	)
	// 具体方言优先于 any
	if it, ok := MatchSnippetByTrigger(store, "postgres", "BVI"); !ok || it.SQL != "PG" {
		t.Fatalf("postgres match=%+v ok=%v", it, ok)
	}
	// 无具体方言时回退 any
	if it, ok := MatchSnippetByTrigger(store, "mysql", "bvi"); !ok || it.SQL != "ANY" {
		t.Fatalf("fallback any=%+v ok=%v", it, ok)
	}
	// 精确匹配：前缀/后缀不命中
	if _, ok := MatchSnippetByTrigger(store, "postgres", "bv"); ok {
		t.Fatal("prefix must not match")
	}
	if _, ok := MatchSnippetByTrigger(store, "postgres", "bvi2"); ok {
		t.Fatal("suffix must not match")
	}
	// 空词不命中
	if _, ok := MatchSnippetByTrigger(store, "postgres", "  "); ok {
		t.Fatal("blank word must not match")
	}
}

func TestExpandSnippetTemplate(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.Local)
	// $CURSOR 定位
	sql, pos := ExpandSnippetTemplate("SELECT * FROM t WHERE x = $CURSOR", now)
	if strings.Contains(sql, "$CURSOR") {
		t.Fatalf("marker not removed: %q", sql)
	}
	if pos != len(sql) {
		t.Fatalf("cursor=%d want %d", pos, len(sql))
	}
	// 中间光标 + $DATE
	sql, pos = ExpandSnippetTemplate("SELECT '$DATE', $CURSOR FROM t", now)
	if !strings.Contains(sql, "2026-12-06") || strings.Contains(sql, "$DATE") {
		t.Fatalf("date expansion failed: %q", sql)
	}
	wantPos := strings.Index(sql, " FROM t")
	if pos != wantPos {
		t.Fatalf("cursor=%d want %d (%q)", pos, wantPos, sql)
	}
	// $0 与无占位符
	if sql, pos := ExpandSnippetTemplate("SELECT 1 $0", now); pos != len("SELECT 1 ") {
		t.Fatalf("$0 cursor=%d (%q)", pos, sql)
	}
	if sql, pos := ExpandSnippetTemplate("SELECT 2", now); sql != "SELECT 2" || pos != len(sql) {
		t.Fatalf("no marker: %q pos=%d", sql, pos)
	}
	// UTF-8 安全：多字节前缀 + 光标
	sql, pos = ExpandSnippetTemplate("-- 注释 $CURSOR", now)
	if pos != len(sql) || pos < 6 {
		t.Fatalf("utf8 cursor=%d len=%d", pos, len(sql))
	}
}
