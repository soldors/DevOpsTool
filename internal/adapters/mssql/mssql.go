// Package mssql 提供 SQL Server 2019+ 的只读目录探索（sys.*）与连接测试。
//
// 范围：仅 SELECT 系统目录；不执行 DDL/DML，不改服务配置，不读取业务表数据。
// 协议：默认 TCP，若 host 形如 np:\\.\pipe\... 或 \\.\pipe\... 则走命名管道（本机默认实例）。
package mssql

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "github.com/microsoft/go-mssqldb" // sqlserver 驱动（纯 Go，无 cgo）

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

// Adapter 是 SQL Server 只读目录适配器（实现 connect.Dialer 与 browse.ExplorerCatalogReader）。
type Adapter struct{}

// New 返回只读适配器。
func New() *Adapter { return &Adapter{} }

const driverName = "sqlserver"

// ConnString 由目标与凭据构造 go-mssqldb 连接串；凭据只进入连接串，不进日志。
func ConnString(t core.Target, s core.Secrets) (string, error) {
	host := strings.TrimSpace(t.Host)
	if host == "" {
		return "", core.NewError(core.ErrInvalid, "mssql.config", "主机或实例名不能为空", nil)
	}
	server := host
	lower := strings.ToLower(host)
	switch {
	case strings.HasPrefix(lower, "np:"):
		// 已是命名管道前缀，原样使用。
	case strings.Contains(host, `\\.\pipe\`) || strings.Contains(host, `\pipe\`):
		server = "np:" + host
	default:
		port := t.Port
		if port <= 0 {
			port = 1433
		}
		if port > 65535 {
			return "", core.NewError(core.ErrInvalid, "mssql.config", "端口必须在 1-65535 之间", nil)
		}
		server = fmt.Sprintf("tcp:%s,%d", host, port)
	}
	user := t.ConnectUser
	if user == "" {
		user = s["username"]
	}
	if user == "" {
		return "", core.NewError(core.ErrInvalid, "mssql.config", "缺少 SQL Server 用户名", nil)
	}
	password := s["password"]
	db := t.Database
	if strings.TrimSpace(db) == "" {
		db = "master"
	}
	encrypt, trust := tlsOptions(t.TLSMode)
	return fmt.Sprintf("server=%s;user id=%s;password=%s;database=%s;encrypt=%s;TrustServerCertificate=%s;connection timeout=8;app name=OpsTool;ApplicationIntent=ReadOnly",
		server, user, password, db, encrypt, trust), nil
}

// tlsOptions 把 OpsTool 的 TLSMode 映射到驱动参数；默认按“优先加密但不校验证书”处理，
// 只有显式 verify-full 才校验证书链。命名管道不受该选项影响。
func tlsOptions(mode string) (encrypt, trust string) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "disable":
		return "disable", "true"
	case "require", "verify-ca":
		return "true", "true"
	case "verify-full":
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
	db, err := sql.Open(driverName, dsn)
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

// Ping 实现 core.Dialer：只读探测版本、当前库与服务器权限。
func (a *Adapter) Ping(ctx context.Context, t core.Target, s core.Secrets) (core.ServerInfo, error) {
	started := time.Now()
	db, err := open(ctx, t, s)
	if err != nil {
		return core.ServerInfo{}, err
	}
	defer db.Close()
	var version, database, serverName string
	if err := db.QueryRowContext(ctx, "SELECT @@VERSION, DB_NAME(), ISNULL(SERVERPROPERTY('ServerName'), '')").
		Scan(&version, &database, &serverName); err != nil {
		return core.ServerInfo{}, classify(err, "mssql.version", s)
	}
	var control int64
	permission := core.PermissionReadOnly
	if err := db.QueryRowContext(ctx, "SELECT CASE WHEN HAS_PERMS_BY_NAME(NULL, NULL, 'CONTROL SERVER') = 1 THEN 1 ELSE 0 END").Scan(&control); err == nil && control == 1 {
		// 即使账号具备管理权限，本工具仍只执行只读查询。
		permission = core.PermissionReadWrite
	}
	return core.ServerInfo{Version: strings.TrimSpace(firstLine(version)), Elapsed: time.Since(started),
		Permission: permission, Database: database, ServerHost: serverName, TLSUsed: false}, nil
}

func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return s[:i]
	}
	return s
}

// Explore 实现 browse.ExplorerCatalogReader：按节点类型返回一页目录行。
func (a *Adapter) Explore(ctx context.Context, target core.Target, secrets core.Secrets, req browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	db, err := open(ctx, target, secrets)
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
	case browse.ExplorerColumn:
		entries, page, err = a.columns(ctx, db, req, limit, offset)
	case browse.ExplorerIndex:
		entries, page, err = a.indexes(ctx, db, req, limit, offset)
	case browse.ExplorerConstraint:
		entries, page, err = a.constraints(ctx, db, req, limit, offset)
	case browse.ExplorerPartition:
		entries, page, err = a.partitions(ctx, db, req, limit, offset)
	default:
		return nil, core.Paging{}, core.NewError(core.ErrInvalid, "mssql.explore", "不支持的目录节点类型", nil)
	}
	if err != nil {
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

// likePattern 把搜索词转成参数化的 LIKE 模式（转义 % _ [ ]）。
func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`, `[`, `\[`, `]`, `\]`)
	return "%" + r.Replace(q) + "%"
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
	return out, pageOf(rows, out, total, limit, offset), nil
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
	return out, pageOf(rows, out, total, limit, offset), nil
}

func (a *Adapter) objects(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, typeCode string, kind browse.ExplorerKind, rel browse.ObjectKind, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	ident := quoteIdent(req.Parent.Database)
	q := `SELECT o.name, o.object_id, COUNT_BIG(*) OVER() FROM ` + ident + `.sys.objects o
JOIN ` + ident + `.sys.schemas s ON s.schema_id = o.schema_id
WHERE o.type = @type AND s.name = @schema AND o.is_ms_shipped = 0`
	args := []any{sql.Named("type", typeCode), sql.Named("schema", req.Parent.Schema), sql.Named("offset", offset), sql.Named("limit", limit)}
	if req.Search != "" {
		q += ` AND o.name LIKE @pattern ESCAPE '\'`
		args = append(args, sql.Named("pattern", likePattern(req.Search)))
	}
	q += " ORDER BY o.name OFFSET @offset ROWS FETCH NEXT @limit ROWS ONLY"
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
		out = append(out, browse.ExplorerEntry{Kind: kind, RelationKind: rel, Database: req.Parent.Database,
			Schema: req.Parent.Schema, Name: name, Parent: req.Parent.Name, OID: uint32(id)})
	}
	return out, pageOf(rows, out, total, limit, offset), nil
}

