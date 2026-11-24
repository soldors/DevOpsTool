//go:build live

package postgres

import (
	"bytes"
	"context"
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/export"
)

func TestNight30CatalogLive(t *testing.T) {
	t.Run("C16", func(t *testing.T) { testNight30C16Names(t, newNight30Live(t)) })
	t.Run("C17", func(t *testing.T) { testNight30C17Paging(t, newNight30Live(t)) })
	t.Run("C46", func(t *testing.T) { testNight30C46Columns(t, newNight30Live(t)) })
	t.Run("C47", func(t *testing.T) { testNight30C47SpecialCSV(t, newNight30Live(t)) })
	t.Run("C53", func(t *testing.T) { testNight30C53ReadOnlyCancel(t, newNight30Live(t)) })
	t.Run("C54", func(t *testing.T) { testNight30C54PoolReopen(t, newNight30Live(t)) })
}

func night30CatalogSetup(t *testing.T, live *night30Live) {
	t.Helper()
	_, err := live.conn.Exec(live.ctx, `
		CREATE SCHEMA "SchemaA"; CREATE SCHEMA "SchemaB";
		CREATE TABLE "SchemaA"."SameName"("id" bigint, "Name" text, "a" int);
		CREATE TABLE "SchemaB"."SameName"("id" int, "Name" text);
		CREATE VIEW "SchemaA"."SameView" AS SELECT "id", "Name" FROM "SchemaA"."SameName";
		CREATE TABLE "SchemaA"."ZeroCols"();
		CREATE TABLE "SchemaA"."special"("line
name" text, "quote""name" text, "comma,name" text);
		INSERT INTO "SchemaA"."special" VALUES ('a
b','q"x','c,d');`)
	if err != nil {
		t.Fatal(err)
	}
}

