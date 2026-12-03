package mysql

// safe_update.go · 安全编辑数据的原子事务执行。

import (
	"context"
	"fmt"

	"opstool/internal/core"
)

// ExecSafeUpdateTx 在独占事务内执行 updateSQL，校验 rowsAffected==expect。
func (a *Adapter) ExecSafeUpdateTx(ctx context.Context, t core.Target, s core.Secrets, updateSQL string, expect int) (int, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return 0, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, updateSQL)
	if err != nil {
		_ = tx.Rollback()
		return 0, err
	}
	n, _ := res.RowsAffected()
	if int(n) != expect {
		_ = tx.Rollback()
		return int(n), fmt.Errorf("影响行数不一致（预检 %d，实际 %d），已回滚以防并发改动覆盖", expect, n)
	}
	if err := tx.Commit(); err != nil {
		return int(n), err
	}
	return int(n), nil
}
