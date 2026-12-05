package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func (a *Adapter) RunObjectAction(ctx context.Context, t core.Target, s core.Secrets, op browse.ObjectAction) (*core.ResultSnapshot, error) {
	if err := op.CheckTarget(t); err != nil {
		return nil, err
	}
	writable := *a
	writable.ReadOnlySession = false
	conn, _, err := writable.openConn(ctx, t, s, statementTimeoutMillis(ctx))
	if err != nil {
		return nil, err
	}
	defer conn.Close(context.Background())
	tx, err := conn.Begin(ctx)
	if err != nil {
		return nil, classify(err, "postgres.explorer.begin", s)
	}
	defer tx.Rollback(context.Background())
	op.Entry, err = verifyObjectAction(ctx, tx, op.Entry)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, core.NewError(core.ErrNotFound, "postgres.explorer.write", "对象或关联表已变化，请刷新目录", nil)
	}
	if err != nil {
		return nil, classify(err, "postgres.explorer.identity", s)
	}
	var definition string
	if op.Verb == "replace" || (op.Verb == "clone" && op.Entry.Kind == browse.ExplorerFunction) {
		definition, err = explorerDefinition(ctx, conn, op.Entry)
		if err != nil {
			return nil, classify(err, "postgres.explorer.definition", s)
		}
	}
	statements, err := browse.ObjectStatements("postgres", op, definition)
	if err != nil {
		return nil, err
	}
	if op.Entry.Kind == browse.ExplorerTrigger && op.Verb == "replace" && op.Entry.TriggerStatus != "O" {
		verb := "enable"
		if op.Entry.TriggerStatus == "D" {
			verb = "disable"
		}
		restore, err := browse.ObjectStatements("postgres", browse.ObjectAction{Entry: op.Entry, Verb: verb}, "")
		if err != nil {
			return nil, err
		}
		statements = append(statements, restore...)
	}
	for _, statement := range statements {
		if _, err := tx.Exec(ctx, statement); err != nil {
			return nil, classify(err, "postgres.explorer.write", s)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, classify(err, "postgres.explorer.commit", s)
	}
	return &core.ResultSnapshot{Target: t, Permission: core.PermissionReadWrite}, nil
}

func verifyObjectAction(ctx context.Context, tx pgx.Tx, e browse.ExplorerEntry) (browse.ExplorerEntry, error) {
	var id uint32
	switch e.Kind {
	case browse.ExplorerFunction:
		err := tx.QueryRow(ctx, `SELECT pg_catalog.pg_get_function_identity_arguments(p.oid)
			FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace
			WHERE p.oid=$1 AND n.nspname=$2 AND p.proname=$3 AND p.prokind IN ('f','w')`, e.OID, e.Schema, e.Name).Scan(&e.Signature)
		return e, err
	case browse.ExplorerTrigger:
		err := tx.QueryRow(ctx, `SELECT n.nspname, c.oid, g.tgenabled::text
			FROM pg_catalog.pg_trigger g JOIN pg_catalog.pg_class c ON c.oid=g.tgrelid
			JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
			WHERE g.oid=$1 AND n.nspname=$2 AND g.tgname=$3 AND NOT g.tgisinternal AND c.relname=$4
			AND ($5::oid=0 OR c.oid=$5)`, e.OID, e.Schema, e.Name, e.Parent, e.ParentOID).Scan(&e.ParentSchema, &id, &e.TriggerStatus)
		e.ParentOID = id
		return e, err
	case browse.ExplorerTable, browse.ExplorerView:
		var relkind string
		err := tx.QueryRow(ctx, `SELECT c.relkind::text FROM pg_catalog.pg_class c
			JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
			WHERE c.oid=$1 AND n.nspname=$2 AND c.relname=$3`, e.OID, e.Schema, e.Name).Scan(&relkind)
		if err == nil && (e.Kind == browse.ExplorerTable && (relkind != "r" && relkind != "p" && relkind != "f") ||
			e.Kind == browse.ExplorerView && (relkind != "v" && relkind != "m")) {
			return e, pgx.ErrNoRows
		}
		e.RelationKind = postgresObjectKind(relkind)
		return e, err
	}
	return e, pgx.ErrNoRows
}
