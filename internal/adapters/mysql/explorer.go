package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqltext"
)

func (a *Adapter) Databases(ctx context.Context, t core.Target, s core.Secrets, page core.Paging) ([]core.DatabaseInfo, core.Paging, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, core.Paging{}, err
	}
	rows, err := db.QueryContext(ctx, "SHOW DATABASES")
	if err != nil {
		return nil, core.Paging{}, classify(err, "mysql.databases", s)
	}
	defer rows.Close()
	var all []core.DatabaseInfo
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, core.Paging{}, err
		}
		all = append(all, core.DatabaseInfo{Name: name})
	}
	// 系统库排到末尾，业务库前置。
	var normal, system []core.DatabaseInfo
	for _, d := range all {
		switch strings.ToLower(d.Name) {
		case "information_schema", "performance_schema", "mysql", "sys":
			system = append(system, d)
		default:
			normal = append(normal, d)
		}
	}
	all = append(normal, system...)
	return pageSlice(all, page), core.Paging{Limit: len(all), Total: int64(len(all))}, nil
}

func pageSlice[T any](items []T, page core.Paging) []T {
	offset := max(0, page.Offset)
	if offset >= len(items) {
		return nil
	}
	end := len(items)
	if page.Limit > 0 && offset+page.Limit < end {
		end = offset + page.Limit
	}
	return items[offset:end]
}

func (a *Adapter) Schemas(context.Context, core.Target, core.Secrets, string, core.Paging) ([]core.SchemaInfo, core.Paging, error) {
	return nil, core.Paging{}, nil
}

func (a *Adapter) Relations(ctx context.Context, t core.Target, s core.Secrets, database, schema string, page core.Paging) ([]core.RelationInfo, core.Paging, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, core.Paging{}, err
	}
	rows, err := db.QueryContext(ctx, `SELECT TABLE_SCHEMA, TABLE_NAME, TABLE_TYPE, COALESCE(TABLE_COMMENT,'')
FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? ORDER BY TABLE_NAME`, firstNonEmpty(database, schema, t.Database))
	if err != nil {
		return nil, core.Paging{}, classify(err, "mysql.relations", s)
	}
	defer rows.Close()
	var out []core.RelationInfo
	for rows.Next() {
		var dbName, name, typ, comment string
		if err := rows.Scan(&dbName, &name, &typ, &comment); err != nil {
			return nil, core.Paging{}, err
		}
		kind := core.RelationTable
		if strings.EqualFold(typ, "VIEW") {
			kind = core.RelationView
		}
		out = append(out, core.RelationInfo{Schema: dbName, Name: name, Kind: kind, Comment: comment})
	}
	return pageSlice(out, page), core.Paging{Limit: len(out), Total: int64(len(out))}, nil
}

func (a *Adapter) Columns(ctx context.Context, t core.Target, s core.Secrets, database, schema, relation string, page core.Paging) ([]core.ColumnInfo, core.Paging, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, core.Paging{}, err
	}
	rows, err := db.QueryContext(ctx, `SELECT TABLE_SCHEMA, TABLE_NAME, COLUMN_NAME, COLUMN_TYPE,
COLUMN_DEFAULT, IS_NULLABLE, COLUMN_COMMENT, ORDINAL_POSITION
FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? ORDER BY ORDINAL_POSITION`,
		firstNonEmpty(database, schema, t.Database), relation)
	if err != nil {
		return nil, core.Paging{}, classify(err, "mysql.columns", s)
	}
	defer rows.Close()
	var out []core.ColumnInfo
	for rows.Next() {
		var c core.ColumnInfo
		var def sql.NullString
		var nullable string
		if err := rows.Scan(&c.Schema, &c.Table, &c.Name, &c.TypeName, &def, &nullable, &c.Comment, &c.Position); err != nil {
			return nil, core.Paging{}, err
		}
		c.Nullable = strings.EqualFold(nullable, "YES")
		if def.Valid {
			c.Default = def.String
		}
		out = append(out, c)
	}
	return pageSlice(out, page), core.Paging{Limit: len(out), Total: int64(len(out))}, nil
}

