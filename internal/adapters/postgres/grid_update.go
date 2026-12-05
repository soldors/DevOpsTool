package postgres

import (
	"context"

	"opstool/internal/core"
)

func (a *Adapter) CommitGridUpdates(ctx context.Context, t core.Target, s core.Secrets, updates []core.CheckedUpdate) error {
	if t.ReadOnly {
		return core.NewError(core.ErrPermission, "postgres.grid-update", "当前目标为只读", nil)
	}
	writable := *a
	writable.ReadOnlySession = false
	conn, _, err := writable.openConn(ctx, t, s, statementTimeoutMillis(ctx))
	if err != nil {
		return err
	}
	defer conn.Close(context.Background())
	tx, err := conn.Begin(ctx)
	if err != nil {
		return classify(err, "postgres.grid-update.begin", s)
	}
	defer tx.Rollback(context.Background())
	for _, u := range updates {
		tag, err := tx.Exec(ctx, u.SQL, u.Args...)
		if err != nil {
			return classify(err, "postgres.grid-update.exec", s)
		}
		if tag.RowsAffected() != 1 {
			return core.NewError(core.ErrState, "sql.grid-update", "目标行已变化或无法唯一定位，全部修改已回滚", nil)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return classify(err, "postgres.grid-update.commit", s)
	}
	return nil
}
