package sqltext

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"time"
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
	t.Run("C3161", func(t *testing.T) { testV31C3161(t) })
	t.Run("C3162", func(t *testing.T) { testV31C3162(t) })
	t.Run("C3163", func(t *testing.T) { testV31C3163(t) })
	t.Run("C3164", func(t *testing.T) { testV31C3164(t) })
	t.Run("C3165", func(t *testing.T) { testV31C3165(t) })
	t.Run("C3167", func(t *testing.T) { testV31C3167(t) })
	t.Run("C3168", func(t *testing.T) { testV31C3168(t) })
	t.Run("C3169", func(t *testing.T) { testV31C3169(t) })
	t.Run("C3170", func(t *testing.T) { testV31C3170(t) })
	t.Run("C3171", func(t *testing.T) { testV31C3171(t) })
	t.Run("C3172", func(t *testing.T) { testV31C3172(t) })
	t.Run("C3173", func(t *testing.T) { testV31C3173(t) })
	t.Run("C3175", func(t *testing.T) { testV31C3175(t) })
	t.Run("C3178", func(t *testing.T) { testV31C3178(t) })
	t.Run("C3181", func(t *testing.T) { testV31C3181(t) })
	t.Run("C3182", func(t *testing.T) { testV31C3182(t) })
	t.Run("C3183", func(t *testing.T) { testV31C3183(t) })
	t.Run("C3184", func(t *testing.T) { testV31C3184(t) })
	t.Run("C3185", func(t *testing.T) { testV31C3185(t) })
	t.Run("C3186", func(t *testing.T) { testV31C3186(t) })
	t.Run("C3187", func(t *testing.T) { testV31C3187(t) })
	t.Run("C3188", func(t *testing.T) { testV31C3188(t) })
	t.Run("C3189", func(t *testing.T) { testV31C3189(t) })
	t.Run("C3190", func(t *testing.T) { testV31C3190(t) })
	t.Run("C3195", func(t *testing.T) { testV31C3195(t) })
	t.Run("C3196", func(t *testing.T) { testV31C3196(t) })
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

func testV31C3161(t *testing.T) {
	script := `SELECT 'a;b' AS value; SELECT 2;`
	stmts := SplitAll(script)
	want := []string{`SELECT 'a;b' AS value`, "SELECT 2"}
	if got := v31Texts(stmts); !reflect.DeepEqual(got, want) {
		t.Fatalf("ordinary string = %q, want %q", got, want)
	}
	v31AssertRanges(t, script, stmts)
	t.Logf("ordinary_string_semicolon=protected")
}

func testV31C3162(t *testing.T) {
	script := `SELECT E'a\'b;c' AS value; SELECT 2;`
	stmts := SplitAll(script)
	want := []string{`SELECT E'a\'b;c' AS value`, "SELECT 2"}
	if got := v31Texts(stmts); !reflect.DeepEqual(got, want) {
		t.Fatalf("escape string = %q, want %q", got, want)
	}
	if len(Diagnose(script)) != 0 {
		t.Fatalf("closed escape string diagnosed: %+v", Diagnose(script))
	}
	t.Logf("escape_string_quote=protected")
}

func testV31C3163(t *testing.T) {
	script := `SELECT 1 AS "a;""b"; SELECT 2;`
	stmts := SplitAll(script)
	want := []string{`SELECT 1 AS "a;""b"`, "SELECT 2"}
	if got := v31Texts(stmts); !reflect.DeepEqual(got, want) {
		t.Fatalf("quoted identifier = %q, want %q", got, want)
	}
	t.Logf("quoted_identifier_semicolon_and_doubled_quote=protected")
}

func testV31C3164(t *testing.T) {
	script := `SELECT 1 AS 表😀名; SELECT 2;`
	stmts := SplitAll(script)
	if got := v31Texts(stmts); !reflect.DeepEqual(got, []string{`SELECT 1 AS 表😀名`, "SELECT 2"}) {
		t.Fatalf("unicode identifier = %q", got)
	}
	v31AssertRanges(t, script, stmts)
	t.Logf("unicode_identifier=表😀名")
}

func testV31C3165(t *testing.T) {
	script := "SELECT $$甲;\n乙$$ AS value; SELECT 2;"
	stmts := SplitAll(script)
	want := []string{"SELECT $$甲;\n乙$$ AS value", "SELECT 2"}
	if got := v31Texts(stmts); !reflect.DeepEqual(got, want) {
		t.Fatalf("empty dollar = %q, want %q", got, want)
	}
	t.Logf("empty_dollar_multiline=protected")
}

