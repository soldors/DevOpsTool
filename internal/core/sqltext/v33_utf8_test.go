package sqltext

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func v33AssertUTF8Range(t *testing.T, script string, statement Statement) {
	t.Helper()
	if statement.Start < 0 || statement.End > len(script) || statement.Start > statement.End {
		t.Fatalf("invalid UTF-8 range: %+v", statement)
	}
	if statement.Start < len(script) && !utf8.RuneStart(script[statement.Start]) || statement.End < len(script) && !utf8.RuneStart(script[statement.End]) {
		t.Fatalf("range splits a UTF-8 rune: %+v", statement)
	}
	if statement.Text != script[statement.Start:statement.End] || !utf8.ValidString(statement.Text) {
		t.Fatalf("text does not match valid source bytes: %+v", statement)
	}
}

func TestV33C3411UTF8Boundaries(t *testing.T) {
	t.Run("C3411", func(t *testing.T) {
		script := "SELECT '中文'; SELECT 2;"
		start := strings.Index(script, "中") + 1
		end := strings.Index(script, "文") + 1
		statement, ok := Locate(script, start, end)
		if !ok || statement.Text != "中文" || statement.Start != strings.Index(script, "中") || statement.End != strings.Index(script, "文")+len("文") {
			t.Fatalf("Chinese selection = %+v", statement)
		}
		v33AssertUTF8Range(t, script, statement)
	})
	t.Run("C3412", func(t *testing.T) {
		script := "SELECT '😀'; SELECT 2;"
		start := strings.Index(script, "😀") + 1
		end := strings.Index(script, "😀") + len("😀")
		statement, ok := Locate(script, start, end)
		if !ok || statement.Text != "😀" || statement.Start != strings.Index(script, "😀") {
			t.Fatalf("supplementary-plane selection = %+v", statement)
		}
		v33AssertUTF8Range(t, script, statement)
	})
	t.Run("C3413", func(t *testing.T) {
		script := "SELECT 'e\u0301'; SELECT 2;"
		combining := strings.Index(script, "\u0301")
		statement, ok := Locate(script, combining+1, combining+1)
		if !ok || statement.Text != "SELECT 'e\u0301'" {
			t.Fatalf("combining-character cursor = %+v", statement)
		}
		v33AssertUTF8Range(t, script, statement)
	})
	t.Run("C3414", func(t *testing.T) {
		script := "-- 中文\r\nSELECT '值';\r\nSELECT 2;"
		crlf := strings.Index(script, "\r\n")
		statement, ok := Locate(script, crlf+1, 0)
		if !ok || statement.Text != "SELECT '值'" {
			t.Fatalf("CRLF cursor = %+v", statement)
		}
		v33AssertUTF8Range(t, script, statement)
	})
	t.Run("C3415", func(t *testing.T) {
		script := "SELECT '中';\r\nSELECT 2;"
		end := strings.Index(script, "\r\n") + 2
		statement, ok := Locate(script, 0, end)
		if !ok || statement.Text != "SELECT '中'" || statement.End != strings.Index(script, ";") {
			t.Fatalf("selection across terminator = %+v", statement)
		}
		v33AssertUTF8Range(t, script, statement)
	})
}
