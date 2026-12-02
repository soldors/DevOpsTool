package sqltext

import (
	"strings"
	"testing"
)

func TestSQLQueryReviewSQLServerBracketIdentifier(t *testing.T) {
	const first = "SELECT 1 AS [一]];right]"
	const second = "SELECT 2"
	script := first + "; " + second
	stmts := SplitAllDialect(script, DialectTSQL)
	if len(stmts) != 2 || stmts[0].Text != first || stmts[1].Text != second {
		t.Fatalf("unexpected T-SQL statements: %+v", stmts)
	}
	caret := strings.Index(script, "right")
	for _, sel := range [][2]int{{caret, caret}, {0, len(first)}} {
		stmt, ok := LocateDialect(script, sel[0], sel[1], DialectTSQL)
		if !ok || stmt.Start != 0 || stmt.End != len(first) || stmt.Text != first {
			t.Fatalf("wrong statement for offsets %v: %+v", sel, stmt)
		}
	}
	if err := ValidateReadOnly(first); err != nil {
		t.Fatalf("rejected a single SELECT: %v", err)
	}
	if err := ValidateReadOnly(script); err == nil {
		t.Fatal("accepted two statements following a bracketed identifier")
	}
	if err := ValidateReadOnly("SELECT 1 AS [unclosed"); err == nil {
		t.Fatal("accepted an unclosed bracket identifier")
	}
}

func TestSQLQueryReviewPostgresArraySubscriptDoesNotQuote(t *testing.T) {
	const first = "SELECT ARRAY['[',';'][1]"
	stmts := SplitAll(first + "; SELECT 2")
	if len(stmts) != 2 || stmts[0].Text != first || stmts[1].Text != "SELECT 2" {
		t.Fatalf("unexpected PostgreSQL statements: %+v", stmts)
	}
}
