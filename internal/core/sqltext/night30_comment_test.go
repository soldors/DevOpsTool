package sqltext

import (
	"strings"
	"testing"
)

func TestNight30C38CommentOnlySelections(t *testing.T) {
	for _, script := range []string{"", " \r\n\t", "-- 注释;\n/* 块; */", "/* 未闭合; }"} {
		if got := SplitAll(script); len(got) != 0 {
			t.Fatalf("comment-only script %q = %+v", script, got)
		}
		if got, ok := Locate(script, 0, len(script)); ok {
			t.Fatalf("comment-only selection %q returned %+v", script, got)
		}
	}
	script := "SELECT 1; /* only ; */ SELECT 2;"
	start := len("SELECT 1; ")
	end := strings.Index(script, "*/") + 2
	got, ok := Locate(script, start, end)
	if !ok || got.Text != "SELECT 2" {
		t.Fatalf("comment selection fallback = %+v, want SELECT 2", got)
	}
	got, ok = Locate("SELECT 1 /* 未闭合;", 0, len("SELECT 1 /* 未闭合;"))
	if !ok || got.Text != "SELECT 1 /* 未闭合" {
		t.Fatalf("unclosed comment fragment = %+v", got)
	}
}
