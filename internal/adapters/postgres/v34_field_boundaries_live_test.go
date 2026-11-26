//go:build live

package postgres

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func v34WideTableSQL(count int) string {
	columns := make([]string, count)
	for i := range columns {
		columns[i] = fmt.Sprintf("c%03d integer", i)
	}
	return `CREATE TABLE catalog.wide_metadata (` + strings.Join(columns, ",") + `); GRANT SELECT ON catalog.wide_metadata TO v34_ro`
}

func TestC3636ColumnFieldBoundaries(t *testing.T) {
	pg15, pg16 := newV34PG(t, 15), newV34PG(t, 16)
	longType := strings.Repeat("x", 63)
	for _, pg := range []*v34PG{pg15, pg16} {
		pg.exec(t, `CREATE DOMAIN catalog.`+QuoteIdentifier(longType)+` AS numeric(40,12)`)
		pg.exec(t, `CREATE TABLE catalog.field_boundaries (
			"发生时间" timestamptz(6) DEFAULT now(),
			amount numeric(50,20),
			`+QuoteIdentifier(longType)+` `+QuoteQualified("catalog", longType)+`,
			"中文 列" text
		); GRANT SELECT ON catalog.field_boundaries TO v34_ro`)
		pg.exec(t, v34WideTableSQL(300))
	}
	t.Run("C3636_timestamptz", func(t *testing.T) {
		for _, pg := range []*v34PG{pg15, pg16} {
			column := v34Details(t, pg, browse.ObjectTable, "field_boundaries").Columns[0]
			var modifier int32
			var defaultExpr string
			if err := pg.conn.QueryRow(context.Background(), `SELECT atttypmod, COALESCE(pg_get_expr(adbin, adrelid),'') FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum WHERE a.attrelid='catalog.field_boundaries'::regclass AND a.attname='发生时间'`).Scan(&modifier, &defaultExpr); err != nil {
				t.Fatal(err)
			}
			if column.TypeName != "timestamp(6) with time zone" || column.TypeModifier != modifier || column.Default != defaultExpr || column.RawTypeName != "timestamptz" {
				t.Fatalf("PG%d timestamptz=%+v catalog modifier=%d default=%q", pg.major, column, modifier, defaultExpr)
			}
		}
	})
	t.Run("C3637_numeric_precision", func(t *testing.T) {
		for _, pg := range []*v34PG{pg15, pg16} {
			column := v34Details(t, pg, browse.ObjectTable, "field_boundaries").Columns[1]
			var modifier int32
			if err := pg.conn.QueryRow(context.Background(), `SELECT atttypmod FROM pg_attribute WHERE attrelid='catalog.field_boundaries'::regclass AND attname='amount'`).Scan(&modifier); err != nil {
				t.Fatal(err)
			}
			if column.TypeName != "numeric(50,20)" || column.TypeModifier != modifier || column.RawTypeName != "numeric" {
				t.Fatalf("PG%d numeric=%+v catalog modifier=%d", pg.major, column, modifier)
			}
		}
	})
	t.Run("C3638_long_type_name", func(t *testing.T) {
		for _, pg := range []*v34PG{pg15, pg16} {
			column := v34Details(t, pg, browse.ObjectTable, "field_boundaries").Columns[2]
			if column.RawTypeName != longType || column.BaseTypeName != "numeric" || column.TypeCategory != "d" || column.TypeName != "catalog."+longType {
				t.Fatalf("PG%d long type=%+v", pg.major, column)
			}
		}
	})
	t.Run("C3639_unicode_label", func(t *testing.T) {
		for _, pg := range []*v34PG{pg15, pg16} {
			column := v34Details(t, pg, browse.ObjectTable, "field_boundaries").Columns[3]
			if column.Name != "中文 列" || column.Key() == "" {
				t.Fatalf("PG%d unicode column=%+v", pg.major, column)
			}
		}
	})
	t.Run("C3640_many_columns", func(t *testing.T) {
		for _, pg := range []*v34PG{pg15, pg16} {
			target, secrets := pg.target()
			ref := browse.ObjectRef{AssetID: target.AssetID, Driver: target.Driver, Database: target.Database, Schema: "catalog", Relation: "wide_metadata", Kind: browse.ObjectTable}
			page, err := New().ColumnsForRef(context.Background(), target, secrets, ref, core.Paging{Limit: 1000})
			if err != nil {
				t.Fatal(err)
			}
			var catalogCount int
			if err := pg.conn.QueryRow(context.Background(), `SELECT count(*) FROM pg_attribute WHERE attrelid='catalog.wide_metadata'::regclass AND attnum>0 AND NOT attisdropped`).Scan(&catalogCount); err != nil {
				t.Fatal(err)
			}
			if page.Page.Total != 300 || int64(page.Page.Total) != int64(catalogCount) || len(page.Columns) != 300 {
				t.Fatalf("PG%d wide page=%+v catalogCount=%d", pg.major, page.Page, catalogCount)
			}
			keys := make(map[string]bool, len(page.Columns))
			for i, column := range page.Columns {
				if column.Position != i+1 || keys[column.Key()] {
					t.Fatalf("PG%d wide column %d=%+v", pg.major, i, column)
				}
				keys[column.Key()] = true
			}
			tail, err := New().ColumnsForRef(context.Background(), target, secrets, ref, core.Paging{Offset: 200, Limit: 100})
			if err != nil || len(tail.Columns) != 100 || tail.Columns[0].Position != 201 || tail.Page.Total != 300 {
				t.Fatalf("PG%d tail=%+v page=%+v err=%v", pg.major, tail.Columns, tail.Page, err)
			}
		}
	})
}
