package mysql

import (
	"context"
	"database/sql"
	"errors"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func (a *Adapter) RunObjectAction(ctx context.Context, t core.Target, s core.Secrets, op browse.ObjectAction) (*core.ResultSnapshot, error) {
	if err := op.CheckTarget(t); err != nil {
		return nil, err
	}
	e := op.Entry
	if e.Schema != t.Database {
		return nil, core.NewError(core.ErrInvalid, "mysql.explorer.write", "对象不在当前数据库", nil)
	}
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, err
	}
	var query string
	args := []any{e.Schema, e.Name}
	switch e.Kind {
	case browse.ExplorerTable:
		query = "SELECT 1 FROM information_schema.TABLES WHERE TABLE_SCHEMA=? AND TABLE_NAME=? AND TABLE_TYPE='BASE TABLE'"
	case browse.ExplorerView:
		query = "SELECT 1 FROM information_schema.VIEWS WHERE TABLE_SCHEMA=? AND TABLE_NAME=?"
	case browse.ExplorerFunction:
		query = "SELECT 1 FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA=? AND ROUTINE_NAME=? AND ROUTINE_TYPE='FUNCTION'"
	case browse.ExplorerTrigger:
		query = "SELECT 1 FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA=? AND TRIGGER_NAME=? AND EVENT_OBJECT_TABLE=?"
		args = append(args, e.Parent)
	default:
		return nil, core.NewError(core.ErrInvalid, "mysql.explorer.write", "不支持此类对象", nil)
	}
	var present int
	err = db.QueryRowContext(ctx, query, args...).Scan(&present)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, core.NewError(core.ErrNotFound, "mysql.explorer.write", "对象或关联表已变化，请刷新目录", nil)
	}
	if err != nil {
		return nil, classify(err, "mysql.explorer.identity", s)
	}
	var definition string
	if op.Verb == "replace" || op.Verb == "clone" && e.Kind == browse.ExplorerFunction {
		rows, _, err := a.exploreDefinition(ctx, db, browse.ExplorerRequest{Parent: e}, s)
		if err != nil {
			return nil, err
		}
		definition = rows[0].Detail
	}
	statements, err := browse.ObjectStatements("mysql", op, definition)
	if err != nil {
		return nil, err
	}
	for _, statement := range statements {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			return nil, classify(err, "mysql.explorer.write", s)
		}
	}
	return &core.ResultSnapshot{Target: t, Permission: core.PermissionReadWrite}, nil
}
