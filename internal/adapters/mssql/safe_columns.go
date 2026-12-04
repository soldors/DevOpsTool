package mssql

// safe_columns.go · 安全编辑弹窗所需的列元数据（含主键标记）。

import (
	"context"
	"database/sql"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

// SafeTableColumns 返回表列（名称/类型/可空/是否主键）。
func (a *Adapter) SafeTableColumns(ctx context.Context, t core.Target, s core.Secrets, schema, table string) ([]browse.ColumnDetail, error) {
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return nil, err
	}
	const q = `
SELECT c.name, ty.name, c.is_nullable,
  CASE WHEN pk.column_id IS NULL THEN 0 ELSE 1 END AS is_pk,
  c.column_id, CASE WHEN c.is_computed = 1 OR c.is_identity = 1 OR COALESCE(COLUMNPROPERTY(c.object_id, c.name, 'GeneratedAlwaysType'), 0) <> 0 THEN 1 ELSE 0 END,
  o.object_id, o.type, sc.name, o.name
FROM sys.columns c
JOIN sys.types ty ON ty.user_type_id = c.user_type_id
JOIN sys.objects o ON o.object_id = c.object_id
JOIN sys.schemas sc ON sc.schema_id = o.schema_id
LEFT JOIN (
  SELECT ic.object_id, ic.column_id FROM sys.indexes i
  JOIN sys.index_columns ic ON ic.object_id=i.object_id AND ic.index_id=i.index_id
  WHERE i.is_primary_key = 1
) pk ON pk.object_id=c.object_id AND pk.column_id=c.column_id
WHERE o.name = @name AND (@schema = '' OR sc.name = @schema)
ORDER BY c.column_id`
	rows, err := db.QueryContext(ctx, q,
		sql.Named("name", table), sql.Named("schema", schema))
	if err != nil {
		return nil, classify(err, "mssql.safecolumns", s)
	}
	defer rows.Close()
	var out []browse.ColumnDetail
	for rows.Next() {
		var name, typ string
		var nullable, isPK, generated bool
		var pos int
		var oid uint32
		var kind, actualSchema, actualTable string
		if err := rows.Scan(&name, &typ, &nullable, &isPK, &pos, &generated, &oid, &kind, &actualSchema, &actualTable); err != nil {
			return nil, err
		}
		objectKind := browse.ObjectView
		if kind == "U " || kind == "U" {
			objectKind = browse.ObjectTable
		}
		cd := browse.ColumnDetail{PrimaryKey: isPK, Generated: generated, ColumnInfo: core.ColumnInfo{Name: name, TypeName: typ,
			Nullable: nullable, Position: pos, Schema: schema, Table: table},
			Object: browse.ObjectRef{AssetID: t.AssetID, Driver: t.Driver, Database: t.Database, Schema: actualSchema, Relation: actualTable, Kind: objectKind, OID: oid}}
		out = append(out, cd)
	}
	return out, rows.Err()
}
