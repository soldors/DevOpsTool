//go:build live && windows

package postgres

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"opstool/internal/core/sqltext"
)

func TestV31C31Dialect(t *testing.T) {
	f := newV31CatalogFixture(t)
	t.Run("C3152", func(t *testing.T) { testV31C3152(t, f) })
	t.Run("C3166", func(t *testing.T) { testV31C3166(t, f) })
}

func testV31C3152(t *testing.T, f *v31CatalogFixture) {
	script := `SELECT 1 AS a; SELECT 'x;y' AS b; SELECT $标签$半;分号$标签$ AS c;`
	stmts := sqltext.SplitAll(script)
	wantTexts := []string{`SELECT 1 AS a`, `SELECT 'x;y' AS b`, `SELECT $标签$半;分号$标签$ AS c`}
	if got := v31SQLTexts(stmts); !reflect.DeepEqual(got, wantTexts) {
		t.Fatalf("SplitAll = %q, want %q", got, wantTexts)
	}
	for _, major := range []int{15, 16} {
		for i, query := range wantTexts {
			var value any
			if err := f.conn(t, major).QueryRow(context.Background(), query).Scan(&value); err != nil {
				t.Fatalf("PG%d statement %d: %v", major, i, err)
			}
			got := fmt.Sprint(value)
			want := []string{"1", "x;y", "半;分号"}[i]
			if got != want {
				t.Fatalf("PG%d statement %d value=%q want=%q", major, i, got, want)
			}
		}
		t.Logf("PG%d legal_fragments=3 values=1,x;y,半;分号", major)
	}
}

func testV31C3166(t *testing.T, f *v31CatalogFixture) {
	query := `SELECT $标签$半;分号$标签$ AS value`
	script := query + `; SELECT 2;`
	if got := v31SQLTexts(sqltext.SplitAll(script)); !reflect.DeepEqual(got, []string{query, "SELECT 2"}) {
		t.Fatalf("unicode dollar split = %q", got)
	}
	for _, major := range []int{15, 16} {
		var value string
		if err := f.conn(t, major).QueryRow(context.Background(), query).Scan(&value); err != nil {
			t.Fatal(err)
		}
		if value != "半;分号" {
			t.Fatalf("PG%d value=%q", major, value)
		}
		t.Logf("PG%d unicode_dollar_value=%q", major, value)
	}
}

func v31SQLTexts(stmts []sqltext.Statement) []string {
	out := make([]string, len(stmts))
	for i := range stmts {
		out[i] = stmts[i].Text
	}
	return out
}
