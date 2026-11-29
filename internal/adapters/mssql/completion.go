package mssql

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqltext"
)

const (
	mssqlCompletionTimeout = 5 * time.Second
	mssqlCompletionLimit   = 512
)

const completionSchemaFilter = ` AND s.name = COALESCE(NULLIF(@schema, N''), COALESCE(SCHEMA_NAME(SCHEMA_ID()), N'dbo'))`
const completionPrefixFilter = ` AND (@prefix = N'' OR o.name LIKE @pattern ESCAPE @escape)`

// Complete 实现 browse.CompletionCatalogReader；目录查询沿用 SQL Server 元数据可见性与排序规则。
func (a *Adapter) Complete(ctx context.Context, target core.Target, secrets core.Secrets, req browse.CompletionRequest) ([]sqltext.CompletionItem, error) {
	if target.Driver != core.DriverMSSQL {
		return nil, core.NewError(core.ErrInvalid, "mssql.completion", "补全目标不是 SQL Server", nil)
	}
	if req.List == browse.CompletionColumns && req.Table == "" {
		return nil, core.NewError(core.ErrInvalid, "mssql.completion", "缺少补全对象名称", nil)
	}
	database := target.Database
	if database == "" {
		database = "master"
	}
	if strings.IndexByte(database, 0) >= 0 || strings.IndexByte(req.Schema, 0) >= 0 || strings.IndexByte(req.Table, 0) >= 0 {
		return nil, core.NewError(core.ErrInvalid, "mssql.completion", "补全范围包含非法字符", nil)
	}
	query, args, err := completionQueryWithComments(database, req, true)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, mssqlCompletionTimeout)
	defer cancel()
	db, err := a.open(ctx, target, secrets)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil && req.List == browse.CompletionColumns {
		// 权限/版本问题导致扩展属性不可读：记录脱敏日志并降级为不带注释的基础查询。
		classified := classify(err, "mssql.completion", secrets)
		log.Printf("mssql completion: MS_Description query failed (%s), falling back to base column query", classified.Message)
		baseQuery, baseArgs, qerr := completionQueryWithComments(database, req, false)
		if qerr == nil {
			rows, err = db.QueryContext(ctx, baseQuery, baseArgs...)
		}
	}
	if err != nil {
		return nil, classify(err, "mssql.completion", secrets)
	}
	defer rows.Close()
	var items []sqltext.CompletionItem
	for rows.Next() {
		item, err := scanCompletionItem(rows, target, database, req.List)
		if err != nil {
			return nil, classify(err, "mssql.completion", secrets)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, classify(err, "mssql.completion", secrets)
	}
	return items, nil
}

func completionQuery(database string, req browse.CompletionRequest) (string, []any, error) {
	return completionQueryWithComments(database, req, true)
}

func completionQueryWithComments(database string, req browse.CompletionRequest, withComments bool) (string, []any, error) {
	ident := quoteIdent(database)
	objectName := "QUOTENAME(s.name) + N'.' + QUOTENAME(o.name)"
	grantee := "(cp.GRANTEE = USER_NAME() OR cp.GRANTEE = 'public' OR IS_ROLEMEMBER(cp.GRANTEE) = 1)"
	relationAccess := `(HAS_PERMS_BY_NAME(` + objectName + `, 'OBJECT', 'SELECT') = 1 OR EXISTS (
		SELECT 1 FROM ` + ident + `.INFORMATION_SCHEMA.COLUMN_PRIVILEGES cp
		WHERE cp.TABLE_SCHEMA = s.name AND cp.TABLE_NAME = o.name AND ` + grantee + `))`
	columnAccess := `(HAS_PERMS_BY_NAME(` + objectName + `, 'OBJECT', 'SELECT') = 1 OR EXISTS (
		SELECT 1 FROM ` + ident + `.INFORMATION_SCHEMA.COLUMN_PRIVILEGES cp
		WHERE cp.TABLE_SCHEMA = s.name AND cp.TABLE_NAME = o.name AND cp.COLUMN_NAME = c.name AND ` + grantee + `))`
	args := []any{
		sql.Named("schema", req.Schema),
		sql.Named("prefix", req.Prefix),
		sql.Named("pattern", likePattern(req.Prefix)),
		sql.Named("escape", likeEscape),
		sql.Named("table", req.Table),
		sql.Named("limit", mssqlCompletionLimit),
	}
	switch req.List {
	case browse.CompletionRelations:
		return `SELECT TOP (@limit) s.name, o.name, o.object_id, o.type
FROM ` + ident + `.sys.objects o
JOIN ` + ident + `.sys.schemas s ON s.schema_id = o.schema_id
WHERE o.is_ms_shipped = 0 AND o.type IN ('U', 'V')
  AND ` + relationAccess + completionSchemaFilter + completionPrefixFilter + `
ORDER BY s.name, o.name, o.object_id`, args, nil
	case browse.CompletionFunctions:
		return `SELECT TOP (@limit) s.name, o.name, o.object_id, o.type
FROM ` + ident + `.sys.objects o
JOIN ` + ident + `.sys.schemas s ON s.schema_id = o.schema_id
WHERE o.is_ms_shipped = 0 AND o.type IN ('FN', 'IF', 'TF', 'FS', 'FT', 'AF')
  AND HAS_PERMS_BY_NAME(QUOTENAME(s.name) + N'.' + QUOTENAME(o.name), 'OBJECT', 'EXECUTE') = 1` + completionSchemaFilter + completionPrefixFilter + `
ORDER BY s.name, o.name, o.object_id`, args, nil
	case browse.CompletionProcedures:
		return `SELECT TOP (@limit) s.name, o.name, o.object_id, o.type
FROM ` + ident + `.sys.objects o
JOIN ` + ident + `.sys.schemas s ON s.schema_id = o.schema_id
WHERE o.is_ms_shipped = 0 AND o.type IN ('P', 'PC')
  AND HAS_PERMS_BY_NAME(QUOTENAME(s.name) + N'.' + QUOTENAME(o.name), 'OBJECT', 'EXECUTE') = 1` + completionSchemaFilter + completionPrefixFilter + `
ORDER BY s.name, o.name, o.object_id`, args, nil
	case browse.CompletionColumns:
		commentExpr := `ISNULL(CONVERT(nvarchar(4000), ep.value), N'')`
		join := `LEFT JOIN ` + ident + `.sys.extended_properties ep ON ep.class = 1 AND ep.name = N'MS_Description' AND ep.major_id = c.object_id AND ep.minor_id = c.column_id`
		if !withComments {
			commentExpr = `CAST(N'' AS nvarchar(4000))`
			join = ``
		}
		return `SELECT TOP (@limit) s.name, o.name, o.object_id, c.name, c.column_id, ty.name, c.is_nullable, ` + commentExpr + `
FROM ` + ident + `.sys.columns c
` + join + `
JOIN ` + ident + `.sys.objects o ON o.object_id = c.object_id
JOIN ` + ident + `.sys.schemas s ON s.schema_id = o.schema_id
JOIN ` + ident + `.sys.types ty ON ty.user_type_id = c.user_type_id
WHERE o.is_ms_shipped = 0 AND o.type IN ('U', 'V') AND o.name = @table AND c.name LIKE @pattern ESCAPE @escape
  AND ` + columnAccess + completionSchemaFilter + `
ORDER BY s.name, o.name, c.column_id`, args, nil
	default:
		return "", nil, core.NewError(core.ErrInvalid, "mssql.completion", "未知补全目录类型", nil)
	}
}

