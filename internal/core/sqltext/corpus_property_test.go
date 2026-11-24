package sqltext

import (
	"math/rand"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDay27C7DeterministicCorpus(t *testing.T) {
	cases := []struct {
		name   string
		script string
		want   []string
	}{
		{name: "empty", script: " \n\t", want: nil},
		{name: "comments_only", script: "-- 注释;\n/* 块; */", want: nil},
		{name: "simple", script: "SELECT 1; SELECT 2;", want: []string{"SELECT 1", "SELECT 2"}},
		{name: "quoted_strings", script: `SELECT 'a;''b', "列;名"; SELECT 2;`, want: []string{`SELECT 'a;''b', "列;名"`, "SELECT 2"}},
		{name: "escape_string", script: `SELECT E'a\'b;c'; SELECT 2;`, want: []string{`SELECT E'a\'b;c'`, "SELECT 2"}},
		{name: "unicode_dollar", script: `SELECT $标签$甲;乙$标签$; SELECT 2;`, want: []string{`SELECT $标签$甲;乙$标签$`, "SELECT 2"}},
		{name: "empty_dollar", script: `SELECT $$甲;乙$$; SELECT 2;`, want: []string{`SELECT $$甲;乙$$`, "SELECT 2"}},
		{name: "identifier_dollar", script: `SELECT 1 AS foo$bar$; SELECT 2;`, want: []string{`SELECT 1 AS foo$bar$`, "SELECT 2"}},
		{name: "parameters", script: `SELECT $1, $2::text; SELECT 3;`, want: []string{`SELECT $1, $2::text`, "SELECT 3"}},
		{name: "nested_comments", script: `SELECT /* 外; /* 内; */ 外; */ 1; SELECT 2;`, want: []string{`SELECT /* 外; /* 内; */ 外; */ 1`, "SELECT 2"}},
		{name: "line_comments", script: "-- 甲;乙\nSELECT 1; -- 丙;丁\nSELECT 2;", want: []string{"SELECT 1", "SELECT 2"}},
		{name: "unclosed_string", script: `SELECT '甲;乙; SELECT 2;`, want: []string{`SELECT '甲;乙; SELECT 2`}},
		{name: "unclosed_dollar", script: `SELECT $标签$甲;乙; SELECT 2;`, want: []string{`SELECT $标签$甲;乙; SELECT 2`}},
		{name: "unclosed_comment", script: `SELECT 1 /* 外; /* 内; */`, want: []string{`SELECT 1 /* 外; /* 内; */`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stmts := SplitAll(tc.script)
			if got := c7Texts(stmts); !slices.Equal(got, tc.want) {
				t.Fatalf("SplitAll = %q, want %q", got, tc.want)
			}
			c7AssertScriptRanges(t, tc.script, stmts)
			c7AssertEveryCursor(t, tc.script, stmts)
		})
	}
}

func TestDay27C7BoundedRandomScripts(t *testing.T) {
	tokens := []string{
		"SELECT", " ", "\n", "1", ";", "'", "''", "\\", "\"", "列", "😀", "$标签$", "$$", "$1",
		"--", "/*", "*/", "E", "=", "(", ")", ",", "foo$bar$",
	}
	rng := rand.New(rand.NewSource(20261125))
	for iteration := 0; iteration < 300; iteration++ {
		var script strings.Builder
		count := 1 + rng.Intn(24)
		for i := 0; i < count; i++ {
			script.WriteString(tokens[rng.Intn(len(tokens))])
		}
		text := script.String()
		if len(text) > 512 {
			t.Fatalf("bounded script too long: %d", len(text))
		}
		stmts := SplitAll(text)
		c7AssertScriptRanges(t, text, stmts)
		c7AssertEveryCursor(t, text, stmts)
	}
}

func FuzzDay27C7SplitAllRanges(f *testing.F) {
	for _, seed := range []string{
		"SELECT 1; SELECT 2;",
		`SELECT '中😀;'; SELECT $标签$甲;乙$标签$;`,
		`SELECT 1 AS foo$bar$; /* 外 /* 内; */ */ SELECT 2;`,
		`SELECT E'a\'b;c'; SELECT $1;`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, script string) {
		if len(script) > 1024 || !utf8.ValidString(script) {
			t.Skip()
		}
		stmts := SplitAll(script)
		c7AssertScriptRanges(t, script, stmts)
		c7AssertEveryCursor(t, script, stmts)
	})
}

func c7AssertScriptRanges(t *testing.T, script string, stmts []Statement) {
	t.Helper()
	previousEnd := 0
	for _, st := range stmts {
		if st.Start < previousEnd || st.End <= st.Start || st.End > len(script) {
			t.Fatalf("invalid range in %q: %+v", script, st)
		}
		if script[st.Start:st.End] != st.Text {
			t.Fatalf("range does not cut original bytes in %q: %+v", script, st)
		}
		if !utf8.ValidString(st.Text) || !utf8.RuneStart(script[st.Start]) || st.End < len(script) && !utf8.RuneStart(script[st.End]) {
			t.Fatalf("range splits UTF-8 in %q: %+v", script, st)
		}
		previousEnd = st.End
	}
}

func c7AssertEveryCursor(t *testing.T, script string, stmts []Statement) {
	t.Helper()
	for offset := 0; offset <= len(script); offset++ {
		st, ok := Locate(script, offset, offset)
		if len(stmts) == 0 {
			if ok {
				t.Fatalf("empty script returned statement at %d: %+v", offset, st)
			}
			continue
		}
		if !ok {
			t.Fatalf("cursor %d found no statement in %q", offset, script)
		}
		found := false
		for _, candidate := range stmts {
			if st == candidate {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("cursor %d returned noncanonical statement %+v in %q", offset, st, script)
		}
	}
}

func c7Texts(stmts []Statement) []string {
	texts := make([]string, len(stmts))
	for i, st := range stmts {
		texts[i] = st.Text
	}
	return texts
}
