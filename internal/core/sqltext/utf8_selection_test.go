package sqltext

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestC3SelectionEndInsideUTF8(t *testing.T) {
	script := "SELECT '中😀'; SELECT 2;"
	emoji := strings.Index(script, "😀")
	statement, ok := Locate(script, 0, emoji+1)
	if !ok {
		t.Fatal("selection not located")
	}
	if !utf8.ValidString(statement.Text) {
		t.Fatalf("selection end split a UTF-8 rune: %q", statement.Text)
	}
	if statement.End != emoji+len("😀") {
		t.Fatalf("selection end = %d, want next UTF-8 boundary %d", statement.End, emoji+len("😀"))
	}
	assertC3Range(t, script, statement)
}

func TestC3SelectionStartInsideUTF8(t *testing.T) {
	script := "SELECT '😀'; SELECT 2;"
	emoji := strings.Index(script, "😀")
	end := strings.Index(script, ";") + 1
	statement, ok := Locate(script, emoji+1, end)
	if !ok {
		t.Fatal("selection not located")
	}
	if !utf8.ValidString(statement.Text) {
		t.Fatalf("selection start split a UTF-8 rune: %q", statement.Text)
	}
	if statement.Start != emoji {
		t.Fatalf("selection start = %d, want previous UTF-8 boundary %d", statement.Start, emoji)
	}
	assertC3Range(t, script, statement)
}

func TestC3CursorAndLegacyBounds(t *testing.T) {
	script := "SELECT '中😀'; SELECT 2;"
	emoji := strings.Index(script, "😀")
	if statement, ok := Locate(script, emoji+1, 0); !ok || statement.Text != "SELECT '中😀'" {
		t.Fatalf("cursor inside supplementary rune = %+v, %v", statement, ok)
	}
	if statement, ok := Locate(script, -10, len(script)+10); !ok || statement.Text != "SELECT '中😀'" {
		t.Fatalf("clamped full selection = %+v, %v", statement, ok)
	}
	if statement, ok := Locate(script, len(script), 0); !ok || statement.Text != "SELECT 2" {
		t.Fatalf("reverse/end cursor contract changed: %+v, %v", statement, ok)
	}
	if statement, ok := Locate(script, emoji+2, emoji+1); !ok || statement.Text != "SELECT '中😀'" {
		t.Fatalf("reverse selection cursor contract changed: %+v, %v", statement, ok)
	}
}

func TestC3CommentSelectionFallback(t *testing.T) {
	script := "-- 中😀 注释\nSELECT 1; SELECT 2;"
	start := strings.Index(script, "--")
	emoji := strings.Index(script, "😀")
	statement, ok := Locate(script, start, emoji+1)
	if !ok || statement.Text != "SELECT 1" {
		t.Fatalf("comment-only selection fallback = %+v, %v", statement, ok)
	}
	assertC3Range(t, script, statement)
}

func assertC3Range(t *testing.T, script string, statement Statement) {
	t.Helper()
	if statement.Start < 0 || statement.End > len(script) || statement.Start > statement.End {
		t.Fatalf("invalid statement range: %+v", statement)
	}
	if statement.Text != script[statement.Start:statement.End] {
		t.Fatalf("statement text is not the original byte slice: %+v", statement)
	}
	if !utf8.ValidString(statement.Text) {
		t.Fatalf("statement text is not valid UTF-8: %q", statement.Text)
	}
}
