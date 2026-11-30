package mssql

import (
	"context"
	"database/sql"
	"fmt"

	"opstool/internal/core"
	"opstool/internal/core/datatransfer"
	"opstool/internal/core/sqlident"
)

type importQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (a *Adapter) InspectImportTable(ctx context.Context, target core.Target, secrets core.Secrets, schema, table string) (datatransfer.TableDescription, error) {
	db, err := a.open(ctx, target, secrets)
	if err != nil {
		return datatransfer.TableDescription{}, err
	}
	defer db.Close()
	description, err := inspectImportTable(ctx, db, target, schema, table)
	if err != nil {
		return datatransfer.TableDescription{}, classify(err, "mssql.import.inspect", secrets)
	}
	return description, nil
}

func inspectImportTable(ctx context.Context, querier importQuerier, target core.Target, schema, table string) (datatransfer.TableDescription, error) {
	qualified := sqlident.QuoteQualified(string(target.Driver), schema, table)
	var objectID sql.NullInt64
	if err := querier.QueryRowContext(ctx, "SELECT OBJECT_ID(@qualified)", sql.Named("qualified", qualified)).Scan(&objectID); err != nil {
		return datatransfer.TableDescription{}, fmt.Errorf("mssql.import.inspect: %w", err)
	}
	if !objectID.Valid {
		return datatransfer.TableDescription{Exists: false}, nil
	}
	var kind string
	if err := querier.QueryRowContext(ctx, "SELECT type_desc FROM sys.objects WHERE object_id = @id", sql.Named("id", objectID.Int64)).Scan(&kind); err != nil {
		return datatransfer.TableDescription{}, fmt.Errorf("mssql.import.inspect: %w", err)
	}
	rows, err := querier.QueryContext(ctx, `SELECT c.name, TYPE_NAME(t.user_type_id), c.column_id,
       c.is_nullable, c.is_identity, c.is_computed,
       CASE WHEN c.default_object_id <> 0 THEN 1 ELSE 0 END,
       HAS_PERMS_BY_NAME(@qualified, 'OBJECT', 'INSERT'),
       HAS_PERMS_BY_NAME(@qualified, 'OBJECT', 'INSERT', c.name, 'COLUMN')
FROM sys.columns c
JOIN sys.types t ON t.user_type_id = c.user_type_id
WHERE c.object_id = @id
ORDER BY c.column_id`, sql.Named("qualified", qualified), sql.Named("id", objectID.Int64))
	if err != nil {
		return datatransfer.TableDescription{}, fmt.Errorf("mssql.import.inspect: %w", err)
	}
	defer rows.Close()
	description := datatransfer.TableDescription{Exists: true, Kind: "other"}
	if kind == "USER_TABLE" {
		description.Kind = "table"
	}
	for rows.Next() {
		var column datatransfer.TableColumn
		var defaultValue int
		if err := rows.Scan(&column.Name, &column.TypeName, &column.Ordinal, &column.Nullable, &column.Identity, &column.Generated, &defaultValue, &column.CanInsert); err != nil {
			return datatransfer.TableDescription{}, fmt.Errorf("mssql.import.inspect: %w", err)
		}
		column.HasDefault = defaultValue != 0
		description.Columns = append(description.Columns, column)
	}
	if err := rows.Err(); err != nil {
		return datatransfer.TableDescription{}, fmt.Errorf("mssql.import.inspect: %w", err)
	}
	return description, nil
}

var _ datatransfer.TargetInspector = (*Adapter)(nil)