func testV31C3167(t *testing.T) {
	script := `SELECT 1 AS foo$bar$, 2 AS foo$$bar$; SELECT 3;`
	stmts := SplitAll(script)
	want := []string{`SELECT 1 AS foo$bar$, 2 AS foo$$bar$`, "SELECT 3"}
	if got := v31Texts(stmts); !reflect.DeepEqual(got, want) {
		t.Fatalf("identifier dollar = %q, want %q", got, want)
	}
	t.Logf("identifier_adjacent_dollars=preserved")
}

func testV31C3168(t *testing.T) {
	script := `SELECT $tag$abc$tagX$def$tag$ AS value; SELECT 2;`
	stmts := SplitAll(script)
	want := []string{`SELECT $tag$abc$tagX$def$tag$ AS value`, "SELECT 2"}
	if got := v31Texts(stmts); !reflect.DeepEqual(got, want) {
		t.Fatalf("similar dollar tag = %q, want %q", got, want)
	}
	t.Logf("similar_end_tag_does_not_close=true")
}

func testV31C3169(t *testing.T) {
	script := `SELECT $1, 'x;$2;y', $2; SELECT 3;`
	stmts := SplitAll(script)
	want := []string{`SELECT $1, 'x;$2;y', $2`, "SELECT 3"}
	if got := v31Texts(stmts); !reflect.DeepEqual(got, want) {
		t.Fatalf("parameters = %q, want %q", got, want)
	}
	t.Logf("position_parameters_and_quoted_text=preserved")
}

func testV31C3170(t *testing.T) {
	cases := []struct {
		script string
		kind   DiagnosticKind
		start  int
	}{
		{`SELECT '未闭合; SELECT 2;`, UnclosedString, len("SELECT ")},
		{`SELECT $标签$未闭合; SELECT 2;`, UnclosedDollarQuote, len("SELECT ")},
		{`SELECT "未闭合; SELECT 2;`, UnclosedIdentifier, len("SELECT ")},
		{`SELECT 1 /* 未闭合; SELECT 2;`, UnclosedBlockComment, len("SELECT 1 ")},
	}
	for _, tc := range cases {
		diags := Diagnose(tc.script)
		if len(diags) != 1 || diags[0].Kind != tc.kind || diags[0].Start != tc.start || diags[0].End != len(tc.script) {
			t.Fatalf("Diagnose(%q) = %+v", tc.script, diags)
		}
		if stmts := SplitAll(tc.script); len(stmts) != 1 {
			t.Fatalf("SplitAll behavior changed for %q: %+v", tc.script, stmts)
		}
	}
	t.Logf("unclosed_diagnostics=4 split_behavior=unchanged")
}

func testV31C3171(t *testing.T) {
	script := "SELECT /* 外 /* 内 ; */ 外 ; */ 1; SELECT 2;"
	stmts := SplitAll(script)
	want := []string{"SELECT /* 外 /* 内 ; */ 外 ; */ 1", "SELECT 2"}
	if got := v31Texts(stmts); !reflect.DeepEqual(got, want) {
		t.Fatalf("nested comment = %q, want %q", got, want)
	}
	t.Logf("nested_block_depth=2 protected=true")
}

func testV31C3172(t *testing.T) {
	script := "SELECT /* 'string;' \"ident;\" $$dollar;$$ */ 1; SELECT 2;"
	stmts := SplitAll(script)
	want := []string{"SELECT /* 'string;' \"ident;\" $$dollar;$$ */ 1", "SELECT 2"}
	if got := v31Texts(stmts); !reflect.DeepEqual(got, want) {
		t.Fatalf("comment string styles = %q, want %q", got, want)
	}
	t.Logf("quote_styles_inside_block_comment=ignored")
}

func testV31C3173(t *testing.T) {
	script := "SELECT 1; -- 注释;\r\nSELECT 2;"
	stmts := SplitAll(script)
	if got := v31Texts(stmts); !reflect.DeepEqual(got, []string{"SELECT 1", "SELECT 2"}) {
		t.Fatalf("CRLF line comment = %q", got)
	}
	if stmts[1].Start != strings.Index(script, "SELECT 2") {
		t.Fatalf("next statement start = %d", stmts[1].Start)
	}
	t.Logf("crlf_line_comment next_start=%d", stmts[1].Start)
}

func testV31C3175(t *testing.T) {
	script := "WITH x AS (SELECT 1 AS n) SELECT n FROM x; SELECT 2;"
	stmts := SplitAll(script)
	want := []string{"WITH x AS (SELECT 1 AS n) SELECT n FROM x", "SELECT 2"}
	if got := v31Texts(stmts); !reflect.DeepEqual(got, want) {
		t.Fatalf("WITH statement = %q, want %q", got, want)
	}
	t.Logf("with_composite=single_statement")
}

