package postgres

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"opstool/internal/core"
	"opstool/internal/core/datatransfer"
	"opstool/internal/core/sqltext"
)

// Pool 是常驻连接池句柄（对象树等批量读取使用）。
type Pool struct {
	pool    *pgxpool.Pool
	target  core.Target
	tlsUsed bool
}

// Close 释放连接池。取消中的 ctx 不影响关闭。
func (p *Pool) Close() { p.pool.Close() }

// TLSUsed 报告池是否启用 TLS。
func (p *Pool) TLSUsed() bool { return p.tlsUsed }

// Target 返回池绑定的目标快照。
func (p *Pool) Target() core.Target { return p.target }

// Conn 暴露底层连接，供 CatalogReader（G06）使用。
func (p *Pool) Conn(ctx context.Context) (*pgxpool.Conn, error) {
	return p.pool.Acquire(ctx)
}

// OpenPool 建立常驻连接池并初始化只读会话模板。
func (a *Adapter) OpenPool(ctx context.Context, t core.Target, s core.Secrets) (*Pool, error) {
	resolved, release, err := core.ResolveSSHTunnel(ctx, t)
	if err != nil {
		return nil, err
	}
	if release != nil {
		defer release()
	}
	dsn, err := BuildConnURL(resolved, s)
	if err != nil {
		return nil, err
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, classify(err, "postgres.pool", s)
	}
	if t.SSHTunnelHostID != "" {
		applyTunnelServerName(cfg.ConnConfig, t.Host)
		cfg.ConnConfig.DialFunc = core.SSHTunnelDialContext(t)
	}
	cfg.MaxConns = 4
	cfg.MinConns = 1
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute
	adapter := *a // 池连接统一初始化只读会话
	adapter.ReadOnlySession = adapter.ReadOnlySession || t.ReadOnly
	cfg.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error {
		return adapter.initSession(ctx, conn, 0)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, classify(err, "postgres.pool", s)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, classify(err, "postgres.ping", s)
	}
	return &Pool{pool: pool, target: t, tlsUsed: cfg.ConnConfig.TLSConfig != nil}, nil
}

// Ping 实现 core.Dialer：建立连接并采集服务器信息与实际权限。
func (a *Adapter) Ping(ctx context.Context, t core.Target, s core.Secrets) (core.ServerInfo, error) {
	conn, tlsUsed, err := a.openConn(ctx, t, s, 0)
	if err != nil {
		return core.ServerInfo{}, err
	}
	defer conn.Close(ctx)
	info, err := a.readServerInfo(ctx, conn)
	if err != nil {
		return core.ServerInfo{}, err
	}
	info.TLSUsed = tlsUsed
	return info, nil
}

// serverInfoRow 是权限探测查询的扫描结构。
type serverInfoRow struct {
	Version    string
	InRecovery bool
	SessionRO  string
	RoleSuper  *bool
	CanCreate  bool
}

// permissionProbeSQL 采集实际生效权限（界面显示真实权限，CON-02）。
// 全部走 pg_catalog，只读、无锁。
const permissionProbeSQL = `SELECT pg_catalog.version(), current_database(),
       pg_catalog.pg_is_in_recovery(),
       pg_catalog.current_setting('transaction_read_only'),
       (SELECT r.rolsuper FROM pg_catalog.pg_roles r WHERE r.rolname = current_user),
       pg_catalog.has_database_privilege(current_user, current_database(), 'CREATE')`

func (a *Adapter) readServerInfo(ctx context.Context, conn *pgx.Conn) (core.ServerInfo, error) {
	var row serverInfoRow
	var db string
	err := conn.QueryRow(ctx, permissionProbeSQL).
		Scan(&row.Version, &db, &row.InRecovery, &row.SessionRO, &row.RoleSuper, &row.CanCreate)
	if err != nil {
		return core.ServerInfo{}, classify(err, "postgres.probe", nil)
	}
	return core.ServerInfo{
		Version:    row.Version,
		Database:   db,
		Permission: effectivePermission(row),
	}, nil
}

// effectivePermission 由会话与角色状态推导实际权限。
//   - 服务器在恢复（只读副本）或会话强制只读 → read-only；
//   - 超级用户或拥有库 CREATE 权限 → read-write；
//   - 其余报告未知（具体表级写权限未枚举）。
func effectivePermission(row serverInfoRow) core.PermissionState {
	if row.InRecovery || row.SessionRO == "on" {
		return core.PermissionReadOnly
	}
	if (row.RoleSuper != nil && *row.RoleSuper) || row.CanCreate {
		return core.PermissionReadWrite
	}
	return core.PermissionUnknown
}

