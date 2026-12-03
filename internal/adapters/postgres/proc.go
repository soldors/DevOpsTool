package postgres

// proc.go · PostgreSQL 存储过程清单与参数解析（browse.ProcCatalogReader 实现）。

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func (a *Adapter) ListProcedures(ctx context.Context, t core.Target, s core.Secrets, req browse.ProcRequest) ([]browse.ProcSummary, error) {
	var out []browse.ProcSummary
	schema := strings.TrimSpace(req.Schema)
	err := a.withConn(ctx, useDatabase(t, ""), s, "", func(conn *pgx.Conn) error {
		const q = `SELECT n.nspname, p.proname
FROM pg_catalog.pg_proc p
JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
WHERE p.prokind = 'p'
  AND ($1 = '' OR n.nspname = $1)
ORDER BY n.nspname, p.proname`
		rows, e := conn.Query(ctx, q, schema)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var ps browse.ProcSummary
			if e := rows.Scan(&ps.Schema, &ps.Name); e != nil {
				return e
			}
			out = append(out, ps)
		}
		return rows.Err()
	})
	return out, err
}

func (a *Adapter) ProcedureParams(ctx context.Context, t core.Target, s core.Secrets, req browse.ProcRequest) ([]browse.ProcParam, error) {
	var out []browse.ProcParam
	schema := strings.TrimSpace(req.Schema)
	err := a.withConn(ctx, useDatabase(t, ""), s, "", func(conn *pgx.Conn) error {
		const q = `SELECT p.proargnames, p.proargmodes,
       COALESCE((SELECT array_agg(pg_catalog.format_type(x, NULL) ORDER BY ord)
                 FROM unnest(p.proargtypes) WITH ORDINALITY AS u(x, ord)), '{}')
FROM pg_catalog.pg_proc p
JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
WHERE p.prokind = 'p' AND p.proname = $1 AND ($2 = '' OR n.nspname = $2)
LIMIT 1`
		var names, modes, types []string
		row := conn.QueryRow(ctx, q, req.Name, schema)
		if e := row.Scan(&names, &modes, &types); e != nil {
			if e == pgx.ErrNoRows {
				return nil
			}
			return e
		}
		out = procParamsFromCatalog(names, modes, types)
		return nil
	})
	return out, err
}

// procParamsFromCatalog 依据 proargnames/proargmodes/proargtypes 还原参数。
func procParamsFromCatalog(names, modes, types []string) []browse.ProcParam {
	var out []browse.ProcParam
	for i, typ := range types {
		name := ""
		if i < len(names) {
			name = names[i]
		}
		dir := browse.ProcParamIn
		if i < len(modes) {
			switch modes[i] {
			case "o", "b": // OUT / INOUT
				if modes[i] == "o" {
					dir = browse.ProcParamOut
				} else {
					dir = browse.ProcParamInOut
				}
			case "t": // TABLE column，与 OUT 类似，跳过命名
				continue
			case "v": // VARIADIC
				dir = browse.ProcParamIn
			}
		}
		if name == "" {
			name = fmt.Sprintf("$%d", i+1)
		}
		out = append(out, browse.ProcParam{
			Name:      name,
			Position:  i + 1,
			Direction: dir,
			DataType:  typ,
		})
	}
	return out
}
