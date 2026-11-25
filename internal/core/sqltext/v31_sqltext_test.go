package sqltext

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestV31C31SQL(t *testing.T) {
	t.Run("C3153", func(t *testing.T) { testV31C3153(t) })
	t.Run("C3154", func(t *testing.T) { testV31C3154(t) })
	t.Run("C3155", func(t *testing.T) { testV31C3155(t) })
	t.Run("C3156", func(t *testing.T) { testV31C3156(t) })
	t.Run("C3157", func(t *testing.T) { testV31C3157(t) })
	t.Run("C3158", func(t *testing.T) { testV31C3158(t) })
	t.Run("C3159", func(t *testing.T) { testV31C3159(t) })
	t.Run("C3160", func(t *testing.T) { testV31C3160(t) })
}

func v31Texts(stmts []Statement) []string {
	out := make([]string, len(stmts))
	for i := range stmts {
		out[i] = stmts[i].Text
	}
	return out
}

func v31AssertRanges(t *testing.T, script string, stmts []Statement) {
	t.Helper()
	previous := 0
	for _, st := range stmts {
		if st.Start < previous || st.End <= st.Start || st.End > len(script) || script[st.Start:st.End] != st.Text || !utf8.ValidString(st.Text) {
			t.Fatalf("invalid range in %q: %+v", script, st)
		}
		previous = st.End
	}
}

func testV31C3153(t *testing.T) {
	script := "SELECT '中😀' AS 值; SELECT 2;"
	start := strings.Index(script, "SELECT '中😀'")
	end := start + len("SELECT '中😀' AS 值")
	st, ok := Locate(script, start, end)
	if !ok || st.Start != start || st.End != end || st.Text != script[start:end] {
		t.Fatalf("forward selection = %+v, want [%d,%d)", st, start, end)
	}
	t.Logf("forward_selection bytes=[%d,%d) text=%q", st.Start, st.End, st.Text)
}

func testV31C3154(t *testing.T) {
	script := "SELECT 1; SELECT 2;"
	start, end := 0, len("SELECT 1")
	forward, ok := Locate(script, start, end)
	if !ok || forward.Text != "SELECT 1" {
		t.Fatalf("forward = %+v", forward)
	}
	reverse, ok := Locate(script, end, start)
	if !ok || reverse.Text != "SELECT 2" {
		t.Fatalf("reverse selection contract = %+v", reverse)
	}
	t.Logf("forward=%q reverse_uses_high_endpoint_cursor=%q", forward.Text, reverse.Text)
}

func testV31C3155(t *testing.T) {
	script := "SELECT 1;\r\nSELECT 2;"
	crlf := strings.Index(script, "\r\n")
	for offset := crlf - 1; offset <= crlf+2; offset++ {
		st, ok := Locate(script, offset, offset)
		if !ok || st.Start < 0 || st.End > len(script) || script[st.Start:st.End] != st.Text || !utf8.ValidString(st.Text) {
			t.Fatalf("CRLF offset %d = %+v", offset, st)
		}
	}
	t.Logf("crlf_offsets=%d..%d valid=true", crlf-1, crlf+2)
}

func testV31C3156(t *testing.T) {
	crlf := "SELECT 1;\r\nSELECT '中;文';\r\nSELECT 3;"
	lf := strings.ReplaceAll(crlf, "\r\n", "\n")
	a, b := v31Texts(SplitAll(crlf)), v31Texts(SplitAll(lf))
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("CRLF=%q LF=%q", a, b)
	}
	t.Logf("statement_order=%q", a)
}

func testV31C3157(t *testing.T) {
	script := "SELECT 1;SELECT 2;"
	semicolon := strings.Index(script, ";")
	for _, tc := range []struct {
		offset int
		want   string
	}{{semicolon - 1, "SELECT 1"}, {semicolon, "SELECT 2"}, {semicolon + 1, "SELECT 2"}} {
		st, ok := Locate(script, tc.offset, tc.offset)
		if !ok || st.Text != tc.want {
			t.Fatalf("cursor %d = %+v, want %q", tc.offset, st, tc.want)
		}
	}
	t.Logf("semicolon=%d before=first on_or_after=second", semicolon)
}

func testV31C3158(t *testing.T) {
	script := "-- only comment;\nSELECT 1; SELECT 2;"
	start := 0
	end := strings.Index(script, "\n")
	st, ok := Locate(script, start, end)
	if !ok || st.Text != "SELECT 1" {
		t.Fatalf("comment-only selection fallback = %+v", st)
	}
	t.Logf("comment_only_selection_fallback=%q", st.Text)
}

func testV31C3159(t *testing.T) {
	script := "SELECT '合法但未结束' AS value"
	stmts := SplitAll(script)
	if len(stmts) != 1 || stmts[0].End != len(script) || stmts[0].Text != script {
		t.Fatalf("unfinished legal statement = %+v", stmts)
	}
	t.Logf("unfinished_legal start=0 end=%d text=%q", stmts[0].End, stmts[0].Text)
}

func testV31C3160(t *testing.T) {
	positive := []string{
		"SELECT 1; SELECT 2;",
		`SELECT 'a;b'; SELECT 2;`,
		`SELECT "列;名"; SELECT 2;`,
		`SELECT $标签$甲;乙$标签$; SELECT 2;`,
	}
	negative := []string{
		`SELECT '未闭合; SELECT 2;`,
		`SELECT $标签$未闭合; SELECT 2;`,
		`SELECT 1 /* 未闭合; SELECT 2;`,
	}
	for _, script := range positive {
		stmts := SplitAll(script)
		if len(stmts) < 2 {
			t.Fatalf("positive corpus %q = %+v", script, stmts)
		}
		v31AssertRanges(t, script, stmts)
	}
	for _, script := range negative {
		stmts := SplitAll(script)
		if len(stmts) != 1 || stmts[0].Start != 0 || stmts[0].End < len(script)-1 {
			t.Fatalf("negative corpus %q = %+v", script, stmts)
		}
		v31AssertRanges(t, script, stmts)
	}
	t.Logf("corpus positive=%d negative=%d expected_source=postgresql_lexical_rules", len(positive), len(negative))
}
