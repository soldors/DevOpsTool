package sqltext

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNight30C11UTF8SelectionMatrix(t *testing.T) {
	script := "SELECT '中😀',\r\n  'é'; SELECT 2;"
	stmts := SplitAll(script)
	if len(stmts) != 2 {
		t.Fatalf("statements = %+v", stmts)
	}
	for offset := 0; offset <= len(script); offset++ {
		got, ok := Locate(script, offset, offset)
		if !ok || !utf8.ValidString(got.Text) || script[got.Start:got.End] != got.Text {
			t.Fatalf("cursor %d = %+v, %v", offset, got, ok)
		}
		found := false
		for _, st := range stmts {
			found = found || got == st
		}
		if !found {
			t.Fatalf("cursor %d returned noncanonical %+v", offset, got)
		}
	}
	for start := 0; start <= len(script); start++ {
		for end := start; end <= len(script); end++ {
			got, ok := Locate(script, start, end)
			if !ok || got.Start < 0 || got.End > len(script) || !utf8.ValidString(got.Text) || script[got.Start:got.End] != got.Text {
				t.Fatalf("selection %d:%d = %+v, %v", start, end, got, ok)
			}
			if !utf8.RuneStart(script[got.Start]) || got.End < len(script) && !utf8.RuneStart(script[got.End]) {
				t.Fatalf("selection %d:%d split UTF-8: %+v", start, end, got)
			}
		}
	}

	firstEnd := strings.Index(script, ";") + 1
	if got, ok := Locate(script, 0, firstEnd); !ok || got != stmts[0] {
		t.Fatalf("forward selection = %+v, want %+v", got, stmts[0])
	}
	if got, ok := Locate(script, firstEnd, 0); !ok || got != stmts[1] {
		t.Fatalf("reverse selection cursor = %+v, want %+v", got, stmts[1])
	}
	emoji := strings.Index(script, "😀")
	if got, ok := Locate(script, emoji+1, emoji+1); !ok || got != stmts[0] {
		t.Fatalf("inside supplementary cursor = %+v, want %+v", got, stmts[0])
	}
}
