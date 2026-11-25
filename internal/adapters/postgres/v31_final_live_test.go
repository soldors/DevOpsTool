//go:build live && windows

package postgres

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"opstool/internal/core"
)

func TestV31C31Final(t *testing.T) {
	f := newV31CatalogFixture(t)
	t.Run("C3141", func(t *testing.T) { testV31C3141(t, f) })
	t.Run("C3142", func(t *testing.T) { testV31C3142(t, f) })
	t.Run("C3143", func(t *testing.T) { testV31C3143(t, f) })
	t.Run("C3144", func(t *testing.T) { testV31C3144(t, f) })
	t.Run("C3145", func(t *testing.T) { testV31C3145(t, f) })
	t.Run("C3146", func(t *testing.T) { testV31C3146(t, f) })
	t.Run("C3147", func(t *testing.T) { testV31C3147(t, f) })
}

func v31WriteEvidence(t *testing.T, name string, value any) {
	t.Helper()
	dir := os.Getenv("OPSTOOL_V31_EVIDENCE_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func testV31C3141(t *testing.T, f *v31CatalogFixture) {
	sample := v31Sample(t, f, 15)
	v31WriteEvidence(t, "C3141-pg15.json", sample)
	if len(sample.Databases) != 1 || len(sample.Relations) == 0 || len(sample.Columns) == 0 {
		t.Fatalf("PG15 final sample incomplete: %+v", sample)
	}
	t.Logf("PG15 real_catalog databases=%d schemas=%d relations=%d columns=%d", len(sample.Databases), len(sample.Schemas), len(sample.Relations), len(sample.Columns))
}

func testV31C3142(t *testing.T, f *v31CatalogFixture) {
	sample := v31Sample(t, f, 16)
	v31WriteEvidence(t, "C3142-pg16.json", sample)
	pg15 := v31Sample(t, f, 15)
	if !reflect.DeepEqual(pg15, sample) {
		t.Fatalf("PG15/PG16 final catalog differs\nPG15=%+v\nPG16=%+v", pg15, sample)
	}
	t.Logf("PG16 real_catalog databases=%d schemas=%d relations=%d columns=%d normalized_diff=none", len(sample.Databases), len(sample.Schemas), len(sample.Relations), len(sample.Columns))
}

func testV31C3143(t *testing.T, f *v31CatalogFixture) {
	port, cleanup := v31StallHandshake(t)
	defer cleanup()
	for _, major := range []int{15, 16} {
		baseline := v31ActivityCount(t, f, major, `AND pid<>pg_backend_pid()`)
		target, secrets := f.target(major, "postgres", v31AdminPassword)
		stalled := target
		stalled.Port = port
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			_, _, err := New().Relations(ctx, stalled, secrets, v31Database, "v31_alpha", core.Paging{Limit: 10})
			done <- err
		}()
		time.Sleep(30 * time.Millisecond)
		cancel()
		if err := <-done; !core.IsKind(err, core.ErrCanceled) && !core.IsKind(err, core.ErrTimeout) {
			t.Fatalf("PG%d canceled catalog=%v", major, err)
		}
		rows, _, err := New().Relations(context.Background(), target, secrets, v31Database, "v31_alpha", core.Paging{Limit: 10})
		if err != nil || len(rows) == 0 {
			t.Fatalf("PG%d catalog retry rows=%+v err=%v", major, rows, err)
		}
		after := v31ActivityCount(t, f, major, `AND pid<>pg_backend_pid()`)
		if after != baseline {
			t.Fatalf("PG%d activity baseline=%d after=%d", major, baseline, after)
		}
		t.Logf("PG%d catalog_cancel_then_retry=ok active_before=%d active_after=%d", major, baseline, after)
	}
}

