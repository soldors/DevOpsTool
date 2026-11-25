//go:build live && windows

package postgres

import (
	"context"
	"fmt"
	"reflect"
	"sort"
	"testing"

	"opstool/internal/core"
)

func TestV31C31Paging(t *testing.T) {
	f := newV31CatalogFixture(t)
	for _, major := range []int{15, 16} {
		v31CreateTables(t, f, major, "v31_page", 12, "p%02d")
	}
	t.Run("C3111", func(t *testing.T) { testV31C3111(t, f) })
	t.Run("C3112", func(t *testing.T) { testV31C3112(t, f) })
	t.Run("C3113", func(t *testing.T) { testV31C3113(t, f) })
	t.Run("C3114", func(t *testing.T) { testV31C3114(t, f) })
	t.Run("C3115", func(t *testing.T) { testV31C3115(t, f) })
	t.Run("C3116", func(t *testing.T) { testV31C3116(t, f) })
	t.Run("C3117", func(t *testing.T) { testV31C3117(t, f) })
	t.Run("C3118", func(t *testing.T) { testV31C3118(t, f) })
	t.Run("C3119", func(t *testing.T) { testV31C3119(t, f) })
	t.Run("C3120", func(t *testing.T) { testV31C3120(t, f) })
}

func v31CreateTables(t *testing.T, f *v31CatalogFixture, major int, schema string, count int, pattern string) {
	t.Helper()
	conn := f.conn(t, major)
	if _, err := conn.Exec(context.Background(), `CREATE SCHEMA `+QuoteIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= count; i++ {
		name := fmt.Sprintf(pattern, i)
		if _, err := conn.Exec(context.Background(), `CREATE TABLE `+QuoteQualified(schema, name)+`(id integer)`); err != nil {
			t.Fatalf("PG%d create %s.%s: %v", major, schema, name, err)
		}
	}
}

func v31RelationsPage(t *testing.T, f *v31CatalogFixture, major int, schema string, page core.Paging) ([]core.RelationInfo, core.Paging) {
	t.Helper()
	target, secrets := f.target(major, "postgres", v31AdminPassword)
	rows, gotPage, err := New().Relations(context.Background(), target, secrets, v31Database, schema, page)
	if err != nil {
		t.Fatal(err)
	}
	return rows, gotPage
}

func v31RelationNames(rows []core.RelationInfo) []string {
	out := make([]string, len(rows))
	for i := range rows {
		out[i] = rows[i].Name
	}
	return out
}

func v31HasNext(rows []core.RelationInfo, page core.Paging) bool {
	return page.Offset+len(rows) < int(page.Total)
}

func testV31C3111(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		v31CreateTables(t, f, major, "v31_exact_page", 5, "e%02d")
		rows, page := v31RelationsPage(t, f, major, "v31_exact_page", core.Paging{Limit: 5})
		if len(rows) != 5 || page.Total != 5 || page.Limit != 5 || v31HasNext(rows, page) {
			t.Fatalf("PG%d exact page rows=%d page=%+v next=%v", major, len(rows), page, v31HasNext(rows, page))
		}
		t.Logf("PG%d objects=5 limit=5 total=5 has_next=false", major)
	}
}

func testV31C3112(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		first, p1 := v31RelationsPage(t, f, major, "v31_page", core.Paging{Limit: 11})
		second, p2 := v31RelationsPage(t, f, major, "v31_page", core.Paging{Limit: 11, Offset: 11})
		all, _ := v31RelationsPage(t, f, major, "v31_page", core.Paging{Limit: 100})
		merged := append(v31RelationNames(first), v31RelationNames(second)...)
		if len(first) != 11 || len(second) != 1 || p1.Total != 12 || p2.Total != 12 || !reflect.DeepEqual(merged, v31RelationNames(all)) {
			t.Fatalf("PG%d pages first=%d second=%d merged=%q all=%q", major, len(first), len(second), merged, v31RelationNames(all))
		}
		t.Logf("PG%d page_plus_one first=11 second=1 merged=12", major)
	}
}

func testV31C3113(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		rows, page := v31RelationsPage(t, f, major, "v31_page", core.Paging{Limit: 6, Offset: 6})
		if len(rows) != 6 || page.Total != 12 || v31HasNext(rows, page) {
			t.Fatalf("PG%d full last page rows=%d page=%+v next=%v", major, len(rows), page, v31HasNext(rows, page))
		}
		t.Logf("PG%d last_page rows=6 total=12 has_next=false", major)
	}
}

func testV31C3114(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		rows, page := v31RelationsPage(t, f, major, "v31_page", core.Paging{Limit: 5, Offset: 10_000})
		if len(rows) != 0 || page.Total != 12 || page.Offset != 10_000 || page.Limit != 5 || v31HasNext(rows, page) {
			t.Fatalf("PG%d out-of-range rows=%+v page=%+v", major, rows, page)
		}
		t.Logf("PG%d out_of_range rows=0 total=12 offset=10000", major)
	}
}

func testV31C3115(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		rows, page := v31RelationsPage(t, f, major, "v31_page", core.Paging{})
		if len(rows) != 12 || page.Total != 12 || page.Limit != defaultCatalogPage || page.Offset != 0 {
			t.Fatalf("PG%d default rows=%d page=%+v", major, len(rows), page)
		}
		t.Logf("PG%d zero_limit effective_limit=%d rows=%d", major, page.Limit, len(rows))
	}
}