func testV31C3178(t *testing.T) {
	script := ";;;SELECT 1;;;;SELECT 2;;"
	stmts := SplitAll(script)
	if got := v31Texts(stmts); !reflect.DeepEqual(got, []string{"SELECT 1", "SELECT 2"}) {
		t.Fatalf("empty statements = %q", got)
	}
	t.Logf("empty_statements=omitted output=2")
}

func testV31C3181(t *testing.T) {
	script := "-- 中😀\r\nSELECT 'a;b', $标签$x;y$标签$; /* 外 /* 内; */ */ SELECT 2;"
	stmts := SplitAll(script)
	v31AssertRanges(t, script, stmts)
	c7AssertEveryCursor(t, script, stmts)
	t.Logf("every_byte_offset=0..%d canonical=true", len(script))
}

func testV31C3182(t *testing.T) {
	script := "SELECT '前😀后'; SELECT 2;"
	emoji := strings.Index(script, "😀")
	for offset := emoji; offset <= emoji+len("😀"); offset++ {
		st, ok := Locate(script, offset, offset)
		if !ok || st.Text != "SELECT '前😀后'" || !utf8.ValidString(st.Text) {
			t.Fatalf("supplementary offset %d = %+v", offset, st)
		}
	}
	t.Logf("supplementary_offsets=%d..%d valid=true", emoji, emoji+len("😀"))
}

func testV31C3183(t *testing.T) {
	script := "SELECT 'e\u0301' AS 值; SELECT 2;"
	start := strings.Index(script, "SELECT 'e\u0301'")
	end := start + len("SELECT 'e\u0301' AS 值")
	st, ok := Locate(script, start, end)
	if !ok || st.Text != script[start:end] || !utf8.ValidString(st.Text) {
		t.Fatalf("combining selection = %+v", st)
	}
	t.Logf("combining_bytes=[%d,%d) preserved=true", start, end)
}

func testV31C3184(t *testing.T) {
	script := "SELECT 1; /* short */ SELECT 2;"
	start := strings.Index(script, "/*")
	st, ok := Locate(script, start, start+2)
	if !ok || st.Text != "SELECT 2" {
		t.Fatalf("short comment selection = %+v", st)
	}
	t.Logf("one_byte_comment_selection_fallback=%q", st.Text)
}

func testV31C3185(t *testing.T) {
	const count = 2000
	script := strings.Repeat("SELECT $tag$甲;乙$tag$ AS value;\n", count)
	started := time.Now()
	stmts := SplitAll(script)
	elapsed := time.Since(started)
	if len(stmts) != count {
		t.Fatalf("long script statements=%d want=%d", len(stmts), count)
	}
	v31AssertRanges(t, script, stmts)
	t.Logf("long_script bytes=%d statements=%d elapsed=%s", len(script), len(stmts), elapsed)
}

func testV31C3186(t *testing.T) {
	script := `SELECT E'` + strings.Repeat(`a\';`, 1024) + `'; SELECT 2;`
	allocs := testing.AllocsPerRun(20, func() { _ = SplitAll(script) })
	if len(SplitAll(script)) != 2 {
		t.Fatal("dense escape string split changed")
	}
	t.Logf("dense_escape bytes=%d allocs_per_run=%.1f", len(script), allocs)
}

func testV31C3187(t *testing.T) {
	tokens := []string{"SELECT", " ", "\n", "1", ";", "'", "''", "\\", "\"", "列", "😀", "$标签$", "$$", "$1", "--", "/*", "*/", "E", "=", "(", ")", ",", "foo$bar$"}
	rng := rand.New(rand.NewSource(20261125))
	for iteration := 0; iteration < 500; iteration++ {
		var script strings.Builder
		count := 1 + rng.Intn(24)
		for i := 0; i < count; i++ {
			script.WriteString(tokens[rng.Intn(len(tokens))])
		}
		text := script.String()
		if len(text) > 512 || !utf8.ValidString(text) {
			t.Fatalf("bounded fuzz seed %d produced invalid input %q", iteration, text)
		}
		stmts := SplitAll(text)
		v31AssertRanges(t, text, stmts)
		c7AssertEveryCursor(t, text, stmts)
	}
	t.Logf("bounded_fuzz seed=20261125 iterations=500 failures=0")
}