func testNight30C16Names(t *testing.T, live *night30Live) {
	night30CatalogSetup(t, live)
	adapter := New()
	schemas, _, err := adapter.Schemas(live.ctx, live.target, live.secrets, "", core.Paging{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	names := night30SchemaNames(schemas)
	if !containsNight30(names, "SchemaA") || !containsNight30(names, "SchemaB") || !containsNight30(names, "public") {
		t.Fatalf("schema names = %v", names)
	}
	for _, schema := range []string{"SchemaA", "SchemaB"} {
		relations, _, err := adapter.Relations(live.ctx, live.target, live.secrets, "", schema, core.Paging{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, relation := range relations {
			if relation.Name == "SameName" && relation.Schema == schema && relation.Kind == core.RelationTable {
				found = true
			}
		}
		if !found {
			t.Fatalf("SameName missing in %s: %+v", schema, relations)
		}
	}
	columns, _, err := adapter.Columns(live.ctx, live.target, live.secrets, "", "SchemaA", "SameName", core.Paging{})
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{columns[0].Name, columns[1].Name, columns[2].Name}; !reflect.DeepEqual(got, []string{"id", "Name", "a"}) {
		t.Fatalf("column order = %v", got)
	}
	snap, err := adapter.RunQuery(live.ctx, live.target, live.secrets, "SELECT current_schema() AS schema", 10)
	if err != nil || snap.Rows[0][0].Text != "public" {
		t.Fatalf("default schema = %+v, %v", snap, err)
	}
	t.Logf("schemas=%v default=public same_name_across_schemas=true columns=%v", names, columns)
}

func testNight30C17Paging(t *testing.T, live *night30Live) {
	if _, err := live.conn.Exec(live.ctx, `CREATE SCHEMA "Paging"`); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 7; i++ {
		if _, err := live.conn.Exec(live.ctx, `CREATE TABLE "Paging"."page_`+string(rune('0'+i))+`"(id int)`); err != nil {
			t.Fatal(err)
		}
	}
	adapter := New()
	var all []string
	for _, offset := range []int{0, 3, 6, 99} {
		relations, page, err := adapter.Relations(live.ctx, live.target, live.secrets, "", "Paging", core.Paging{Limit: 3, Offset: offset})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total < 7 || offset == 99 && len(relations) != 0 {
			t.Fatalf("page %d = %+v total %d", offset, relations, page.Total)
		}
		for _, relation := range relations {
			if strings.HasPrefix(relation.Name, "page_") {
				all = append(all, relation.Name)
			}
		}
	}
	sort.Strings(all)
	if want := []string{"page_1", "page_2", "page_3", "page_4", "page_5", "page_6", "page_7"}; !reflect.DeepEqual(all, want) {
		t.Fatalf("paged names = %v, want %v", all, want)
	}
	before := append([]string(nil), all...)
	ctx, cancel := context.WithCancel(live.ctx)
	cancel()
	if _, _, err := adapter.Relations(ctx, live.target, live.secrets, "", "Paging", core.Paging{Limit: 3}); !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("canceled catalog = %v", err)
	}
	if !reflect.DeepEqual(all, before) {
		t.Fatal("canceled query changed prior page snapshot")
	}
	empty, page, err := adapter.Relations(live.ctx, live.target, live.secrets, "", "empty_schema_missing", core.Paging{Limit: 3})
	if err != nil || len(empty) != 0 || page.Total != 0 {
		t.Fatalf("empty schema page = %+v, %+v, %v", empty, page, err)
	}
	t.Logf("pages=%v total=%d canceled=ErrCanceled prior_snapshot_unchanged=true", all, page.Total)
}

func testNight30C46Columns(t *testing.T, live *night30Live) {
	night30CatalogSetup(t, live)
	adapter := New()
	zero, page, err := adapter.Columns(live.ctx, live.target, live.secrets, "", "SchemaA", "ZeroCols", core.Paging{})
	if err != nil || len(zero) != 0 || page.Total != 0 {
		t.Fatalf("zero columns = %+v, %+v, %v", zero, page, err)
	}
	cols, _, err := adapter.Columns(live.ctx, live.target, live.secrets, "", "SchemaA", "SameView", core.Paging{})
	if err != nil || len(cols) != 2 || cols[0].Position != 1 || cols[1].Position != 2 {
		t.Fatalf("view columns = %+v, %v", cols, err)
	}
	rels, _, err := adapter.Relations(live.ctx, live.target, live.secrets, "", "SchemaA", core.Paging{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]core.RelationKind{}
	for _, rel := range rels {
		kinds[rel.Name] = rel.Kind
	}
	if kinds["SameName"] != core.RelationTable || kinds["SameView"] != core.RelationView || kinds["ZeroCols"] != core.RelationTable {
		t.Fatalf("relation kinds = %v", kinds)
	}
	t.Logf("zero_columns=true view_ordinals=%d,%d table_view_separate=true", cols[0].Position, cols[1].Position)
}

func testNight30C47SpecialCSV(t *testing.T, live *night30Live) {
	night30CatalogSetup(t, live)
	adapter := New()
	snap, err := adapter.RunQuery(live.ctx, live.target, live.secrets, `SELECT "line
name", "quote""name", "comma,name" FROM "SchemaA"."special"`, 10)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "special.csv")
	svc := export.NewService(core.NewDispatcher())
	if _, err := svc.StartSync(live.ctx, export.Request{TargetPath: path, Snapshot: snap, IncludeHeader: true}); err != nil {
		t.Fatal(err)
	}
	svc.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(data[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"line\nname", `quote"name`, "comma,name"}, {"a\nb", `q"x`, "c,d"}}
	if !reflect.DeepEqual(records, want) {
		t.Fatalf("special CSV = %q, want %q", records, want)
	}
	t.Logf("special_columns=%q values=%q", records[0], records[1])
}

func testNight30C53ReadOnlyCancel(t *testing.T, live *night30Live) {
	if _, err := live.conn.Exec(live.ctx, `CREATE TABLE public.permission_probe(id int); INSERT INTO public.permission_probe VALUES (1)`); err != nil {
		t.Fatal(err)
	}
	adapter := New()
	adapter.ReadOnlySession = true
	if _, err := adapter.RunQuery(live.ctx, live.target, live.secrets, "INSERT INTO public.permission_probe VALUES (2)", 10); !core.IsKind(err, core.ErrPermission) {
		t.Fatalf("write in read-only target = %v", err)
	}
	ctx, cancel := context.WithCancel(live.ctx)
	cancel()
	if _, err := adapter.RunQuery(ctx, live.target, live.secrets, "SELECT pg_sleep(5)", 10); !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("canceled read-only query = %v", err)
	}
	snap, err := adapter.RunQuery(live.ctx, live.target, live.secrets, "SELECT count(*) FROM public.permission_probe", 10)
	if err != nil || snap.Rows[0][0].Text != "1" {
		t.Fatalf("healthy read after cancel = %+v, %v", snap, err)
	}
	t.Log("write=ErrPermission cancel=ErrCanceled healthy_rows=1")
}

func testNight30C54PoolReopen(t *testing.T, live *night30Live) {
	adapter := New()
	pool, err := adapter.OpenPool(live.ctx, live.target, live.secrets)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pool.Conn(live.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var first int
	if err := conn.QueryRow(live.ctx, "SELECT 1").Scan(&first); err != nil || first != 1 {
		t.Fatalf("first pool = %d, %v", first, err)
	}
	conn.Release()
	pool.Close()
	pool2, err := adapter.OpenPool(live.ctx, live.target, live.secrets)
	if err != nil {
		t.Fatalf("reopen pool: %v", err)
	}
	defer pool2.Close()
	conn2, err := pool2.Conn(live.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn2.Release()
	var second int
	if err := conn2.QueryRow(live.ctx, "SELECT 2").Scan(&second); err != nil || second != 2 {
		t.Fatalf("reopened pool = %d, %v", second, err)
	}
	t.Log("first_pool=1 close=ok reopened_pool=2")
}

func night30SchemaNames(schemas []core.SchemaInfo) []string {
	out := make([]string, len(schemas))
	for i, schema := range schemas {
		out[i] = schema.Name
	}
	return out
}

func containsNight30(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
