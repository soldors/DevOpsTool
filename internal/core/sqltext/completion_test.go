package sqltext

import (
	"strings"
	"testing"
)

func completionAtMarker(t *testing.T, script string) CompletionContext {
	t.Helper()
	return completionAtMarkerDialect(t, script, DialectPostgres)
}

func tsqlCompletionAtMarker(t *testing.T, script string) CompletionContext {
	t.Helper()
	return completionAtMarkerDialect(t, script, DialectTSQL)
}

func completionAtMarkerDialect(t *testing.T, script string, dialect Dialect) CompletionContext {
	t.Helper()
	caret := strings.IndexByte(script, '|')
	if caret < 0 {
		t.Fatal("missing caret marker")
	}
	ctx, ok := CompletionAtDialect(script[:caret]+script[caret+1:], caret, dialect)
	if !ok {
		t.Fatalf("completion unexpectedly unavailable at %q", script)
	}
	return ctx
}

func TestCompletionContextScopes(t *testing.T) {
	tests := []struct {
		script                                  string
		mode                                    CompletionMode
		qualifier, schema, table, alias, column string
	}{
		{script: "seL|", mode: CompleteStatement},
		{script: "SELECT * FROM /* target */ app.ord|", mode: CompleteRelation, qualifier: "app"},
		{script: "SELECT * FROM first, |", mode: CompleteRelation},
		{script: "CALL app.pr|", mode: CompleteProcedure, qualifier: "app"},
		{script: `SELECT u.名|称 FROM "业务"."订单" AS u`, mode: CompleteMember, qualifier: "u", schema: "业务", table: "订单", alias: "u"},
		{script: "SELECT a.| FROM sales.orders a JOIN sales.items i ON i.id = a.id", mode: CompleteMember, qualifier: "a", schema: "sales", table: "orders", alias: "a"},
		{script: "SELECT (/* nested */ SELECT u.| FROM inner_table u) FROM outer_table u", mode: CompleteMember, qualifier: "u", table: "inner_table", alias: "u"},
		{script: "SELECT (SELECT o.| FROM child c) FROM parent AS o", mode: CompleteMember, qualifier: "o", table: "parent", alias: "o"},
		{script: "WITH q(label) AS (SELECT name FROM users) SELECT q.la| FROM q", mode: CompleteMember, qualifier: "q", table: "q", alias: "q", column: "label"},
		{script: "SELECT t.na| FROM (SELECT name, n AS count FROM users) AS t", mode: CompleteMember, qualifier: "t", alias: "t", column: "name"},
		{script: "SELECT u.id FROM users u; SELECT u.na| FROM unrelated u", mode: CompleteMember, qualifier: "u", table: "unrelated", alias: "u"},
		{script: "SELECT u.id FROM users u UNION ALL SELECT u.na| FROM unrelated u", mode: CompleteMember, qualifier: "u", table: "unrelated", alias: "u"},
	}
	for _, tt := range tests {
		t.Run(tt.script, func(t *testing.T) {
			ctx := completionAtMarker(t, tt.script)
			if ctx.Mode != tt.mode {
				t.Fatalf("mode %v want %v, context %+v", ctx.Mode, tt.mode, ctx)
			}
			if tt.qualifier != "" && (len(ctx.Qualifiers) == 0 || ctx.Qualifiers[0] != tt.qualifier) {
				t.Fatalf("qualifiers %+v want %q", ctx.Qualifiers, tt.qualifier)
			}
			if tt.alias != "" {
				sources := ctx.CompletionSources()
				if len(sources) != 1 || sources[0].Schema != tt.schema || sources[0].Table != tt.table || sources[0].Alias != tt.alias {
					t.Fatalf("wrong resolved source: %+v", sources)
				}
				if tt.column != "" && (!sources[0].Local || len(sources[0].Columns) == 0 || sources[0].Columns[0] != tt.column) {
					t.Fatalf("local projection: %+v", sources[0])
				}
			}
		})
	}
}

