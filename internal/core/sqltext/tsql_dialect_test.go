package sqltext

import (
	"slices"
	"testing"
)

func TestTSQLDoesNotSuggestPostgresBuiltins(t *testing.T) {
	for _, example := range []struct{ text, postgresOnly string }{
		{"SELECT DATE_TR", "DATE_TRUNC"},
		{"SELECT * FROM LAT", "LATERAL"},
		{"SELECT RETURN", "RETURNING"},
	} {
		site, valid := CompletionAtDialect(example.text, len(example.text), DialectTSQL)
		if !valid {
			t.Fatalf("completion site could not be analyzed: %q", example.text)
		}
		for _, item := range site.Suggest(nil, 60) {
			if item.Name == example.postgresOnly {
				t.Errorf("%s suggests PostgreSQL %s", example.text, item.Name)
			}
		}
	}
}

func TestTSQLSuggestsDialectCandidates(t *testing.T) {
	for _, tt := range []struct {
		text, want string
		kind       CompletionKind
	}{
		{text: "SELECT GET", want: "GETDATE", kind: CompletionFunction},
		{text: "SELECT ISN", want: "ISNULL", kind: CompletionFunction},
		{text: "SELECT TO", want: "TOP", kind: CompletionKeyword},
		{text: "TOP", want: "TOP", kind: CompletionKeyword},
	} {
		site, ok := CompletionAtDialect(tt.text, len(tt.text), DialectTSQL)
		if !ok || site.Dialect != DialectTSQL {
			t.Fatalf("context for %q: %+v %v", tt.text, site, ok)
		}
		items := site.Suggest(nil, 100)
		if !slices.ContainsFunc(items, func(item CompletionItem) bool { return item.Name == tt.want && item.Kind == tt.kind }) {
			t.Fatalf("%q missing %s %s in %+v", tt.text, tt.kind, tt.want, items)
		}
	}
}

func TestPostgresKeepsOriginalCandidates(t *testing.T) {
	for _, tt := range []struct{ text, want string }{
		{"SELECT DATE_TR", "DATE_TRUNC"},
		{"SELECT * FROM LAT", "LATERAL"},
	} {
		site, ok := CompletionAt(tt.text, len(tt.text))
		if !ok || site.Dialect != DialectPostgres {
			t.Fatalf("context for %q: %+v %v", tt.text, site, ok)
		}
		items := site.Suggest(nil, 100)
		if !slices.ContainsFunc(items, func(item CompletionItem) bool { return item.Name == tt.want }) {
			t.Fatalf("%q lost PostgreSQL candidate %s in %+v", tt.text, tt.want, items)
		}
	}
}

func TestDialectIdentifierQuoting(t *testing.T) {
	tsql, ok := CompletionAtDialect("SELECT [ord|", len("SELECT [ord"), DialectTSQL)
	if !ok || tsql.Identifier(`order]s`, false) != `[order]]s]` {
		t.Fatalf("T-SQL identifier quoting: %+v", tsql)
	}
	postgres, ok := CompletionAt(`SELECT "ord|`, len(`SELECT "ord`))
	if !ok || postgres.Identifier(`order"name`, false) != `"order""name"` {
		t.Fatalf("PostgreSQL identifier quoting: %+v", postgres)
	}
}
