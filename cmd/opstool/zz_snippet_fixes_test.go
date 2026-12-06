package main

// zz_snippet_fixes_test.go · 片段文本/方言/补全/删除确认回归。

import (
	"path/filepath"
	"strings"
	"testing"

	"opstool/internal/sqlstore"
)

func TestSnippetSQLNewlineNormalization(t *testing.T) {
	in := "SELECT 1\nFROM t\r\nWHERE a=1\r"
	crlf := snippetNormalizeSQLForEdit(in)
	if strings.Contains(strings.ReplaceAll(crlf, "\r\n", ""), "\n") {
		t.Fatalf("EDIT text must be pure CRLF: %q", crlf)
	}
	if strings.Count(crlf, "\r\n") != 3 {
		t.Fatalf("want 3 CRLF, got %q", crlf)
	}
	if back := snippetNormalizeSQLFromEdit(crlf); strings.Contains(back, "\r") {
		t.Fatalf("save text must be LF: %q", back)
	}
}

func TestSnippetOneLinePreviewCollapsesLines(t *testing.T) {
	sql := "-- 注释\nSELECT 1;\r\nselect *\tFROM t   WHERE x = 1"
	got := snippetOneLinePreview(sql)
	if strings.ContainsAny(got, "\r\n\t") {
		t.Fatalf("preview must not contain line breaks/tabs: %q", got)
	}
	if strings.Contains(got, "注释SELECT") || strings.Contains(got, "1;select") {
		t.Fatalf("preview glued tokens: %q", got)
	}
	if !strings.Contains(got, "-- 注释 SELECT 1; select * FROM t WHERE x = 1") {
		t.Fatalf("unexpected preview: %q", got)
	}
	if got := snippetOneLinePreview("a  b"); got != "a b" {
		t.Fatalf("multi-space collapse: %q", got)
	}
}

func TestSnippetDialectLabels(t *testing.T) {
	cases := map[string]string{
		"mssql": "SQL Server", "sql server": "SQL Server", "oracle": "Oracle",
		"postgres": "PostgreSQL", "postgresql": "PostgreSQL", "mysql": "MySQL",
		"any": "通用", "": "通用",
	}
	for in, want := range cases {
		if got := snippetDialectLabel(in); got != want {
			t.Fatalf("%q => %q want %q", in, got, want)
		}
	}
}

func TestSnippetCompletionDetailDedupesTrigger(t *testing.T) {
	if got := snippetCompletionDetail("bvi", "bvi", "SELECT *\nFROM t"); got != "SELECT * FROM t" {
		t.Fatalf("duplicate trigger detail=%q", got)
	}
	if got := snippetCompletionDetail("", "bvi", "SELECT 1"); got != "SELECT 1" {
		t.Fatalf("empty title detail=%q", got)
	}
	if got := snippetCompletionDetail("业务访问", "bvi", "SELECT 1"); got != "业务访问" {
		t.Fatalf("distinct title must be kept: %q", got)
	}
}

func TestSnippetDeleteConfirmSeam(t *testing.T) {
	prev := snippetDeleteConfirm
	t.Cleanup(func() { snippetDeleteConfirm = prev })
	store := sqlstore.OpenFavorites(filepath.Join(t.TempDir(), "f.json"))
	item := sqlstore.FavoriteItem{ID: "1", Kind: sqlstore.FavoriteKindSnippet, Trigger: "bvi", SQL: "SELECT 1"}
	if err := store.Upsert(item); err != nil {
		t.Fatal(err)
	}
	asked := 0
	snippetDeleteConfirm = func(owner uintptr, msg string) bool { asked++; return false }
	if snippetDeleteConfirm(0, "x") {
		t.Fatal("cancel must return false")
	}
	if asked != 1 || len(store.Items()) != 1 {
		t.Fatal("cancel must keep the snippet")
	}
	snippetDeleteConfirm = func(owner uintptr, msg string) bool { asked++; return true }
	if !snippetDeleteConfirm(0, "x") {
		t.Fatal("confirm must return true")
	}
	if err := store.Remove("1"); err != nil {
		t.Fatal(err)
	}
	if len(store.Items()) != 0 {
		t.Fatal("confirmed delete must remove the snippet")
	}
}
