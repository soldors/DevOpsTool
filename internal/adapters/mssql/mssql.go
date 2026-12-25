// Package mssql provides SQL Server catalog exploration, queries and transactional imports.
// Import executes only structured plan DDL/DML on explicitly writable targets; it does not change server configuration or authorization.
//
// Protocol: TCP by default; np:\\.\pipe\... or \\.\pipe\... uses named pipes.
package mssql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"runtime"
	"strings"
	"time"

	msdriver "github.com/microsoft/go-mssqldb"
	_ "github.com/microsoft/go-mssqldb/namedpipe"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/datatransfer"
)

// Adapter 是 SQL Server 目录、查询与导入适配器。
type Adapter struct {
	openDB func(context.Context, core.Target, core.Secrets) (*sql.DB, error)
}

// New 返回 SQL Server 适配器。
func New() *Adapter { return &Adapter{openDB: open} }

func (a *Adapter) open(ctx context.Context, t core.Target, s core.Secrets) (*sql.DB, error) {
	if a.openDB != nil {
		return a.openDB(ctx, t, s)
	}
	return open(ctx, t, s)
}

const driverName = "sqlserver"

type connectionSpec struct {
	server, database, user, password string
	encrypt, trust                   string
	integrated                       bool
	readOnly                         bool
	tunnel                           string
}

