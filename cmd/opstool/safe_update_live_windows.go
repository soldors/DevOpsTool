package main

// safe_update_live_windows.go · 安全编辑数据的目录/预检/事务执行后端分派（按驱动复用适配器）。

import (
	"context"

	"opstool/internal/adapters/mssql"
	"opstool/internal/adapters/mysql"
	"opstool/internal/adapters/oracle"
	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
	"opstool/internal/core/browse"
)

// safeUpdateColumns 拉取表列元数据（同步）。
func (b *liveWorkbench) safeUpdateColumns(ctx context.Context, t core.Target, s core.Secrets, schema, table string) ([]browse.ColumnDetail, error) {
	switch t.Driver {
	case core.DriverMSSQL:
		a := mssql.New()
		defer a.Close()
		return a.SafeTableColumns(ctx, t, s, schema, table)
	case core.DriverMySQL:
		return mysql.New().SafeTableColumns(ctx, t, s, schema, table)
	case core.DriverOracle:
		return oracle.New().SafeTableColumns(ctx, t, s, schema, table)
	default:
		a := postgres.New()
		return a.SafeTableColumns(ctx, t, s, schema, table)
	}
}

// safeUpdateCount 执行 SELECT COUNT(1) 预检。
func (b *liveWorkbench) safeUpdateCount(ctx context.Context, t core.Target, s core.Secrets, countSQL string) (int, error) {
	n := 0
	countFn := func(_ []string, row []string) error {
		if len(row) > 0 {
			n = atoiSafe(row[0])
		}
		return nil
	}
	_, err := b.streamQueryDriver(ctx, t, s, countSQL, countFn)
	return n, err
}

// safeUpdateExec 在独占事务内执行 UPDATE 并校验影响行数一致性。
func (b *liveWorkbench) safeUpdateExec(ctx context.Context, t core.Target, s core.Secrets, updateSQL string, expect int) (int, error) {
	switch t.Driver {
	case core.DriverMSSQL:
		a := mssql.New()
		defer a.Close()
		return a.ExecSafeUpdateTx(ctx, t, s, updateSQL, expect)
	case core.DriverMySQL:
		return mysql.New().ExecSafeUpdateTx(ctx, t, s, updateSQL, expect)
	case core.DriverOracle:
		return oracle.New().ExecSafeUpdateTx(ctx, t, s, updateSQL, expect)
	default:
		return postgres.New().ExecSafeUpdateTx(ctx, t, s, updateSQL, expect)
	}
}

// streamQueryDriver 复用四方言 StreamQuery（供 COUNT 预检）。
func (b *liveWorkbench) streamQueryDriver(ctx context.Context, t core.Target, s core.Secrets, sqlText string, fn func([]string, []string) error) (int, error) {
	switch t.Driver {
	case core.DriverMSSQL:
		a := mssql.New()
		defer a.Close()
		return a.StreamQuery(ctx, t, s, sqlText, fn)
	case core.DriverMySQL:
		return mysql.New().StreamQuery(ctx, t, s, sqlText, fn)
	case core.DriverOracle:
		return oracle.New().StreamQuery(ctx, t, s, sqlText, fn)
	default:
		a := postgres.New()
		defer func() { _ = a.Close(context.Background()) }()
		return a.StreamQuery(ctx, t, s, sqlText, fn)
	}
}

func atoiSafe(s string) int {
	n := 0
	neg := false
	for i, c := range s {
		if c == '-' && i == 0 {
			neg = true
			continue
		}
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + int(c-'0')
	}
	if neg {
		return -n
	}
	return n
}