// RunQuery 实现 core.QueryRunner（G05 初版；G07/G08/G10 深化）。
// 使用独立连接：取消或超时直接断开；会话固定只读（a.ReadOnlySession）。
func (a *Adapter) RunQuery(ctx context.Context, t core.Target, s core.Secrets, sql string, limit int) (*core.ResultSnapshot, error) {
	return a.runQuery(ctx, t, s, sql, limit, nil)
}

func (a *Adapter) RunQueryWithProgress(ctx context.Context, t core.Target, s core.Secrets, sql string, limit int, report func(int, bool)) (*core.ResultSnapshot, error) {
	var onFirstRow func()
	if report != nil {
		onFirstRow = func() { report(1, false) }
	}
	return a.runQuery(ctx, t, s, sql, limit, onFirstRow)
}

func (a *Adapter) runQuery(ctx context.Context, t core.Target, s core.Secrets, sql string, limit int, onFirstRow func()) (*core.ResultSnapshot, error) {
	statements := sqltext.SplitAll(sql)
	if len(statements) != 1 {
		return nil, core.NewError(core.ErrInvalid, "postgres.run", "每次需要执行一条 SQL 语句", nil)
	}
	sql = statements[0].Text
	if limit <= 0 {
		limit = core.PreviewRowLimit
	}
	conn, _, err := a.openConn(ctx, t, s, statementTimeoutMillis(ctx))
	if err != nil {
		return nil, err
	}
	defer conn.Close(context.Background()) // 关闭不受执行 ctx 取消影响

	// 冻结本会话的真实生效权限（CON-02 / SQL-04：界面显示真实权限）。
	permission := core.PermissionUnknown
	if info, perr := a.readServerInfo(ctx, conn); perr == nil {
		permission = info.Permission
	}
	query := conn.Query
	if a.ReadOnlySession || t.ReadOnly {
		tx, err := conn.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
		if err != nil {
			return nil, classify(err, "postgres.begin", s)
		}
		defer tx.Rollback(context.Background())
		permission = core.PermissionReadOnly
		query = tx.Query
	}
	queryCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	started := time.Now()
	rows, err := query(queryCtx, sql)
	if err != nil {
		return nil, classify(err, "postgres.run", s)
	}
	defer rows.Close()
	snap, err := buildSnapshot(rows, limit, t, sql, permission, started, onFirstRow)
	if err != nil {
		return nil, classify(err, "postgres.fetch", s)
	}
	if err := ctx.Err(); err != nil {
		return nil, classify(err, "postgres.fetch", s)
	}
	if snap.Truncated {
		cancel()
	}
	return snap, nil
}

func statementTimeoutMillis(ctx context.Context) int {
	timeout := core.DefaultQueryTimeout
	if deadline, ok := ctx.Deadline(); ok {
		timeout = time.Until(deadline)
	}
	// PostgreSQL expects a positive millisecond value in a signed 32-bit range.
	return int(max(1, min(1<<31-1, timeout.Milliseconds())))
}

// cellFrom 把驱动值转成快照单元（G10 深化数值/时间格式化）。
func cellFrom(v any, typeName string) core.Cell {
	switch value := v.(type) {
	case nil:
		return core.Cell{Value: nil, Text: ""}
	case string:
		return core.Cell{Value: value, Text: value}
	case []byte:
		return core.Cell{Value: value, Text: string(value)}
	case time.Time:
		if typeName == "timestamptz" {
			return core.Cell{Value: value, Text: value.UTC().Format(time.RFC3339Nano)}
		}
		return core.Cell{Value: value, Text: value.Format("2006-01-02 15:04:05.999999999")}
	case pgtype.Numeric:
		// numeric 保持字符串形式，避免精度丢失；排序在视图层解析。
		if b, err := value.MarshalJSON(); err == nil {
			return core.Cell{Value: value, Text: string(b)}
		}
		return core.Cell{Value: value, Text: ""}
	case int8, int16, int32, int64, uint8, uint16, uint32, uint64, float32, float64:
		return core.Cell{Value: value, Text: pgTypeString(value)}
	case bool:
		if value {
			return core.Cell{Value: value, Text: "true"}
		}
		return core.Cell{Value: value, Text: "false"}
	default:
		return core.Cell{Value: value, Text: pgTypeString(value)}
	}
}