func testV31C3144(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		for _, statement := range []string{
			`REVOKE SELECT ON ALL TABLES IN SCHEMA v31_beta FROM v31_ro`,
			`REVOKE USAGE ON SCHEMA v31_beta FROM v31_ro`,
		} {
			if _, err := f.conn(t, major).Exec(context.Background(), statement); err != nil {
				t.Fatal(err)
			}
		}
		target, secrets := f.target(major, "v31_ro", v31ROPW)
		a := New()
		schemas, _, err := a.Schemas(context.Background(), target, secrets, v31Database, core.Paging{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		visible := make(map[string]bool)
		for _, schema := range schemas {
			visible[schema.Name] = true
		}
		if !visible["v31_alpha"] || visible["v31_beta"] {
			t.Fatalf("PG%d downgraded schemas=%v", major, visible)
		}
		beta, page, err := a.Relations(context.Background(), target, secrets, v31Database, "v31_beta", core.Paging{Limit: 100})
		if err != nil || len(beta) != 0 || page.Total != 0 {
			t.Fatalf("PG%d downgraded beta rows=%+v page=%+v err=%v", major, beta, page, err)
		}
		t.Logf("PG%d permission_downgrade alpha=visible beta=empty", major)
	}
}

func testV31C3145(t *testing.T, f *v31CatalogFixture) {
	want := map[string]string{
		"id": "bigint", "amount": "numeric(30,10)", "label": "text",
		"happened_at": "timestamp with time zone", "day": "date", "payload": "jsonb",
		"token": "uuid", "enabled": "boolean", "raw": "bytea",
		`带"引号`: "text", "换\n行": "text",
	}
	var normalized []string
	for _, major := range []int{15, 16} {
		target, secrets := f.target(major, "v31_ro", v31ROPW)
		columns, _, err := New().Columns(context.Background(), target, secrets, v31Database, "v31_alpha", "typical", core.Paging{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		got := make(map[string]string)
		for _, col := range columns {
			got[col.Name] = col.TypeName
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("PG%d typical types=%v want=%v", major, got, want)
		}
		names := make([]string, 0, len(got))
		for name := range got {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			normalized = append(normalized, name+"="+got[name])
		}
		t.Logf("PG%d typical_types=%d sorted_catalog=true", major, len(got))
	}
	v31WriteEvidence(t, "C3145-types.json", normalized)
}

func testV31C3146(t *testing.T, f *v31CatalogFixture) {
	type timing struct {
		Version int   `json:"version"`
		Objects int64 `json:"objects"`
		Millis  int64 `json:"millis"`
	}
	var timings []timing
	for _, major := range []int{15, 16} {
		v31CreateTables(t, f, major, "v31_bench", maxCatalogPage+5, "b%04d")
		target, secrets := f.target(major, "postgres", v31AdminPassword)
		started := time.Now()
		rows, page, err := New().Relations(context.Background(), target, secrets, v31Database, "v31_bench", core.Paging{Limit: maxCatalogPage})
		elapsed := time.Since(started)
		if err != nil || len(rows) != maxCatalogPage || page.Total != maxCatalogPage+5 {
			t.Fatalf("PG%d benchmark rows=%d page=%+v err=%v", major, len(rows), page, err)
		}
		timings = append(timings, timing{Version: major, Objects: page.Total, Millis: elapsed.Milliseconds()})
		t.Logf("PG%d slowest_catalog_query objects=%d returned=%d elapsed=%s", major, page.Total, len(rows), elapsed)
	}
	v31WriteEvidence(t, "C3146-timings.json", timings)
}

func testV31C3147(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		if _, err := f.conn(t, major).Exec(context.Background(), `REVOKE CONNECT ON DATABASE postgres, template1 FROM PUBLIC`); err != nil {
			t.Fatal(err)
		}
		conn := f.pg(major).connect(t, v31Database, "v31_none", "v31-none-pw")
		var before int
		if err := conn.QueryRow(context.Background(), `SELECT count(*) FROM pg_catalog.pg_database d WHERE d.datallowconn`).Scan(&before); err != nil {
			t.Fatal(err)
		}
		_ = conn.Close(context.Background())
		target, secrets := f.target(major, "v31_none", "v31-none-pw")
		rows, _, err := New().Databases(context.Background(), target, secrets, core.Paging{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		if before != 3 || len(rows) != 1 || rows[0].Name != v31Database {
			t.Fatalf("PG%d before=%d after=%+v", major, before, rows)
		}
		t.Logf("PG%d baseline_predicate_visible=%d fixed_adapter_visible=%d", major, before, len(rows))
	}
}