func resolveConnectionSpec(t core.Target, s core.Secrets) (connectionSpec, error) {
	host := strings.TrimSpace(t.Host)
	if host == "" {
		return connectionSpec{}, core.NewError(core.ErrInvalid, "mssql.config", "主机或实例名不能为空", nil)
	}
	server := host
	lower := strings.ToLower(host)
	switch {
	case strings.HasPrefix(lower, "np:"):
	case strings.Contains(host, `\\.\pipe\`) || strings.Contains(host, `\pipe\`):
		server = "np:" + host
	default:
		port := t.Port
		if port <= 0 {
			port = 1433
		}
		if port > 65535 {
			return connectionSpec{}, core.NewError(core.ErrInvalid, "mssql.config", "端口必须在 1-65535 之间", nil)
		}
		server = fmt.Sprintf("tcp:%s,%d", host, port)
	}
	user := t.ConnectUser
	if user == "" {
		user = s["username"]
	}
	password := s["password"]
	integrated := user == "" && password == "" && runtime.GOOS == "windows"
	if user == "" && !integrated {
		return connectionSpec{}, core.NewError(core.ErrInvalid, "mssql.config", "缺少 SQL Server 用户名", nil)
	}
	database := strings.TrimSpace(t.Database)
	if database == "" {
		database = "master"
	}
	encrypt, trust := tlsOptions(t.TLSMode)
	return connectionSpec{server: server, database: database, user: user, password: password,
		encrypt: encrypt, trust: trust, integrated: integrated, readOnly: t.ReadOnly,
		tunnel: strings.TrimSpace(t.SSHTunnelHostID)}, nil
}

func (c connectionSpec) dsn() string {
	auth := ""
	if !c.integrated {
		auth = "user id=" + quoteConnValue(c.user) + ";password=" + quoteConnValue(c.password) + ";"
	}
	return fmt.Sprintf("server=%s;%sdatabase=%s;encrypt=%s;TrustServerCertificate=%s;dial timeout=8;app name=OpsTool;ApplicationIntent=%s",
		quoteConnValue(c.server), auth, quoteConnValue(c.database), c.encrypt, c.trust, c.applicationIntent())
}

func (c connectionSpec) applicationIntent() string {
	if c.readOnly {
		return "ReadOnly"
	}
	return "ReadWrite"
}

// ConnString 由目标与凭据构造 go-mssqldb 连接串；凭据只进入连接串，不进日志。
func ConnString(t core.Target, s core.Secrets) (string, error) {
	spec, err := resolveConnectionSpec(t, s)
	if err != nil {
		return "", err
	}
	return spec.dsn(), nil
}

func quoteConnValue(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

// tlsOptions 把 OpsTool 的 TLSMode 映射到驱动参数；默认按“优先加密但不校验证书”处理，
// 只有显式 verify-full 才校验证书链。命名管道不受该选项影响。
func tlsOptions(mode string) (encrypt, trust string) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "disable":
		return "disable", "true"
	case "require":
		return "true", "true"
	case "verify-full", "verify-ca":
		return "true", "false"
	default:
		return "true", "true"
	}
}

func open(ctx context.Context, t core.Target, s core.Secrets) (*sql.DB, error) {
	dsn, err := ConnString(t, s)
	if err != nil {
		return nil, err
	}
	var db *sql.DB
	if t.SSHTunnelHostID != "" {
		db, err = openTunnelDB(t, dsn)
	} else {
		db, err = sql.Open(driverName, dsn)
	}
	if err != nil {
		return nil, classify(err, "mssql.connect", s)
	}
	db.SetMaxOpenConns(2)
	db.SetConnMaxIdleTime(30 * time.Second)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, classify(err, "mssql.connect", s)
	}
	return db, nil
}

// tunnelDialer 把驱动的 TCP 拨号改道到 ResolveSSHTunnel 分配的本地端口；
// 连接串仍保留原始主机名，TLS ServerName 与 Kerberos SPN 保持不变。
type tunnelDialer struct{ target core.Target }

func (d tunnelDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return core.SSHTunnelDialContext(d.target)(ctx, network, addr)
}

func openTunnelDB(t core.Target, dsn string) (*sql.DB, error) {
	connector, err := msdriver.NewConnector(dsn)
	if err != nil {
		return nil, err
	}
	connector.Dialer = tunnelDialer{target: t}
	return sql.OpenDB(connector), nil
}

// Ping 实现 core.Dialer：只读探测版本、当前库与服务器权限。
func (a *Adapter) Ping(ctx context.Context, t core.Target, s core.Secrets) (core.ServerInfo, error) {
	started := time.Now()
	db, err := open(ctx, t, s)
	if err != nil {
		return core.ServerInfo{}, err
	}
	defer db.Close()
	var version, database, serverName string
	if err := db.QueryRowContext(ctx, "SELECT @@VERSION, DB_NAME(), COALESCE(CONVERT(nvarchar(128), SERVERPROPERTY('ServerName')), N'')").
		Scan(&version, &database, &serverName); err != nil {
		return core.ServerInfo{}, classify(err, "mssql.version", s)
	}
	encrypt, _ := tlsOptions(t.TLSMode)
	return core.ServerInfo{Version: strings.TrimSpace(firstLine(version)), Elapsed: time.Since(started),
		Permission: core.PermissionReadOnly, Database: database, ServerHost: serverName, TLSUsed: encrypt == "true"}, nil
}

func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return s[:i]
	}
	return s
}

func explorerQueryTarget(target core.Target, req browse.ExplorerRequest) (core.Target, browse.ExplorerRequest) {
	if req.Kind == browse.ExplorerDatabase {
		return target, req
	}
	database := strings.TrimSpace(req.Parent.Database)
	if req.Kind == browse.ExplorerSearch && database == "" {
		return target, req
	}
	if database == "" {
		database = strings.TrimSpace(target.Database)
	}
	if database == "" {
		database = "master"
	}
	queryTarget := target
	queryTarget.Database = database
	req.Parent.Database = database
	return queryTarget, req
}

// Explore 实现 browse.ExplorerCatalogReader：按节点类型返回一页目录行。
func (a *Adapter) Explore(ctx context.Context, target core.Target, secrets core.Secrets, req browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	queryTarget, req := explorerQueryTarget(target, req)
	db, err := a.open(ctx, queryTarget, secrets)
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer db.Close()
	limit := page.Limit
	if limit <= 0 {
		limit = 100
	}
	offset := page.Offset
	if offset < 0 {
		offset = 0
	}
	var entries []browse.ExplorerEntry
	switch req.Kind {
	case browse.ExplorerDatabase:
		entries, page, err = a.databases(ctx, db, limit, offset)
	case browse.ExplorerSchema:
		entries, page, err = a.schemas(ctx, db, req.Parent.Database, limit, offset)
	case browse.ExplorerTable:
		entries, page, err = a.objects(ctx, db, req, "U", browse.ExplorerTable, browse.ObjectTable, limit, offset)
	case browse.ExplorerView:
		entries, page, err = a.objects(ctx, db, req, "V", browse.ExplorerView, browse.ObjectView, limit, offset)
	case browse.ExplorerProcedure:
		entries, page, err = a.objects(ctx, db, req, "P", browse.ExplorerProcedure, browse.ObjectView, limit, offset)
	case browse.ExplorerFunction:
		entries, page, err = a.functions(ctx, db, req, limit, offset)
	case browse.ExplorerTrigger:
		entries, page, err = a.triggers(ctx, db, req, limit, offset)
	case browse.ExplorerSequence:
		entries, page, err = a.sequences(ctx, db, req, limit, offset)
	case browse.ExplorerSynonym:
		entries, page, err = a.objects(ctx, db, req, "SN", browse.ExplorerSynonym, "", limit, offset)
	case browse.ExplorerColumn:
		entries, page, err = a.columns(ctx, db, req, limit, offset)
	case browse.ExplorerIndex:
		entries, page, err = a.indexes(ctx, db, req, limit, offset)
	case browse.ExplorerConstraint:
		entries, page, err = a.constraints(ctx, db, req, limit, offset)
	case browse.ExplorerPartition:
		entries, page, err = a.partitions(ctx, db, req, limit, offset)
	case browse.ExplorerSearch:
		entries, page, err = a.search(ctx, db, queryTarget, secrets, req, limit, offset)
	case browse.ExplorerDefinition:
		entries, page, err = a.definition(ctx, db, req.Parent)
	default:
		return nil, core.Paging{}, core.NewError(core.ErrInvalid, "mssql.explore", "不支持的目录节点类型", nil)
	}
	if err != nil {
		var classified *core.Error
		if errors.As(err, &classified) {
			return nil, core.Paging{}, classified
		}
		return nil, core.Paging{}, classify(err, "mssql.explore", secrets)
	}
	for i := range entries {
		if entries[i].Database == "" {
			entries[i].Database = req.Parent.Database
		}
	}
	return entries, page, nil
}

// pagingSQL 生成只读分页片段：sys 目录按 name 稳定排序后 OFFSET/FETCH。
func pagingSQL(orderBy string) string {
	return " ORDER BY " + orderBy + " OFFSET @offset ROWS FETCH NEXT @limit ROWS ONLY"
}

const likeEscape = `\`

// likePattern 把搜索词转成参数化的 LIKE 模式（转义 \ % _ [ ]）。
func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`, `[`, `\[`, `]`, `\]`)
	return "%" + r.Replace(q) + "%"
}

func likePatternArgs(q string) []any {
	return []any{sql.Named("pattern", likePattern(q)), sql.Named("escape", likeEscape)}
}

func catalogDatabaseLiteral(database string) string {
	return "N'" + strings.ReplaceAll(database, "'", "''") + "'"
}

func catalogObjectName(database, schema, object string) string {
	return "QUOTENAME(" + catalogDatabaseLiteral(database) + ") + N'.' + QUOTENAME(" + schema + ".name) + N'.' + QUOTENAME(" + object + ".name)"
}

func catalogRelationAccess(database, ident, schema, object string) string {
	objectName := catalogObjectName(database, schema, object)
	return `(HAS_PERMS_BY_NAME(` + objectName + `, 'OBJECT', 'SELECT') = 1 OR EXISTS (
		SELECT 1 FROM ` + ident + `.sys.columns c
		WHERE c.object_id = ` + object + `.object_id
		  AND HAS_PERMS_BY_NAME(` + objectName + `, 'OBJECT', 'SELECT', c.name, 'COLUMN') = 1))`
}

func catalogColumnAccess(database, schema, object, column string) string {
	return "HAS_PERMS_BY_NAME(" + catalogObjectName(database, schema, object) + ", 'OBJECT', 'SELECT', " + column + ".name, 'COLUMN') = 1"
}

func catalogObjectAccess(database, schema, object, permission string) string {
	return "HAS_PERMS_BY_NAME(" + catalogObjectName(database, schema, object) + ", 'OBJECT', '" + permission + "') = 1"
}

func catalogFunctionAccess(database, schema, object string) string {
	return `((` + object + `.type IN ('IF','TF','FT') AND ` + catalogObjectAccess(database, schema, object, "SELECT") + `)
	  OR (` + object + `.type IN ('FN','FS','AF') AND ` + catalogObjectAccess(database, schema, object, "EXECUTE") + `))`
}

func (a *Adapter) databases(ctx context.Context, db *sql.DB, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	const q = `SELECT name, database_id, COUNT_BIG(*) OVER() FROM sys.databases
WHERE state = 0 AND HAS_DBACCESS(name) = 1 AND name <> 'tempdb'` + " ORDER BY name OFFSET @offset ROWS FETCH NEXT @limit ROWS ONLY"
	rows, err := db.QueryContext(ctx, q, sql.Named("offset", offset), sql.Named("limit", limit))
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer rows.Close()
	var out []browse.ExplorerEntry
	var total int64
	for rows.Next() {
		var name string
		var id int64
		if err := rows.Scan(&name, &id, &total); err != nil {
			return nil, core.Paging{}, err
		}
		out = append(out, browse.ExplorerEntry{Kind: browse.ExplorerDatabase, Database: name, Name: name, OID: uint32(id)})
	}
	return catalogPageExact(ctx, db, q, nil, rows, out, total, limit, offset)
}

func (a *Adapter) schemas(ctx context.Context, db *sql.DB, database string, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	ident := quoteIdent(database)
	q := `SELECT s.name, s.schema_id, COUNT_BIG(*) OVER() FROM ` + ident + `.sys.schemas s
WHERE s.schema_id < 16384 ORDER BY s.name OFFSET @offset ROWS FETCH NEXT @limit ROWS ONLY`
	rows, err := db.QueryContext(ctx, q, sql.Named("offset", offset), sql.Named("limit", limit))
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer rows.Close()
	var out []browse.ExplorerEntry
	var total int64
	for rows.Next() {
		var name string
		var id int64
		if err := rows.Scan(&name, &id, &total); err != nil {
			return nil, core.Paging{}, err
		}
		out = append(out, browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: database, Schema: name, Name: name, OID: uint32(id)})
	}
	return catalogPageExact(ctx, db, q, nil, rows, out, total, limit, offset)
}