func pgTypeString(v any) string {
	if s, ok := v.(fmt.Stringer); ok {
		return s.String()
	}
	switch value := v.(type) {
	case int64:
		return strconv.FormatInt(value, 10)
	case int32:
		return strconv.FormatInt(int64(value), 10)
	case int16:
		return strconv.FormatInt(int64(value), 10)
	case int8:
		return strconv.FormatInt(int64(value), 10)
	case uint64:
		return strconv.FormatUint(value, 10)
	case uint32:
		return strconv.FormatUint(uint64(value), 10)
	case float64:
		return strconv.FormatFloat(value, 'g', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(value), 'g', -1, 32)
	case time.Time:
		return value.Format(time.RFC3339Nano)
	default:
		return fmt.Sprintf("%v", v)
	}
}

// 编译期断言：适配器实现核心接口。
var (
	_ core.Dialer      = (*Adapter)(nil)
	_ core.QueryRunner = (*Adapter)(nil)
	_                  = pgconn.PgError{}
)

// StreamQuery 以游标方式逐行读取查询结果（供全表流式导出，不落内存快照）。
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
	// This stream owns exactly one connection, including header-only and canceled reads.
	conn, _, err := a.openConn(ctx, t, s, 0)
	if err != nil {
		return 0, err
	}
	defer conn.Close(context.Background())
	rows, err := conn.Query(ctx, sql)
	if err != nil {
		return 0, classify(err, "postgres.stream", s)
	}
	defer rows.Close()
	fields := rows.FieldDescriptions()
	cols := make([]string, len(fields))
	for i, f := range fields {
		cols[i] = string(f.Name)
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
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return count, classify(err, "postgres.stream", s)
		}
		row := make(core.Row, len(values))
		for i, v := range values {
			typeName := ""
			if fields[i].DataTypeOID == pgtype.TimestamptzOID {
				typeName = "timestamptz"
			}
			row[i] = cellFrom(v, typeName)
		}
		if err := fn(cols, row); err != nil {
			return count, err
		}
		count++
	}
	return count, rows.Err()
}

// ImportRows 事务批量参数化导入；返回写入行数。
func (a *Adapter) ImportRows(ctx context.Context, t core.Target, s core.Secrets, qualified string, columns []string, rows [][]string, batch int, useTx bool, continueOnError bool, progress func(done, skipped int, msg string)) (int, error) {
	if len(columns) == 0 || len(columns) > datatransfer.ParamsLimit(string(t.Driver))-100 {
		return 0, core.NewError(core.ErrInvalid, "postgres.import", "导入列数超过参数预算", nil)
	}
	if continueOnError {
		return 0, core.NewError(core.ErrInvalid, "postgres.import", "continueOnError 无法保证跳过结果，已拒绝", nil)
	}
	if batch < 1 {
		batch = 500
	}
	batch = datatransfer.BatchRowsForParams(len(columns), string(t.Driver), batch)
	pool, err := a.OpenPool(ctx, t, s)
	if err != nil {
		return 0, classifyImportError(err, "postgres.import.open", s)
	}
	defer pool.Close()
	conn, err := pool.Conn(ctx)
	if err != nil {
		return 0, classifyImportError(err, "postgres.import.acquire", s)
	}
	defer conn.Release()
	pgconn := conn.Conn()
	var tx pgx.Tx
	if useTx {
		tx, err = pgconn.Begin(ctx)
		if err != nil {
			return 0, classifyImportError(err, "postgres.import.begin", s)
		}
	}
	exec := func(sql string, args []any) error {
		if tx != nil {
			_, e := tx.Exec(ctx, sql, args...)
			return e
		}
		_, e := pgconn.Exec(ctx, sql, args...)
		return e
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
			b.WriteString(`"` + strings.ReplaceAll(col, `"`, `""`) + `"`)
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
				b.WriteString(fmt.Sprintf("$%d", argN))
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
		if err := exec(b.String(), args); err != nil {
			skipped += end - start
			if progress != nil {
				progress(written, skipped, "批次写入失败")
			}
			if tx != nil {
				cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				rollbackErr := tx.Rollback(cleanupCtx)
				cancel()
				if rollbackErr != nil {
					return written, core.NewError(core.ErrState, "postgres.import.rollback", "回滚结果未知，请独立核对目标表", rollbackErr)
				}
			}
			return written, classifyImportError(err, "postgres.import.exec", s)
		}
		written += end - start
		if progress != nil {
			progress(written, skipped, "")
		}
	}
	if tx != nil {
		if err := tx.Commit(ctx); err != nil {
			return written, core.NewError(core.ErrState, "postgres.import.commit", "提交结果未知，请独立核对目标表", err)
		}
	}
	return written, nil
}