func TestTSQLCompletionBracketScopes(t *testing.T) {
	for _, tt := range []struct {
		script                          string
		mode                            CompletionMode
		qualifier, schema, table, alias string
	}{
		{script: "SELECT * FROM [sales].[ord|", mode: CompleteRelation, qualifier: "sales"},
		{script: "SELECT * FROM [dbo].[order]]s|", mode: CompleteRelation, qualifier: "dbo"},
		{script: "SELECT [o].[na|me] FROM [sales].[order]]s] AS [o]", mode: CompleteMember, qualifier: "o", schema: "sales", table: "order]s", alias: "o"},
		{script: "SELECT [o].| FROM [sales].[order]]s] AS [o]", mode: CompleteMember, qualifier: "o", schema: "sales", table: "order]s", alias: "o"},
	} {
		t.Run(tt.script, func(t *testing.T) {
			ctx := tsqlCompletionAtMarker(t, tt.script)
			if ctx.Mode != tt.mode || len(ctx.Qualifiers) == 0 || ctx.Qualifiers[0] != tt.qualifier {
				t.Fatalf("wrong T-SQL context: %+v", ctx)
			}
			if tt.alias != "" {
				sources := ctx.CompletionSources()
				if len(sources) != 1 || sources[0].Schema != tt.schema || sources[0].Table != tt.table || sources[0].Alias != tt.alias {
					t.Fatalf("wrong resolved source: %+v", sources)
				}
			}
		})
	}
}

func TestCompletionUTF8RangesAndOpaqueText(t *testing.T) {
	script := `SELECT u."客户|名称" FROM customer AS u`
	ctx := completionAtMarker(t, script)
	text := strings.Replace(script, "|", "", 1)
	if !ctx.Quoted || ctx.Prefix != "客户" || text[ctx.Start:ctx.End] != `"客户名称"` {
		t.Fatalf("byte span did not cover quoted identifier: %+v", ctx)
	}
	for _, script := range []string{
		"SELECT -- co|unt", "/* outer /* in|side */ out */", "SELECT E'abc\\'de|f'",
		"SELECT $标记$te|xt;$标记$", "SELECT 'unclosed|", "SELECT $$unclosed|",
	} {
		caret := strings.IndexByte(script, '|')
		if ctx, ok := CompletionAt(strings.Replace(script, "|", "", 1), caret); ok {
			t.Errorf("completion inside %q: %+v", script, ctx)
		}
	}
}

func TestCompletionBracketIdentifierRanges(t *testing.T) {
	for _, tt := range []struct {
		script, prefix, span string
	}{
		{script: "SELECT * FROM [客|户 订单]", prefix: "客", span: "[客户 订单]"},
		{script: "SELECT * FROM [order]]s|]", prefix: "order]s", span: "[order]]s]"},
		{script: "SELECT * FROM [order|", prefix: "order", span: "[order"},
	} {
		ctx := tsqlCompletionAtMarker(t, tt.script)
		text := strings.Replace(tt.script, "|", "", 1)
		if !ctx.Quoted || !ctx.BracketQuoted || ctx.Prefix != tt.prefix || text[ctx.Start:ctx.End] != tt.span {
			t.Fatalf("wrong bracket completion span for %q: %+v", tt.script, ctx)
		}
	}
}

func TestPostgresArraySubscriptIsNotBracketIdentifier(t *testing.T) {
	ctx := completionAtMarker(t, "SELECT arr[idx|")
	if ctx.Quoted || ctx.BracketQuoted || ctx.Prefix != "idx" {
		t.Fatalf("PostgreSQL array subscript changed: %+v", ctx)
	}
}

func TestCompletionStableCatalogIdentity(t *testing.T) {
	ctx := completionAtMarker(t, "SELECT * FROM ord|")
	items := []CompletionItem{
		{Name: "orders", Detail: "z_schema", Kind: CompletionTable, Key: "object-2"},
		{Name: "orders", Detail: "a_schema", Kind: CompletionTable, Key: "object-1"},
	}
	got := ctx.Suggest(items, 10)
	if len(got) != 2 || got[0].Key != "object-2" || got[1].Key != "object-1" {
		t.Fatalf("catalog order or same-name identity changed: %+v", got)
	}
}