func (a *Adapter) objects(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, typeCode string, kind browse.ExplorerKind, rel browse.ObjectKind, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	ident := quoteIdent(req.Parent.Database)
	q := `SELECT o.name, o.object_id, o.type, COUNT_BIG(*) OVER() FROM ` + ident + `.sys.objects o
JOIN ` + ident + `.sys.schemas s ON s.schema_id = o.schema_id
WHERE (o.type = @type OR (@type = 'P' AND o.type = 'PC') OR (@type = '' AND o.type IN ('U','V')))
  AND s.name = @schema AND o.is_ms_shipped = 0
  AND ((o.type IN ('U','V') AND ` + catalogRelationAccess(req.Parent.Database, ident, "s", "o") + `)
    OR (o.type IN ('P','PC') AND ` + catalogObjectAccess(req.Parent.Database, "s", "o", "EXECUTE") + `)
    OR (o.type = 'SN' AND ` + catalogObjectAccess(req.Parent.Database, "s", "o", "VIEW DEFINITION") + `))`
	args := []any{sql.Named("type", typeCode), sql.Named("schema", req.Parent.Schema), sql.Named("offset", offset), sql.Named("limit", limit)}
	if req.Search != "" {
		q += ` AND o.name LIKE @pattern ESCAPE @escape`
		args = append(args, likePatternArgs(req.Search)...)
	}
	order := "o.name, o.object_id"
	if req.Descending {
		order = "o.name DESC, o.object_id"
	}
	q += pagingSQL(order)
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer rows.Close()
	var out []browse.ExplorerEntry
	var total int64
	for rows.Next() {
		var name, code string
		var id int64
		if err := rows.Scan(&name, &id, &code, &total); err != nil {
			return nil, core.Paging{}, err
		}
		entryKind, relationKind := kind, rel
		if typeCode == "" {
			entryKind, relationKind = browse.ExplorerTable, browse.ObjectTable
			if strings.TrimSpace(code) == "V" {
				entryKind, relationKind = browse.ExplorerView, browse.ObjectView
			}
		}
		out = append(out, browse.ExplorerEntry{Kind: entryKind, RelationKind: relationKind, Database: req.Parent.Database,
			Schema: req.Parent.Schema, Name: name, Parent: req.Parent.Name, OID: uint32(id)})
	}
	return catalogPageExact(ctx, db, q, args, rows, out, total, limit, offset)
}

func (a *Adapter) functions(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	ident := quoteIdent(req.Parent.Database)
	q := `SELECT o.name, o.object_id, o.type, COUNT_BIG(*) OVER() FROM ` + ident + `.sys.objects o
JOIN ` + ident + `.sys.schemas s ON s.schema_id = o.schema_id
WHERE o.type IN ('FN','IF','TF','FS','FT','AF') AND s.name = @schema AND o.is_ms_shipped = 0
	  AND ` + catalogFunctionAccess(req.Parent.Database, "s", "o") + ``
	args := []any{sql.Named("schema", req.Parent.Schema), sql.Named("offset", offset), sql.Named("limit", limit)}
	if req.Search != "" {
		q += ` AND o.name LIKE @pattern ESCAPE @escape`
		args = append(args, likePatternArgs(req.Search)...)
	}
	order := "o.name, o.object_id"
	if req.Descending {
		order = "o.name DESC, o.object_id"
	}
	q += pagingSQL(order)
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer rows.Close()
	var out []browse.ExplorerEntry
	var total int64
	for rows.Next() {
		var name, typeCode string
		var id int64
		if err := rows.Scan(&name, &id, &typeCode, &total); err != nil {
			return nil, core.Paging{}, err
		}
		out = append(out, browse.ExplorerEntry{Kind: browse.ExplorerFunction, RelationKind: browse.ObjectView,
			Database: req.Parent.Database, Schema: req.Parent.Schema, Name: name, Parent: req.Parent.Name,
			OID: uint32(id), Detail: functionTypeLabel(typeCode)})
	}
	return catalogPageExact(ctx, db, q, args, rows, out, total, limit, offset)
}

