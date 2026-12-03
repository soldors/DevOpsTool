package oracle

// safe_columns.go · 安全编辑弹窗所需的列元数据（含主键标记，绑定目标 Schema）。

import (
	"context"
	"database/sql"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func (a *Adapter) SafeTableColumns(ctx context.Context, t core.Target, s core.Secrets, schema, table string) ([]browse.ColumnDetail, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, err
	}
	var out []browse.ColumnDetail
	err = withOracleSchema(ctx, db, schema, func(conn *sql.Conn) error {
		owner := schema
		if owner == "" {
			if e := conn.QueryRowContext(ctx, "SELECT USER FROM DUAL").Scan(&owner); e != nil {
				return e
			}
		}
		const q = `SELECT c.COLUMN_NAME, c.DATA_TYPE, (c.NULLABLE='Y'),
  CASE WHEN pk.COLUMN_NAME IS NULL THEN 0 ELSE 1 END AS is_pk,
  c.COLUMN_ID
FROM ALL_TAB_COLUMNS c
LEFT JOIN (
  SELECT cc.COLUMN_NAME, cc.TABLE_NAME FROM ALL_CONSTRAINTS con
  JOIN ALL_CONS_COLUMNS cc ON cc.OWNER=con.OWNER AND cc.CONSTRAINT_NAME=con.CONSTRAINT_NAME
  WHERE con.CONSTRAINT_TYPE='P' AND con.OWNER=:1 AND con.TABLE_NAME=:2
) pk ON pk.COLUMN_NAME=c.COLUMN_NAME AND pk.TABLE_NAME=c.TABLE_NAME
WHERE c.OWNER=:3 AND c.TABLE_NAME=:4
ORDER BY c.COLUMN_ID`
		rows, e := conn.QueryContext(ctx, q, owner, table, owner, table)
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
				Nullable: nullable, Position: pos, Schema: owner, Table: table},
				Object: browse.ObjectRef{AssetID: t.AssetID, Driver: t.Driver, Database: t.Database, Schema: owner, Relation: table}})
		}
		return rows.Err()
	})
	return out, err
}