func testV31C3116(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		v31CreateTables(t, f, major, "v31_many", maxCatalogPage+5, "m%04d")
		rows, page := v31RelationsPage(t, f, major, "v31_many", core.Paging{Limit: int(^uint(0) >> 1)})
		if len(rows) != maxCatalogPage || page.Total != maxCatalogPage+5 || page.Limit != maxCatalogPage || !v31HasNext(rows, page) {
			t.Fatalf("PG%d max rows=%d page=%+v next=%v", major, len(rows), page, v31HasNext(rows, page))
		}
		t.Logf("PG%d requested_limit=maxint effective_limit=%d rows=%d total=%d", major, page.Limit, len(rows), page.Total)
	}
}

func testV31C3117(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		for _, schema := range []string{"v31_group_a", "v31_group_b"} {
			v31CreateTables(t, f, major, schema, 6, "same_%02d")
		}
		var combined []core.RelationInfo
		for _, schema := range []string{"v31_group_a", "v31_group_b"} {
			for offset := 0; offset < 6; offset += 2 {
				rows, page := v31RelationsPage(t, f, major, schema, core.Paging{Limit: 2, Offset: offset})
				if len(rows) != 2 || page.Total != 6 {
					t.Fatalf("PG%d %s offset=%d rows=%d page=%+v", major, schema, offset, len(rows), page)
				}
				combined = append(combined, rows...)
			}
		}
		sort.Slice(combined, func(i, j int) bool {
			if combined[i].Name != combined[j].Name {
				return combined[i].Name < combined[j].Name
			}
			return combined[i].Schema < combined[j].Schema
		})
		for i := 0; i < len(combined); i += 2 {
			if i+1 >= len(combined) {
				t.Fatalf("PG%d odd identity count at %d: %+v", major, i, combined[i])
			}
			if combined[i].Name != combined[i+1].Name || combined[i].Schema == combined[i+1].Schema {
				t.Fatalf("PG%d same-name pair split at %d: %+v / %+v", major, i, combined[i], combined[i+1])
			}
		}
		t.Logf("PG%d cross_page_identities=%d duplicate_pairs=6", major, len(combined))
	}
}

func testV31C3118(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		conn := f.conn(t, major)
		for _, name := range []string{"p10", "p11", "p12"} {
			if _, err := conn.Exec(context.Background(), `DROP TABLE `+QuoteQualified("v31_page", name)); err != nil {
				t.Fatal(err)
			}
		}
		rows, page := v31RelationsPage(t, f, major, "v31_page", core.Paging{Limit: 5, Offset: 10})
		if len(rows) != 0 || page.Total != 9 || page.Offset != 10 {
			t.Fatalf("PG%d shrunk rows=%+v page=%+v", major, rows, page)
		}
		t.Logf("PG%d shrunk_total=9 stale_offset=10 rows=0", major)
	}
}

func testV31C3119(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		beforeRows, _ := v31RelationsPage(t, f, major, "v31_page", core.Paging{Limit: 100})
		if _, err := f.conn(t, major).Exec(context.Background(), `CREATE TABLE `+QuoteQualified("v31_page", "p05b")+`(id integer)`); err != nil {
			t.Fatal(err)
		}
		afterRows, page := v31RelationsPage(t, f, major, "v31_page", core.Paging{Limit: 100})
		before, after := v31RelationNames(beforeRows), v31RelationNames(afterRows)
		if len(after) != len(before)+1 || page.Total != int64(len(before)+1) || !sort.StringsAreSorted(after) {
			t.Fatalf("PG%d before=%q after=%q page=%+v", major, before, after, page)
		}
		found := false
		for i, name := range after {
			if name == "p05b" {
				found = true
				if i == 0 || i+1 >= len(after) || after[i-1] != "p05" || after[i+1] != "p06" {
					t.Fatalf("PG%d inserted order=%q", major, after)
				}
			}
		}
		if !found {
			t.Fatalf("PG%d inserted object missing: %q", major, after)
		}
		t.Logf("PG%d independent_reload old=%d new=%d order=relname", major, len(before), len(after))
	}
}

func testV31C3120(t *testing.T, f *v31CatalogFixture) {
	for _, major := range []int{15, 16} {
		first, p1 := v31RelationsPage(t, f, major, "v31_page", core.Paging{Limit: 4, Offset: 2})
		second, p2 := v31RelationsPage(t, f, major, "v31_page", core.Paging{Limit: 4, Offset: 2})
		ids1, ids2 := v31IdentitySequence(first), v31IdentitySequence(second)
		if !reflect.DeepEqual(ids1, ids2) || p1.Total != p2.Total || p1.Limit != p2.Limit || p1.Offset != p2.Offset {
			t.Fatalf("PG%d repeat first=%q second=%q p1=%+v p2=%+v", major, ids1, ids2, p1, p2)
		}
		t.Logf("PG%d repeat_identity_sequence=%q", major, ids1)
	}
}

func v31IdentitySequence(rows []core.RelationInfo) []string {
	out := make([]string, len(rows))
	for i, row := range rows {
		out[i] = row.Schema + "\x00" + row.Name + "\x00" + string(row.Kind)
	}
	return out
}
