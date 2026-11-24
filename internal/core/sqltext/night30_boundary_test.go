package sqltext

import (
	"reflect"
	"strings"
	"testing"
)

func TestNight30C9DollarBoundaries(t *testing.T) {
	cases := []struct {
		name, script string
		want         []string
	}{
		{"combining_tag", `SELECT $é$甲;乙$é$; SELECT 2;`, []string{`SELECT $é$甲;乙$é$`, `SELECT 2`}},
		{"continuous_dollars", `SELECT 1 AS foo$$bar$; SELECT 2;`, []string{`SELECT 1 AS foo$$bar$`, `SELECT 2`}},
		{"non_ascii_symbol", `SELECT $😀$甲;乙$😀$; SELECT 2;`, []string{`SELECT $😀$甲;乙$😀$`, `SELECT 2`}},
		{"case_sensitive_and_similar", `SELECT $tag$甲$TAG$;乙$tag$; SELECT 2;`, []string{`SELECT $tag$甲$TAG$;乙$tag$`, `SELECT 2`}},
		{"fullwidth_lookalike", `SELECT '＄tag＄;'; SELECT 2;`, []string{`SELECT '＄tag＄;'`, `SELECT 2`}},
		{"identifier_dollar", `SELECT 1 AS 表$名$; SELECT 2;`, []string{`SELECT 1 AS 表$名$`, `SELECT 2`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stmts := SplitAll(tc.script)
			if got := c3StatementTexts(stmts); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("SplitAll = %q, want %q", got, tc.want)
			}
			c3AssertByteRanges(t, tc.script, stmts)
			for i, st := range stmts {
				for _, offset := range []int{st.Start, st.End - 1} {
					got, ok := Locate(tc.script, offset, offset)
					if !ok || got != st {
						t.Fatalf("boundary %d = %+v, want %+v", offset, got, st)
					}
				}
				if semi := strings.Index(tc.script[st.Start:st.End], ";"); semi >= 0 {
					got, ok := Locate(tc.script, st.Start+semi, st.Start+semi)
					if !ok || got != st {
						t.Fatalf("internal semicolon = %+v, want %+v", got, st)
					}
				}
				got, ok := Locate(tc.script, st.End, st.End)
				if !ok {
					t.Fatal("statement end located nothing")
				}
				if i+1 < len(stmts) && got != stmts[i+1] || i+1 == len(stmts) && got != st {
					t.Fatalf("end cursor = %+v, statement = %+v", got, st)
				}
			}
		})
	}
}

func TestNight30C10StringsAndComments(t *testing.T) {
	cases := []struct {
		name, script string
		want         []string
	}{
		{"quoted_and_escape", `SELECT 'a'';b', E'a\'b;c'; SELECT 2;`, []string{`SELECT 'a'';b', E'a\'b;c'`, `SELECT 2`}},
		{"escape_newline", "SELECT E'a\\\r\nb;c'; SELECT 2;", []string{"SELECT E'a\\\r\nb;c'", "SELECT 2"}},
		{"ordinary_backslash", `SELECT 'a\b;c'; SELECT 2;`, []string{`SELECT 'a\b;c'`, `SELECT 2`}},
		{"quoted_identifier", `SELECT "a"";b"; SELECT 2;`, []string{`SELECT "a"";b"`, `SELECT 2`}},
		{"nested_block", `SELECT 1 /* 外; /* 内; */ 外; */; SELECT 2;`, []string{`SELECT 1 /* 外; /* 内; */ 外; */`, `SELECT 2`}},
		{"line_comment_crlf", "-- 甲;乙\r\nSELECT 1; -- 丙;丁\r\nSELECT 2;", []string{"SELECT 1", "SELECT 2"}},
		{"unclosed_string_consumes_rest", `SELECT '甲;乙; SELECT 2;`, []string{`SELECT '甲;乙; SELECT 2`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stmts := SplitAll(tc.script)
			if got := c3StatementTexts(stmts); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("SplitAll = %q, want %q", got, tc.want)
			}
			c3AssertByteRanges(t, tc.script, stmts)
		})
	}

	script := `SELECT 1; SELECT 'unterminated; SELECT 2;`
	start := strings.Index(script, "SELECT 'unterminated")
	got, ok := Locate(script, start, len(script))
	if !ok || got.Text != `SELECT 'unterminated; SELECT 2` || got.Start != start {
		t.Fatalf("selected error fragment = %+v, want only selected bytes", got)
	}
}