func functionTypeLabel(code string) string {
	switch code {
	case "FN":
		return "标量函数"
	case "IF":
		return "内联表值函数"
	case "TF":
		return "表值函数"
	case "FS", "FT":
		return "CLR 函数"
	case "AF":
		return "聚合函数"
	}
	return "函数"
}

func (a *Adapter) triggers(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	ident := quoteIdent(req.Parent.Database)
	q := `SELECT t.name, t.object_id, COALESCE(base.name, N''), COALESCE(base.object_id, 0), COALESCE(base_schema.name, N''), t.is_disabled, COUNT_BIG(*) OVER() FROM ` + ident + `.sys.triggers t
JOIN ` + ident + `.sys.objects o ON o.object_id = t.object_id
JOIN ` + ident + `.sys.schemas s ON s.schema_id = o.schema_id
LEFT JOIN ` + ident + `.sys.objects base ON base.object_id = t.parent_id
LEFT JOIN ` + ident + `.sys.schemas base_schema ON base_schema.schema_id = base.schema_id
WHERE s.name = @schema AND t.is_ms_shipped = 0
  AND ((t.parent_id = 0 AND ` + catalogObjectAccess(req.Parent.Database, "s", "o", "VIEW DEFINITION") + `)
    OR (t.parent_id <> 0 AND ` + catalogRelationAccess(req.Parent.Database, ident, "base_schema", "base") + `))`
	args := []any{sql.Named("schema", req.Parent.Schema), sql.Named("offset", offset), sql.Named("limit", limit)}
	if req.Parent.Kind != browse.ExplorerSchema {
		q += ` AND t.parent_id = OBJECT_ID(@qualified)`
		args = append(args, sql.Named("qualified", qualifiedObject(req.Parent)))
	}
	if req.Search != "" {
		q += ` AND t.name LIKE @pattern ESCAPE @escape`
		args = append(args, likePatternArgs(req.Search)...)
	}
	q += pagingSQL("t.name, t.object_id")
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer rows.Close()
	var out []browse.ExplorerEntry
	var total int64
	for rows.Next() {
		var name, parentName, parentSchema string
		var id, parentOID int64
		var disabled bool
		if err := rows.Scan(&name, &id, &parentName, &parentOID, &parentSchema, &disabled, &total); err != nil {
			return nil, core.Paging{}, err
		}
		out = append(out, browse.ExplorerEntry{Kind: browse.ExplorerTrigger, Database: req.Parent.Database,
			Schema: req.Parent.Schema, Name: name, Parent: parentName, ParentSchema: parentSchema, ParentOID: uint32(parentOID), OID: uint32(id),
			TriggerStatus: triggerStatus(disabled)})
	}
	return catalogPageExact(ctx, db, q, args, rows, out, total, limit, offset)
}

func triggerStatus(disabled bool) string {
	if disabled {
		return "已禁用"
	}
	return "已启用"
}

func (a *Adapter) sequences(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	ident := quoteIdent(req.Parent.Database)
	q := `SELECT q.name, q.object_id, COUNT_BIG(*) OVER() FROM ` + ident + `.sys.sequences q
JOIN ` + ident + `.sys.schemas s ON s.schema_id = q.schema_id
WHERE s.name = @schema
  AND (` + catalogObjectAccess(req.Parent.Database, "s", "q", "VIEW DEFINITION") + ` OR ` + catalogObjectAccess(req.Parent.Database, "s", "q", "SELECT") + `)`
	args := []any{sql.Named("schema", req.Parent.Schema), sql.Named("offset", offset), sql.Named("limit", limit)}
	if req.Search != "" {
		q += ` AND q.name LIKE @pattern ESCAPE @escape`
		args = append(args, likePatternArgs(req.Search)...)
	}
	q += " ORDER BY q.name OFFSET @offset ROWS FETCH NEXT @limit ROWS ONLY"
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer rows.Close()
	var out []browse.ExplorerEntry
	var total int64
	for rows.Next() {
		var name string
		var id int64
		if err := rows.Scan(&name, &id, &total); err != nil {
			return nil, core.Paging{}, err
		}
		out = append(out, browse.ExplorerEntry{Kind: browse.ExplorerSequence, Database: req.Parent.Database,
			Schema: req.Parent.Schema, Name: name, Parent: req.Parent.Name, OID: uint32(id)})
	}
	return catalogPageExact(ctx, db, q, args, rows, out, total, limit, offset)
}

type catalogColumn struct {
	info      core.ColumnInfo
	detail    string
	rawType   string
	generated bool
}

func (a *Adapter) columns(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	cols, page, err := readColumns(ctx, db, req, limit, offset)
	if err != nil {
		return nil, core.Paging{}, err
	}
	entries := make([]browse.ExplorerEntry, 0, len(cols))
	for _, col := range cols {
		entries = append(entries, browse.ExplorerEntry{Kind: browse.ExplorerColumn, Database: req.Parent.Database,
			Schema: col.info.Schema, Parent: col.info.Table, ParentOID: req.Parent.OID, Name: col.info.Name, OID: uint32(col.info.Position), Ordinal: uint32(col.info.Position), Detail: col.detail})
	}
	return entries, page, nil
}

