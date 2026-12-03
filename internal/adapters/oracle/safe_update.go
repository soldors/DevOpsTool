package oracle

// safe_update.go · 安全编辑数据的原子事务执行（绑定目标 Schema）。

import (
	"context"
	"database/sql"
	"fmt"

	"opstool/internal/core"
)

// ExecSafeUpdateTx 在独占事务内（目标 Schema 生效）执行 updateSQL，校验 rowsAffected==expect。
func (a *Adapter) ExecSafeUpdateTx(ctx context.Context, t core.Target, s core.Secrets, updateSQL string, expect int) (int, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return 0, err
	}
	var affected int
	err = withOracleSchema(ctx, db, t.Schema, func(conn *sql.Conn) error {
		tx, berr := conn.BeginTx(ctx, nil)
		if berr != nil {
			return berr
		}
		res, xerr := tx.ExecContext(ctx, updateSQL)
		if xerr != nil {
			_ = tx.Rollback()
			return xerr
		}
		n, _ := res.RowsAffected()
		affected = int(n)
		if affected != expect {
			_ = tx.Rollback()
			return fmt.Errorf("影响行数不一致（预检 %d，实际 %d），已回滚以防并发改动覆盖", expect, affected)
		}
		return tx.Commit()
	})
	return affected, err
}
