package sqltext

import (
	"reflect"
	"testing"
)

func TestDay27C3PostgresDialectBoundaries(t *testing.T) {
	cases := []struct {
		name   string
		script string
		want   []string
	}{
		{
			name:   "unicode_dollar_tag",
			script: `SELECT $标签$半;分号$标签$; SELECT 2;`,
			want:   []string{`SELECT $标签$半;分号$标签$`, `SELECT 2`},
		},
		{
			name:   "identifier_adjacent_dollar",
			script: `SELECT 1 AS foo$bar$; SELECT 2;`,
			want:   []string{`SELECT 1 AS foo$bar$`, `SELECT 2`},
		},
		{
			name:   "position_parameters",
			script: `SELECT $1; SELECT $2;`,
			want:   []string{`SELECT $1`, `SELECT $2`},
		},
		{
			name:   "escape_string",
			script: `SELECT E'a\'b;c'; SELECT 2;`,
			want:   []string{`SELECT E'a\'b;c'`, `SELECT 2`},
		},
		{
			name:   "nested_comments",
			script: `SELECT 1 /* outer ; /* inner ; */ still ; */; SELECT 2;`,
			want:   []string{`SELECT 1 /* outer ; /* inner ; */ still ; */`, `SELECT 2`},
		},
		{
			name:   "unicode_identifier_dollar",
			script: `SELECT 1 AS 表$名$; SELECT 2;`,
			want:   []string{`SELECT 1 AS 表$名$`, `SELECT 2`},
		},
		{
			name:   "identifier_with_adjacent_dollar_signs",
			script: `SELECT 1 AS foo$$bar$; SELECT 2;`,
			want:   []string{`SELECT 1 AS foo$$bar$`, `SELECT 2`},
		},
		{
			name:   "unicode_symbol_in_dollar_tag",
			script: `SELECT $😀$半;分号$😀$; SELECT 2;`,
			want:   []string{`SELECT $😀$半;分号$😀$`, `SELECT 2`},
		},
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
}

func TestDay27C3LocateInsideUnicodeDollarTag(t *testing.T) {
	script := `SELECT $标签$半;分号$标签$; SELECT 2;`
	offset := len(`SELECT $标签$半`) + 1
	st, ok := Locate(script, offset, offset)
	if !ok {
		t.Fatal("Locate did not find statement")
	}
	want := `SELECT $标签$半;分号$标签$`
	if st.Text != want || st.Start != 0 || st.End != len(want) || script[st.Start:st.End] != st.Text {
		t.Fatalf("Locate = %+v, want %q", st, want)
	}
}

func c3StatementTexts(stmts []Statement) []string {
	texts := make([]string, len(stmts))
	for i, st := range stmts {
		texts[i] = st.Text
	}
	return texts
}

func c3AssertByteRanges(t *testing.T, script string, stmts []Statement) {
	t.Helper()
	previousEnd := 0
	for _, st := range stmts {
		if st.Start < previousEnd || st.End <= st.Start || st.End > len(script) {
			t.Fatalf("invalid statement range: %+v", st)
		}
		if script[st.Start:st.End] != st.Text {
			t.Fatalf("statement text does not match script bytes: %+v", st)
		}
		previousEnd = st.End
	}
}
