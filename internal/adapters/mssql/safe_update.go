package mssql

// safe_update.go · 安全编辑数据的原子事务执行（rowsAffected 与预检一致性保护）。

import (
	"context"
	"database/sql"
	"fmt"

	"opstool/internal/adapters/dbpool"
	"opstool/internal/core"
)

func (a *Adapter) CommitGridUpdates(ctx context.Context, t core.Target, s core.Secrets, updates []core.CheckedUpdate) error {
	if t.ReadOnly {
		return core.NewError(core.ErrPermission, "mssql.grid-update", "当前目标为只读", nil)
	}
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return err
	}
	return dbpool.CommitCheckedUpdates(ctx, db.BeginTx, updates, countGridUpdateRows)
}

// countGridUpdateRows reads the explicit OUTPUT count. Driver RowsAffected
// can include statements executed by table triggers.
func countGridUpdateRows(ctx context.Context, tx *sql.Tx, update core.CheckedUpdate) (int64, error) {
	rows, err := tx.QueryContext(ctx, update.SQL, update.Args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var count int64
	found := false
	for {
		cols, err := rows.Columns()
		if err != nil {
			return 0, err
		}
		if len(cols) == 1 && cols[0] == "OpsToolCheckedRows" {
			if found || !rows.Next() {
				return 0, fmt.Errorf("无法确认更新行数")
			}
			if err := rows.Scan(&count); err != nil {
				return 0, err
			}
			if rows.Next() {
				return 0, fmt.Errorf("收到重复的更新行数")
			}
			found = true
		}
		if !rows.NextResultSet() {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if !found {
		return 0, fmt.Errorf("未收到确认更新行数")
	}
	return count, nil
}

// ExecSafeUpdateTx 校验影响行数后提交单条更新。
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
