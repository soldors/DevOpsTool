package oracle

import (
	"context"
	"database/sql"
	"strconv"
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
	owner := firstNonEmpty(schema, t.Schema, t.ConnectUser, s["username"])
	rows, err := db.QueryContext(ctx, `SELECT c.OWNER, c.TABLE_NAME, c.COLUMN_NAME, c.DATA_TYPE,
NVL(c.DATA_LENGTH,0), NVL(c.DATA_PRECISION,0), NVL(c.DATA_SCALE,0), NVL(c.CHAR_LENGTH,0),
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
		var baseType, nullable string
		var dataLength, precision, scale, charLength int64
		var pos int
		if err := rows.Scan(&c.Schema, &c.Table, &c.Name, &baseType, &dataLength, &precision, &scale, &charLength,
			&c.Default, &nullable, &c.Comment, &pos); err != nil {
			return nil, core.Paging{}, err
		}
		c.TypeName = oracleColumnType(baseType, dataLength, precision, scale, charLength)
		c.Nullable = strings.EqualFold(nullable, "Y")
		c.Position = pos
		out = append(out, c)
	}
	return pageSlice(out, page), core.Paging{Limit: len(out), Total: int64(len(out))}, nil
}

func oracleColumnType(base string, dataLength, precision, scale, charLength int64) string {
	upper := strings.ToUpper(strings.TrimSpace(base))
	switch upper {
	case "VARCHAR2", "CHAR", "NVARCHAR2", "NCHAR":
		if charLength > 0 {
			return upper + "(" + strconv.FormatInt(charLength, 10) + ")"
		}
		if dataLength > 0 {
			return upper + "(" + strconv.FormatInt(dataLength, 10) + ")"
		}
	case "NUMBER", "DECIMAL", "NUMERIC":
		if precision > 0 {
			if scale > 0 {
				return upper + "(" + strconv.FormatInt(precision, 10) + "," + strconv.FormatInt(scale, 10) + ")"
			}
			return upper + "(" + strconv.FormatInt(precision, 10) + ")"
		}
	}
	return upper
}

func (a *Adapter) Explore(ctx context.Context, t core.Target, s core.Secrets, req browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, core.Paging{}, err
	}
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
WHERE OWNER=:1 AND TABLE_TYPE=:2 AND UPPER(TABLE_NAME) LIKE :3 ESCAPE '\' ORDER BY TABLE_NAME`, owner, typ, likePrefix(strings.ToUpper(req.Search)))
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
WHERE OWNER=:1 AND OBJECT_TYPE=:2 AND UPPER(OBJECT_NAME) LIKE :3 ESCAPE '\' ORDER BY OBJECT_NAME`, owner, typ, likePrefix(strings.ToUpper(req.Search)))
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
	case browse.ExplorerTrigger:
		parent := req.Parent.NameIfRelation()
		rows, err := db.QueryContext(ctx, `SELECT g.OWNER,g.TRIGGER_NAME,g.TABLE_OWNER,g.TABLE_NAME,g.STATUS,o.OBJECT_ID,
			COALESCE(p.OBJECT_ID,0) FROM ALL_TRIGGERS g JOIN ALL_OBJECTS o ON
			o.OWNER=g.OWNER AND o.OBJECT_NAME=g.TRIGGER_NAME AND o.OBJECT_TYPE='TRIGGER'
			LEFT JOIN ALL_OBJECTS p ON p.OWNER=g.TABLE_OWNER AND p.OBJECT_NAME=g.TABLE_NAME AND p.OBJECT_TYPE=g.BASE_OBJECT_TYPE
			WHERE g.OWNER=:1 AND UPPER(g.TRIGGER_NAME) LIKE :2 ESCAPE '\' AND g.TABLE_NAME IS NOT NULL AND (:3 IS NULL OR g.TABLE_NAME=:4)
			ORDER BY g.TRIGGER_NAME`, owner, likePrefix(strings.ToUpper(req.Search)), parent, parent)
		if err != nil {
			return nil, core.Paging{}, classify(err, "oracle.explore.triggers", s)
		}
		defer rows.Close()
		var all []browse.ExplorerEntry
		for rows.Next() {
			e := browse.ExplorerEntry{Kind: browse.ExplorerTrigger, Database: t.Database}
			if err := rows.Scan(&e.Schema, &e.Name, &e.ParentSchema, &e.Parent, &e.TriggerStatus, &e.OID, &e.ParentOID); err != nil {
				return nil, core.Paging{}, err
			}
			all = append(all, e)
		}
		return pageSlice(all, page), core.Paging{Limit: page.Limit, Offset: page.Offset, Total: int64(len(all))}, rows.Err()
	case browse.ExplorerColumn, browse.ExplorerIndex, browse.ExplorerConstraint:
		return a.exploreColumns(ctx, db, req, owner, t, s)
	case browse.ExplorerDefinition:
		return a.exploreDefinition(ctx, db, req, owner, t, s)
	case browse.ExplorerSearch:
		return a.search(ctx, db, req, t, s)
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
		if e.RelationKind == browse.ObjectMaterializedView {
			typ = "MATERIALIZED_VIEW"
		}
	case browse.ExplorerTrigger:
		typ = "TRIGGER"
	case browse.ExplorerProcedure:
		typ = "PROCEDURE"
	case browse.ExplorerFunction:
		typ = "FUNCTION"
	}
	objectName := e.Name
	if typ == "PROCEDURE" && e.Parent != "" && !strings.EqualFold(e.Parent, owner) {
		typ, objectName = "PACKAGE", e.Parent
	}
	var ddl sql.NullString
	err := db.QueryRowContext(ctx, `SELECT DBMS_METADATA.GET_DDL(:1, :2, :3) FROM DUAL`, typ, objectName, owner).Scan(&ddl)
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
	qualified := sqlidentQuote(owner) + "." + sqlidentQuote(e.Name)
	var b strings.Builder
	b.WriteString("-- [降级拼装] 当前账号无 DBMS_METADATA 权限，以下由数据字典动态拼装（不含触发器、分区、外键等高级存储属性）\n")
	b.WriteString("CREATE TABLE " + qualified + " (\n")
	for i, c := range cols {
		if i > 0 {
			b.WriteString(",\n")
		}
		b.WriteString("  " + sqlidentQuote(c.Name) + " " + c.TypeName)
		if def := strings.TrimSpace(c.Default); def != "" && def != " " {
			b.WriteString(" DEFAULT " + def)
		}
		if !c.Nullable {
			b.WriteString(" NOT NULL")
		}
	}
	var pkName string
	var pkCols []string
	rows, pkErr := db.QueryContext(ctx, `SELECT c.CONSTRAINT_NAME, cc.COLUMN_NAME
FROM ALL_CONSTRAINTS c JOIN ALL_CONS_COLUMNS cc
  ON cc.OWNER=c.OWNER AND cc.TABLE_NAME=c.TABLE_NAME AND cc.CONSTRAINT_NAME=c.CONSTRAINT_NAME
WHERE c.OWNER=:1 AND c.TABLE_NAME=:2 AND c.CONSTRAINT_TYPE='P'
ORDER BY cc.POSITION`, owner, e.Name)
	if pkErr == nil {
		for rows.Next() {
			var name, column string
			if rows.Scan(&name, &column) == nil {
				pkName = name
				pkCols = append(pkCols, sqlidentQuote(column))
			}
		}
		rows.Close()
	}
	if len(pkCols) > 0 {
		b.WriteString(",\n  CONSTRAINT " + sqlidentQuote(pkName) + " PRIMARY KEY (" + strings.Join(pkCols, ", ") + ")")
	}
	b.WriteString("\n);")
	var tableComment sql.NullString
	_ = db.QueryRowContext(ctx, `SELECT COMMENTS FROM ALL_TAB_COMMENTS WHERE OWNER=:1 AND TABLE_NAME=:2`,
		owner, e.Name).Scan(&tableComment)
	if tableComment.Valid && strings.TrimSpace(tableComment.String) != "" {
		b.WriteString("\nCOMMENT ON TABLE " + qualified + " IS '" + escapeOracleLiteral(tableComment.String) + "';")
	}
	for _, c := range cols {
		if comment := strings.TrimSpace(c.Comment); comment != "" {
			b.WriteString("\nCOMMENT ON COLUMN " + qualified + "." + sqlidentQuote(c.Name) +
				" IS '" + escapeOracleLiteral(comment) + "';")
		}
	}
	// 普通索引（跳过主键约束索引），低开销从数据字典读取。
	idxRows, idxErr := db.QueryContext(ctx, `SELECT i.INDEX_NAME, i.UNIQUENESS, c.COLUMN_NAME
FROM ALL_INDEXES i JOIN ALL_IND_COLUMNS c
  ON c.OWNER=i.OWNER AND c.INDEX_NAME=i.INDEX_NAME AND c.TABLE_NAME=i.TABLE_NAME
WHERE i.OWNER=:1 AND i.TABLE_NAME=:2
  AND i.INDEX_NAME NOT IN (SELECT CONSTRAINT_NAME FROM ALL_CONSTRAINTS
      WHERE OWNER=:3 AND TABLE_NAME=:4 AND CONSTRAINT_TYPE='P')
ORDER BY i.INDEX_NAME, c.COLUMN_POSITION`, owner, e.Name, owner, e.Name)
	if idxErr == nil {
		type idx struct {
			name, unique string
			cols         []string
		}
		var order []string
		indexes := map[string]*idx{}
		for idxRows.Next() {
			var name, unique, column string
			if idxRows.Scan(&name, &unique, &column) != nil {
				continue
			}
			item := indexes[name]
			if item == nil {
				item = &idx{name: name, unique: unique}
				indexes[name] = item
				order = append(order, name)
			}
			item.cols = append(item.cols, sqlidentQuote(column))
		}
		idxRows.Close()
		for _, name := range order {
			item := indexes[name]
			prefix := "CREATE INDEX "
			if strings.EqualFold(item.unique, "UNIQUE") {
				prefix = "CREATE UNIQUE INDEX "
			}
			b.WriteString("\n" + prefix + sqlidentQuote(item.name) + " ON " + qualified +
				" (" + strings.Join(item.cols, ", ") + ");")
		}
	}
	b.WriteString("\n-- 未包含触发器、分区、外键等高级存储属性。")
	e.Detail = b.String()
	return []browse.ExplorerEntry{e}, core.Paging{Limit: 1, Total: 1}, nil
}

