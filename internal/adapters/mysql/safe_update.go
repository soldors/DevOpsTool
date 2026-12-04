package mysql

// safe_update.go · 安全编辑数据的原子事务执行。

import (
	"context"
	"fmt"

	"opstool/internal/core"
)

// ExecSafeUpdateTx 在独占事务内执行 updateSQL，校验 rowsAffected==expect。
//
// 错误语义（供 UI 区分重试/放弃）：
//   - 执行期失败（含行锁等待超时 1205、连接中断）→ classify(err, "mysql.safe-update", s)，
//     行锁超时归入 core.ErrTimeout，凭据经 classify 脱敏后不会外泄；
//   - RowsAffected() 取不到（驱动不支持）→ 视为不可信结果，回滚并按 ErrInternal 上报；
//   - 行数不一致 → 回滚，返回 (实际行数, 错误)，绝不留半提交状态。
func (a *Adapter) ExecSafeUpdateTx(ctx context.Context, t core.Target, s core.Secrets, updateSQL string, expect int) (int, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return 0, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, classify(err, "mysql.safe-update", s)
	}
	res, err := tx.ExecContext(ctx, updateSQL)
	if err != nil {
		_ = tx.Rollback()
		return 0, classify(err, "mysql.safe-update", s)
	}
	n, err := res.RowsAffected()
	if err != nil {
		_ = tx.Rollback()
		return 0, classify(fmt.Errorf("无法确认影响行数：%w", err), "mysql.safe-update", s)
	}
	if int(n) != expect {
		_ = tx.Rollback()
		return int(n), fmt.Errorf("影响行数不一致（预检 %d，实际 %d），已回滚以防并发改动覆盖", expect, n)
	}
	if err := tx.Commit(); err != nil {
		return int(n), classify(err, "mysql.safe-update", s)
	}
	return int(n), nil
}
