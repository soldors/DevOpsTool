package postgres

// safe_columns.go · 安全编辑弹窗所需的列元数据（含主键标记）。

import (
	"context"

	"github.com/jackc/pgx/v5"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func (a *Adapter) SafeTableColumns(ctx context.Context, t core.Target, s core.Secrets, schema, table string) ([]browse.ColumnDetail, error) {
	if schema == "" {
		schema = "public"
	}
	var out []browse.ColumnDetail
	err := a.withConn(ctx, useDatabase(t, ""), s, schema, func(conn *pgx.Conn) error {
		const q = `
SELECT a.attname, pg_catalog.format_type(a.atttypid, a.atttypmod), (NOT a.attnotnull),
  CASE WHEN pk.attnum IS NULL THEN 0 ELSE 1 END,
  a.attnum
FROM pg_catalog.pg_attribute a
JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN (
  SELECT con.conrelid, unnest(con.conkey) AS attnum FROM pg_catalog.pg_constraint con
  WHERE con.contype = 'p' AND con.conrelid = (
    SELECT c2.oid FROM pg_catalog.pg_class c2 JOIN pg_catalog.pg_namespace n2 ON n2.oid=c2.relnamespace
    WHERE c2.relname=$2 AND n2.nspname=$1)
) pk ON pk.conrelid = a.attrelid AND pk.attnum = a.attnum
WHERE c.relname=$2 AND n.nspname=$1 AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY a.attnum`
		rows, e := conn.Query(ctx, q, schema, table)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var name, typ string
			var nullable, isPK bool
			var pos int
			if e := rows.Scan(&name, &typ, &nullable, &isPK, &pos); e != nil {
				return e
			}
			out = append(out, browse.ColumnDetail{ColumnInfo: core.ColumnInfo{Name: name, TypeName: typ,
				Nullable: nullable, Position: pos, Schema: schema, Table: table},
				Object: browse.ObjectRef{AssetID: t.AssetID, Driver: t.Driver, Database: t.Database, Schema: schema, Relation: table}})
		}
		return rows.Err()
	})
	return out, err
}