func (a *Adapter) functions(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	ident := quoteIdent(req.Parent.Database)
	q := `SELECT o.name, o.object_id, o.type, COUNT_BIG(*) OVER() FROM ` + ident + `.sys.objects o
JOIN ` + ident + `.sys.schemas s ON s.schema_id = o.schema_id
WHERE o.type IN ('FN','IF','TF','FS','FT','AF') AND s.name = @schema AND o.is_ms_shipped = 0`
	args := []any{sql.Named("schema", req.Parent.Schema), sql.Named("offset", offset), sql.Named("limit", limit)}
	if req.Search != "" {
		q += ` AND o.name LIKE @pattern ESCAPE '\'`
		args = append(args, sql.Named("pattern", likePattern(req.Search)))
	}
	q += " ORDER BY o.name OFFSET @offset ROWS FETCH NEXT @limit ROWS ONLY"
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
	return out, pageOf(rows, out, total, limit, offset), nil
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
	q := `SELECT t.name, t.object_id, COUNT_BIG(*) OVER() FROM ` + ident + `.sys.triggers t
WHERE t.parent_id = OBJECT_ID(@qualified)`
	args := []any{sql.Named("qualified", req.Parent.Schema+"."+req.Parent.Name), sql.Named("offset", offset), sql.Named("limit", limit)}
	if req.Search != "" {
		q += ` AND t.name LIKE @pattern ESCAPE '\'`
		args = append(args, sql.Named("pattern", likePattern(req.Search)))
	}
	q += " ORDER BY t.name OFFSET @offset ROWS FETCH NEXT @limit ROWS ONLY"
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
		out = append(out, browse.ExplorerEntry{Kind: browse.ExplorerTrigger, Database: req.Parent.Database,
			Schema: req.Parent.Schema, Name: name, Parent: req.Parent.Name, OID: uint32(id)})
	}
	return out, pageOf(rows, out, total, limit, offset), nil
}

