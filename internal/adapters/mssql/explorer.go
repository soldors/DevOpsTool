package mssql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func (a *Adapter) search(ctx context.Context, db *sql.DB, target core.Target, secrets core.Secrets, req browse.ExplorerRequest, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	page := core.Paging{Limit: limit, Offset: offset}
	if strings.TrimSpace(req.Search) == "" {
		return nil, page, nil
	}
	if req.Parent.Database != "" {
		return searchDatabase(ctx, db, req, req.Parent.Database, limit, offset)
	}

	var entries []browse.ExplorerEntry
	skip := offset
	const dbBatch = 128
	for dbOffset := 0; ; {
		databases, dbPage, err := a.databases(ctx, db, dbBatch, dbOffset)
		if err != nil {
			return nil, core.Paging{}, err
		}
		for _, database := range databases {
			remaining := limit - len(entries)
			results, part, err := func() ([]browse.ExplorerEntry, core.Paging, error) {
				searchDB := db
				// Column grants and role membership must be evaluated in the searched database.
				if database.Name != target.Database {
					databaseTarget := target
					databaseTarget.Database = database.Name
					opened, err := a.open(ctx, databaseTarget, secrets)
					if err != nil {
						return nil, core.Paging{}, err
					}
					defer opened.Close()
					searchDB = opened
				}
				results, part, err := searchDatabase(ctx, searchDB, req, database.Name, max(1, remaining), 0)
				if err != nil || int64(skip) >= part.Total || remaining == 0 || skip == 0 {
					return results, part, err
				}
				return searchDatabase(ctx, searchDB, req, database.Name, remaining, skip)
			}()
			if err != nil {
				return nil, core.Paging{}, err
			}
			page.Total += part.Total
			if int64(skip) >= part.Total {
				skip -= int(part.Total)
				continue
			}
			if remaining == 0 {
				continue
			}
			skip = 0
			entries = append(entries, results...)
		}
		dbOffset += len(databases)
		if len(databases) == 0 || int64(dbOffset) >= dbPage.Total {
			return entries, page, nil
		}
	}
}

func searchDatabase(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, database string, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	ident := quoteIdent(database)
	query := `SELECT s.name, o.name, o.object_id, o.type, COALESCE(p.name, N''), COALESCE(p.object_id, 0), COUNT_BIG(*) OVER()
FROM ` + ident + `.sys.objects o
JOIN ` + ident + `.sys.schemas s ON s.schema_id = o.schema_id
LEFT JOIN ` + ident + `.sys.objects p ON p.object_id = o.parent_object_id
LEFT JOIN ` + ident + `.sys.schemas ps ON ps.schema_id = p.schema_id
WHERE o.is_ms_shipped = 0 AND o.type IN ('U','V','P','PC','FN','IF','TF','FS','FT','AF','TR','TA','SO','SN')
AND o.name LIKE @pattern ESCAPE @escape
AND ((o.type IN ('U','V') AND ` + catalogRelationAccess(database, ident, "s", "o") + `)
  OR (o.type IN ('P','PC') AND ` + catalogObjectAccess(database, "s", "o", "EXECUTE") + `)
  OR (o.type IN ('FN','IF','TF','FS','FT','AF') AND ` + catalogFunctionAccess(database, "s", "o") + `)
  OR (o.type = 'SO' AND (` + catalogObjectAccess(database, "s", "o", "VIEW DEFINITION") + ` OR ` + catalogObjectAccess(database, "s", "o", "SELECT") + `))
  OR (o.type = 'SN' AND ` + catalogObjectAccess(database, "s", "o", "VIEW DEFINITION") + `)
  OR (o.type IN ('TR','TA') AND ((p.object_id IS NOT NULL AND ` + catalogRelationAccess(database, ident, "ps", "p") + `)
    OR (p.object_id IS NULL AND ` + catalogObjectAccess(database, "s", "o", "VIEW DEFINITION") + `))))`
	args := append(likePatternArgs(req.Search), sql.Named("offset", offset), sql.Named("limit", limit))
	if req.Parent.Schema != "" {
		query += " AND s.name = @schema"
		args = append(args, sql.Named("schema", req.Parent.Schema))
	}
	pagedQuery := query + pagingSQL("s.name, o.name, o.object_id")
	rows, err := db.QueryContext(ctx, pagedQuery, args...)
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer rows.Close()
	var entries []browse.ExplorerEntry
	var total int64
	for rows.Next() {
		var entry browse.ExplorerEntry
		var id int32
		var parentOID int32
		var code string
		if err := rows.Scan(&entry.Schema, &entry.Name, &id, &code, &entry.Parent, &parentOID, &total); err != nil {
			return nil, core.Paging{}, err
		}
		entry.Database, entry.OID, entry.ParentOID = database, uint32(id), uint32(parentOID)
		switch strings.TrimSpace(code) {
		case "U":
			entry.Kind, entry.RelationKind = browse.ExplorerTable, browse.ObjectTable
		case "V":
			entry.Kind, entry.RelationKind = browse.ExplorerView, browse.ObjectView
		case "P", "PC":
			entry.Kind = browse.ExplorerProcedure
		case "TR", "TA":
			entry.Kind = browse.ExplorerTrigger
		case "SO":
			entry.Kind = browse.ExplorerSequence
		case "SN":
			entry.Kind = browse.ExplorerSynonym
		default:
			entry.Kind, entry.Detail = browse.ExplorerFunction, functionTypeLabel(code)
		}
		entries = append(entries, entry)
	}
	return catalogPageExact(ctx, db, pagedQuery, args, rows, entries, total, limit, offset)
}