func readColumns(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, limit, offset int) ([]catalogColumn, core.Paging, error) {
	ident := quoteIdent(req.Parent.Database)
	q := `SELECT c.name, c.column_id, ty.name, c.is_nullable, c.is_identity, c.max_length,
       c.precision, c.scale, COALESCE(dc.definition, N''), COALESCE(cc.definition, N''),
       COALESCE(CONVERT(nvarchar(100), ic.seed_value), N''),
       COALESCE(CONVERT(nvarchar(100), ic.increment_value), N''), COUNT_BIG(*) OVER()
FROM ` + ident + `.sys.columns c
JOIN ` + ident + `.sys.types ty ON ty.user_type_id = c.user_type_id
JOIN ` + ident + `.sys.objects o ON o.object_id = c.object_id
JOIN ` + ident + `.sys.schemas s ON s.schema_id = o.schema_id
LEFT JOIN ` + ident + `.sys.default_constraints dc ON dc.object_id = c.default_object_id
LEFT JOIN ` + ident + `.sys.computed_columns cc ON cc.object_id = c.object_id AND cc.column_id = c.column_id
LEFT JOIN ` + ident + `.sys.identity_columns ic ON ic.object_id = c.object_id AND ic.column_id = c.column_id
WHERE c.object_id = OBJECT_ID(@qualified)
  AND ` + catalogColumnAccess(req.Parent.Database, "s", "o", "c") + ``
	args := []any{sql.Named("qualified", qualifiedObject(req.Parent)), sql.Named("offset", offset), sql.Named("limit", limit)}
	if req.Parent.OID != 0 {
		q += " AND c.object_id = @objectID"
		args = append(args, sql.Named("objectID", int32(req.Parent.OID)))
	}
	if req.Search != "" {
		q += ` AND c.name LIKE @pattern ESCAPE @escape`
		args = append(args, likePatternArgs(req.Search)...)
	}
	q += " ORDER BY c.column_id OFFSET @offset ROWS FETCH NEXT @limit ROWS ONLY"
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer rows.Close()
	var out []catalogColumn
	var total int64
	for rows.Next() {
		var name, typeName, def, computed, seed, increment string
		var id, maxLen, precision, scale int64
		var nullable, identity bool
		if err := rows.Scan(&name, &id, &typeName, &nullable, &identity, &maxLen, &precision, &scale,
			&def, &computed, &seed, &increment, &total); err != nil {
			return nil, core.Paging{}, err
		}
		displayType := columnType(typeName, maxLen, precision, scale)
		detail := displayType
		if identity && seed != "" && increment != "" {
			detail += " IDENTITY(" + seed + ", " + increment + ")"
		}
		if nullable {
			detail += " NULL"
		} else {
			detail += " NOT NULL"
		}
		if def != "" {
			detail += " DEFAULT " + def
		}
		if computed != "" {
			detail = "AS " + computed
		}
		out = append(out, catalogColumn{
			info: core.ColumnInfo{Schema: req.Parent.Schema, Table: req.Parent.Name, Name: name,
				Position: int(id), TypeName: displayType, Nullable: nullable, Default: def},
			detail: detail, rawType: typeName, generated: computed != "",
		})
		if computed != "" {
			out[len(out)-1].info.Default = computed
		}
	}
	return catalogPageExact(ctx, db, q, args, rows, out, total, limit, offset)
}

func columnType(name string, length, precision, scale int64) string {
	switch name {
	case "nchar", "nvarchar":
		if length >= 0 {
			length /= 2
		}
		fallthrough
	case "char", "varchar", "binary", "varbinary":
		if length < 0 {
			return name + "(max)"
		}
		return fmt.Sprintf("%s(%d)", name, length)
	case "decimal", "numeric":
		return fmt.Sprintf("%s(%d,%d)", name, precision, scale)
	case "time", "datetime2", "datetimeoffset":
		return fmt.Sprintf("%s(%d)", name, scale)
	}
	return name
}

func (a *Adapter) indexes(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	ident := quoteIdent(req.Parent.Database)
	q := `SELECT i.name, i.index_id, i.type_desc, i.is_unique, i.is_primary_key, COUNT_BIG(*) OVER()
FROM ` + ident + `.sys.indexes i
JOIN ` + ident + `.sys.objects o ON o.object_id = i.object_id
JOIN ` + ident + `.sys.schemas s ON s.schema_id = o.schema_id
WHERE i.object_id = OBJECT_ID(@qualified) AND i.name IS NOT NULL
  AND ` + catalogRelationAccess(req.Parent.Database, ident, "s", "o")
	args := []any{sql.Named("qualified", qualifiedObject(req.Parent)), sql.Named("offset", offset), sql.Named("limit", limit)}
	if req.Search != "" {
		q += ` AND i.name LIKE @pattern ESCAPE @escape`
		args = append(args, likePatternArgs(req.Search)...)
	}
	q += " ORDER BY i.index_id OFFSET @offset ROWS FETCH NEXT @limit ROWS ONLY"
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer rows.Close()
	var out []browse.ExplorerEntry
	var total int64
	for rows.Next() {
		var name, typeDesc string
		var id int64
		var unique, primary bool
		if err := rows.Scan(&name, &id, &typeDesc, &unique, &primary, &total); err != nil {
			return nil, core.Paging{}, err
		}
		detail := typeDesc
		if primary {
			detail += " · 主键"
		} else if unique {
			detail += " · 唯一"
		}
		out = append(out, browse.ExplorerEntry{Kind: browse.ExplorerIndex, Database: req.Parent.Database,
			Schema: req.Parent.Schema, Name: name, Parent: req.Parent.Name, ParentOID: req.Parent.OID, OID: uint32(id), Detail: detail})
	}
	return catalogPageExact(ctx, db, q, args, rows, out, total, limit, offset)
}

