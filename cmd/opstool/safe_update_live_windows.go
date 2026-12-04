package main

// safe_update_live_windows.go · 安全编辑数据的目录/预检/事务执行后端分派。
//
// 连接池纪律：四个驱动的适配器实例由 liveWorkbench 持有（explorers/procReaders
// 里就是同一批指针），本文件的三个入口一律复用它们；只有在工作台未接线
// （测试/无 live 场景）时才临时 New 一次，并且**立即关闭**，绝不每次调用都
// 丢弃一个带连接池的适配器。

import (
	"context"

	"opstool/internal/adapters/mssql"
	"opstool/internal/adapters/mysql"
	"opstool/internal/adapters/oracle"
	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
	"opstool/internal/core/browse"
)

// safeUpdateAdapter 是安全编辑所需的最小适配器能力集合（四驱动均实现）。
type safeUpdateAdapter interface {
	SafeTableColumns(ctx context.Context, t core.Target, s core.Secrets, schema, table string) ([]browse.ColumnDetail, error)
	ExecSafeUpdateTx(ctx context.Context, t core.Target, s core.Secrets, updateSQL string, expect int) (int, error)
	StreamQuery(ctx context.Context, t core.Target, s core.Secrets, sqlText string, fn func([]string, []string) error) (int, error)
}

// adapterFor 返回工作台持有的该驱动适配器（不存在时返回 nil）。
func (b *liveWorkbench) adapterFor(driver core.Driver) safeUpdateAdapter {
	if b == nil {
		return nil
	}
	if r, ok := b.explorers[driver].(safeUpdateAdapter); ok {
		return r
	}
	if r, ok := b.procReaders[driver].(safeUpdateAdapter); ok {
		return r
	}
	return nil
}

// newSafeUpdateAdapter 建一个临时适配器（仅在工作台未接线时使用）。
func newSafeUpdateAdapter(driver core.Driver) safeUpdateAdapter {
	switch driver {
	case core.DriverMSSQL:
		return mssql.New()
	case core.DriverMySQL:
		return mysql.New()
	case core.DriverOracle:
		return oracle.New()
	default:
		return postgres.New()
	}
}

// closeSafeUpdateAdapter 关闭临时适配器的连接池；对四种既有 Close 形态统一处理。
func closeSafeUpdateAdapter(a any) {
	switch v := a.(type) {
	case nil:
		return
	case interface{ CloseAll() }:
		v.CloseAll()
	case interface{ Close() error }:
		_ = v.Close()
	case interface{ Close(context.Context) error }:
		_ = v.Close(context.Background())
	}
}

// withAdapter 复用工作台适配器；未接线时临时建一个并在返回前关闭。
func (b *liveWorkbench) withAdapter(driver core.Driver, fn func(safeUpdateAdapter) error) error {
	if a := b.adapterFor(driver); a != nil {
		return fn(a)
	}
	a := newSafeUpdateAdapter(driver)
	defer closeSafeUpdateAdapter(a)
	return fn(a)
}

// safeUpdateColumns 拉取表列元数据（同步）。
func (b *liveWorkbench) safeUpdateColumns(ctx context.Context, t core.Target, s core.Secrets, schema, table string) ([]browse.ColumnDetail, error) {
	var out []browse.ColumnDetail
	err := b.withAdapter(t.Driver, func(a safeUpdateAdapter) error {
		cols, cerr := a.SafeTableColumns(ctx, t, s, schema, table)
		out = cols
		return cerr
	})
	if err != nil {
		return nil, err
	}
	return out, nil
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
	affected := 0
	err := b.withAdapter(t.Driver, func(a safeUpdateAdapter) error {
		n, xerr := a.ExecSafeUpdateTx(ctx, t, s, updateSQL, expect)
		affected = n
		return xerr
	})
	return affected, err
}

// streamQueryDriver 复用四方言 StreamQuery（供 COUNT 预检）。
func (b *liveWorkbench) streamQueryDriver(ctx context.Context, t core.Target, s core.Secrets, sqlText string, fn func([]string, []string) error) (int, error) {
	rows := 0
	err := b.withAdapter(t.Driver, func(a safeUpdateAdapter) error {
		n, serr := a.StreamQuery(ctx, t, s, sqlText, fn)
		rows = n
		return serr
	})
	return rows, err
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