func (a *Adapter) Explore(ctx context.Context, t core.Target, s core.Secrets, req browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, core.Paging{}, err
	}
	database := firstNonEmpty(req.Parent.Database, t.Database)
	switch req.Kind {
	case browse.ExplorerDatabase:
		dbs, pg, err := a.Databases(ctx, t, s, page)
		if err != nil {
			return nil, core.Paging{}, err
		}
		out := make([]browse.ExplorerEntry, 0, len(dbs))
		for _, d := range dbs {
			out = append(out, browse.ExplorerEntry{Kind: browse.ExplorerDatabase, Name: d.Name, Database: d.Name})
		}
		return out, pg, nil
	case browse.ExplorerTable, browse.ExplorerView:
		typ := "BASE TABLE"
		if req.Kind == browse.ExplorerView {
			typ = "VIEW"
		}
		rows, err := db.QueryContext(ctx, `SELECT TABLE_SCHEMA, TABLE_NAME, TABLE_TYPE, COALESCE(TABLE_ROWS,0), COALESCE(TABLE_COMMENT,'')
FROM information_schema.TABLES WHERE TABLE_SCHEMA = ? AND TABLE_TYPE = ? AND TABLE_NAME LIKE ? ORDER BY TABLE_NAME LIMIT ? OFFSET ?`,
			database, typ, likePrefix(req.Search), pageSize(page), max(0, page.Offset))
		if err != nil {
			return nil, core.Paging{}, classify(err, "mysql.explore", s)
		}
		defer rows.Close()
		var out []browse.ExplorerEntry
		for rows.Next() {
			var e browse.ExplorerEntry
			var rowsCount int64
			if err := rows.Scan(&e.Database, &e.Name, &e.Detail, &rowsCount, &e.Comment); err != nil {
				return nil, core.Paging{}, err
			}
			e.Schema = e.Database
			e.Kind = browse.ExplorerTable
			e.RelationKind = browse.ObjectTable
			if strings.EqualFold(e.Detail, "VIEW") {
				e.Kind, e.RelationKind = browse.ExplorerView, browse.ObjectView
			}
			e.Signature = fmt.Sprintf("%d 行", rowsCount)
			out = append(out, e)
		}
		return out, core.Paging{Limit: pageSize(page), Offset: page.Offset}, nil
	case browse.ExplorerProcedure, browse.ExplorerFunction:
		kind := "PROCEDURE"
		if req.Kind == browse.ExplorerFunction {
			kind = "FUNCTION"
		}
		rows, err := db.QueryContext(ctx, `SELECT ROUTINE_SCHEMA, ROUTINE_NAME, ROUTINE_TYPE
FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA = ? AND ROUTINE_TYPE = ? AND ROUTINE_NAME LIKE ? ORDER BY ROUTINE_NAME`,
			database, kind, likePrefix(req.Search))
		if err != nil {
			return nil, core.Paging{}, classify(err, "mysql.explore.routines", s)
		}
		defer rows.Close()
		var out []browse.ExplorerEntry
		for rows.Next() {
			var e browse.ExplorerEntry
			if err := rows.Scan(&e.Database, &e.Name, &e.Detail); err != nil {
				return nil, core.Paging{}, err
			}
			e.Schema = e.Database
			e.Kind = browse.ExplorerProcedure
			if req.Kind == browse.ExplorerFunction {
				e.Kind = browse.ExplorerFunction
			}
			out = append(out, e)
		}
		return out, core.Paging{Limit: len(out), Total: int64(len(out))}, nil
	case browse.ExplorerTrigger:
		rows, err := db.QueryContext(ctx, `SELECT TRIGGER_SCHEMA,TRIGGER_NAME,EVENT_OBJECT_SCHEMA,EVENT_OBJECT_TABLE
			FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA=? AND TRIGGER_NAME LIKE ? AND
			(?='' OR EVENT_OBJECT_TABLE=?) ORDER BY TRIGGER_NAME`, database, likePrefix(req.Search), req.Parent.NameIfRelation(), req.Parent.NameIfRelation())
		if err != nil {
			return nil, core.Paging{}, classify(err, "mysql.explore.triggers", s)
		}
		defer rows.Close()
		var all []browse.ExplorerEntry
		for rows.Next() {
			e := browse.ExplorerEntry{Kind: browse.ExplorerTrigger, Database: database, TriggerStatus: "始终启用"}
			if err := rows.Scan(&e.Schema, &e.Name, &e.ParentSchema, &e.Parent); err != nil {
				return nil, core.Paging{}, err
			}
			all = append(all, e)
		}
		return pageSlice(all, page), core.Paging{Limit: pageSize(page), Offset: page.Offset, Total: int64(len(all))}, rows.Err()
	case browse.ExplorerColumn, browse.ExplorerIndex, browse.ExplorerConstraint:
		return a.exploreColumns(ctx, db, req, database, s)
	case browse.ExplorerDefinition:
		return a.exploreDefinition(ctx, db, req, s)
	case browse.ExplorerSearch:
		return a.search(ctx, db, req, database, s)
	}
	return nil, core.Paging{}, nil
}

