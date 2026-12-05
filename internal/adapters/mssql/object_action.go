package mssql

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
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, classify(err, "mssql.explorer.write", s)
	}
	defer tx.Rollback()
	var kind, parent, parentSchema string
	var parentID int32
	var disabled bool
	var definition sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT RTRIM(o.type), o.parent_object_id,
		COALESCE(OBJECT_NAME(o.parent_object_id), N''), COALESCE(OBJECT_SCHEMA_NAME(o.parent_object_id), N''),
		OBJECT_DEFINITION(o.object_id), CONVERT(bit,COALESCE(g.is_disabled,0))
		FROM sys.objects o JOIN sys.schemas sc ON sc.schema_id=o.schema_id
		LEFT JOIN sys.triggers g ON g.object_id=o.object_id
		WHERE o.object_id=@id AND sc.name=@schema AND o.name=@name AND o.is_ms_shipped=0`,
		sql.Named("id", int32(e.OID)), sql.Named("schema", e.Schema), sql.Named("name", e.Name)).
		Scan(&kind, &parentID, &parent, &parentSchema, &definition, &disabled)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !objectActionKind(e, kind, uint32(parentID), parent) {
		return nil, core.NewError(core.ErrNotFound, "mssql.explorer.write", "对象或关联表已变化，请刷新目录", nil)
	}
	if err != nil {
		return nil, classify(err, "mssql.explorer.identity", s)
	}
	if e.Kind == browse.ExplorerTrigger {
		op.Entry.ParentSchema = parentSchema
	}
	statements, err := browse.ObjectStatements("mssql", op, definition.String)
	if err != nil {
		return nil, err
	}
	if e.Kind == browse.ExplorerTrigger && op.Verb == "replace" && disabled {
		restore, err := browse.ObjectStatements("mssql", browse.ObjectAction{Entry: op.Entry, Verb: "disable"}, "")
		if err != nil {
			return nil, err
		}
		statements = append(statements, restore...)
	}
	for _, statement := range statements {
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return nil, classify(err, "mssql.explorer.write", s)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, classify(err, "mssql.explorer.commit", s)
	}
	return &core.ResultSnapshot{Target: t, Permission: core.PermissionReadWrite}, nil
}

func objectActionKind(e browse.ExplorerEntry, kind string, parentID uint32, parent string) bool {
	switch e.Kind {
	case browse.ExplorerTable:
		return kind == "U"
	case browse.ExplorerView:
		return kind == "V"
	case browse.ExplorerFunction:
		return strings.Contains("|FN|TF|IF|FS|FT|", "|"+kind+"|")
	case browse.ExplorerTrigger:
		return (kind == "TR" || kind == "TA") && parentID != 0 &&
			(e.ParentOID == 0 || e.ParentOID == parentID) && e.Parent == parent
	}
	return false
}
