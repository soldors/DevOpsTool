//go:build live && windows

package postgres

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sqltext"
)

func TestV31C31Dialect(t *testing.T) {
	f := newV31CatalogFixture(t)
	t.Run("C3152", func(t *testing.T) { testV31C3152(t, f) })
	t.Run("C3166", func(t *testing.T) { testV31C3166(t, f) })
	t.Run("C3174", func(t *testing.T) { testV31C3174(t, f) })
	t.Run("C3176", func(t *testing.T) { testV31C3176(t, f) })
	t.Run("C3177", func(t *testing.T) { testV31C3177(t, f) })
	t.Run("C3179", func(t *testing.T) { testV31C3179(t, f) })
	t.Run("C3180", func(t *testing.T) { testV31C3180(t, f) })
	t.Run("C3191", func(t *testing.T) { testV31C3191(t, f) })
	t.Run("C3192", func(t *testing.T) { testV31C3192(t, f) })
	t.Run("C3194", func(t *testing.T) { testV31C3194(t, f) })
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

func testV31C3174(t *testing.T, f *v31CatalogFixture) {
	query := `SELECT /*+ HashJoin */ 1 AS value`
	for _, major := range []int{15, 16} {
		var value int
		if err := f.conn(t, major).QueryRow(context.Background(), query).Scan(&value); err != nil {
			t.Fatal(err)
		}
		if value != 1 {
			t.Fatalf("PG%d hint value=%d", major, value)
		}
		t.Logf("PG%d pg_hint_comment=ignored value=1", major)
	}
}

func testV31C3176(t *testing.T, f *v31CatalogFixture) {
	query := `DO $$ BEGIN EXECUTE 'CREATE TABLE v31_alpha.should_not_exist(id integer)'; END $$`
	if got := v31SQLTexts(sqltext.SplitAll(query + "; SELECT 2;")); !reflect.DeepEqual(got, []string{query, "SELECT 2"}) {
		t.Fatalf("DO split = %q", got)
	}
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "v31_ro", v31ROPW)
		a := New()
		a.ReadOnlySession = true
		_, err := a.RunQuery(context.Background(), target, secrets, query, 10)
		if !core.IsKind(err, core.ErrPermission) {
			t.Fatalf("PG%d DO write = %v", major, err)
		}
		var exists bool
		if err := f.conn(t, major).QueryRow(context.Background(), `SELECT to_regclass('v31_alpha.should_not_exist') IS NOT NULL`).Scan(&exists); err != nil {
			t.Fatal(err)
		}
		if exists {
			t.Fatalf("PG%d DO write created table", major)
		}
		t.Logf("PG%d do_block_split=single write=ErrPermission table_absent=true", major)
	}
}

func testV31C3177(t *testing.T, f *v31CatalogFixture) {
	query := `\dt`
	if got := v31SQLTexts(sqltext.SplitAll(query)); !reflect.DeepEqual(got, []string{query}) {
		t.Fatalf("psql command split = %q", got)
	}
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "v31_ro", v31ROPW)
		a := New()
		a.ReadOnlySession = true
		_, err := a.RunQuery(context.Background(), target, secrets, query, 10)
		if err == nil || core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("PG%d psql command should reach driver and fail: %v", major, err)
		}
		t.Logf("PG%d psql_meta_command=unsupported driver_error=%s", major, errKind(err))
	}
}

func testV31C3179(t *testing.T, f *v31CatalogFixture) {
	query := `COPY v31_alpha.same_name FROM STDIN`
	if got := v31SQLTexts(sqltext.SplitAll(query + "; SELECT 2;")); !reflect.DeepEqual(got, []string{query, "SELECT 2"}) {
		t.Fatalf("COPY split = %q", got)
	}
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "v31_ro", v31ROPW)
		a := New()
		a.ReadOnlySession = true
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, err := a.RunQuery(ctx, target, secrets, query, 10)
		cancel()
		if !core.IsKind(err, core.ErrPermission) {
			t.Fatalf("PG%d COPY write = %v", major, err)
		}
		var count int
		if err := f.conn(t, major).QueryRow(context.Background(), `SELECT count(*) FROM v31_alpha.same_name`).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("PG%d COPY changed row count=%d", major, count)
		}
		t.Logf("PG%d copy_from_stdin=ErrPermission rows=0", major)
	}
}

func testV31C3180(t *testing.T, f *v31CatalogFixture) {
	query := "SELECT 1\u00a0"
	stmts := sqltext.SplitAll(query)
	if len(stmts) != 1 || stmts[0].Text != query {
		t.Fatalf("unicode trailing whitespace slice = %+v", stmts)
	}
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "v31_ro", v31ROPW)
		a := New()
		a.ReadOnlySession = true
		_, err := a.RunQuery(context.Background(), target, secrets, query, 10)
		if err == nil {
			t.Fatalf("PG%d driver unexpectedly accepted NBSP", major)
		}
		t.Logf("PG%d client_preserves_nbsp=true driver_error=%s", major, errKind(err))
	}
}

func testV31C3191(t *testing.T, f *v31CatalogFixture) {
	script := "SELECT 1; SELECT '选中;值' AS value; SELECT 99;"
	start := strings.Index(script, "SELECT '选中;值'")
	end := start + len("SELECT '选中;值' AS value")
	st, ok := sqltext.Locate(script, start, end)
	if !ok {
		t.Fatal("selection not located")
	}
	var value string
	if err := f.conn(t, 15).QueryRow(context.Background(), st.Text).Scan(&value); err != nil {
		t.Fatal(err)
	}
	if value != "选中;值" {
		t.Fatalf("PG15 value=%q", value)
	}
	t.Logf("PG15 locate_range=[%d,%d) value=%q", st.Start, st.End, value)
}

func testV31C3192(t *testing.T, f *v31CatalogFixture) {
	script := "SELECT 1; SELECT '选中;值' AS value; SELECT 99;"
	start := strings.Index(script, "SELECT '选中;值'")
	end := start + len("SELECT '选中;值' AS value")
	st, ok := sqltext.Locate(script, start, end)
	if !ok {
		t.Fatal("selection not located")
	}
	var value string
	if err := f.conn(t, 16).QueryRow(context.Background(), st.Text).Scan(&value); err != nil {
		t.Fatal(err)
	}
	if value != "选中;值" {
		t.Fatalf("PG16 value=%q", value)
	}
	t.Logf("PG16 locate_range=[%d,%d) value=%q", st.Start, st.End, value)
}

func testV31C3194(t *testing.T, f *v31CatalogFixture) {
	script := "SELEC 1; SELECT 2 AS value;"
	stmts := sqltext.SplitAll(script)
	if len(stmts) != 2 {
		t.Fatalf("recovery split = %+v", stmts)
	}
	for _, major := range []int{15, 16} {
		if _, err := f.conn(t, major).Exec(context.Background(), stmts[0].Text); err == nil {
			t.Fatalf("PG%d invalid fragment unexpectedly succeeded", major)
		}
		var value int
		if err := f.conn(t, major).QueryRow(context.Background(), stmts[1].Text).Scan(&value); err != nil {
			t.Fatal(err)
		}
		if value != 2 {
			t.Fatalf("PG%d recovery value=%d", major, value)
		}
		t.Logf("PG%d failed_fragment=separate recovery_value=2", major)
	}
}

func v31SQLTexts(stmts []sqltext.Statement) []string {
	out := make([]string, len(stmts))
	for i := range stmts {
		out[i] = stmts[i].Text
	}
	return out
}