func (a *Adapter) exploreColumns(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, database string, s core.Secrets) ([]browse.ExplorerEntry, core.Paging, error) {
	if req.Kind == browse.ExplorerIndex {
		rows, err := db.QueryContext(ctx, `SELECT INDEX_NAME, GROUP_CONCAT(COLUMN_NAME ORDER BY SEQ_IN_INDEX), NON_UNIQUE
FROM information_schema.STATISTICS WHERE TABLE_SCHEMA=? AND TABLE_NAME=? GROUP BY INDEX_NAME, NON_UNIQUE ORDER BY INDEX_NAME`,
			database, req.Parent.Name)
		if err != nil {
			return nil, core.Paging{}, classify(err, "mysql.indexes", s)
		}
		defer rows.Close()
		var out []browse.ExplorerEntry
		for rows.Next() {
			var e browse.ExplorerEntry
			var unique int
			if err := rows.Scan(&e.Name, &e.Detail, &unique); err != nil {
				return nil, core.Paging{}, err
			}
			if unique == 0 {
				e.Comment = "唯一"
			}
			e.Kind, e.Database, e.Schema, e.Parent = browse.ExplorerIndex, database, database, req.Parent.Name
			out = append(out, e)
		}
		return out, core.Paging{Limit: len(out), Total: int64(len(out))}, nil
	}
	if req.Kind == browse.ExplorerConstraint {
		rows, err := db.QueryContext(ctx, `SELECT CONSTRAINT_NAME, CONSTRAINT_TYPE
FROM information_schema.TABLE_CONSTRAINTS WHERE TABLE_SCHEMA=? AND TABLE_NAME=? ORDER BY CONSTRAINT_NAME`,
			database, req.Parent.Name)
		if err != nil {
			return nil, core.Paging{}, classify(err, "mysql.constraints", s)
		}
		defer rows.Close()
		var out []browse.ExplorerEntry
		for rows.Next() {
			var e browse.ExplorerEntry
			if err := rows.Scan(&e.Name, &e.Detail); err != nil {
				return nil, core.Paging{}, err
			}
			e.Kind, e.Database, e.Schema, e.Parent = browse.ExplorerConstraint, database, database, req.Parent.Name
			out = append(out, e)
		}
		return out, core.Paging{Limit: len(out), Total: int64(len(out))}, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT COLUMN_NAME, COLUMN_TYPE, IS_NULLABLE, COALESCE(COLUMN_COMMENT,''), ORDINAL_POSITION
FROM information_schema.COLUMNS WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? ORDER BY ORDINAL_POSITION`,
		database, req.Parent.Name)
	if err != nil {
		return nil, core.Paging{}, classify(err, "mysql.columns", s)
	}
	defer rows.Close()
	var out []browse.ExplorerEntry
	for rows.Next() {
		var e browse.ExplorerEntry
		var nullable string
		var pos int
		if err := rows.Scan(&e.Name, &e.Detail, &nullable, &e.Comment, &pos); err != nil {
			return nil, core.Paging{}, err
		}
		e.Kind, e.Database, e.Schema, e.Parent, e.Ordinal = browse.ExplorerColumn, database, database, req.Parent.Name, uint32(pos)
		out = append(out, e)
	}
	return out, core.Paging{Limit: len(out), Total: int64(len(out))}, nil
}

func (a *Adapter) exploreDefinition(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, s core.Secrets) ([]browse.ExplorerEntry, core.Paging, error) {
	e := req.Parent
	database := firstNonEmpty(e.Database, e.Schema)
	if database == "" {
		return nil, core.Paging{}, core.NewError(core.ErrInvalid, "mysql.definition", "缺少数据库上下文", nil)
	}
	kind := "TABLE"
	switch e.Kind {
	case browse.ExplorerView:
		kind = "VIEW"
	case browse.ExplorerProcedure:
		kind = "PROCEDURE"
	case browse.ExplorerFunction:
		kind = "FUNCTION"
	case browse.ExplorerTrigger:
		kind = "TRIGGER"
	}
	var ddl string
	q := fmt.Sprintf("SHOW CREATE %s `%s`.`%s`", kind, strings.ReplaceAll(database, "`", "``"), strings.ReplaceAll(e.Name, "`", "``"))
	rows, err := db.QueryContext(ctx, q)
	if err != nil {
		return nil, core.Paging{}, classify(err, "mysql.definition", s)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, core.Paging{}, err
	}
	if !rows.Next() {
		return nil, core.Paging{}, core.NewError(core.ErrNotFound, "mysql.definition", "对象定义不存在", nil)
	}
	vals := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return nil, core.Paging{}, classify(err, "mysql.definition", s)
	}
	for i, col := range cols {
		if !strings.EqualFold(col, "Create "+kind) && !(kind == "TRIGGER" && strings.EqualFold(col, "SQL Original Statement")) {
			continue
		}
		switch value := vals[i].(type) {
		case string:
			ddl = value
		case []byte:
			ddl = string(value)
		}
		break
	}
	if ddl == "" {
		return nil, core.Paging{}, core.NewError(core.ErrPermission, "mysql.definition", "无法读取对象定义："+e.Name, nil)
	}
	e.Detail = ddl
	return []browse.ExplorerEntry{e}, core.Paging{Limit: 1, Total: 1}, nil
}

func (a *Adapter) search(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, database string, s core.Secrets) ([]browse.ExplorerEntry, core.Paging, error) {
	rows, err := db.QueryContext(ctx, `SELECT TABLE_SCHEMA, TABLE_NAME, TABLE_TYPE FROM information_schema.TABLES
WHERE TABLE_SCHEMA = ? AND TABLE_NAME LIKE ? ORDER BY TABLE_NAME LIMIT 200`, database, likePrefix(req.Search))
	if err != nil {
		return nil, core.Paging{}, classify(err, "mysql.search", s)
	}
	defer rows.Close()
	var out []browse.ExplorerEntry
	for rows.Next() {
		var e browse.ExplorerEntry
		var typ string
		if err := rows.Scan(&e.Database, &e.Name, &typ); err != nil {
			return nil, core.Paging{}, err
		}
		e.Schema, e.Kind, e.RelationKind = e.Database, browse.ExplorerTable, browse.ObjectTable
		if strings.EqualFold(typ, "VIEW") {
			e.Kind, e.RelationKind = browse.ExplorerView, browse.ObjectView
		}
		out = append(out, e)
	}
	return out, core.Paging{Limit: 200, Total: int64(len(out))}, nil
}

func (a *Adapter) Complete(ctx context.Context, t core.Target, s core.Secrets, req browse.CompletionRequest) ([]sqltext.CompletionItem, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, err
	}
	database := firstNonEmpty(req.Schema, t.Database)
	switch req.List {
	case browse.CompletionRelations, browse.CompletionFunctions, browse.CompletionProcedures:
		typ := "BASE TABLE"
		kind := sqltext.CompletionTable
		if req.List == browse.CompletionFunctions {
			typ, kind = "FUNCTION", sqltext.CompletionFunction
		} else if req.List == browse.CompletionProcedures {
			typ, kind = "PROCEDURE", sqltext.CompletionProcedure
		}
		var rows *sql.Rows
		if req.List == browse.CompletionRelations {
			rows, err = db.QueryContext(ctx, `SELECT TABLE_NAME FROM information_schema.TABLES
WHERE TABLE_SCHEMA = ? AND TABLE_TYPE IN ('BASE TABLE','VIEW') AND TABLE_NAME LIKE ? ORDER BY TABLE_NAME LIMIT 200`,
				database, likePrefix(req.Prefix))
		} else {
			rows, err = db.QueryContext(ctx, `SELECT ROUTINE_NAME FROM information_schema.ROUTINES
WHERE ROUTINE_SCHEMA = ? AND ROUTINE_TYPE = ? AND ROUTINE_NAME LIKE ? ORDER BY ROUTINE_NAME LIMIT 200`,
				database, typ, likePrefix(req.Prefix))
		}
		if err != nil {
			return nil, classify(err, "mysql.completion", s)
		}
		defer rows.Close()
		var out []sqltext.CompletionItem
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				return nil, err
			}
			out = append(out, sqltext.CompletionItem{Name: name, Kind: kind, Detail: "MySQL"})
		}
		return out, nil
	case browse.CompletionColumns:
		rows, err := db.QueryContext(ctx, `SELECT COLUMN_NAME, COLUMN_TYPE FROM information_schema.COLUMNS
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? AND COLUMN_NAME LIKE ? ORDER BY ORDINAL_POSITION LIMIT 500`,
			database, req.Table, likePrefix(req.Prefix))
		if err != nil {
			return nil, classify(err, "mysql.completion.columns", s)
		}
		defer rows.Close()
		var out []sqltext.CompletionItem
		for rows.Next() {
			var name, typ string
			if err := rows.Scan(&name, &typ); err != nil {
				return nil, err
			}
			out = append(out, sqltext.CompletionItem{Name: name, Kind: sqltext.CompletionColumn, Detail: typ})
		}
		return out, nil
	}
	return nil, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func pageSize(page core.Paging) int {
	if page.Limit <= 0 {
		return 100
	}
	return page.Limit
}

func likePrefix(prefix string) string {
	p := strings.ReplaceAll(strings.ReplaceAll(prefix, "\\", "\\\\"), "%", "\\%")
	p = strings.ReplaceAll(p, "_", "\\_")
	return p + "%"
}