func (a *Adapter) constraints(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	ident := quoteIdent(req.Parent.Database)
	q := `SELECT k.name, k.object_id, k.type_desc, COUNT_BIG(*) OVER()
FROM (
  SELECT name, object_id, type_desc, parent_object_id FROM ` + ident + `.sys.objects
  WHERE type IN ('PK','UQ','F','C','D')
) k
JOIN ` + ident + `.sys.objects o ON o.object_id = k.parent_object_id
JOIN ` + ident + `.sys.schemas s ON s.schema_id = o.schema_id
WHERE k.parent_object_id = OBJECT_ID(@qualified)
  AND ` + catalogRelationAccess(req.Parent.Database, ident, "s", "o")
	args := []any{sql.Named("qualified", qualifiedObject(req.Parent)), sql.Named("offset", offset), sql.Named("limit", limit)}
	if req.Search != "" {
		q += ` AND k.name LIKE @pattern ESCAPE @escape`
		args = append(args, likePatternArgs(req.Search)...)
	}
	q += " ORDER BY k.name OFFSET @offset ROWS FETCH NEXT @limit ROWS ONLY"
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer rows.Close()
	var out []browse.ExplorerEntry
	var total int64
	for rows.Next() {
		var name, typeDesc string
		var id int64
		if err := rows.Scan(&name, &id, &typeDesc, &total); err != nil {
			return nil, core.Paging{}, err
		}
		out = append(out, browse.ExplorerEntry{Kind: browse.ExplorerConstraint, Database: req.Parent.Database,
			Schema: req.Parent.Schema, Name: name, Parent: req.Parent.Name, ParentOID: req.Parent.OID, OID: uint32(id), Detail: typeDesc})
	}
	return catalogPageExact(ctx, db, q, args, rows, out, total, limit, offset)
}

func (a *Adapter) partitions(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	ident := quoteIdent(req.Parent.Database)
	q := `SELECT CONVERT(varchar(20), p.partition_number), p.partition_number, CONVERT(varchar(20), p.rows), COUNT_BIG(*) OVER()
FROM ` + ident + `.sys.partitions p
JOIN ` + ident + `.sys.objects o ON o.object_id = p.object_id
JOIN ` + ident + `.sys.schemas s ON s.schema_id = o.schema_id
WHERE p.object_id = OBJECT_ID(@qualified) AND p.index_id IN (0,1)
  AND ` + catalogRelationAccess(req.Parent.Database, ident, "s", "o")
	args := []any{sql.Named("qualified", qualifiedObject(req.Parent)), sql.Named("offset", offset), sql.Named("limit", limit)}
	q += " ORDER BY p.partition_number OFFSET @offset ROWS FETCH NEXT @limit ROWS ONLY"
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer rows.Close()
	var out []browse.ExplorerEntry
	var total int64
	for rows.Next() {
		var label string
		var number, rowCount int64
		if err := rows.Scan(&label, &number, &rowCount, &total); err != nil {
			return nil, core.Paging{}, err
		}
		out = append(out, browse.ExplorerEntry{Kind: browse.ExplorerPartition, Database: req.Parent.Database,
			Schema: req.Parent.Schema, Name: "分区 " + label, Parent: req.Parent.Name, ParentOID: req.Parent.OID,
			OID: uint32(number), Detail: fmt.Sprintf("%d 行", rowCount)})
	}
	return catalogPageExact(ctx, db, q, args, rows, out, total, limit, offset)
}

func catalogPage[T any](rows *sql.Rows, entries []T, total int64, limit, offset int) ([]T, core.Paging, error) {
	if err := rows.Err(); err != nil {
		return nil, core.Paging{}, err
	}
	return entries, core.Paging{Limit: limit, Offset: offset, Total: total}, nil
}

func catalogPageExact[T any](ctx context.Context, db *sql.DB, query string, args []any, rows *sql.Rows, entries []T, total int64, limit, offset int) ([]T, core.Paging, error) {
	entries, page, err := catalogPage(rows, entries, total, limit, offset)
	if err != nil || len(entries) != 0 || offset == 0 {
		return entries, page, err
	}
	if order := strings.LastIndex(query, " ORDER BY "); order >= 0 {
		query = query[:order]
	}
	countArgs := make([]any, 0, len(args))
	for _, arg := range args {
		if named, ok := arg.(sql.NamedArg); ok && (named.Name == "offset" || named.Name == "limit") {
			continue
		}
		countArgs = append(countArgs, arg)
	}
	base := catalogCountSource(query)
	var exact int64
	if err := db.QueryRowContext(ctx, "SELECT COUNT_BIG(*) FROM ("+base+") AS catalog_rows", countArgs...).Scan(&exact); err != nil {
		return nil, core.Paging{}, err
	}
	page.Total = exact
	return entries, page, nil
}

func catalogCountSource(query string) string {
	depth := 0
	for i := 0; i < len(query); i++ {
		switch query[i] {
		case '(':
			depth++
		case ')':
			depth--
		default:
			if depth == 0 && i+5 <= len(query) && strings.EqualFold(query[i:i+5], "FROM ") {
				return "SELECT 1 AS catalog_present " + query[i:]
			}
		}
	}
	return query
}

// QuoteIdentifier 用 T-SQL 方括号转义标识符。
func QuoteIdentifier(name string) string {
	return "[" + strings.ReplaceAll(name, "]", "]]") + "]"
}

func quoteIdent(name string) string { return QuoteIdentifier(name) }

func qualifiedObject(entry browse.ExplorerEntry) string {
	return quoteIdent(entry.Database) + "." + quoteIdent(entry.Schema) + "." + quoteIdent(entry.Name)
}

