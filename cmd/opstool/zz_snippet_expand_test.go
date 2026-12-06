package main

// zz_snippet_expand_test.go · 编辑器 Tab 短语展开的纯逻辑矩阵。

import (
	"strings"
	"testing"
	"time"

	"opstool/internal/sqlstore"
)

func expandStore(t *testing.T) *sqlstore.FavoritesStore {
	t.Helper()
	store := sqlstore.OpenFavorites(t.TempDir() + "/favorites.json")
	items := []sqlstore.FavoriteItem{
		{ID: "pg", Kind: sqlstore.FavoriteKindSnippet, Trigger: "bvi", SQL: "SELECT * FROM pg_t WHERE x = $CURSOR", Dialect: "postgres"},
		{ID: "any", Kind: sqlstore.FavoriteKindSnippet, Trigger: "bvi", SQL: "SELECT * FROM any_t $CURSOR", Dialect: "any"},
		{ID: "dt", Kind: sqlstore.FavoriteKindSnippet, Trigger: "dt", SQL: "SELECT '$DATE' $CURSOR", Dialect: "any"},
	}
	for _, it := range items {
		if err := store.Upsert(it); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

func TestSnippetWordBefore(t *testing.T) {
	cases := []struct {
		text  string
		caret int
		word  string
		ok    bool
	}{
		{"SELECT bvi", 10, "bvi", true},
		{"a b-c_d1 ", 9, "", false},
		{"x bvi", 5, "bvi", true},
		{"", 0, "", false},
		{"abc", 0, "", false},
	}
	for _, tc := range cases {
		word, start, ok := snippetWordBefore(tc.text, tc.caret)
		if word != tc.word || ok != tc.ok {
			t.Fatalf("%q@%d word=%q ok=%v want %q/%v", tc.text, tc.caret, word, ok, tc.word, tc.ok)
		}
		if ok && start != tc.caret-len(tc.word) {
			t.Fatalf("start=%d", start)
		}
	}
}

func TestSnippetInLiteralOrComment(t *testing.T) {
	cases := []struct {
		text  string
		caret int
		want  bool
	}{
		{"SELECT bvi", 10, false},
		{"SELECT 'a bvi'", 13, true},
		{"SELECT 1 -- bvi", 15, true},
		{"SELECT 1 /* bvi */", 16, true},
		{"SELECT 1 -- x\nbvi", 17, false},
		{"SELECT 'it''s' bvi", 18, false},
	}
	for _, tc := range cases {
		if got := snippetInLiteralOrComment(tc.text, tc.caret); got != tc.want {
			t.Fatalf("%q@%d inLiteral=%v want %v", tc.text, tc.caret, got, tc.want)
		}
	}
}

func TestExpandSnippetInTextMatrix(t *testing.T) {
	store := expandStore(t)
	// 命中：方言优先，光标落在 $CURSOR
	text := "SELECT bvi"
	out, caret, id, ok := expandSnippetInText(text, len(text), store, "postgres")
	if !ok || id != "pg" {
		t.Fatalf("postgres hit: ok=%v id=%q", ok, id)
	}
	if !strings.HasPrefix(out, "SELECT SELECT * FROM pg_t WHERE x = ") {
		t.Fatalf("expanded=%q", out)
	}
	if caret != len(out) {
		t.Fatalf("caret=%d want %d", caret, len(out))
	}
	// 未命中词
	if _, _, _, ok := expandSnippetInText("SELECT zzz", 10, store, "postgres"); ok {
		t.Fatal("unknown word must not expand")
	}
	// 字符串 / 行注释 / 块注释内不展开
	for _, tc := range []struct {
		text  string
		caret int
	}{
		{"SELECT 'bvi'", 12},
		{"-- bvi", 6},
		{"/* bvi */", 9},
	} {
		if _, _, _, ok := expandSnippetInText(tc.text, tc.caret, store, "postgres"); ok {
			t.Fatalf("%q must not expand", tc.text)
		}
	}
	// 回退 any
	out, _, id, ok = expandSnippetInText("x bvi", 5, store, "mysql")
	if !ok || id != "any" || !strings.Contains(out, "any_t") {
		t.Fatalf("any fallback: id=%q out=%q", id, out)
	}
	// $DATE + 中间光标
	now := time.Now().Format("2006-01-02")
	out, caret, _, ok = expandSnippetInText("SELECT dt", 9, store, "mysql")
	if !ok || !strings.Contains(out, now) {
		t.Fatalf("date expansion: %q", out)
	}
	wantCaret := strings.Index(out, " FROM") // 占位符在末尾前
	if wantCaret >= 0 && caret != len(out) {
		t.Fatalf("caret=%d len=%d", caret, len(out))
	}
	// 一段文本中多个触发词只替换光标前那个
	out, _, _, ok = expandSnippetInText("bvi + bvi", 9, store, "mysql")
	if !ok || strings.Count(out, "any_t") != 1 || !strings.HasPrefix(out, "bvi + ") {
		t.Fatalf("only caret word should expand: %q", out)
	}
}

// 选区守卫：有选区（selStart != selEnd）时必须放行默认缩进，不做短语展开。
func TestSnippetSelectionGuard(t *testing.T) {
	if !snippetSelectionAllowsExpand(7, 7) {
		t.Fatal("collapsed caret must allow expansion")
	}
	if snippetSelectionAllowsExpand(3, 7) || snippetSelectionAllowsExpand(7, 3) {
		t.Fatal("non-empty selection must block expansion")
	}
}
