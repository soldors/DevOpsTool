package postgres

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
	"opstool/internal/core/sqltext"
)

// RunProcedure opens a writable connection for the selected procedure only.
func (a *Adapter) RunProcedure(ctx context.Context, t core.Target, s core.Secrets, op browse.ProcedureAction, limit int) (*core.ResultSnapshot, error) {
	if t.ReadOnly {
		return nil, core.NewError(core.ErrPermission, "postgres.procedure", "当前连接只读", nil)
	}
	writable := *a
	writable.ReadOnlySession = false
	conn, _, err := writable.openConn(ctx, t, s, statementTimeoutMillis(ctx))
	if err != nil {
		return nil, err
	}
	defer conn.Close(context.Background())

	var oid uint32
	var signature, source string
	err = conn.QueryRow(ctx, `SELECT p.oid, pg_catalog.pg_get_function_identity_arguments(p.oid),
		pg_catalog.pg_get_functiondef(p.oid)
		FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace
		WHERE p.prokind='p' AND n.nspname=$1 AND p.proname=$2 AND
		(($3::oid<>0 AND p.oid=$3) OR ($3=0 AND
		  (SELECT count(*) FROM pg_catalog.pg_proc x WHERE x.pronamespace=p.pronamespace AND x.proname=p.proname AND x.prokind='p')=1))`,
		op.Schema, op.Name, op.OID).Scan(&oid, &signature, &source)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, core.NewError(core.ErrInvalid, "postgres.procedure", "无法确认过程签名，请从对象浏览器选择后刷新重试", nil)
	}
	if err != nil {
		return nil, classify(err, "postgres.procedure.identity", s)
	}
	q := QuoteQualified(op.Schema, op.Name)
	if op.Verb == "call" {
		return runCatalogProcedure(ctx, conn, t, s, op, oid, q, limit)
	}
	if op.OID == 0 {
		return nil, core.NewError(core.ErrInvalid, "postgres.procedure", "请刷新目录后再修改过程", nil)
	}
	var ddl string
	switch op.Verb {
	case "rename":
		ddl = "ALTER PROCEDURE " + q + "(" + signature + ") RENAME TO " + QuoteIdentifier(op.NewName)
	case "drop":
		ddl = "DROP PROCEDURE " + q + "(" + signature + ")"
	case "clone":
		ddl, err = sqltext.ProcedureCloneSQL(source, sqlident.Postgres, op.Schema, op.Name, op.NewName)
	case "alter":
		ddl, err = sqltext.ReplacePostgresProcedureSQL(source, op.Definition, op.Schema, op.Name)
	default:
		return nil, core.NewError(core.ErrInvalid, "postgres.procedure", "不支持的存储过程操作", nil)
	}
	if err != nil {
		return nil, err
	}
	if _, err := conn.Exec(ctx, ddl); err != nil {
		return nil, classify(err, "postgres.procedure.write", s)
	}
	return &core.ResultSnapshot{Target: t, Permission: core.PermissionReadWrite}, nil
}

func runCatalogProcedure(ctx context.Context, conn *pgx.Conn, t core.Target, s core.Secrets, op browse.ProcedureAction, oid uint32, q string, limit int) (*core.ResultSnapshot, error) {
	var modes, types, names []string
	err := conn.QueryRow(ctx, `SELECT p.proargmodes, ARRAY(
		SELECT pg_catalog.format_type(typ, NULL) FROM unnest(COALESCE(p.proallargtypes, p.proargtypes::oid[]))
		WITH ORDINALITY AS u(typ, pos) ORDER BY pos), p.proargnames FROM pg_catalog.pg_proc p WHERE p.oid=$1`,
		oid).Scan(&modes, &types, &names)
	if err != nil {
		return nil, classify(err, "postgres.procedure.params", s)
	}
	params := procParamsFromCatalog(names, modes, types)
	if len(params) != len(op.Call.Params) {
		return nil, core.NewError(core.ErrInvalid, "postgres.procedure", "过程参数已变化，请重新读取", nil)
	}
	var args []any
	var placeholders []string
	for i, p := range params {
		if p.Name != op.Call.Params[i].Name || string(p.Direction) != op.Call.Params[i].Direction {
			return nil, core.NewError(core.ErrInvalid, "postgres.procedure", "过程参数已变化，请重新读取", nil)
		}
		placeholder := "($" + strconv.Itoa(i+1) + "::pg_catalog.text)::" + p.DataType
		if i < len(modes) && modes[i] == "v" {
			placeholder = "VARIADIC " + placeholder
		}
		placeholders = append(placeholders, placeholder)
		v := op.Call.Values[p.Name]
		if p.Direction == browse.ProcParamOut || v.Null {
			args = append(args, nil)
		} else {
			args = append(args, v.Value)
		}
	}
	statement := "CALL " + q + "(" + strings.Join(placeholders, ", ") + ")"
	started := time.Now()
	rows, err := conn.Query(ctx, statement, args...)
	if err != nil {
		return nil, classify(err, "postgres.procedure.call", s)
	}
	defer rows.Close()
	if limit <= 0 {
		limit = core.PreviewRowLimit
	}
	snapshot, err := buildSnapshot(rows, min(limit, core.PreviewRowLimit), t, statement, core.PermissionReadWrite, started, nil)
	if err != nil {
		return nil, classify(err, "postgres.procedure.result", s)
	}
	return snapshot, nil
}
