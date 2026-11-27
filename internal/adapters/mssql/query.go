package mssql

// query.go · SQL Server 只读查询执行（纯 Go go-mssqldb）。
//
// 连接池按 (host:port, database, user, tls) 复用：切换数据库直接体现在 DSN 的
// database=，绝不在共享连接上执行 USE（避免并发查询互相污染库上下文）。

import (
	"context"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sqltext"
)

const maxPreviewBytes = 64

var (
	poolMu sync.Mutex
	pools  = map[string]*sql.DB{}
)

func poolKey(t core.Target, s core.Secrets) string {
	db := strings.TrimSpace(t.Database)
	if db == "" {
		db = "master"
	}
	return fmt.Sprintf("%s|%d|%s|%s|%s", strings.ToLower(t.Host), t.Port, db, strings.ToLower(t.ConnectUser), t.TLSMode)
}

// pooledDB 返回（或创建）按数据库隔离的连接池。
func pooledDB(ctx context.Context, t core.Target, s core.Secrets) (*sql.DB, error) {
	key := poolKey(t, s)
	poolMu.Lock()
	if db, ok := pools[key]; ok {
		poolMu.Unlock()
		return db, nil
	}
	poolMu.Unlock()
	dsn, err := ConnString(t, s)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, classify(err, "mssql.connect", s)
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(60 * time.Second)
	db.SetConnMaxLifetime(10 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, classify(err, "mssql.connect", s)
	}
	poolMu.Lock()
	if existing, ok := pools[key]; ok {
		poolMu.Unlock()
		db.Close()
		return existing, nil
	}
	pools[key] = db
	poolMu.Unlock()
	return db, nil
}

// RunQuery 实现 core.QueryRunner：只读执行、行数上限与类型格式化。
func (a *Adapter) RunQuery(ctx context.Context, t core.Target, s core.Secrets, sqlText string, limit int) (*core.ResultSnapshot, error) {
	return a.runQuery(ctx, t, s, sqlText, limit, nil)
}

// RunQueryWithProgress 在首行到达时回调，供界面显示"执行中"。
func (a *Adapter) RunQueryWithProgress(ctx context.Context, t core.Target, s core.Secrets, sqlText string, limit int, report func(int, bool)) (*core.ResultSnapshot, error) {
	var onFirstRow func()
	if report != nil {
		onFirstRow = func() { report(1, false) }
	}
	return a.runQuery(ctx, t, s, sqlText, limit, onFirstRow)
}

func (a *Adapter) runQuery(ctx context.Context, t core.Target, s core.Secrets, sqlText string, limit int, onFirstRow func()) (*core.ResultSnapshot, error) {
	// 只读校验：多语句仅在选中片段内允许单条；写操作直接拒绝。
	if err := sqltext.ValidateReadOnly(sqlText); err != nil {
		return nil, core.NewError(core.ErrPermission, "mssql.run", err.Error(), nil)
	}
	if limit <= 0 {
		limit = core.PreviewRowLimit
	}
	started := time.Now()
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, sqlText)
	if err != nil {
		return nil, classify(err, "mssql.run", s)
	}
	defer rows.Close()
	cols, err := rows.ColumnTypes()
	if err != nil {
		return nil, classify(err, "mssql.result", s)
	}
	columns := make([]core.Column, len(cols))
	typeNames := make([]string, len(cols))
	for i, c := range cols {
		typeNames[i] = strings.ToUpper(c.DatabaseTypeName())
		columns[i] = core.Column{Name: c.Name(), TypeName: typeNames[i]}
	}
	snap := &core.ResultSnapshot{Target: t, SQL: sqlText, Columns: columns, Permission: core.PermissionReadOnly}
	snap.Rows = make([]core.Row, 0, min(limit, 256))
	raw := make([]any, len(cols))
	pointers := make([]any, len(cols))
	for i := range raw {
		pointers[i] = &raw[i]
	}
	truncated := false
	for rows.Next() {
		if err := rows.Scan(pointers...); err != nil {
			return nil, classify(err, "mssql.scan", s)
		}
		if len(snap.Rows) == 0 && onFirstRow != nil {
			onFirstRow()
		}
		row := make(core.Row, len(cols))
		for i := range raw {
			row[i] = formatCell(raw[i], typeNames[i])
		}
		snap.Rows = append(snap.Rows, row)
		snap.ReadRows++
		if len(snap.Rows) >= limit {
			truncated = true
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, classify(err, "mssql.rows", s)
	}
	snap.Truncated = truncated
	if truncated {
		snap.Notice = fmt.Sprintf("已达单次显示上限（%d 行），建议增加 TOP 或 WHERE 条件", limit)
	}
	snap.Elapsed = time.Since(started)
	snap.CompletedAt = time.Now()
	return snap, nil
}