func TestCompletionRankingAndOutputAliases(t *testing.T) {
	ctx := completionAtMarker(t, "SELECT name AS display_name FROM users ORDER BY dis|")
	got := ctx.Suggest([]CompletionItem{{Name: "display_note", Kind: CompletionColumn}}, 10)
	if len(got) < 2 || got[0].Name != "display_name" || got[0].Detail != "查询输出" {
		t.Fatalf("ORDER BY output alias missing: %+v", got)
	}
	ctx = completionAtMarker(t, "select co| from users u")
	got = ctx.Suggest([]CompletionItem{{Name: "account", Kind: CompletionColumn}, {Name: "country", Kind: CompletionColumn}}, 20)
	if len(got) == 0 || got[0].Name != "country" {
		t.Fatalf("scoped prefix should rank first: %+v", got)
	}
	if CompletionIdentifier("select", false) != `"select"` || CompletionIdentifier(`Odd"Name`, false) != `"Odd""Name"` {
		t.Fatal("identifiers must retain exact PostgreSQL spelling")
	}
}

func TestTSQLCompletionScopesUndelimitedUpdates(t *testing.T) {
	for _, tc := range []struct {
		sql, table string
	}{
		{"SELECT vis| FROM dbo.visits\r\n\r\nUPDATE dbo.notes SET visit_note = NULL", "visits"},
		{"SELECT * FROM dbo.visits WHERE visit_no = 'UPDATE dbo.notes'\nUPDATE dbo.notes SET vis| = NULL", "notes"},
		{"UPDATE dbo.notes SET visit_note = NULL\nSELECT vis| FROM dbo.visits", "visits"},
		{"UPDATE dbo.notes SET vis| = NULL\nSELECT visit_no FROM dbo.visits", "notes"},
		{"SELECT vis| FROM dbo.visits\nSELECT id FROM dbo.notes\nUPDATE dbo.notes SET visit_note = NULL", "visits"},
		{"WITH q AS (SELECT visit_no FROM dbo.visits) SELECT vis| FROM q\nUPDATE dbo.notes SET visit_note = NULL", "q"},
		{"SELECT vis| FROM dbo.visits UNION ALL SELECT visit_no FROM dbo.notes\nUPDATE dbo.notes SET visit_note = NULL", "visits"},
		{"SELECT visit_no FROM dbo.visits UNION ALL SELECT vis| FROM dbo.notes\nUPDATE dbo.notes SET visit_note = NULL", "notes"},
	} {
		t.Run(tc.sql, func(t *testing.T) {
			ctx := tsqlCompletionAtMarker(t, tc.sql)
			if got := ctx.CompletionSources(); len(got) != 1 || got[0].Table != tc.table || ctx.Mode != CompleteExpression {
				t.Fatalf("want only %s in expression scope, got %+v", tc.table, ctx)
			}
		})
	}
}

func TestCompletionSuggestsSetAfterUpdateTarget(t *testing.T) {
	for _, tc := range []struct {
		sql  string
		want bool
	}{
		{"UPDATE dbo.visits se|", true},
		{"UPDATE [dbo].[visits] |", true},
		{"UPDATE dbo.visits SE| WHERE visit_no = 1", true},
		{"UPDATE se|", false},
		{"UPDATE dbo.se|", false},
		{"UPDATE dbo.visits SET se|", false},
		{"UPDATE dbo.visits SET name = se|", false},
		{"SELECT se| FROM dbo.visits", false},
		{"UPDATE dbo.visits [se|]", false},
	} {
		t.Run(tc.sql, func(t *testing.T) {
			ctx := tsqlCompletionAtMarker(t, tc.sql)
			found := false
			for _, item := range ctx.Suggest(nil, 100) {
				found = found || item.Kind == CompletionKeyword && item.Name == "SET"
			}
			if found != tc.want {
				t.Fatalf("SET suggested = %t, want %t", found, tc.want)
			}
		})
	}
}
