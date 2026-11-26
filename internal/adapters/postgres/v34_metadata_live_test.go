//go:build live

package postgres

import (
	"context"
	"fmt"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func v34Details(t *testing.T, pg *v34PG, kind browse.ObjectKind, relation string) browse.ColumnPage {
	t.Helper()
	target, secrets := pg.target()
	ref := browse.ObjectRef{AssetID: target.AssetID, Driver: target.Driver, Database: target.Database, Schema: "catalog", Relation: relation, Kind: kind}
	page, err := New().ColumnsForRef(context.Background(), target, secrets, ref, core.Paging{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestC3606ColumnMetadataCatalogReadback(t *testing.T) {
	pg15, pg16 := newV34PG(t, 15), newV34PG(t, 16)
	t.Run("C3606_ordinal", func(t *testing.T) {
		for _, pg := range []*v34PG{pg15, pg16} {
			page := v34Details(t, pg, browse.ObjectTable, "metadata")
			if len(page.Columns) != 5 {
				t.Fatalf("PG%d columns=%d", pg.major, len(page.Columns))
			}
			for i, column := range page.Columns {
				var ordinal int
				if err := pg.conn.QueryRow(context.Background(), `SELECT attnum FROM pg_catalog.pg_attribute WHERE attrelid = 'catalog.metadata'::regclass AND attname = $1`, column.Name).Scan(&ordinal); err != nil {
					t.Fatal(err)
				}
				if column.Position != i+1 || column.Position != ordinal {
					t.Fatalf("PG%d %s position=%d catalog=%d index=%d", pg.major, column.Name, column.Position, ordinal, i)
				}
			}
		}
	})
	t.Run("C3607_nullable", func(t *testing.T) {
		for _, pg := range []*v34PG{pg15, pg16} {
			for _, column := range v34Details(t, pg, browse.ObjectTable, "metadata").Columns {
				var notNull bool
				if err := pg.conn.QueryRow(context.Background(), `SELECT attnotnull FROM pg_catalog.pg_attribute WHERE attrelid = 'catalog.metadata'::regclass AND attname = $1`, column.Name).Scan(&notNull); err != nil {
					t.Fatal(err)
				}
				if column.Nullable == notNull {
					t.Fatalf("PG%d %s nullable=%v attnotnull=%v", pg.major, column.Name, column.Nullable, notNull)
				}
			}
		}
	})
	t.Run("C3608_raw_type", func(t *testing.T) {
		for _, pg := range []*v34PG{pg15, pg16} {
			for _, column := range v34Details(t, pg, browse.ObjectTable, "metadata").Columns {
				var raw string
				if err := pg.conn.QueryRow(context.Background(), `SELECT t.typname FROM pg_catalog.pg_attribute a JOIN pg_catalog.pg_type t ON t.oid=a.atttypid WHERE a.attrelid='catalog.metadata'::regclass AND a.attname=$1`, column.Name).Scan(&raw); err != nil {
					t.Fatal(err)
				}
				if column.RawTypeName != raw {
					t.Fatalf("PG%d %s raw=%q catalog=%q", pg.major, column.Name, column.RawTypeName, raw)
				}
			}
		}
	})
	t.Run("C3609_display_type", func(t *testing.T) {
		for _, pg := range []*v34PG{pg15, pg16} {
			amount := v34Details(t, pg, browse.ObjectTable, "metadata").Columns[1]
			var display string
			if err := pg.conn.QueryRow(context.Background(), `SELECT pg_catalog.format_type(atttypid, atttypmod) FROM pg_catalog.pg_attribute WHERE attrelid='catalog.metadata'::regclass AND attname='amount'`).Scan(&display); err != nil {
				t.Fatal(err)
			}
			if amount.TypeName != display || amount.TypeName != "numeric(40,12)" {
				t.Fatalf("PG%d display=%q catalog=%q", pg.major, amount.TypeName, display)
			}
		}
	})
	t.Run("C3610_generated", func(t *testing.T) {
		for _, pg := range []*v34PG{pg15, pg16} {
			page := v34Details(t, pg, browse.ObjectTable, "metadata")
			for _, column := range page.Columns {
				var generated string
				if err := pg.conn.QueryRow(context.Background(), `SELECT attgenerated::text FROM pg_catalog.pg_attribute WHERE attrelid='catalog.metadata'::regclass AND attname=$1`, column.Name).Scan(&generated); err != nil {
					t.Fatal(err)
				}
				if column.Generated != (generated != "") {
					t.Fatalf("PG%d %s generated=%v catalog=%q", pg.major, column.Name, column.Generated, generated)
				}
			}
			if !page.Columns[4].Generated || page.Columns[4].Default == "" {
				t.Fatalf("PG%d generated expression missing: %+v", pg.major, page.Columns[4])
			}
			t.Log(fmt.Sprintf("PG%d metadata rows=%d generated=%s", pg.major, len(page.Columns), page.Columns[4].Default))
		}
	})
}
