package mysql

// safe_columns.go · 安全编辑弹窗所需的列元数据（含主键标记）。

import (
	"context"
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func (a *Adapter) SafeTableColumns(ctx context.Context, t core.Target, s core.Secrets, schema, table string) ([]browse.ColumnDetail, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, err
	}
	if schema == "" {
		schema = t.Database
	}
	const q = `
SELECT c.COLUMN_NAME, c.DATA_TYPE, (c.IS_NULLABLE='YES'),
  CASE WHEN k.COLUMN_NAME IS NULL THEN 0 ELSE 1 END AS is_pk,
  c.ORDINAL_POSITION, COALESCE(c.COLUMN_DEFAULT,''), c.EXTRA
FROM information_schema.COLUMNS c
LEFT JOIN information_schema.KEY_COLUMN_USAGE k
  ON k.TABLE_SCHEMA=c.TABLE_SCHEMA AND k.TABLE_NAME=c.TABLE_NAME AND k.COLUMN_NAME=c.COLUMN_NAME AND k.CONSTRAINT_NAME='PRIMARY'
WHERE c.TABLE_SCHEMA=? AND c.TABLE_NAME=?
ORDER BY c.ORDINAL_POSITION`
	rows, err := db.QueryContext(ctx, q, schema, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []browse.ColumnDetail
	for rows.Next() {
		var name, typ, def, extra string
		var nullable, isPK bool
		var pos int
		if err := rows.Scan(&name, &typ, &nullable, &isPK, &pos, &def, &extra); err != nil {
			return nil, err
		}
		out = append(out, browse.ColumnDetail{ColumnInfo: core.ColumnInfo{Name: name, TypeName: typ,
			Nullable: nullable, Position: pos, Schema: schema, Table: table, Default: def},
			PrimaryKey: isPK, Generated: strings.Contains(extra, "auto_increment") || strings.Contains(extra, "GENERATED") && !strings.Contains(extra, "DEFAULT_GENERATED"),
			Object: browse.ObjectRef{AssetID: t.AssetID, Driver: t.Driver, Database: t.Database, Schema: schema, Relation: table}})
	}
	return out, rows.Err()
}