func (a *Adapter) sequences(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	ident := quoteIdent(req.Parent.Database)
	q := `SELECT q.name, q.object_id, COUNT_BIG(*) OVER() FROM ` + ident + `.sys.sequences q
JOIN ` + ident + `.sys.schemas s ON s.schema_id = q.schema_id
WHERE s.name = @schema`
	args := []any{sql.Named("schema", req.Parent.Schema), sql.Named("offset", offset), sql.Named("limit", limit)}
	if req.Search != "" {
		q += ` AND q.name LIKE @pattern ESCAPE '\'`
		args = append(args, sql.Named("pattern", likePattern(req.Search)))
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
	return out, pageOf(rows, out, total, limit, offset), nil
}

func (a *Adapter) columns(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	ident := quoteIdent(req.Parent.Database)
	q := `SELECT c.name, c.column_id, TYPE_NAME(c.user_type_id), c.is_nullable, c.is_identity, c.max_length, COUNT_BIG(*) OVER()
FROM ` + ident + `.sys.columns c
WHERE c.object_id = OBJECT_ID(@qualified)`
	args := []any{sql.Named("qualified", req.Parent.Schema+"."+req.Parent.Name), sql.Named("offset", offset), sql.Named("limit", limit)}
	if req.Search != "" {
		q += ` AND c.name LIKE @pattern ESCAPE '\'`
		args = append(args, sql.Named("pattern", likePattern(req.Search)))
	}
	q += " ORDER BY c.column_id OFFSET @offset ROWS FETCH NEXT @limit ROWS ONLY"
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, core.Paging{}, err
	}
	defer rows.Close()
	var out []browse.ExplorerEntry
	var total int64
	for rows.Next() {
		var name, typeName string
		var id, nullable, identity, maxLen int64
		if err := rows.Scan(&name, &id, &typeName, &nullable, &identity, &maxLen, &total); err != nil {
			return nil, core.Paging{}, err
		}
		detail := typeName
		if nullable == 1 {
			detail += " NULL"
		} else {
			detail += " NOT NULL"
		}
		if identity == 1 {
			detail += " IDENTITY"
		}
		out = append(out, browse.ExplorerEntry{Kind: browse.ExplorerColumn, Database: req.Parent.Database,
			Schema: req.Parent.Schema, Name: name, Parent: req.Parent.Name, OID: uint32(id), Detail: detail})
	}
	return out, pageOf(rows, out, total, limit, offset), nil
}

func (a *Adapter) indexes(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	ident := quoteIdent(req.Parent.Database)
	q := `SELECT i.name, i.index_id, i.type_desc, i.is_unique, i.is_primary_key, COUNT_BIG(*) OVER()
FROM ` + ident + `.sys.indexes i WHERE i.object_id = OBJECT_ID(@qualified) AND i.name IS NOT NULL`
	args := []any{sql.Named("qualified", req.Parent.Schema+"."+req.Parent.Name), sql.Named("offset", offset), sql.Named("limit", limit)}
	if req.Search != "" {
		q += ` AND i.name LIKE @pattern ESCAPE '\'`
		args = append(args, sql.Named("pattern", likePattern(req.Search)))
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
		var id, unique, primary int64
		if err := rows.Scan(&name, &id, &typeDesc, &unique, &primary, &total); err != nil {
			return nil, core.Paging{}, err
		}
		detail := typeDesc
		if primary == 1 {
			detail += " · 主键"
		} else if unique == 1 {
			detail += " · 唯一"
		}
		out = append(out, browse.ExplorerEntry{Kind: browse.ExplorerIndex, Database: req.Parent.Database,
			Schema: req.Parent.Schema, Name: name, Parent: req.Parent.Name, OID: uint32(id), Detail: detail})
	}
	return out, pageOf(rows, out, total, limit, offset), nil
}

func (a *Adapter) constraints(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	ident := quoteIdent(req.Parent.Database)
	q := `SELECT k.name, k.object_id, k.type_desc, COUNT_BIG(*) OVER()
FROM (
  SELECT name, object_id, type_desc, parent_object_id FROM ` + ident + `.sys.key_constraints
  UNION ALL
  SELECT name, object_id, type_desc, parent_object_id FROM ` + ident + `.sys.foreign_keys
) k WHERE k.parent_object_id = OBJECT_ID(@qualified)`
	args := []any{sql.Named("qualified", req.Parent.Schema+"."+req.Parent.Name), sql.Named("offset", offset), sql.Named("limit", limit)}
	if req.Search != "" {
		q += ` AND k.name LIKE @pattern ESCAPE '\'`
		args = append(args, sql.Named("pattern", likePattern(req.Search)))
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
			Schema: req.Parent.Schema, Name: name, Parent: req.Parent.Name, OID: uint32(id), Detail: typeDesc})
	}
	return out, pageOf(rows, out, total, limit, offset), nil
}

func (a *Adapter) partitions(ctx context.Context, db *sql.DB, req browse.ExplorerRequest, limit, offset int) ([]browse.ExplorerEntry, core.Paging, error) {
	ident := quoteIdent(req.Parent.Database)
	q := `SELECT CONVERT(varchar(20), p.partition_number), p.partition_number, CONVERT(varchar(20), p.rows), COUNT_BIG(*) OVER()
FROM ` + ident + `.sys.partitions p WHERE p.object_id = OBJECT_ID(@qualified) AND p.index_id IN (0,1)`
	args := []any{sql.Named("qualified", req.Parent.Schema+"."+req.Parent.Name), sql.Named("offset", offset), sql.Named("limit", limit)}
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
			Schema: req.Parent.Schema, Name: "分区 " + label, Parent: req.Parent.Name,
			OID: uint32(number), Detail: fmt.Sprintf("%d 行", rowCount)})
	}
	return out, pageOf(rows, out, total, limit, offset), nil
}

