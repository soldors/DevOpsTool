package sqltext

import (
	"strings"
	"testing"
)

func TestV33C3416SelectionSemantics(t *testing.T) {
	t.Run("C3416", func(t *testing.T) {
		script := "SELECT 1; SELECT 2; SELECT 3;"
		start := strings.Index(script, "SELECT 2")
		statement, ok := Locate(script, start, start+len("SELECT 2"))
		v33AssertStatement(t, script, statement, ok, "SELECT 2")
	})
	t.Run("C3417", func(t *testing.T) {
		script := "SELECT 1; SELECT 2;"
		second := strings.Index(script, "SELECT 2")
		statement, ok := Locate(script, second+3, 2)
		v33AssertStatement(t, script, statement, ok, "SELECT 2")
	})
	t.Run("C3418", func(t *testing.T) {
		script := "SELECT 1;   SELECT 2;"
		start := strings.Index(script, "   ")
		statement, ok := Locate(script, start, start+2)
		v33AssertStatement(t, script, statement, ok, "SELECT 2")
	})
	t.Run("C3419", func(t *testing.T) {
		script := "SELECT 1; SELECT 2; SELECT 3;"
		statement, ok := Locate(script, 0, len(script))
		v33AssertStatement(t, script, statement, ok, "SELECT 1")
	})
	t.Run("C3420", func(t *testing.T) {
		script := "/* 头注释 */ SELECT 1; /* 尾注释 */"
		statement, ok := Locate(script, 0, len(script))
		v33AssertStatement(t, script, statement, ok, "SELECT 1")
		if statement.Start != strings.Index(script, "SELECT") || statement.End != strings.Index(script, ";") {
			t.Fatalf("comment-trimmed range = %+v", statement)
		}
	})
}
