package mssql

import (
	"context"

	"opstool/internal/core"
)

// Exec 执行无结果集的语句（DDL / CREATE EVENT SESSION 等），供追踪模块使用。
//
// 复用连接池（pooledDB），错误经 classify 归一为 core.Error，
// 便于上层按 ErrPermission 判定权限不足并降级。
func (a *Adapter) Exec(ctx context.Context, t core.Target, s core.Secrets, sql string) error {
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, sql); err != nil {
		return classify(err, "mssql.exec", s)
	}
	return nil
}
