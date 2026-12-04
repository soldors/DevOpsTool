package oracle

// safe_update.go · 安全编辑数据的原子事务执行（绑定目标 Schema）。

import (
	"context"
	"database/sql"
	"fmt"

	"opstool/internal/adapters/dbpool"
	"opstool/internal/core"
)

func (a *Adapter) CommitGridUpdates(ctx context.Context, t core.Target, s core.Secrets, updates []core.CheckedUpdate) error {
	if t.ReadOnly {
		return core.NewError(core.ErrPermission, "oracle.grid-update", "当前目标为只读", nil)
	}
	db, err := a.db(ctx, t, s)
	if err != nil {
		return err
	}
	return withOracleSchema(ctx, db, t.Schema, func(conn *sql.Conn) error {
		return dbpool.CommitCheckedUpdates(ctx, conn.BeginTx, updates, func(ctx context.Context, tx *sql.Tx, update core.CheckedUpdate) (int64, error) {
			result, err := tx.ExecContext(ctx, update.SQL, update.Args...)
			if err != nil {
				return 0, err
			}
			return result.RowsAffected()
		})
	})
}

// ExecSafeUpdateTx 在独占事务内（目标 Schema 生效）执行 updateSQL，校验 rowsAffected==expect。
//
// 错误语义（供 UI 区分重试/放弃）：
//   - 执行期失败（含 ORA-00054 资源忙、ORA-00060 死锁、连接中断）→
//     classify(err, "oracle.safe-update", s)，按超时/权限等类别上报，凭据已脱敏；
//   - RowsAffected() 取不到 → 不可信结果，回滚并按 ErrInternal 上报；
//   - 行数不一致 → 回滚，返回 (实际行数, 错误)。
func (a *Adapter) ExecSafeUpdateTx(ctx context.Context, t core.Target, s core.Secrets, updateSQL string, expect int) (int, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return 0, err
	}
	var affected int
	err = withOracleSchema(ctx, db, t.Schema, func(conn *sql.Conn) error {
		tx, berr := conn.BeginTx(ctx, nil)
		if berr != nil {
			return classify(berr, "oracle.safe-update", s)
		}
		res, xerr := tx.ExecContext(ctx, updateSQL)
		if xerr != nil {
			_ = tx.Rollback()
			return classify(xerr, "oracle.safe-update", s)
		}
		n, rerr := res.RowsAffected()
		if rerr != nil {
			_ = tx.Rollback()
			return classify(fmt.Errorf("无法确认影响行数：%w", rerr), "oracle.safe-update", s)
		}
		affected = int(n)
		if affected != expect {
			_ = tx.Rollback()
			return fmt.Errorf("影响行数不一致（预检 %d，实际 %d），已回滚以防并发改动覆盖", expect, affected)
		}
		if cerr := tx.Commit(); cerr != nil {
			return classify(cerr, "oracle.safe-update", s)
		}
		return nil
	})
	return affected, err
}
