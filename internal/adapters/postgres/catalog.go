package postgres

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"opstool/internal/core"
)

// QuoteIdentifier 以双引号引用 PostgreSQL 标识符。
// 中文、点号、空格与内嵌双引号都安全（内嵌引号翻倍）。
func QuoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// QuoteQualified 引用 "schema"."object" 形式的限定名。
func QuoteQualified(parts ...string) string {
	for i, p := range parts {
		parts[i] = QuoteIdentifier(p)
	}
	return strings.Join(parts, ".")
}

// withConn 在目标库（或 database 覆盖）上执行回调。
// 每次浏览使用独立短连接；取消即断开，无残留会话。
func (a *Adapter) withConn(ctx context.Context, t core.Target, s core.Secrets, database string, fn func(*pgx.Conn) error) error {
	conn, _, err := a.openConn(ctx, t, s, 0)
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	return fn(conn)
}

// useDatabase 返回带覆盖库的目标副本（浏览其他库时使用）。
func useDatabase(t core.Target, database string) core.Target {
	if database == "" || database == t.Database {
		return t
	}
	clone := t
	clone.Database = database
	return clone
}

const (
	defaultCatalogPage = 200
	maxCatalogPage     = 1000
)

func pageOf(p core.Paging) (limit, offset int) {
	limit, offset = p.Limit, p.Offset
	if limit <= 0 {
		limit = defaultCatalogPage
	}
	if limit > maxCatalogPage {
		limit = maxCatalogPage
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

// Databases 列出可连接的数据库。
func (a *Adapter) Databases(ctx context.Context, t core.Target, s core.Secrets, page core.Paging) ([]core.DatabaseInfo, core.Paging, error) {
	limit, offset := pageOf(page)
	page.Limit, page.Offset = limit, offset
	var total int64
	var out []core.DatabaseInfo
	err := a.withConn(ctx, useDatabase(t, ""), s, "", func(conn *pgx.Conn) error {
		if err := conn.QueryRow(ctx,
			`SELECT count(*) FROM pg_catalog.pg_database d
			 WHERE d.datallowconn AND pg_catalog.has_database_privilege(d.oid, 'CONNECT')`).Scan(&total); err != nil {
			return err
		}
		rows, err := conn.Query(ctx, `
			SELECT d.datname, pg_catalog.pg_get_userbyid(d.datdba),
			       COALESCE(pg_catalog.shobj_description(d.oid, 'pg_database'), '')
			FROM pg_catalog.pg_database d
			WHERE d.datallowconn AND pg_catalog.has_database_privilege(d.oid, 'CONNECT')
			ORDER BY d.datname LIMIT $1 OFFSET $2`, limit, offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var info core.DatabaseInfo
			if err := rows.Scan(&info.Name, &info.Owner, &info.Comment); err != nil {
				return err
			}
			out = append(out, info)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, core.Paging{}, classify(err, "postgres.catalog", s)
	}
	page.Total = total
	return out, page, nil
}

// Schemas 列出指定库中的 schema（排除临时与 toast）。
func (a *Adapter) Schemas(ctx context.Context, t core.Target, s core.Secrets, database string, page core.Paging) ([]core.SchemaInfo, core.Paging, error) {
	limit, offset := pageOf(page)
	page.Limit, page.Offset = limit, offset
	var total int64
	var out []core.SchemaInfo
	err := a.withConn(ctx, useDatabase(t, database), s, database, func(conn *pgx.Conn) error {
		if err := conn.QueryRow(ctx, `
			SELECT count(*) FROM pg_catalog.pg_namespace n
			WHERE n.nspname NOT LIKE 'pg\_temp\_%' AND n.nspname NOT LIKE 'pg\_toast\_%'
			  AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')`).Scan(&total); err != nil {
			return err
		}
		rows, err := conn.Query(ctx, `
			SELECT n.nspname, pg_catalog.pg_get_userbyid(n.nspowner),
			       COALESCE(pg_catalog.obj_description(n.oid, 'pg_namespace'), '')
			FROM pg_catalog.pg_namespace n
			WHERE n.nspname NOT LIKE 'pg\_temp\_%' AND n.nspname NOT LIKE 'pg\_toast\_%'
			  AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')
			ORDER BY n.nspname LIMIT $1 OFFSET $2`, limit, offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var info core.SchemaInfo
			if err := rows.Scan(&info.Name, &info.Owner, &info.Comment); err != nil {
				return err
			}
			out = append(out, info)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, core.Paging{}, classify(err, "postgres.catalog", s)
	}
	page.Total = total
	return out, page, nil
}

// Relations 列出 schema 中的表与视图（含物化视图与分区表）。
// 名称全部走参数绑定，中文与带点名称天然安全。
func (a *Adapter) Relations(ctx context.Context, t core.Target, s core.Secrets, database, schema string, page core.Paging) ([]core.RelationInfo, core.Paging, error) {
	if schema == "" {
		return nil, core.Paging{}, core.NewError(core.ErrInvalid, "postgres.catalog", "缺少 schema 名称", nil)
	}
	limit, offset := pageOf(page)
	page.Limit, page.Offset = limit, offset
	var total int64
	var out []core.RelationInfo
	err := a.withConn(ctx, useDatabase(t, database), s, database, func(conn *pgx.Conn) error {
		if err := conn.QueryRow(ctx, `
			SELECT count(*) FROM pg_catalog.pg_class c
			JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = $1 AND c.relkind IN ('r','v','m','p')
			  AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')
			  AND (pg_catalog.has_table_privilege(c.oid, 'SELECT')
			       OR pg_catalog.has_any_column_privilege(c.oid, 'SELECT'))`, schema).Scan(&total); err != nil {
			return err
		}
		rows, err := conn.Query(ctx, `
			SELECT c.relname, c.relkind::text, COALESCE(pg_catalog.obj_description(c.oid, 'pg_class'), '')
			FROM pg_catalog.pg_class c
			JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = $1 AND c.relkind IN ('r','v','m','p')
			  AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')
			  AND (pg_catalog.has_table_privilege(c.oid, 'SELECT')
			       OR pg_catalog.has_any_column_privilege(c.oid, 'SELECT'))
			ORDER BY c.relname LIMIT $2 OFFSET $3`, schema, limit, offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var info core.RelationInfo
			var kind string
			if err := rows.Scan(&info.Name, &kind, &info.Comment); err != nil {
				return err
			}
			info.Schema = schema
			info.Kind = relationKind(kind)
			out = append(out, info)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, core.Paging{}, classify(err, "postgres.catalog", s)
	}
	page.Total = total
	return out, page, nil
}

func relationKind(relKind string) core.RelationKind {
	switch relKind {
	case "v", "m": // 视图与物化视图
		return core.RelationView
	default: // r、p：表与分区表
		return core.RelationTable
	}
}

// Columns 列出关系的列定义。
func (a *Adapter) Columns(ctx context.Context, t core.Target, s core.Secrets, database, schema, relation string, page core.Paging) ([]core.ColumnInfo, core.Paging, error) {
	if schema == "" || relation == "" {
		return nil, core.Paging{}, core.NewError(core.ErrInvalid, "postgres.catalog", "缺少 schema 或关系名称", nil)
	}
	limit, offset := pageOf(page)
	page.Limit, page.Offset = limit, offset
	var total int64
	var out []core.ColumnInfo
	err := a.withConn(ctx, useDatabase(t, database), s, database, func(conn *pgx.Conn) error {
		if err := conn.QueryRow(ctx, `
			SELECT count(*) FROM pg_catalog.pg_attribute a
			JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
			JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
			WHERE n.nspname = $1 AND c.relname = $2 AND a.attnum > 0 AND NOT a.attisdropped
			  AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')
			  AND pg_catalog.has_column_privilege(c.oid, a.attnum, 'SELECT')`, schema, relation).Scan(&total); err != nil {
			return err
		}
		rows, err := conn.Query(ctx, `
			SELECT a.attname, pg_catalog.format_type(a.atttypid, a.atttypmod),
			       a.attnotnull,
			       COALESCE(pg_catalog.pg_get_expr(d.adbin, d.adrelid), ''),
			       a.attnum,
			       COALESCE(pg_catalog.col_description(a.attrelid, a.attnum), '')
			FROM pg_catalog.pg_attribute a
			JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
			JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
			LEFT JOIN pg_catalog.pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
			WHERE n.nspname = $1 AND c.relname = $2 AND a.attnum > 0 AND NOT a.attisdropped
			  AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')
			  AND pg_catalog.has_column_privilege(c.oid, a.attnum, 'SELECT')
			ORDER BY a.attnum LIMIT $3 OFFSET $4`, schema, relation, limit, offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var info core.ColumnInfo
			if err := rows.Scan(&info.Name, &info.TypeName, &info.Nullable, &info.Default, &info.Position, &info.Comment); err != nil {
				return err
			}
			info.Nullable = !info.Nullable // attnotnull 反转
			info.Schema, info.Table = schema, relation
			out = append(out, info)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, core.Paging{}, classify(err, "postgres.catalog", s)
	}
	page.Total = total
	return out, page, nil
}

// 编译期断言：适配器实现 CatalogReader。
var _ core.CatalogReader = (*Adapter)(nil)