// pageOf 把本页结果折算成 core.Paging（Total 来自 COUNT_BIG() OVER()）。
func pageOf(rows *sql.Rows, entries []browse.ExplorerEntry, total int64, limit, offset int) core.Paging {
	p := core.Paging{Limit: limit, Offset: offset, Total: total}
	if total < 0 {
		p.Total = int64(offset + len(entries))
	}
	if rows != nil && rows.Err() != nil {
		p.Total = int64(offset + len(entries))
	}
	return p
}

// quoteIdent 用 T-SQL 方括号转义标识符；库名来自系统目录，仍需转义以防注入。
func quoteIdent(name string) string {
	return "[" + strings.ReplaceAll(name, "]", "]]") + "]"
}

// classify 把驱动错误映射为 OpsTool 的错误类别；文案不包含凭据。
func classify(err error, stage string, secrets core.Secrets) *core.Error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	for _, secret := range secrets {
		if secret != "" {
			msg = strings.ReplaceAll(msg, secret, "***")
		}
	}
	kind := core.ErrInternal
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "login failed"), strings.Contains(lower, "18456"):
		kind = core.ErrAuth
	case strings.Contains(lower, "permission"), strings.Contains(lower, "229"), strings.Contains(lower, "230"):
		kind = core.ErrPermission
	case strings.Contains(lower, "timeout"), strings.Contains(lower, "deadline exceeded"):
		kind = core.ErrTimeout
	case strings.Contains(lower, "could not open a connection"), strings.Contains(lower, "tcp"), strings.Contains(lower, "no such host"):
		kind = core.ErrAddress
	case strings.Contains(lower, "tls"), strings.Contains(lower, "certificate"):
		kind = core.ErrTLS
	}
	return core.NewError(kind, stage, msg, err)
}

// 以下四个方法实现 core.CatalogReader：供补全/对象详情等既有路径复用，
// 与 Explore 共用同一批只读 sys.* 查询与分页语义。
func (a *Adapter) Databases(ctx context.Context, t core.Target, s core.Secrets, page core.Paging) ([]core.DatabaseInfo, core.Paging, error) {
	entries, p, err := a.Exploring(ctx, t, s, browse.ExplorerRequest{Kind: browse.ExplorerDatabase}, page)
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
	entries, p, err := a.Exploring(ctx, t, s, browse.ExplorerRequest{Kind: browse.ExplorerSchema, Parent: browse.ExplorerEntry{Database: database}}, page)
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
	entries, p, err := a.Exploring(ctx, t, s, browse.ExplorerRequest{Kind: browse.ExplorerTable, Parent: parent}, page)
	if err != nil {
		return nil, core.Paging{}, err
	}
	out := make([]core.RelationInfo, 0, len(entries))
	for _, e := range entries {
		out = append(out, core.RelationInfo{Schema: e.Schema, Name: e.Name, Kind: core.RelationTable})
	}
	return out, p, nil
}

func (a *Adapter) Columns(ctx context.Context, t core.Target, s core.Secrets, database, schema, relation string, page core.Paging) ([]core.ColumnInfo, core.Paging, error) {
	parent := browse.ExplorerEntry{Database: database, Schema: schema, Name: relation}
	entries, p, err := a.Exploring(ctx, t, s, browse.ExplorerRequest{Kind: browse.ExplorerColumn, Parent: parent}, page)
	if err != nil {
		return nil, core.Paging{}, err
	}
	out := make([]core.ColumnInfo, 0, len(entries))
	for i, e := range entries {
		out = append(out, core.ColumnInfo{Schema: e.Schema, Table: relation, Name: e.Name,
			TypeName: e.Detail, Nullable: strings.Contains(e.Detail, "NULL") && !strings.Contains(e.Detail, "NOT NULL"), Position: i + 1})
	}
	return out, p, nil
}

// Exploring 与 Explore 同义，供内部复用已打开连接的路径使用（这里重新打开，保证调用方简单）。
func (a *Adapter) Exploring(ctx context.Context, t core.Target, s core.Secrets, req browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	return a.Explore(ctx, t, s, req, page)
}

var (
	_ core.Dialer                  = (*Adapter)(nil)
	_ core.CatalogReader           = (*Adapter)(nil)
	_ browse.ExplorerCatalogReader = (*Adapter)(nil)
)