// classify 把驱动错误映射为 OpsTool 的错误类别；文案不包含凭据。
func classify(err error, stage string, secrets core.Secrets) *core.Error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	var se msdriver.Error
	var ptr *msdriver.Error
	if errors.As(err, &ptr) && ptr != nil {
		se = *ptr
	}
	kind := core.ErrInternal
	if ptr != nil || errors.As(err, &se) {
		chain := se.All
		if len(chain) == 0 {
			chain = []msdriver.Error{se}
		}
		var out strings.Builder
		for i, item := range chain {
			if i > 0 {
				out.WriteByte('\n')
			}
			fmt.Fprintf(&out, "SQL Server 错误 %d（第 %d 行）：%s", item.Number, item.LineNo, item.Message)
			if kind == core.ErrInternal {
				kind = sqlServerErrorKind(item.Number)
			}
		}
		msg = out.String()
	}
	if kind == core.ErrInternal {
		kind = classifyFallback(err, msg)
	}
	for _, secret := range secrets {
		if secret != "" {
			msg = strings.ReplaceAll(msg, secret, "***")
		}
	}
	return core.NewError(kind, stage, msg, err)
}

func sqlServerErrorKind(number int32) core.ErrorKind {
	switch number {
	case 102, 105, 137, 156, 170, 201, 207, 208, 209, 241, 245, 248, 260, 512, 515, 547,
		2601, 2627, 2628, 4104, 8114, 8115, 8120, 8134, 8152:
		return core.ErrInvalid
	case 911, 916, 4060:
		return core.ErrNotFound
	case 18452, 18456, 18470:
		return core.ErrAuth
	case 229, 230, 262, 297, 300, 15247:
		return core.ErrPermission
	case 1205, 1222:
		return core.ErrTimeout
	}
	return core.ErrInternal
}

func classifyFallback(err error, msg string) core.ErrorKind {
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "invalid object name"), strings.Contains(lower, "invalid column name"),
		strings.Contains(lower, "incorrect syntax"), strings.Contains(lower, "syntax error"),
		strings.Contains(lower, "must declare"), strings.Contains(lower, "not found"):
		return core.ErrInvalid
	case strings.Contains(lower, "cannot open database"), strings.Contains(lower, "4060"),
		strings.Contains(lower, "not able to access the database"), strings.Contains(lower, "916"):
		return core.ErrNotFound
	case strings.Contains(lower, "1205"), strings.Contains(lower, "deadlock"):
		return core.ErrTimeout
	case errors.Is(err, context.Canceled):
		return core.ErrCanceled
	case errors.Is(err, context.DeadlineExceeded):
		return core.ErrTimeout
	case strings.Contains(lower, "login failed"), strings.Contains(lower, "18456"):
		return core.ErrAuth
	case strings.Contains(lower, "permission"), strings.Contains(lower, "229"), strings.Contains(lower, "230"):
		return core.ErrPermission
	case strings.Contains(lower, "timeout"), strings.Contains(lower, "deadline exceeded"):
		return core.ErrTimeout
	case strings.Contains(lower, "could not open a connection"), strings.Contains(lower, "tcp"), strings.Contains(lower, "no such host"):
		return core.ErrAddress
	case strings.Contains(lower, "tls"), strings.Contains(lower, "certificate"):
		return core.ErrTLS
	}
	return core.ErrInternal
}

// 以下四个方法实现 core.CatalogReader：供补全/对象详情等既有路径复用，
// 与 Explore 共用同一批只读 sys.* 查询与分页语义。
func (a *Adapter) Databases(ctx context.Context, t core.Target, s core.Secrets, page core.Paging) ([]core.DatabaseInfo, core.Paging, error) {
	entries, p, err := a.Explore(ctx, t, s, browse.ExplorerRequest{Kind: browse.ExplorerDatabase}, page)
	if err != nil {
		return nil, core.Paging{}, err
	}
	out := make([]core.DatabaseInfo, 0, len(entries))
	for _, e := range entries {
		out = append(out, core.DatabaseInfo{Name: e.Name})
	}
	return out, p, nil
}

func (a *Adapter) Schemas(ctx context.Context, t core.Target, s core.Secrets, database string, page core.Paging) ([]core.SchemaInfo, core.Paging, error) {
	entries, p, err := a.Explore(ctx, t, s, browse.ExplorerRequest{Kind: browse.ExplorerSchema, Parent: browse.ExplorerEntry{Database: database}}, page)
	if err != nil {
		return nil, core.Paging{}, err
	}
	out := make([]core.SchemaInfo, 0, len(entries))
	for _, e := range entries {
		out = append(out, core.SchemaInfo{Name: e.Name})
	}
	return out, p, nil
}

func (a *Adapter) Relations(ctx context.Context, t core.Target, s core.Secrets, database, schema string, page core.Paging) ([]core.RelationInfo, core.Paging, error) {
	parent := browse.ExplorerEntry{Database: database, Schema: schema}
	db, err := open(ctx, t, s)
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer db.Close()
	entries, p, err := a.objects(ctx, db, browse.ExplorerRequest{Parent: parent}, "", "", "", max(page.Limit, 1), max(page.Offset, 0))
	if err != nil {
		return nil, core.Paging{}, classify(err, "mssql.relations", s)
	}
	out := make([]core.RelationInfo, 0, len(entries))
	for _, e := range entries {
		kind := core.RelationTable
		if e.Kind == browse.ExplorerView {
			kind = core.RelationView
		}
		out = append(out, core.RelationInfo{Schema: e.Schema, Name: e.Name, Kind: kind})
	}
	return out, p, nil
}

func (a *Adapter) Columns(ctx context.Context, t core.Target, s core.Secrets, database, schema, relation string, page core.Paging) ([]core.ColumnInfo, core.Paging, error) {
	ref := browse.ObjectRef{AssetID: t.AssetID, Driver: t.Driver, Database: database, Schema: schema, Relation: relation, Kind: browse.ObjectTable}
	result, err := a.ColumnsForRef(ctx, t, s, ref, page)
	if err != nil {
		return nil, core.Paging{}, err
	}
	out := make([]core.ColumnInfo, 0, len(result.Columns))
	for _, col := range result.Columns {
		out = append(out, col.ColumnInfo)
	}
	return out, result.Page, nil
}

