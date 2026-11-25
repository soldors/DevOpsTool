package sqltext

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func v33AssertStatement(t *testing.T, script string, statement Statement, ok bool, want string) {
	t.Helper()
	if !ok {
		t.Fatal("expected a located statement")
	}
	if statement.Text != want || script[statement.Start:statement.End] != want {
		t.Fatalf("statement = %+v, want %q", statement, want)
	}
	if statement.Start < 0 || statement.End > len(script) || !utf8.ValidString(statement.Text) {
		t.Fatalf("invalid statement range: %+v", statement)
	}
}

func TestV33C3401DefaultSelection(t *testing.T) {
	t.Run("C3401", func(t *testing.T) {
		for _, script := range []string{"", " \t\r\n", "-- comment only\n/* block */"} {
			if statement, ok := Locate(script, 0, 0); ok || statement != (Statement{}) {
				t.Fatalf("empty script %q located %+v", script, statement)
			}
			if statements := SplitAll(script); len(statements) != 0 {
				t.Fatalf("empty script %q split into %+v", script, statements)
			}
		}
	})
	t.Run("C3402", func(t *testing.T) {
		script := " \n\t  SELECT 1;"
		statement, ok := Locate(script, 0, 0)
		v33AssertStatement(t, script, statement, ok, "SELECT 1")
		if statement.Start != strings.Index(script, "SELECT") || statement.End != strings.Index(script, ";") {
			t.Fatalf("leading whitespace range = %+v", statement)
		}
	})
	t.Run("C3403", func(t *testing.T) {
		script := "SELECT 1; SELECT 2;"
		semicolon := strings.Index(script, ";")
		statement, ok := Locate(script, semicolon-1, 0)
		v33AssertStatement(t, script, statement, ok, "SELECT 1")
	})
	t.Run("C3404", func(t *testing.T) {
		script := "SELECT 1;   SELECT 2;"
		semicolon := strings.Index(script, ";")
		statement, ok := Locate(script, semicolon+1, 0)
		v33AssertStatement(t, script, statement, ok, "SELECT 2")
	})
	t.Run("C3405", func(t *testing.T) {
		script := "SELECT 1; -- 尾部注释\n"
		cursor := strings.Index(script, "尾部")
		statement, ok := Locate(script, cursor, 0)
		v33AssertStatement(t, script, statement, ok, "SELECT 1")
	})
}
