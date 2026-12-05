package oracle

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func (a *Adapter) RunObjectAction(ctx context.Context, t core.Target, s core.Secrets, op browse.ObjectAction) (*core.ResultSnapshot, error) {
	if err := op.CheckTarget(t); err != nil {
		return nil, err
	}
	e := op.Entry
	kind := strings.ToUpper(string(e.Kind))
	switch e.Kind {
	case browse.ExplorerTable, browse.ExplorerFunction, browse.ExplorerTrigger:
	case browse.ExplorerView:
		if e.RelationKind == browse.ObjectMaterializedView {
			kind = "MATERIALIZED VIEW"
		}
	default:
		return nil, core.NewError(core.ErrInvalid, "oracle.explorer.write", "不支持此类对象", nil)
	}
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, err
	}
	err = withOracleSchema(ctx, db, e.Schema, func(conn *sql.Conn) error {
		var id uint32
		err := conn.QueryRowContext(ctx, `SELECT OBJECT_ID FROM ALL_OBJECTS
			WHERE OWNER=:1 AND OBJECT_NAME=:2 AND OBJECT_TYPE=:3 AND SUBOBJECT_NAME IS NULL`, e.Schema, e.Name, kind).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) || err == nil && e.OID != 0 && e.OID != id {
			return core.NewError(core.ErrNotFound, "oracle.explorer.write", "对象已变化，请刷新目录", nil)
		}
		if err != nil {
			return classify(err, "oracle.explorer.identity", s)
		}
		if e.Kind == browse.ExplorerTrigger {
			var parent string
			if err := conn.QueryRowContext(ctx, `SELECT TABLE_OWNER,TABLE_NAME,STATUS FROM ALL_TRIGGERS
				WHERE OWNER=:1 AND TRIGGER_NAME=:2 AND TABLE_NAME IS NOT NULL`, e.Schema, e.Name).Scan(&op.Entry.ParentSchema, &parent, &op.Entry.TriggerStatus); err != nil {
				return classify(err, "oracle.explorer.trigger", s)
			}
			if parent != e.Parent {
				return core.NewError(core.ErrNotFound, "oracle.explorer.trigger", "触发器所属关系已变化，请刷新目录", nil)
			}
		}
		var definition string
		if op.Verb == "replace" || op.Verb == "clone" && e.Kind == browse.ExplorerFunction {
			if err := conn.QueryRowContext(ctx, "SELECT DBMS_METADATA.GET_DDL(:1,:2,:3) FROM DUAL", kind, e.Name, e.Schema).Scan(&definition); err != nil {
				return classify(err, "oracle.explorer.definition", s)
			}
		}
		statements, err := browse.ObjectStatements("oracle", op, definition)
		if err != nil {
			return err
		}
		if e.Kind == browse.ExplorerTrigger && op.Verb == "replace" && op.Entry.TriggerStatus == "DISABLED" {
			restore, err := browse.ObjectStatements("oracle", browse.ObjectAction{Entry: op.Entry, Verb: "disable"}, "")
			if err != nil {
				return err
			}
			statements = append(statements, restore...)
		}
		for _, statement := range statements {
			if _, err := conn.ExecContext(ctx, statement); err != nil {
				return classify(err, "oracle.explorer.write", s)
			}
		}
		if (op.Verb == "replace" || op.Verb == "compile" || op.Verb == "clone" && e.Kind == browse.ExplorerFunction) && e.Kind != browse.ExplorerTable {
			name := e.Name
			if op.Verb == "clone" {
				name = op.Name
			}
			var state string
			if err := conn.QueryRowContext(ctx, "SELECT STATUS FROM ALL_OBJECTS WHERE OWNER=:1 AND OBJECT_NAME=:2 AND OBJECT_TYPE=:3",
				e.Schema, name, kind).Scan(&state); err != nil {
				return classify(err, "oracle.explorer.compile", s)
			}
			if state == "INVALID" {
				var detail string
				_ = conn.QueryRowContext(ctx, `SELECT TEXT FROM (SELECT TEXT FROM ALL_ERRORS
					WHERE OWNER=:1 AND NAME=:2 AND TYPE=:3 ORDER BY SEQUENCE) WHERE ROWNUM=1`, e.Schema, name, kind).Scan(&detail)
				return core.NewError(core.ErrInvalid, "oracle.explorer.compile", "定义已下发，但对象编译未通过："+strings.TrimSpace(detail), nil)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &core.ResultSnapshot{Target: t, Permission: core.PermissionReadWrite}, nil
}
