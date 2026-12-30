package main

import (
	"testing"
	"text/scanner"

	"opstool/internal/core/sqltext"
)

func TestV12ClauseWeights(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	ctx := sqltext.CompletionContext{Prefix: "", Sources: []sqltext.CompletionSource{{Table: "t"}}}
	items := []sqltext.CompletionItem{
		{Name: "WHEN", Kind: sqltext.CompletionKeyword},
		{Name: "SELECT", Kind: sqltext.CompletionKeyword},
		{Name: "WHERE", Kind: sqltext.CompletionKeyword},
	}
	d.rankCompletionItemsScored(&ctx, "FROM", items)
	if items[0].Name != "WHERE" {
		t.Fatalf("FROM 子句后 WHERE 应排第一: %+v", items)
	}
	// SELECT 子句（尚无 FROM）时 FROM 最前。
	items2 := []sqltext.CompletionItem{
		{Name: "WHEN", Kind: sqltext.CompletionKeyword},
		{Name: "FROM", Kind: sqltext.CompletionKeyword},
	}
	d.rankCompletionItemsScored(&ctx, "SELECT", items2)
	if items2[0].Name != "FROM" {
		t.Fatalf("SELECT 后 FROM 应排第一: %+v", items2)
	}
	_ = scanner.EOF
}

func TestV12DialectIsolation(t *testing.T) {
	items := []sqltext.CompletionItem{
		{Name: "FLOOR", Kind: sqltext.CompletionFunction, Detail: "PostgreSQL"},
		{Name: "GETDATE", Kind: sqltext.CompletionFunction, Detail: "T-SQL"},
		{Name: "ABS", Kind: sqltext.CompletionFunction, Detail: ""},
	}
	ms := filterCompletionDialect(append([]sqltext.CompletionItem(nil), items...), "mssql")
	for _, it := range ms {
		if it.Detail == "PostgreSQL" {
			t.Fatalf("SQL Server 标签页出现 PostgreSQL 函数: %+v", ms)
		}
	}
	pg := filterCompletionDialect(append([]sqltext.CompletionItem(nil), items...), "postgres")
	for _, it := range pg {
		if it.Detail == "T-SQL" {
			t.Fatalf("PostgreSQL 标签页出现 T-SQL 函数: %+v", pg)
		}
	}
}