func (a *Adapter) definition(ctx context.Context, db *sql.DB, entry browse.ExplorerEntry) ([]browse.ExplorerEntry, core.Paging, error) {
	ident := quoteIdent(entry.Database)
	qualified := qualifiedObject(entry)
	var definition sql.NullString
	var err error
	switch entry.Kind {
	case browse.ExplorerTable:
		const columnLimit = 1024
		cols, page, err := a.columns(ctx, db, browse.ExplorerRequest{Parent: entry}, columnLimit, 0)
		if err != nil {
			return nil, core.Paging{}, err
		}
		if len(cols) == 0 {
			return nil, core.Paging{}, core.NewError(core.ErrPermission, "mssql.definition", "无法读取表的列结构，请检查对象是否存在及目录权限", nil)
		}
		if page.Total > int64(len(cols)) {
			return nil, core.Paging{}, core.NewError(core.ErrTruncated, "mssql.definition", "列数超过结构预览上限，请在对象树中分页查看", nil)
		}
		lines := make([]string, 0, len(cols))
		for _, col := range cols {
			lines = append(lines, "    "+quoteIdent(col.Name)+" "+col.Detail)
		}
		definition = sql.NullString{String: "-- 列结构预览，省略表级约束、索引和存储属性。\nCREATE TABLE " +
			qualified + " (\n" + strings.Join(lines, ",\n") + "\n);", Valid: true}
	case browse.ExplorerSynonym:
		err = db.QueryRowContext(ctx, "SELECT base_object_name FROM "+ident+".sys.synonyms WHERE object_id = OBJECT_ID(@object)",
			sql.Named("object", qualified)).Scan(&definition)
		if definition.Valid {
			definition.String = "CREATE SYNONYM " + qualified + " FOR " + definition.String + ";"
		}
	case browse.ExplorerSequence:
		query := `SELECT CONCAT(N'CREATE SEQUENCE ', @object, N' START WITH ', CONVERT(nvarchar(100), start_value),
       N' INCREMENT BY ', CONVERT(nvarchar(100), increment), N' MINVALUE ', CONVERT(nvarchar(100), minimum_value),
       N' MAXVALUE ', CONVERT(nvarchar(100), maximum_value), CASE WHEN is_cycling = 1 THEN N' CYCLE;' ELSE N' NO CYCLE;' END)
FROM ` + ident + `.sys.sequences WHERE object_id = OBJECT_ID(@object)`
		err = db.QueryRowContext(ctx, query, sql.Named("object", qualified)).Scan(&definition)
	default:
		err = db.QueryRowContext(ctx, "SELECT definition FROM "+ident+".sys.sql_modules WHERE object_id = OBJECT_ID(@object) AND (@oid = 0 OR object_id = @oid)",
			sql.Named("object", qualified), sql.Named("oid", int32(entry.OID))).Scan(&definition)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, core.Paging{}, err
	}
	if !definition.Valid || definition.String == "" {
		return nil, core.Paging{}, core.NewError(core.ErrPermission, "mssql.definition",
			fmt.Sprintf("无法读取“%s”的定义，请检查对象是否存在以及定义权限", entry.Name), nil)
	}
	entry.Detail = definition.String
	return []browse.ExplorerEntry{entry}, core.Paging{Limit: 1, Total: 1}, nil
}
