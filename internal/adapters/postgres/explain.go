package postgres

// explain.go · PostgreSQL 执行计划（EXPLAIN）实现 coreexec.Explainer。

import (
	"context"
	"fmt"
	"strings"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/sqltext"
)

// Explain 在独占连接上执行 EXPLAIN（ANALYZE 关闭，避免真实执行写操作），
// 返回可读的计划文本快照。
func (a *Adapter) Explain(ctx context.Context, t core.Target, s core.Secrets, sqlText string) (*core.ResultSnapshot, error) {
	if err := sqltext.ValidateReadOnly(sqlText); err != nil {
		return nil, core.NewError(core.ErrPermission, "postgres.explain", err.Error(), nil)
	}
	started := time.Now()
	conn, _, err := a.openConn(ctx, t, s, 0)
	if err != nil {
		return nil, err
	}
	defer conn.Close(context.Background())

	planSQL := "EXPLAIN (FORMAT TEXT, COSTS TRUE) " + strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(sqlText), ";"))
	rows, err := conn.Query(ctx, planSQL)
	if err != nil {
		return nil, classify(err, "postgres.explain", s)
	}
	defer rows.Close()

	snap := &core.ResultSnapshot{
		Target: t, SQL: sqlText, Permission: core.PermissionReadOnly,
		Columns: []core.Column{{Name: "执行计划", TypeName: "TEXT"}},
	}
	lineNo := 1
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return nil, classify(err, "postgres.explain", s)
		}
		snap.Rows = append(snap.Rows, core.Row{
			{Text: line, Value: line},
			{Text: fmt.Sprintf("%d", lineNo), Value: lineNo},
		})
		lineNo++
	}
	if err := rows.Err(); err != nil {
		return nil, classify(err, "postgres.explain", s)
	}
	snap.ReadRows = len(snap.Rows)
	snap.Elapsed = time.Since(started)
	snap.CompletedAt = time.Now()
	return snap, nil
}
