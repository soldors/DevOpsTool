package oracle

import (
	"context"
	"database/sql"
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqltext"
)

func (a *Adapter) Databases(ctx context.Context, t core.Target, s core.Secrets, page core.Paging) ([]core.DatabaseInfo, core.Paging, error) {
	return []core.DatabaseInfo{{Name: t.Database}}, core.Paging{Limit: 1, Total: 1}, nil
}

func (a *Adapter) Schemas(ctx context.Context, t core.Target, s core.Secrets, database string, page core.Paging) ([]core.SchemaInfo, core.Paging, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT USERNAME FROM ALL_USERS
ORDER BY CASE WHEN USERNAME = USER THEN 0
              WHEN USERNAME IN ('SYS','SYSTEM','SYSAUX','OUTLN','DBSNMP','APPQOSSYS','CTXSYS','MDSYS','ORDSYS','XDB','WMSYS','OLAPSYS','ORDDATA','ANONYMOUS','XS$NULL') THEN 2
              ELSE 1 END, USERNAME`)
	if err != nil {
		return nil, core.Paging{}, classify(err, "oracle.schemas", s)
	}
	defer rows.Close()
	var out []core.SchemaInfo
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, core.Paging{}, err
		}
		out = append(out, core.SchemaInfo{Name: name, Owner: name})
	}
	return pageSlice(out, page), core.Paging{Limit: len(out), Total: int64(len(out))}, nil
}

func (a *Adapter) Relations(ctx context.Context, t core.Target, s core.Secrets, database, schema string, page core.Paging) ([]core.RelationInfo, core.Paging, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer db.Close()
	owner := firstNonEmpty(schema, t.Schema, t.ConnectUser, s["username"])
	rows, err := db.QueryContext(ctx, `SELECT OWNER, TABLE_NAME, 'TABLE', COALESCE(COMMENTS,' ') FROM ALL_TAB_COMMENTS
WHERE OWNER = :1 AND TABLE_TYPE = 'TABLE'
UNION ALL
SELECT OWNER, VIEW_NAME, 'VIEW', ' ' FROM ALL_VIEWS WHERE OWNER = :2
ORDER BY 2`, owner, owner)
	if err != nil {
		return nil, core.Paging{}, classify(err, "oracle.relations", s)
	}
	defer rows.Close()
	var out []core.RelationInfo
	for rows.Next() {
		var schemaName, name, typ, comment string
		if err := rows.Scan(&schemaName, &name, &typ, &comment); err != nil {
			return nil, core.Paging{}, err
		}
		kind := core.RelationTable
		if typ == "VIEW" {
			kind = core.RelationView
		}
		out = append(out, core.RelationInfo{Schema: schemaName, Name: name, Kind: kind, Comment: comment})
	}
	return pageSlice(out, page), core.Paging{Limit: len(out), Total: int64(len(out))}, nil
}

func (a *Adapter) Columns(ctx context.Context, t core.Target, s core.Secrets, database, schema, relation string, page core.Paging) ([]core.ColumnInfo, core.Paging, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer db.Close()
	owner := firstNonEmpty(schema, t.Schema, t.ConnectUser, s["username"])
	rows, err := db.QueryContext(ctx, `SELECT c.OWNER, c.TABLE_NAME, c.COLUMN_NAME, c.DATA_TYPE,
NVL(c.DATA_DEFAULT,' '), c.NULLABLE, NVL(cc.COMMENTS,' '), NVL(c.COLUMN_ID,0)
FROM ALL_TAB_COLUMNS c LEFT JOIN ALL_COL_COMMENTS cc
ON cc.OWNER=c.OWNER AND cc.TABLE_NAME=c.TABLE_NAME AND cc.COLUMN_NAME=c.COLUMN_NAME
WHERE c.OWNER=:1 AND c.TABLE_NAME=:2 ORDER BY NVL(c.COLUMN_ID,0)`, owner, relation)
	if err != nil {
		return nil, core.Paging{}, classify(err, "oracle.columns", s)
	}
	defer rows.Close()
	var out []core.ColumnInfo
	for rows.Next() {
		var c core.ColumnInfo
		var nullable string
		var pos int
		if err := rows.Scan(&c.Schema, &c.Table, &c.Name, &c.TypeName, &c.Default, &nullable, &c.Comment, &pos); err != nil {
			return nil, core.Paging{}, err
		}
		c.Nullable = strings.EqualFold(nullable, "Y")
		c.Position = pos
		out = append(out, c)
	}
	return pageSlice(out, page), core.Paging{Limit: len(out), Total: int64(len(out))}, nil
}

func (a *Adapter) Explore(ctx context.Context, t core.Target, s core.Secrets, req browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer db.Close()
	owner := firstNonEmpty(req.Parent.Schema, req.Parent.Name, t.Schema, t.ConnectUser, s["username"])
	switch req.Kind {
	case browse.ExplorerDatabase:
		schemas, pg, err := a.Schemas(ctx, t, s, t.Database, page)
		if err != nil {
			return nil, core.Paging{}, err
		}
		out := make([]browse.ExplorerEntry, 0, len(schemas))
		for _, sc := range schemas {
			out = append(out, browse.ExplorerEntry{Kind: browse.ExplorerSchema, Name: sc.Name, Schema: sc.Name, Database: t.Database})
		}
		return out, pg, nil
	case browse.ExplorerTable, browse.ExplorerView:
		typ := "TABLE"
		if req.Kind == browse.ExplorerView {
			typ = "VIEW"
		}
		rows, err := db.QueryContext(ctx, `SELECT OWNER, TABLE_NAME, COALESCE(COMMENTS,' ') FROM ALL_TAB_COMMENTS
WHERE OWNER=:1 AND TABLE_TYPE=:2 AND TABLE_NAME LIKE :3 ORDER BY TABLE_NAME`, owner, typ, likePrefix(req.Search))
		if err != nil {
			return nil, core.Paging{}, classify(err, "oracle.explore", s)
		}
		defer rows.Close()
		var out []browse.ExplorerEntry
		for rows.Next() {
			var e browse.ExplorerEntry
			if err := rows.Scan(&e.Schema, &e.Name, &e.Comment); err != nil {
				return nil, core.Paging{}, err
			}
			e.Database = t.Database
			e.Kind, e.RelationKind = browse.ExplorerTable, browse.ObjectTable
			if typ == "VIEW" {
				e.Kind, e.RelationKind = browse.ExplorerView, browse.ObjectView
			}
			out = append(out, e)
		}
		return out, core.Paging{Limit: len(out), Total: int64(len(out))}, nil
	case browse.ExplorerProcedure, browse.ExplorerFunction:
		typ := "PROCEDURE"
		kind := browse.ExplorerProcedure
		if req.Kind == browse.ExplorerFunction {
			typ, kind = "FUNCTION", browse.ExplorerFunction
		}
		rows, err := db.QueryContext(ctx, `SELECT OWNER, OBJECT_NAME FROM ALL_OBJECTS
WHERE OWNER=:1 AND OBJECT_TYPE=:2 AND OBJECT_NAME LIKE :3 ORDER BY OBJECT_NAME`, owner, typ, likePrefix(req.Search))
		if err != nil {
			return nil, core.Paging{}, classify(err, "oracle.explore.routines", s)
		}
		defer rows.Close()
		var out []browse.ExplorerEntry
		for rows.Next() {
			var e browse.ExplorerEntry
			if err := rows.Scan(&e.Schema, &e.Name); err != nil {
				return nil, core.Paging{}, err
			}
			e.Database, e.Kind = t.Database, kind
			out = append(out, e)
		}
		return out, core.Paging{Limit: len(out), Total: int64(len(out))}, nil
	case browse.ExplorerColumn, browse.ExplorerIndex, browse.ExplorerConstraint:
		return a.exploreColumns(ctx, db, req, owner, t, s)
	case browse.ExplorerDefinition:
		return a.exploreDefinition(ctx, db, req, owner, t, s)
	case browse.ExplorerSearch:
		return a.search(ctx, db, req, owner, t, s)
	}
	return nil, core.Paging{}, nil
}

func (a *Adapter) exploreColumns(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, owner string, t core.Target, s core.Secrets) ([]browse.ExplorerEntry, core.Paging, error) {
	if req.Kind == browse.ExplorerIndex {
		rows, err := db.QueryContext(ctx, `SELECT INDEX_NAME, UNIQUENESS, NVL(COLUMN_NAME,'')
FROM ALL_IND_COLUMNS WHERE OWNER=:1 AND TABLE_NAME=:2 ORDER BY INDEX_NAME, COLUMN_POSITION`, owner, req.Parent.Name)
		if err != nil {
			return nil, core.Paging{}, classify(err, "oracle.indexes", s)
		}
		defer rows.Close()
		var out []browse.ExplorerEntry
		for rows.Next() {
			var e browse.ExplorerEntry
			var unique, column string
			if err := rows.Scan(&e.Name, &unique, &column); err != nil {
				return nil, core.Paging{}, err
			}
			e.Detail, e.Comment = column, unique
			e.Kind, e.Database, e.Schema, e.Parent = browse.ExplorerIndex, t.Database, owner, req.Parent.Name
			out = append(out, e)
		}
		return out, core.Paging{Limit: len(out), Total: int64(len(out))}, nil
	}
	if req.Kind == browse.ExplorerConstraint {
		rows, err := db.QueryContext(ctx, `SELECT CONSTRAINT_NAME, CONSTRAINT_TYPE
FROM ALL_CONSTRAINTS WHERE OWNER=:1 AND TABLE_NAME=:2 ORDER BY CONSTRAINT_NAME`, owner, req.Parent.Name)
		if err != nil {
			return nil, core.Paging{}, classify(err, "oracle.constraints", s)
		}
		defer rows.Close()
		var out []browse.ExplorerEntry
		for rows.Next() {
			var e browse.ExplorerEntry
			if err := rows.Scan(&e.Name, &e.Detail); err != nil {
				return nil, core.Paging{}, err
			}
			e.Kind, e.Database, e.Schema, e.Parent = browse.ExplorerConstraint, t.Database, owner, req.Parent.Name
			out = append(out, e)
		}
		return out, core.Paging{Limit: len(out), Total: int64(len(out))}, nil
	}
	rows, err := db.QueryContext(ctx, `SELECT c.COLUMN_NAME, c.DATA_TYPE, c.NULLABLE, NVL(cc.COMMENTS,' '), NVL(c.COLUMN_ID,0)
FROM ALL_TAB_COLUMNS c LEFT JOIN ALL_COL_COMMENTS cc
ON cc.OWNER=c.OWNER AND cc.TABLE_NAME=c.TABLE_NAME AND cc.COLUMN_NAME=c.COLUMN_NAME
WHERE c.OWNER=:1 AND c.TABLE_NAME=:2 ORDER BY NVL(c.COLUMN_ID,0)`, owner, req.Parent.Name)
	if err != nil {
		return nil, core.Paging{}, classify(err, "oracle.columns", s)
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
		e.Kind, e.Database, e.Schema, e.Parent, e.Ordinal = browse.ExplorerColumn, t.Database, owner, req.Parent.Name, uint32(pos)
		out = append(out, e)
	}
	return out, core.Paging{Limit: len(out), Total: int64(len(out))}, nil
}

func (a *Adapter) exploreDefinition(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, owner string, t core.Target, s core.Secrets) ([]browse.ExplorerEntry, core.Paging, error) {
	e := req.Parent
	typ := "TABLE"
	switch e.Kind {
	case browse.ExplorerView:
		typ = "VIEW"
	case browse.ExplorerProcedure:
		typ = "PROCEDURE"
	case browse.ExplorerFunction:
		typ = "FUNCTION"
	}
	var ddl sql.NullString
	err := db.QueryRowContext(ctx, `SELECT DBMS_METADATA.GET_DDL(:1, :2, :3) FROM DUAL`, typ, e.Name, owner).Scan(&ddl)
	if err == nil && ddl.Valid && strings.TrimSpace(ddl.String) != "" {
		e.Detail = ddl.String
		return []browse.ExplorerEntry{e}, core.Paging{Limit: 1, Total: 1}, nil
	}
	if typ != "TABLE" {
		return nil, core.Paging{}, core.NewError(core.ErrPermission, "oracle.definition", "无法读取对象定义："+e.Name, err)
	}
	cols, _, cErr := a.Columns(ctx, t, s, t.Database, owner, e.Name, core.Paging{Limit: 1024})
	if cErr != nil {
		return nil, core.Paging{}, cErr
	}
	var b strings.Builder
	b.WriteString("-- DBMS_METADATA 无权限，以下为根据 ALL_TAB_COLUMNS 降级拼装的 DDL。\n")
	b.WriteString("CREATE TABLE " + sqlidentQuote(owner) + "." + sqlidentQuote(e.Name) + " (\n")
	for i, c := range cols {
		if i > 0 {
			b.WriteString(",\n")
		}
		b.WriteString("  " + sqlidentQuote(c.Name) + " " + c.TypeName)
		if !c.Nullable {
			b.WriteString(" NOT NULL")
		}
	}
	b.WriteString("\n);")
	e.Detail = b.String()
	return []browse.ExplorerEntry{e}, core.Paging{Limit: 1, Total: 1}, nil
}

func (a *Adapter) search(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, owner string, t core.Target, s core.Secrets) ([]browse.ExplorerEntry, core.Paging, error) {
	rows, err := db.QueryContext(ctx, `SELECT OWNER, OBJECT_NAME, OBJECT_TYPE FROM ALL_OBJECTS
WHERE OWNER=:1 AND OBJECT_NAME LIKE :2 AND OBJECT_TYPE IN ('TABLE','VIEW','PROCEDURE','FUNCTION') ORDER BY OBJECT_NAME`,
		owner, likePrefix(req.Search))
	if err != nil {
		return nil, core.Paging{}, classify(err, "oracle.search", s)
	}
	defer rows.Close()
	var out []browse.ExplorerEntry
	for rows.Next() {
		var e browse.ExplorerEntry
		var typ string
		if err := rows.Scan(&e.Schema, &e.Name, &typ); err != nil {
			return nil, core.Paging{}, err
		}
		e.Database = t.Database
		switch typ {
		case "VIEW":
			e.Kind, e.RelationKind = browse.ExplorerView, browse.ObjectView
		case "PROCEDURE":
			e.Kind = browse.ExplorerProcedure
		case "FUNCTION":
			e.Kind = browse.ExplorerFunction
		default:
			e.Kind, e.RelationKind = browse.ExplorerTable, browse.ObjectTable
		}
		out = append(out, e)
	}
	return out, core.Paging{Limit: len(out), Total: int64(len(out))}, nil
}

func (a *Adapter) Complete(ctx context.Context, t core.Target, s core.Secrets, req browse.CompletionRequest) ([]sqltext.CompletionItem, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	owner := firstNonEmpty(req.Schema, t.Schema, t.ConnectUser, s["username"])
	switch req.List {
	case browse.CompletionRelations:
		rows, err := db.QueryContext(ctx, `SELECT OWNER, OBJECT_NAME, OBJECT_TYPE FROM ALL_OBJECTS
WHERE OWNER=:1 AND OBJECT_TYPE IN ('TABLE','VIEW') AND OBJECT_NAME LIKE :2 ORDER BY OBJECT_NAME`,
			owner, likePrefix(req.Prefix))
		if err != nil {
			return nil, classify(err, "oracle.completion", s)
		}
		defer rows.Close()
		var out []sqltext.CompletionItem
		for rows.Next() {
			var schema, name, typ string
			if err := rows.Scan(&schema, &name, &typ); err != nil {
				return nil, err
			}
			out = append(out, sqltext.CompletionItem{Name: name, Kind: sqltext.CompletionTable, Detail: schema})
		}
		return out, nil
	case browse.CompletionColumns:
		rows, err := db.QueryContext(ctx, `SELECT COLUMN_NAME, DATA_TYPE FROM ALL_TAB_COLUMNS
WHERE OWNER=:1 AND TABLE_NAME=:2 AND COLUMN_NAME LIKE :3 ORDER BY COLUMN_ID`,
			owner, req.Table, likePrefix(req.Prefix))
		if err != nil {
			return nil, classify(err, "oracle.completion.columns", s)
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
	case browse.CompletionFunctions, browse.CompletionProcedures:
		typ := "FUNCTION"
		kind := sqltext.CompletionFunction
		if req.List == browse.CompletionProcedures {
			typ, kind = "PROCEDURE", sqltext.CompletionProcedure
		}
		rows, err := db.QueryContext(ctx, `SELECT OBJECT_NAME FROM ALL_OBJECTS
WHERE OWNER=:1 AND OBJECT_TYPE=:2 AND OBJECT_NAME LIKE :3 ORDER BY OBJECT_NAME`, owner, typ, likePrefix(req.Prefix))
		if err != nil {
			return nil, classify(err, "oracle.completion.routines", s)
		}
		defer rows.Close()
		var out []sqltext.CompletionItem
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				return nil, err
			}
			out = append(out, sqltext.CompletionItem{Name: name, Kind: kind, Detail: owner})
		}
		return out, nil
	}
	return nil, nil
}

func sqlidentQuote(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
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

func likePrefix(prefix string) string {
	p := strings.ReplaceAll(strings.ReplaceAll(prefix, "\\", "\\\\"), "%", "\\%")
	p = strings.ReplaceAll(p, "_", "\\_")
	return p + "%"
}
