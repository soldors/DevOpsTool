package dbpool

import (
	"context"
	"database/sql"
	"fmt"

	"opstool/internal/core"
)

// CommitCheckedUpdates commits the whole batch only if each mutation changed exactly one row.
func CommitCheckedUpdates(ctx context.Context, begin func(context.Context, *sql.TxOptions) (*sql.Tx, error), updates []core.CheckedUpdate, count func(context.Context, *sql.Tx, core.CheckedUpdate) (int64, error)) error {
	if len(updates) == 0 {
		return fmt.Errorf("没有可提交的行修改")
	}
	tx, err := begin(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, update := range updates {
		rows, err := count(ctx, tx, update)
		if err != nil {
			return err
		}
		if rows != 1 {
			return core.NewError(core.ErrState, "sql.grid-update", fmt.Sprintf("第 %d 条修改的主键或原值已变化，整批已回滚，请重新查询", i+1), nil)
		}
	}
	if err := tx.Commit(); err != nil {
		return core.NewError(core.ErrState, "sql.grid-update.commit", "无法确认提交结果，请重新查询核对后再编辑", err)
	}
	return nil
}
