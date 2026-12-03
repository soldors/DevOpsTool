package mssql

// safe_update.go · 安全编辑数据的原子事务执行（rowsAffected 与预检一致性保护）。

import (
	"context"
	"fmt"

	"opstool/internal/core"
)

// ExecSafeUpdateTx 在独占事务内执行 updateSQL，校验 rowsAffected==expect。
// 不一致立即 Rollback 并报错；一致则 Commit。
func (a *Adapter) ExecSafeUpdateTx(ctx context.Context, t core.Target, s core.Secrets, updateSQL string, expect int) (int, error) {
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return 0, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, classify(err, "mssql.safeupdate.begin", s)
	}
	res, err := tx.ExecContext(ctx, updateSQL)
	if err != nil {
		_ = tx.Rollback()
		return 0, classify(err, "mssql.safeupdate.exec", s)
	}
	n, _ := res.RowsAffected()
	if int(n) != expect {
		_ = tx.Rollback()
		return int(n), fmt.Errorf("影响行数不一致（预检 %d，实际 %d），已回滚以防并发改动覆盖", expect, n)
	}
	if err := tx.Commit(); err != nil {
		return int(n), classify(err, "mssql.safeupdate.commit", s)
	}
	return int(n), nil
}
