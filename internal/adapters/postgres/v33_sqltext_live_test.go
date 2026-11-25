//go:build live && windows

package postgres

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"opstool/internal/core/sqltext"
)

func TestV33C3406ComplexLexer(t *testing.T) {
	pg15 := newV33PG(t, 15)
	pg16 := newV33PG(t, 16)
	cases := []struct {
		round string
		query string
		value string
	}{
		{"C3406", `SELECT $标签$半;分号$标签$ AS value`, "半;分号"},
		{"C3407", `SELECT $tag$first$tag$ AS a, $tag$second$tag$ AS b`, "first"},
		{"C3408", `SELECT 1 /* outer ; /* inner ; */ still ; */ AS value`, "1"},
		{"C3409", `SELECT E'a\'b;c' AS value`, "a'b;c"},
		{"C3410", `SELECT 1 AS "带;引号"`, "1"},
	}
	for _, tc := range cases {
		t.Run(tc.round, func(t *testing.T) {
			script := tc.query + `; SELECT 2;`
			cursor := strings.Index(script, ";")
			if cursor < 0 {
				cursor = len("SELECT ")
			}
			statement, ok := sqltext.Locate(script, cursor-1, 0)
			if !ok || statement.Text != tc.query || script[statement.Start:statement.End] != tc.query {
				t.Fatalf("located statement = %+v, want %q", statement, tc.query)
			}
			if statements := sqltext.SplitAll(script); len(statements) != 2 || statements[0].Text != tc.query || statements[1].Text != "SELECT 2" {
				t.Fatalf("split statements = %+v", statements)
			}
			var values []string
			for _, pg := range []*v33PG{pg15, pg16} {
				target, secrets := pg.target()
				snapshot, err := New().RunQuery(context.Background(), target, secrets, statement.Text, 10)
				if err != nil {
					t.Fatalf("PG%d execute located text: %v", pg.major, err)
				}
				if len(snapshot.Rows) != 1 || snapshot.Rows[0][0].Text != tc.value {
					t.Fatalf("PG%d value = %+v, want %q", pg.major, snapshot.Rows, tc.value)
				}
				values = append(values, snapshot.Rows[0][0].Text)
			}
			if !reflect.DeepEqual(values, []string{tc.value, tc.value}) {
				t.Fatalf("cross-version values = %v", values)
			}
		})
	}
}
