package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"opstool/internal/core"
	"opstool/internal/core/datatransfer"
	"opstool/internal/core/sqlident"
)

type importQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func (a *Adapter) InspectImportTable(ctx context.Context, target core.Target, secrets core.Secrets, schema, table string) (datatransfer.TableDescription, error) {
	conn, _, err := a.openConn(ctx, target, secrets, 0)
	if err != nil {
		return datatransfer.TableDescription{}, err
	}
	defer conn.Close(context.Background())
	description, err := inspectImportTable(ctx, conn, target, schema, table)
	if err != nil {
		return datatransfer.TableDescription{}, classify(err, "postgres.import.inspect", secrets)
	}
	return description, nil
}

func inspectImportTable(ctx context.Context, querier importQuerier, target core.Target, schema, table string) (datatransfer.TableDescription, error) {
	qualified := sqlident.QuoteQualified(string(target.Driver), schema, table)
	var exists bool
	if err := querier.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", qualified).Scan(&exists); err != nil {
		return datatransfer.TableDescription{}, err
	}
	if !exists {
		return datatransfer.TableDescription{Exists: false}, nil
	}
	var kind string
	if err := querier.QueryRow(ctx, "SELECT c.relkind::text FROM pg_catalog.pg_class c WHERE c.oid = to_regclass($1)", qualified).Scan(&kind); err != nil {
		return datatransfer.TableDescription{}, err
	}
	rows, err := querier.Query(ctx, `SELECT a.attname, pg_catalog.format_type(a.atttypid, a.atttypmod), a.attnum,
       NOT a.attnotnull, a.atthasdef, a.attidentity <> '', a.attgenerated <> '',
       pg_catalog.has_table_privilege(pg_catalog.format('%I.%I', n.nspname, c.relname), 'INSERT'),
       pg_catalog.has_column_privilege(pg_catalog.format('%I.%I', n.nspname, c.relname), a.attname, 'INSERT')
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid
WHERE c.oid = pg_catalog.to_regclass($1)
  AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY a.attnum`, qualified)
	if err != nil {
		return datatransfer.TableDescription{}, err
	}
	defer rows.Close()
	description := datatransfer.TableDescription{Exists: true, Kind: "other"}
	if kind == "r" || kind == "p" {
		description.Kind = "table"
	}
	for rows.Next() {
		var column datatransfer.TableColumn
		if err := rows.Scan(&column.Name, &column.TypeName, &column.Ordinal, &column.Nullable, &column.HasDefault, &column.Identity, &column.Generated, &column.CanInsert); err != nil {
			return datatransfer.TableDescription{}, err
		}
		description.Columns = append(description.Columns, column)
	}
	if err := rows.Err(); err != nil {
		return datatransfer.TableDescription{}, err
	}
	return description, nil
}

var _ datatransfer.TargetInspector = (*Adapter)(nil)