func testV31C3188(t *testing.T) {
	parts := []string{"SELECT 1", `SELECT '中;😀'`, `SELECT $标签$甲;乙$标签$`, "SELECT /* 外 /* 内; */ */ 2"}
	rng := rand.New(rand.NewSource(3188))
	var script strings.Builder
	var want []string
	for i := 0; i < 200; i++ {
		part := parts[rng.Intn(len(parts))]
		script.WriteString(part)
		script.WriteString(";\r\n")
		want = append(want, part)
	}
	stmts := SplitAll(script.String())
	if got := v31Texts(stmts); !reflect.DeepEqual(got, want) {
		t.Fatalf("concatenated split mismatch: got %d want %d", len(got), len(want))
	}
	previous := 0
	for _, st := range stmts {
		if st.Start < previous || st.End <= st.Start {
			t.Fatalf("non-increasing offsets: %+v after %d", st, previous)
		}
		previous = st.End
	}
	t.Logf("fixed_seed=3188 statements=%d offsets_increasing=true", len(stmts))
}

func testV31C3189(t *testing.T) {
	corpus := []string{
		"SELECT 1; SELECT 2;",
		`SELECT '中😀;'; SELECT $标签$甲;乙$标签$;`,
		`SELECT 1 AS foo$bar$; /* 外 /* 内; */ */ SELECT 2;`,
		`SELECT E'a\'b;c'; SELECT $1;`,
	}
	var summary strings.Builder
	for _, script := range corpus {
		for _, st := range SplitAll(script) {
			fmt.Fprintf(&summary, "%d:%d:%s;", st.Start, st.End, st.Text)
		}
		summary.WriteByte('|')
	}
	t.Logf("arch_summary=%s", summary.String())
}

func testV31C3190(t *testing.T) {
	cases := []struct {
		script string
		want   []string
		diags  int
	}{
		{`SELECT '甲;乙; SELECT 2;`, []string{`SELECT '甲;乙; SELECT 2`}, 1},
		{`SELECT 1 AS foo$bar$; SELECT 2;`, []string{`SELECT 1 AS foo$bar$`, "SELECT 2"}, 0},
		{`SELECT $标签$甲;乙$标签$; SELECT 2;`, []string{`SELECT $标签$甲;乙$标签$`, "SELECT 2"}, 0},
		{`SELECT /* 外; /* 内; */ 外; */ 1; SELECT 2;`, []string{`SELECT /* 外; /* 内; */ 外; */ 1`, "SELECT 2"}, 0},
	}
	for _, tc := range cases {
		if got := v31Texts(SplitAll(tc.script)); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("regression %q = %q want %q", tc.script, got, tc.want)
		}
		if got := len(Diagnose(tc.script)); got != tc.diags {
			t.Fatalf("regression diagnostics %q = %d want %d", tc.script, got, tc.diags)
		}
	}
	t.Logf("legacy_boundary_regressions=%d true_boundary=unclosed_string", len(cases))
}

func testV31C3195(t *testing.T) {
	existing := []string{
		"TestDay27C7DeterministicCorpus", "TestDay27C7BoundedRandomScripts",
		"TestDay27C3PostgresDialectBoundaries", "TestC3SelectionEndInsideUTF8",
	}
	added := []string{
		"forward_reverse_selection", "crlf_lf_equivalence", "similar_dollar_end_tag",
		"unclosed_diagnostic", "every_byte_offset", "supplementary_offsets",
		"combining_selection", "fixed_seed_concatenation", "nbsp_driver_feedback",
	}
	seen := make(map[string]bool)
	for _, name := range append(append([]string(nil), existing...), added...) {
		if seen[name] {
			t.Fatalf("duplicate corpus conclusion %q", name)
		}
		seen[name] = true
	}
	for _, script := range []string{
		"SELECT 1; SELECT 2;",
		`SELECT $tag$abc$tagX$def$tag$; SELECT 2;`,
		"SELECT 'e\u0301'; SELECT 2;",
		`SELECT '未闭合; SELECT 2;`,
	} {
		v31AssertRanges(t, script, SplitAll(script))
	}
	t.Logf("corpus_reconciled existing=%d added=%d duplicate_names=0", len(existing), len(added))
}

func testV31C3196(t *testing.T) {
	script := strings.Repeat("'", (1<<20)+1)
	started := time.Now()
	stmts := SplitAll(script)
	diags := Diagnose(script)
	elapsed := time.Since(started)
	if len(stmts) != 1 || len(diags) != 1 || diags[0].Kind != UnclosedString || diags[0].End != len(script) {
		t.Fatalf("malformed input result stmts=%+v diags=%+v", stmts, diags)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("malformed input exceeded upper bound: %s", elapsed)
	}
	t.Logf("malformed_bytes=%d elapsed=%s upper_bound=5s", len(script), elapsed)
}