// Explain 使用独占 *sql.Conn 执行 SHOWPLAN_TEXT，返回计划文本行。
func (a *Adapter) Explain(ctx context.Context, t core.Target, s core.Secrets, sqlText string) (*core.ResultSnapshot, error) {
	if err := sqltext.ValidateReadOnly(sqlText); err != nil {
		return nil, core.NewError(core.ErrPermission, "mssql.explain", err.Error(), nil)
	}
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return nil, err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, classify(err, "mssql.explain", s)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "SET SHOWPLAN_TEXT ON"); err != nil {
		return nil, classify(err, "mssql.explain", s)
	}
	defer conn.ExecContext(context.Background(), "SET SHOWPLAN_TEXT OFF")
	rows, err := conn.QueryContext(ctx, sqlText)
	if err != nil {
		return nil, classify(err, "mssql.explain", s)
	}
	defer rows.Close()
	snap := &core.ResultSnapshot{Target: t, SQL: sqlText, Permission: core.PermissionReadOnly,
		Columns: []core.Column{{Name: "执行计划", TypeName: "NVARCHAR"}}}
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			continue
		}
		snap.Rows = append(snap.Rows, core.Row{{Text: line}})
	}
	snap.ReadRows = len(snap.Rows)
	snap.CompletedAt = time.Now()
	return snap, nil
}

// formatCell 把驱动返回值转换为界面可读文本与原生值。
func formatCell(v any, typeName string) core.Cell {
	if v == nil {
		return core.Cell{Value: nil, Text: "NULL"}
	}
	switch value := v.(type) {
	case time.Time:
		text := value.Format("2006-01-02 15:04:05")
		if value.Nanosecond() != 0 {
			text = value.Format("2006-01-02 15:04:05.999")
		}
		return core.Cell{Value: value, Text: text}
	case bool:
		if value {
			return core.Cell{Value: true, Text: "true"}
		}
		return core.Cell{Value: false, Text: "false"}
	case []byte:
		return formatBytes(value, typeName)
	case string:
		return core.Cell{Value: value, Text: value}
	case int64:
		return core.Cell{Value: value, Text: fmt.Sprintf("%d", value)}
	case float64:
		return core.Cell{Value: value, Text: formatFloat(value)}
	}
	text := fmt.Sprint(v)
	return core.Cell{Value: v, Text: text}
}

func formatBytes(b []byte, typeName string) core.Cell {
	switch typeName {
	case "DECIMAL", "NUMERIC", "MONEY", "SMALLMONEY":
		if isASCIINumber(b) {
			text := string(b)
			return core.Cell{Value: text, Text: text}
		}
	case "UNIQUEIDENTIFIER":
		if len(b) == 16 {
			text := guidString(b)
			return core.Cell{Value: text, Text: text}
		}
		return core.Cell{Value: string(b), Text: string(b)}
	case "BINARY", "VARBINARY", "IMAGE", "TIMESTAMP", "ROWVERSION":
		return core.Cell{Value: b, Text: hexPreview(b)}
	}
	// 其余按 UTF-8 文本展示（NVARCHAR/VARCHAR/TEXT/XML 等）。
	text := string(b)
	return core.Cell{Value: text, Text: text}
}

func isASCIINumber(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	for _, c := range b {
		if (c >= '0' && c <= '9') || c == '.' || c == '-' || c == '+' {
			continue
		}
		return false
	}
	return true
}

// guidString 按 SQL Server 混合端序把 16 字节格式化为标准 GUID。
func guidString(b []byte) string {
	return fmt.Sprintf("%02X%02X%02X%02X-%02X%02X-%02X%02X-%02X%02X-%02X%02X%02X%02X%02X%02X",
		b[3], b[2], b[1], b[0], b[5], b[4], b[7], b[6],
		b[8], b[9], b[10], b[11], b[12], b[13], b[14], b[15])
}

// hexPreview 输出 0x 前缀十六进制；超长时截断并附总字节数。
func hexPreview(b []byte) string {
	if len(b) <= maxPreviewBytes {
		return "0x" + strings.ToUpper(hex.EncodeToString(b))
	}
	return fmt.Sprintf("0x%s…（%d 字节）", strings.ToUpper(hex.EncodeToString(b[:32])), len(b))
}

func formatFloat(v float64) string {
	if v == float64(int64(v)) {
		return fmt.Sprintf("%d", int64(v))
	}
	return fmt.Sprintf("%g", v)
}
