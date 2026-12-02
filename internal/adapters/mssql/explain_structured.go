package mssql

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sqltext"
)

// ExplainStructured 使用独占连接执行 SHOWPLAN_ALL，返回真实算子/预估行数/开销列。
// 任何成功或失败路径都会在 defer 中执行 SET SHOWPLAN_ALL OFF；若还原失败则丢弃连接。
func (a *Adapter) ExplainStructured(ctx context.Context, t core.Target, s core.Secrets, sqlText string) (*core.ResultSnapshot, error) {
	if err := sqltext.ValidateReadOnly(sqlText); err != nil {
		return nil, core.NewError(core.ErrPermission, "mssql.explain", err.Error(), nil)
	}
	started := time.Now()
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return nil, err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, classify(err, "mssql.explain", s)
	}
	reusable := false
	defer func() {
		if reusable {
			_ = conn.Close()
			return
		}
		discardPlanConn(conn)
	}()
	if _, err := conn.ExecContext(ctx, "SET SHOWPLAN_ALL ON"); err != nil {
		// 权限或旧版本不支持 ALL 时回退 TEXT；当前连接未开启 SHOWPLAN，可安全归还。
		reusable = true
		_ = conn.Close()
		return a.Explain(ctx, t, s, sqlText)
	}

	queryCtx, cancelQuery := context.WithCancel(ctx)
	defer cancelQuery()
	rows, queryErr := conn.QueryContext(queryCtx, sqlText)
	var snap *core.ResultSnapshot
	if queryErr == nil {
		snap, queryErr = scanStructuredPlan(rows, t, sqlText, started)
		_ = rows.Close()
	}
	cancelQuery()

	cleanupCtx, cancelCleanup := context.WithTimeout(context.Background(), planCleanupTimeout)
	_, cleanupErr := conn.ExecContext(cleanupCtx, "SET SHOWPLAN_ALL OFF")
	cancelCleanup()
	if cleanupErr != nil {
		ce := classify(cleanupErr, "mssql.explain.cleanup", s)
		if queryErr != nil {
			return nil, core.NewError(ce.Kind, ce.Op, "执行计划失败；SHOWPLAN_ALL 还原失败，已丢弃连接", queryErr)
		}
		return nil, ce
	}
	reusable = true
	if queryErr != nil {
		// 某些账号仅允许 SHOWPLAN_TEXT；ALL 查询失败时降级为真实 TEXT 计划。
		if fallback, fallbackErr := a.Explain(ctx, t, s, sqlText); fallbackErr == nil {
			return fallback, nil
		}
		return nil, classify(queryErr, "mssql.explain", s)
	}
	if err := ctx.Err(); err != nil {
		return nil, classify(err, "mssql.explain", s)
	}
	return snap, nil
}

func scanStructuredPlan(rows *sql.Rows, t core.Target, sqlText string, started time.Time) (*core.ResultSnapshot, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	types, err := rows.ColumnTypes()
	if err != nil {
		return nil, err
	}
	columns := make([]core.Column, len(cols))
	typeNames := make([]string, len(cols))
	for i, name := range cols {
		columns[i] = core.Column{Name: name}
		if i < len(types) {
			columns[i].TypeName = strings.ToUpper(types[i].DatabaseTypeName())
			typeNames[i] = columns[i].TypeName
		}
	}
	snap := &core.ResultSnapshot{Target: t, SQL: sqlText, Permission: core.PermissionReadOnly,
		Columns: columns, Rows: make([]core.Row, 0, 64)}
	values := make([]any, len(cols))
	dest := make([]any, len(cols))
	for i := range values {
		dest[i] = &values[i]
	}
	bytes := len(strings.Join(cols, ""))
	byteLimited, rowLimited := false, false
	for rows.Next() {
		if len(snap.Rows) >= maxPlanRows {
			rowLimited, snap.Truncated = true, true
			break
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		row := make(core.Row, len(cols))
		rowBytes := 0
		for i := range values {
			row[i] = formatCell(values[i], typeNames[i])
			rowBytes += textCellBytes(row[i])
			values[i] = nil
		}
		if bytes+rowBytes > maxPlanBytes {
			byteLimited, snap.Truncated = true, true
			break
		}
		bytes += rowBytes
		snap.Rows = append(snap.Rows, row)
	}
	if err := rows.Err(); err != nil && !isContextInterruption(err) {
		return nil, err
	}
	snap.ReadRows = len(snap.Rows)
	if rowLimited {
		snap.Notice = fmt.Sprintf("执行计划达到行数上限（%d 行）", maxPlanRows)
	} else if byteLimited {
		snap.Notice = fmt.Sprintf("执行计划达到字节上限（%d 字节），已保留 %d 行", maxPlanBytes, snap.ReadRows)
	}
	snap.Elapsed = time.Since(started)
	snap.CompletedAt = time.Now()
	return snap, nil
}
