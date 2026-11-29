package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqltext"
)

const completionSchemas = `
	SELECT 'schema'::text, n.nspname::text, ''::text, 1, 0::oid, ''::text, 'schema'::text
	FROM pg_catalog.pg_namespace n
	WHERE $1 = '' AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')
	  AND n.nspname !~ '^pg_(temp|toast)(_|$)'`

const completionRelations = `
	SELECT 'table'::text, c.relname::text, n.nspname::text,
	       CASE WHEN n.nspname IN ('pg_catalog','information_schema') THEN 2 ELSE 0 END,
	       c.oid, ''::text, CASE WHEN c.relkind IN ('m','v') THEN 'view' ELSE 'table' END
	FROM pg_catalog.pg_class c
	JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
	WHERE c.relkind IN ('r','p','v','m','f')
	  AND (($1 = '' AND pg_catalog.pg_table_is_visible(c.oid)) OR n.nspname = $1)
	  AND ` + explorerRelationAccess

const completionRoutines = `
	SELECT CASE WHEN p.prokind='p' THEN 'procedure' ELSE 'function' END::text,
	       p.proname::text, n.nspname::text, CASE WHEN n.nspname = 'pg_catalog' THEN 2 ELSE 0 END,
	       p.oid, pg_catalog.pg_get_function_identity_arguments(p.oid),
	       CASE WHEN p.prokind = 'p' THEN 'procedure' ELSE 'function' END
	FROM pg_catalog.pg_proc p
	JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
	WHERE CASE WHEN $3::bool THEN p.prokind='p' ELSE p.prokind IN ('f','a','w') END
	  AND (($1 = '' AND pg_catalog.pg_function_is_visible(p.oid)) OR n.nspname = $1)
	  AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')
	  AND pg_catalog.has_function_privilege(p.oid, 'EXECUTE')`

const completionColumns = `
	SELECT 'column'::text, a.attname::text, pg_catalog.format_type(a.atttypid, a.atttypmod),
	       COALESCE(pg_catalog.col_description(c.oid, a.attnum), ''), c.oid, a.attnum, n.nspname::text
	FROM pg_catalog.pg_attribute a
	JOIN pg_catalog.pg_class c ON c.oid=a.attrelid
	JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
	WHERE a.attnum > 0 AND NOT a.attisdropped AND c.relkind IN ('r','p','v','m','f')
	  AND c.relname = $2 AND (($1 = '' AND pg_catalog.pg_table_is_visible(c.oid)) OR n.nspname = $1)
	  AND pg_catalog.has_schema_privilege(n.oid, 'USAGE')
	  AND pg_catalog.has_column_privilege(c.oid, a.attnum, 'SELECT')
	ORDER BY a.attnum
	LIMIT 2048`

// Complete reads only PostgreSQL catalogs. Names and prefixes always travel as
// parameter values, and visibility follows the same role and search_path as execution.
func (a *Adapter) Complete(ctx context.Context, target core.Target, secrets core.Secrets, req browse.CompletionRequest) ([]sqltext.CompletionItem, error) {
	var rowsSQL string
	var args []any
	switch req.List {
	case browse.CompletionColumns:
		if req.Table == "" {
			return nil, core.NewError(core.ErrInvalid, "postgres.completion", "缺少补全对象名称", nil)
		}
		rowsSQL, args = completionColumns, []any{req.Schema, req.Table}
	case browse.CompletionRelations, browse.CompletionFunctions, browse.CompletionProcedures:
		source := completionRelations + " UNION ALL " + completionSchemas
		args = []any{req.Schema, req.Prefix}
		if req.List != browse.CompletionRelations {
			source = completionRoutines
			if req.List == browse.CompletionProcedures {
				source += " UNION ALL " + completionSchemas
			}
			args = append(args, req.List == browse.CompletionProcedures)
		}
		rowsSQL = `
			WITH candidates(kind, name, detail, weight, oid, signature, object_kind) AS (` + source + `)
			SELECT kind, name, detail, oid, signature, object_kind FROM (
				SELECT DISTINCT kind, name, detail, weight, oid, signature, object_kind,
				       CASE WHEN pg_catalog.lower(name) = pg_catalog.lower($2) THEN 0
				            WHEN pg_catalog.strpos(pg_catalog.lower(name),pg_catalog.lower($2)) = 1 THEN 1 ELSE 2 END AS score
				FROM candidates
				WHERE $2 = '' OR pg_catalog.strpos(pg_catalog.lower(name),pg_catalog.lower($2)) > 0
			) ranked
			ORDER BY score, weight, name, kind, detail, oid LIMIT 80`
	default:
		return nil, core.NewError(core.ErrInvalid, "postgres.completion", "未知补全目录类型", nil)
	}
	target.ReadOnly = true
	var items []sqltext.CompletionItem
	err := a.withConn(ctx, target, secrets, target.Database, func(conn *pgx.Conn) error {
		rows, err := conn.Query(ctx, rowsSQL, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var kind string
			var item sqltext.CompletionItem
			if req.List == browse.CompletionColumns {
				var objectOID, ordinal uint32
				var schema string
				if err := rows.Scan(&kind, &item.Name, &item.Detail, &item.Comment, &objectOID, &ordinal, &schema); err != nil {
					return err
				}
				item.Kind = sqltext.CompletionColumn
				item.Table, item.Schema = req.Table, schema
				item.Database, item.ObjectOID = target.Database, objectOID
				entry := browse.ExplorerEntry{Kind: browse.ExplorerColumn, Database: target.Database, Schema: schema,
					Parent: req.Table, ParentOID: objectOID, Name: item.Name, OID: objectOID, Ordinal: ordinal}
				item.Key = entry.CatalogKey(target.AssetID)
				items = append(items, item)
				continue
			}
			var objectOID uint32
			var signature, objectKind string
			if err := rows.Scan(&kind, &item.Name, &item.Detail, &objectOID, &signature, &objectKind); err != nil {
				return err
			}
			item.Kind = sqltext.CompletionKind(kind)
			schema := item.Detail
			if item.Kind == sqltext.CompletionSchema {
				schema = item.Name
			}
			item.Schema, item.Database, item.ObjectOID = schema, target.Database, objectOID
			item.Signature = signature
			entry := browse.ExplorerEntry{Kind: browse.ExplorerKind(objectKind), Database: target.Database,
				Schema: schema, Name: item.Name, OID: objectOID, Signature: signature}
			item.Key = entry.CatalogKey(target.AssetID)
			items = append(items, item)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, classify(err, "postgres.completion", secrets)
	}
	return items, nil
}

var _ browse.CompletionCatalogReader = (*Adapter)(nil)