func scanCompletionItem(rows *sql.Rows, target core.Target, database string, list browse.CompletionList) (sqltext.CompletionItem, error) {
	var schema, name, code string
	var objectID int64
	item := sqltext.CompletionItem{}
	if list == browse.CompletionColumns {
		var columnID int64
		var typeName string
		var nullable bool
		var comment sql.NullString
		if err := rows.Scan(&schema, &name, &objectID, &item.Name, &columnID, &typeName, &nullable, &comment); err != nil {
			return item, err
		}
		item.Comment = comment.String
		item.Table, item.Schema = name, schema
		item.Database, item.ObjectOID = database, uint32(objectID)
		entry := browse.ExplorerEntry{Kind: browse.ExplorerColumn, Database: database, Schema: schema,
			Parent: name, ParentOID: uint32(objectID), Name: item.Name, OID: uint32(columnID)}
		item.Kind, item.Key = sqltext.CompletionColumn, entry.CatalogKey(target.AssetID)
		item.Detail = typeName
		if nullable {
			item.Detail += " NULL"
		} else {
			item.Detail += " NOT NULL"
		}
		return item, nil
	}
	if err := rows.Scan(&schema, &name, &objectID, &code); err != nil {
		return item, err
	}
	code = strings.TrimSpace(code)
	item.Name, item.Detail, item.Schema = name, schema, schema
	item.Database, item.ObjectOID = database, uint32(objectID)
	entry := browse.ExplorerEntry{Database: database, Schema: schema, Name: name, OID: uint32(objectID)}
	switch list {
	case browse.CompletionRelations:
		entry.Kind, item.Kind = browse.ExplorerTable, sqltext.CompletionTable
		if code == "V" {
			entry.Kind = browse.ExplorerView
		}
		item.Detail += " · 表 / 视图"
	case browse.CompletionFunctions:
		entry.Kind, item.Kind = browse.ExplorerFunction, sqltext.CompletionFunction
		item.Detail += " · " + functionTypeLabel(code)
	case browse.CompletionProcedures:
		entry.Kind, item.Kind = browse.ExplorerProcedure, sqltext.CompletionProcedure
		item.Detail += " · 存储过程"
	default:
		return item, fmt.Errorf("unsupported completion list %q", list)
	}
	item.Key = entry.CatalogKey(target.AssetID)
	return item, nil
}

var _ browse.CompletionCatalogReader = (*Adapter)(nil)

// stripColumnComments 去掉扩展属性 JOIN 并保留同列数的空注释列（降级查询）。
func stripColumnComments(query string) string {
	joinStart := strings.Index(query, "LEFT JOIN ")
	if joinStart >= 0 {
		if joinEnd := strings.Index(query[joinStart:], "WHERE "); joinEnd > 0 {
			query = query[:joinStart] + query[joinStart+joinEnd:]
		}
	}
	query = strings.Replace(query, "ISNULL(CONVERT(nvarchar(4000), ep.value), N'')", "CAST(N'' AS nvarchar(4000))", 1)
	return query
}
