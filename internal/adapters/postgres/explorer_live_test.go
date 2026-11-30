//go:build live

package postgres

import (
	"context"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func TestExplorerPostgreSQL(t *testing.T) {
	for _, version := range []struct {
		name  string
		major int
	}{{"PG15", 15}, {"PG16", 16}} {
		t.Run(version.name, func(t *testing.T) {
			pg := newV34PG(t, version.major)
			pg.exec(t, `
				CREATE TABLE catalog."resource.一%" (
					id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
					raw integer NOT NULL DEFAULT 4,
					calculated integer GENERATED ALWAYS AS (raw+1) STORED
				);
				CREATE INDEX explore_raw_idx ON catalog."resource.一%" (raw);
				COMMENT ON TABLE catalog."resource.一%" IS '1''s comment';
				GRANT SELECT ON catalog."resource.一%" TO v34_ro;
				CREATE TABLE catalog."resource.hidden" (secret text);
				CREATE TABLE catalog."resource.restricted" (allowed int, secret text);
				GRANT SELECT (allowed) ON catalog."resource.restricted" TO v34_ro;
				CREATE FUNCTION catalog.catalog_probe(n integer) RETURNS integer LANGUAGE sql AS 'SELECT n';
				CREATE FUNCTION catalog.catalog_probe(t text) RETURNS text LANGUAGE sql AS 'SELECT t';
				CREATE PROCEDURE catalog.catalog_proc(n integer) LANGUAGE sql AS 'SELECT n';
				CREATE PROCEDURE catalog.read_proc() LANGUAGE sql AS 'SELECT 1';
				CREATE PROCEDURE catalog.write_proc() LANGUAGE sql AS 'INSERT INTO catalog."resource.一%" (raw) VALUES (1)';
				GRANT INSERT ON catalog."resource.一%" TO v34_ro;
				CREATE FUNCTION catalog.explorer_trigger_fn() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RETURN NEW; END';
				CREATE TRIGGER probe_trigger BEFORE INSERT ON catalog."resource.一%"
					FOR EACH ROW EXECUTE FUNCTION catalog.explorer_trigger_fn();
				GRANT USAGE ON SEQUENCE catalog.unsupported_sequence TO v34_ro;
				CREATE SCHEMA child_ns;
				GRANT USAGE ON SCHEMA child_ns TO v34_ro;
				CREATE TABLE child_ns.sample_part PARTITION OF catalog.partitioned_sample FOR VALUES FROM (0) TO (10);
				GRANT SELECT ON child_ns.sample_part TO v34_ro;`)
			adapter := New()
			target, secrets := pg.target()
			ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
			defer cancel()
			schema := browse.ExplorerEntry{Database: v34Database, Schema: "catalog"}
			read := func(kind browse.ExplorerKind, parent browse.ExplorerEntry, search string, limit, offset int) ([]browse.ExplorerEntry, core.Paging) {
				t.Helper()
				rows, page, err := adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: kind, Parent: parent, Search: search}, core.Paging{Limit: limit, Offset: offset})
				if err != nil {
					t.Fatalf("%s %q: %v", kind, search, err)
				}
				return rows, page
			}
			find := func(rows []browse.ExplorerEntry, name string) browse.ExplorerEntry {
				t.Helper()
				for _, row := range rows {
					if row.Name == name {
						return row
					}
				}
				t.Fatalf("missing %q from %+v", name, rows)
				return browse.ExplorerEntry{}
			}
			definition := func(e browse.ExplorerEntry, want ...string) {
				t.Helper()
				rows, _ := read(browse.ExplorerDefinition, e, "", 1, 0)
				for _, fragment := range want {
					if !strings.Contains(rows[0].Detail, fragment) {
						t.Errorf("%s: missing %q in %q", e.Name, fragment, rows[0].Detail)
					}
				}
			}
			tables, page := read(browse.ExplorerTable, schema, "", 100, 0)
			table := find(tables, "resource.一%")
			restricted := find(tables, "resource.restricted")
			for _, row := range tables {
				if row.Name == "resource.hidden" {
					t.Fatal("hidden table leaked")
				}
			}
			if page.Total != int64(len(tables)) {
				t.Fatalf("total %+v / %d", page, len(tables))
			}
			first, p1 := read(browse.ExplorerTable, schema, "", 1, 0)
			second, p2 := read(browse.ExplorerTable, schema, "", 1, 1)
			if first[0].Key(target.AssetID) == second[0].Key(target.AssetID) || p1.Total != p2.Total {
				t.Fatal("offset did not advance")
			}
			empty, p3 := read(browse.ExplorerTable, schema, "", 1, 10000)
			if len(empty) != 0 || p3.Total != page.Total {
				t.Fatalf("out-of-range page: %+v %+v", empty, p3)
			}
			matches, matchPage := read(browse.ExplorerSearch, schema, "RESOURCE.一%", 50, 0)
			if len(matches) != 1 || matches[0].Key(target.AssetID) != table.Key(target.AssetID) || matchPage.Total != 1 {
				t.Fatalf("literal search scope: %+v / %+v", matches, matchPage)
			}
			for _, offset := range []int{1, 2} {
				tail, tailPage := read(browse.ExplorerSearch, schema, "RESOURCE.一%", 1, offset)
				if len(tail) != 0 || tailPage.Total != 1 {
					t.Fatalf("search tail offset %d: %+v / %+v", offset, tail, tailPage)
				}
			}
			serverMatches, _ := read(browse.ExplorerSearch, browse.ExplorerEntry{}, "resource.一%", 50, 0)
			if len(serverMatches) != 1 || serverMatches[0].Database != v34Database {
				t.Fatalf("cross-database results: %+v", serverMatches)
			}
			functions, _ := read(browse.ExplorerFunction, schema, "", 100, 0)
			var overloads []browse.ExplorerEntry
			for _, fn := range functions {
				if fn.Name == "catalog_probe" {
					overloads = append(overloads, fn)
				}
			}
			if len(overloads) != 2 || overloads[0].OID == overloads[1].OID || overloads[0].Signature == overloads[1].Signature {
				t.Fatalf("lost overload identity: %+v", overloads)
			}
			definition(overloads[0], "CREATE OR REPLACE FUNCTION catalog.catalog_probe")
			procedures, _ := read(browse.ExplorerProcedure, schema, "", 100, 0)
			definition(find(procedures, "catalog_proc"), "CREATE OR REPLACE PROCEDURE catalog.catalog_proc")
			if _, err := adapter.RunQuery(ctx, target, secrets, "CALL catalog.read_proc()", 1); err != nil {
				t.Fatalf("read-only procedure: %v", err)
			}
			if _, err := adapter.RunQuery(ctx, target, secrets, "CALL catalog.write_proc()", 1); !core.IsKind(err, core.ErrPermission) {
				t.Fatalf("procedure must retain read-only protection: %v", err)
			}
			views, _ := read(browse.ExplorerView, schema, "", 100, 0)
			definition(find(views, "metadata_view"), `CREATE VIEW "catalog"."metadata_view" AS`)
			definition(find(views, "metadata_mv"), `CREATE MATERIALIZED VIEW "catalog"."metadata_mv" AS`)
			triggers, _ := read(browse.ExplorerTrigger, table, "", 100, 0)
			trigger := find(triggers, "probe_trigger")
			if trigger.ParentOID != table.OID {
				t.Fatalf("trigger parent identity: %+v", trigger)
			}
			definition(trigger, "CREATE TRIGGER probe_trigger")
			triggerMatches, _ := read(browse.ExplorerSearch, schema, "probe_trigger", 50, 0)
			if len(triggerMatches) != 1 || triggerMatches[0].CatalogKey(target.AssetID) != trigger.CatalogKey(target.AssetID) {
				t.Fatalf("search/tree trigger identity: tree=%+v search=%+v", trigger, triggerMatches)
			}
			sequences, _ := read(browse.ExplorerSequence, schema, "", 100, 0)
			definition(find(sequences, "unsupported_sequence"), "CREATE SEQUENCE", "INCREMENT BY")
			indexes, _ := read(browse.ExplorerIndex, table, "", 100, 0)
			index := find(indexes, "explore_raw_idx")
			if index.ParentOID != table.OID {
				t.Fatalf("index parent identity: %+v", index)
			}
			constraints, _ := read(browse.ExplorerConstraint, table, "", 100, 0)
			if len(constraints) != 1 || !strings.Contains(constraints[0].Detail, "PRIMARY KEY") {
				t.Fatalf("constraints: %+v", constraints)
			}
			if constraints[0].ParentOID != table.OID {
				t.Fatalf("constraint parent identity: %+v", constraints[0])
			}
			columns, _ := read(browse.ExplorerColumn, restricted, "", 100, 0)
			if len(columns) != 1 || columns[0].Name != "allowed" {
				t.Fatalf("column grants: %+v", columns)
			}
			if columns[0].OID != restricted.OID || columns[0].Ordinal != 1 || columns[0].ParentOID != restricted.OID {
				t.Fatalf("column identity: %+v", columns[0])
			}
			_, _, err := adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerDefinition, Parent: restricted}, core.Paging{Limit: 1})
			if err == nil {
				t.Fatal("table DDL exposed column hidden from current role")
			}
			definition(table, `"catalog"."resource.一%"`, "AS IDENTITY", "GENERATED ALWAYS AS", "explore_raw_idx", "COMMENT ON TABLE")
			parent := find(tables, "partitioned_sample")
			partitions, _ := read(browse.ExplorerPartition, parent, "", 100, 0)
			part := find(partitions, "sample_part")
			if part.Schema != "child_ns" {
				t.Fatalf("partition scoped to wrong schema: %+v", part)
			}
			if part.ParentOID != parent.OID {
				t.Fatalf("partition parent identity: %+v", part)
			}
			definition(part, "PARTITION OF catalog.partitioned_sample", "FOR VALUES FROM")
			pg.exec(t, `DROP TABLE catalog."resource.一%";
				CREATE TABLE catalog."resource.一%" (replacement int);
				GRANT SELECT ON catalog."resource.一%" TO v34_ro;`)
			_, _, err = adapter.Explore(ctx, target, secrets, browse.ExplorerRequest{Kind: browse.ExplorerColumn, Parent: table}, core.Paging{Limit: 5})
			if err == nil {
				t.Fatal("old object identity resolved to the replacement table")
			}
		})
	}
}
