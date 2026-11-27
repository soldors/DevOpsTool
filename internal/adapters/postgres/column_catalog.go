package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func postgresObjectKind(kind string) browse.ObjectKind {
	switch kind {
	case "r":
		return browse.ObjectTable
	case "v":
		return browse.ObjectView
	case "m":
		return browse.ObjectMaterializedView
	case "f":
		return browse.ObjectForeignTable
	case "p":
		return browse.ObjectPartitionedTable
	default:
		return ""
	}
}

func (a *Adapter) ColumnsForRef(ctx context.Context, t core.Target, s core.Secrets, ref browse.ObjectRef, page core.Paging) (browse.ColumnPage, error) {
	if err := ref.Validate(); err != nil {
		return browse.ColumnPage{}, err
	}
	if ref.AssetID != t.AssetID || ref.Driver != t.Driver || ref.Driver != core.DriverPostgres {
		return browse.ColumnPage{}, core.NewError(core.ErrInvalid, "postgres.columns", "对象引用与 PostgreSQL 目标不一致", nil)
	}
	limit, offset := pageOf(page)
	page.Limit, page.Offset = limit, offset
	var total int64
	var columns []browse.ColumnDetail
	err := a.withConn(ctx, useDatabase(t, ref.Database), s, ref.Database, func(conn *pgx.Conn) error {
		var actualKind string
		var oid uint32
		var usage, selectable bool
		err := conn.QueryRow(ctx, `
			SELECT c.oid, c.relkind::text,
			       pg_catalog.has_schema_privilege(n.oid, 'USAGE'),
			       pg_catalog.has_table_privilege(c.oid, 'SELECT') OR pg_catalog.has_any_column_privilege(c.oid, 'SELECT')
			FROM pg_catalog.pg_class c
			JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = $1 AND c.relname = $2`, ref.Schema, ref.Relation).Scan(&oid, &actualKind, &usage, &selectable)
		if err == pgx.ErrNoRows {
			return core.NewError(core.ErrNotFound, "postgres.columns", "对象不存在或当前账号不可见", nil)
		}
		if err != nil {
			return err
		}
		if postgresObjectKind(actualKind) != ref.Kind {
			return core.NewError(core.ErrState, "postgres.columns", "对象类型已变化，请刷新对象目录", nil)
		}
		if ref.OID != 0 && oid != ref.OID {
			return core.NewError(core.ErrState, "postgres.columns", "对象已重新创建，请刷新对象目录", nil)
		}
		if !usage || !selectable {
			return core.NewError(core.ErrPermission, "postgres.columns", "当前账号没有读取该对象列的权限", nil)
		}
		if err := conn.QueryRow(ctx, `
			SELECT count(*) FROM pg_catalog.pg_attribute a
			WHERE a.attrelid = $1::oid AND a.attnum > 0 AND NOT a.attisdropped
			  AND pg_catalog.has_column_privilege(a.attrelid, a.attnum, 'SELECT')`,
			oid).Scan(&total); err != nil {
			return err
		}
		rows, err := conn.Query(ctx, `
			SELECT a.attname, t.typname, bt.typname,
			       pg_catalog.format_type(a.atttypid, a.atttypmod),
			       a.attnotnull, COALESCE(pg_catalog.pg_get_expr(d.adbin, d.adrelid), ''),
			       a.attnum, COALESCE(pg_catalog.col_description(a.attrelid, a.attnum), ''),
			       a.atttypid, bt.oid, a.atttypmod, t.typtype::text, a.attgenerated <> ''
			FROM pg_catalog.pg_attribute a
			JOIN pg_catalog.pg_type t ON t.oid = a.atttypid
			JOIN pg_catalog.pg_type bt ON bt.oid = CASE WHEN t.typtype = 'd' THEN t.typbasetype ELSE t.oid END
			LEFT JOIN pg_catalog.pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
			WHERE a.attrelid = $1::oid AND a.attnum > 0 AND NOT a.attisdropped
			  AND pg_catalog.has_column_privilege(a.attrelid, a.attnum, 'SELECT')
			ORDER BY a.attnum LIMIT $2 OFFSET $3`, oid, limit, offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var column browse.ColumnDetail
			var notNull bool
			err := rows.Scan(&column.Name, &column.RawTypeName, &column.BaseTypeName, &column.TypeName,
				&notNull, &column.Default, &column.Position, &column.Comment,
				&column.TypeOID, &column.BaseTypeOID, &column.TypeModifier, &column.TypeCategory, &column.Generated)
			if err != nil {
				return err
			}
			column.Nullable = !notNull
			column.Schema, column.Table = ref.Schema, ref.Relation
			column.Object = ref
			columns = append(columns, column)
		}
		return rows.Err()
	})
	if err != nil {
		return browse.ColumnPage{}, classify(err, "postgres.columns", s)
	}
	page.Total = total
	return browse.ColumnPage{Object: ref, Columns: columns, Page: page}, nil
}

var _ browse.ColumnCatalogReader = (*Adapter)(nil)