func (a *Adapter) ColumnsForRef(ctx context.Context, t core.Target, s core.Secrets, ref browse.ObjectRef, page core.Paging) (browse.ColumnPage, error) {
	db, err := open(ctx, t, s)
	if err != nil {
		return browse.ColumnPage{}, err
	}
	defer db.Close()
	parent := browse.ExplorerEntry{Database: ref.Database, Schema: ref.Schema, Name: ref.Relation, OID: ref.OID}
	cols, p, err := readColumns(ctx, db, browse.ExplorerRequest{Parent: parent}, max(page.Limit, 1), max(page.Offset, 0))
	if err != nil {
		return browse.ColumnPage{}, classify(err, "mssql.columns", s)
	}
	result := browse.ColumnPage{Object: ref, Page: p}
	for _, col := range cols {
		result.Columns = append(result.Columns, browse.ColumnDetail{Object: ref, ColumnInfo: col.info,
			RawTypeName: col.rawType, BaseTypeName: col.rawType, Generated: col.generated})
	}
	return result, nil
}

var (
	_ core.Dialer                  = (*Adapter)(nil)
	_ core.CatalogReader           = (*Adapter)(nil)
	_ browse.ExplorerCatalogReader = (*Adapter)(nil)
	_ browse.ColumnCatalogReader   = (*Adapter)(nil)
)

// StreamQuery 以游标方式逐行读取查询结果（供全表流式导出）。
func (a *Adapter) StreamQuery(ctx context.Context, t core.Target, s core.Secrets, sql string, fn func(cols []string, row []string) error) (int, error) {
	if fn == nil {
		return a.StreamQueryWithHeader(ctx, t, s, sql, nil, nil)
	}
	return a.StreamQueryWithHeader(ctx, t, s, sql, nil, func(cols []string, row core.Row) error {
		text := make([]string, len(row))
		for i, cell := range row {
			text[i] = cell.Text
		}
		return fn(cols, text)
	})
}

// StreamQueryWithHeader delivers metadata even when a SELECT returns zero rows.
// A nil row callback reads only the header. Cells preserve the distinction between SQL NULL and empty text.
func (a *Adapter) StreamQueryWithHeader(ctx context.Context, t core.Target, s core.Secrets, sql string,
	header func([]string) error, fn func(cols []string, row core.Row) error) (int, error) {
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return 0, err
	}
	rows, err := db.QueryContext(ctx, sql)
	if err != nil {
		return 0, classify(err, "mssql.stream", s)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return 0, err
	}

	if header != nil {
		if err := header(cols); err != nil {
			return 0, err
		}
	}
	if fn == nil {
		return 0, rows.Err()
	}
	count := 0
	raw := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range raw {
		ptrs[i] = &raw[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return count, classify(err, "mssql.stream", s)
		}
		row := make(core.Row, len(raw))
		for i, v := range raw {
			row[i].Value = v
			switch x := v.(type) {
			case nil:
			case []byte:
				row[i].Text = string(x)
			default:
				row[i].Text = fmt.Sprint(x)
			}
		}
		if err := fn(cols, row); err != nil {
			return count, err
		}
		count++
	}
	return count, rows.Err()
}

// ImportRows 事务批量参数化导入（SQL Server @pN 占位符）。
func (a *Adapter) ImportRows(ctx context.Context, t core.Target, s core.Secrets, qualified string, columns []string, rows [][]string, batch int, useTx bool, continueOnError bool, progress func(done, skipped int, msg string)) (int, error) {
	if len(columns) == 0 || len(columns) > datatransfer.ParamsLimit(string(t.Driver))-100 {
		return 0, core.NewError(core.ErrInvalid, "mssql.import", "导入列数超过参数预算", nil)
	}
	if continueOnError {
		return 0, core.NewError(core.ErrInvalid, "mssql.import", "continueOnError 无法保证跳过结果，已拒绝", nil)
	}
	if batch < 1 {
		batch = 500
	}
	batch = datatransfer.BatchRowsForParams(len(columns), string(t.Driver), batch)
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return 0, classifyImportError(err, "mssql.import.open", s)
	}
	var tx *sql.Tx
	if useTx {
		tx, err = db.BeginTx(context.WithoutCancel(ctx), nil)
		if err != nil {
			return 0, classifyImportError(err, "mssql.import.begin", s)
		}
	}
	written, skipped := 0, 0
	for start := 0; start < len(rows); start += batch {
		end := min(len(rows), start+batch)
		var b strings.Builder
		b.WriteString("INSERT INTO " + qualified + " (")
		for i, col := range columns {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString("[" + strings.ReplaceAll(col, "]", "]]") + "]")
		}
		b.WriteString(") VALUES ")
		args := make([]any, 0, (end-start)*len(columns))
		argN := 1
		for r := start; r < end; r++ {
			if r > start {
				b.WriteString(", ")
			}
			b.WriteString("(")
			for ci := range columns {
				if ci > 0 {
					b.WriteString(", ")
				}
				b.WriteString(fmt.Sprintf("@p%d", argN))
				argN++
				v := ""
				if ci < len(rows[r]) {
					v = rows[r][ci]
				}
				if v == "" {
					args = append(args, nil)
				} else {
					args = append(args, v)
				}
			}
			b.WriteString(")")
		}
		var execErr error
		if tx != nil {
			_, execErr = tx.ExecContext(ctx, b.String(), args...)
		} else {
			_, execErr = db.ExecContext(ctx, b.String(), args...)
		}
		if execErr != nil {
			skipped += end - start
			if progress != nil {
				progress(written, skipped, "批次写入失败")
			}
			if tx != nil {
				if rollbackErr := tx.Rollback(); rollbackErr != nil {
					return written, core.NewError(core.ErrState, "mssql.import.rollback", "回滚结果未知，请独立核对目标表", rollbackErr)
				}
			}
			return written, classifyImportError(execErr, "mssql.import.exec", s)
		}
		written += end - start
		if progress != nil {
			progress(written, skipped, "")
		}
	}
	if tx != nil {
		if err := tx.Commit(); err != nil {
			return written, core.NewError(core.ErrState, "mssql.import.commit", "提交结果未知，请独立核对目标表", err)
		}
	}
	return written, nil
}