func escapeOracleLiteral(s string) string { return strings.ReplaceAll(s, "'", "''") }

func (a *Adapter) search(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, t core.Target, s core.Secrets) ([]browse.ExplorerEntry, core.Paging, error) {
	query := strings.TrimSpace(req.Search)
	if query == "" {
		return nil, core.Paging{}, nil
	}
	owner := firstNonEmpty(req.Parent.Schema, t.Schema)
	pattern := strings.ToUpper(likePrefix(query))
	rows, err := db.QueryContext(ctx, `SELECT OWNER, OBJECT_NAME, OBJECT_TYPE FROM ALL_OBJECTS
WHERE OWNER=NVL(:1, USER) AND UPPER(OBJECT_NAME) LIKE :2 ESCAPE '\' AND OBJECT_TYPE IN ('TABLE','VIEW','PROCEDURE','FUNCTION') ORDER BY OBJECT_NAME`,
		owner, pattern)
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
	return out, core.Paging{Limit: len(out), Total: int64(len(out))}, classify(rows.Err(), "oracle.search", s)
}

func (a *Adapter) Complete(ctx context.Context, t core.Target, s core.Secrets, req browse.CompletionRequest) ([]sqltext.CompletionItem, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, err
	}
	// Oracle 空字符串按 NULL 处理，未指定 schema 时使用实际会话用户。
	owner := firstNonEmpty(req.Schema, t.Schema)
	pattern := likePrefix(strings.ToUpper(req.Prefix))
	switch req.List {
	case browse.CompletionRelations:
		rows, err := db.QueryContext(ctx, `SELECT OWNER, OBJECT_NAME, OBJECT_TYPE FROM ALL_OBJECTS
WHERE OWNER=NVL(:1, USER) AND OBJECT_TYPE IN ('TABLE','VIEW') AND UPPER(OBJECT_NAME) LIKE :2 ESCAPE '\' ORDER BY OBJECT_NAME`,
			owner, pattern)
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
		return out, classify(rows.Err(), "oracle.completion", s)
	case browse.CompletionColumns:
		rows, err := db.QueryContext(ctx, `SELECT COLUMN_NAME, DATA_TYPE FROM ALL_TAB_COLUMNS
WHERE OWNER=NVL(:1, USER) AND TABLE_NAME=:2 AND UPPER(COLUMN_NAME) LIKE :3 ESCAPE '\' ORDER BY COLUMN_ID`,
			owner, req.Table, pattern)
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
		return out, classify(rows.Err(), "oracle.completion", s)
	case browse.CompletionFunctions, browse.CompletionProcedures:
		typ := "FUNCTION"
		kind := sqltext.CompletionFunction
		if req.List == browse.CompletionProcedures {
			typ, kind = "PROCEDURE", sqltext.CompletionProcedure
		}
		rows, err := db.QueryContext(ctx, `SELECT OBJECT_NAME FROM ALL_OBJECTS
WHERE OWNER=NVL(:1, USER) AND OBJECT_TYPE=:2 AND UPPER(OBJECT_NAME) LIKE :3 ESCAPE '\' ORDER BY OBJECT_NAME`, owner, typ, pattern)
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
