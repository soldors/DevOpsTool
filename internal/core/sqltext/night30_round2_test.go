package sqltext

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestNight30C27DeclarationSequence(t *testing.T) {
	script := `WITH src AS (SELECT 'a;b'::text AS v)
	SELECT v FROM src; -- 注释;
	SELECT $tag$文本;分号$tag$ AS body; SELECT 2;`
	stmts := SplitAll(script)
	want := []string{
		"WITH src AS (SELECT 'a;b'::text AS v)\n\tSELECT v FROM src",
		"SELECT $tag$文本;分号$tag$ AS body",
		"SELECT 2",
	}
	if got := c3StatementTexts(stmts); !reflect.DeepEqual(got, want) {
		t.Fatalf("declaration sequence = %q, want %q", got, want)
	}
	c7AssertScriptRanges(t, script, stmts)
	c7AssertEveryCursor(t, script, stmts)
}

func TestNight30C56ASCIIAndFullwidthSemicolons(t *testing.T) {
	script := "SELECT '中；文';\r\nSELECT 1； SELECT 2;"
	stmts := SplitAll(script)
	want := []string{"SELECT '中；文'", "SELECT 1； SELECT 2"}
	if got := c3StatementTexts(stmts); !reflect.DeepEqual(got, want) {
		t.Fatalf("mixed semicolons = %q, want %q", got, want)
	}
	c7AssertScriptRanges(t, script, stmts)
	if strings.Count(script, ";") != 2 {
		t.Fatal("fixture must contain one ASCII and one fullwidth semicolon")
	}
}

func BenchmarkNight30C28Scan(b *testing.B) {
	script := strings.Repeat("SELECT $标签$'a;''b';/* 外 /* 内; */ */$标签$;\n", 1000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if got := len(SplitAll(script)); got != 1000 {
			b.Fatalf("statements = %d", got)
		}
	}
}

func TestNight30C28FixedScriptRanges(t *testing.T) {
	script := strings.Repeat("SELECT E'a\\'b;c', $😀$x;y$😀$; -- z;\n", 200)
	stmts := SplitAll(script)
	if len(stmts) != 200 {
		t.Fatalf("fixed script statements = %d", len(stmts))
	}
	c7AssertScriptRanges(t, script, stmts)
	for i, st := range stmts {
		if !strings.HasPrefix(st.Text, fmt.Sprintf("SELECT")) {
			t.Fatalf("statement %d = %q", i, st.Text)
		}
	}
}
