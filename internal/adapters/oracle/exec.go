package oracle

import (
	"context"

	"opstool/internal/core"
)

// Exec 执行无结果集的语句（追踪模块用于探测/清理），供 tracer 适配器接口复用。
//
// Oracle 侧追踪主要依赖只读动态性能视图，本方法保留给 future DDL/探测语句。
func (a *Adapter) Exec(ctx context.Context, t core.Target, s core.Secrets, sql string) error {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, sql); err != nil {
		return classify(err, "oracle.exec", s)
	}
	return nil
}
