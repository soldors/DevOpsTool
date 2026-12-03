package postgres

// safe_update.go · 安全编辑数据的原子事务执行。

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"opstool/internal/core"
)

// ExecSafeUpdateTx 在独占事务内执行 updateSQL，校验 rowsAffected==expect。
func (a *Adapter) ExecSafeUpdateTx(ctx context.Context, t core.Target, s core.Secrets, updateSQL string, expect int) (int, error) {
	var affected int
	err := a.withConn(ctx, useDatabase(t, ""), s, t.Schema, func(conn *pgx.Conn) error {
		tx, berr := conn.Begin(ctx)
		if berr != nil {
			return berr
		}
		ct, xerr := tx.Exec(ctx, updateSQL)
		if xerr != nil {
			_ = tx.Rollback(ctx)
			return xerr
		}
		affected = int(ct.RowsAffected())
		if affected != expect {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("影响行数不一致（预检 %d，实际 %d），已回滚以防并发改动覆盖", expect, affected)
		}
		return tx.Commit(ctx)
	})
	return affected, err
}
