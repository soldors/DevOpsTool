package mysql

// proc.go · MySQL 存储过程清单与参数解析（browse.ProcCatalogReader 实现）。

import (
	"context"
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func (a *Adapter) ListProcedures(ctx context.Context, t core.Target, s core.Secrets, req browse.ProcRequest) ([]browse.ProcSummary, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, err
	}
	schema := strings.TrimSpace(req.Schema)
	if schema == "" {
		schema = strings.TrimSpace(t.Database)
	}
	const q = `SELECT ROUTINE_SCHEMA, ROUTINE_NAME
FROM information_schema.ROUTINES
WHERE ROUTINE_SCHEMA = ?
  AND ROUTINE_TYPE = 'PROCEDURE'
ORDER BY ROUTINE_NAME`
	rows, err := db.QueryContext(ctx, q, schema)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []browse.ProcSummary
	for rows.Next() {
		var ps browse.ProcSummary
		if err := rows.Scan(&ps.Schema, &ps.Name); err != nil {
			return nil, err
		}
		out = append(out, ps)
	}
	return out, rows.Err()
}

func (a *Adapter) ProcedureParams(ctx context.Context, t core.Target, s core.Secrets, req browse.ProcRequest) ([]browse.ProcParam, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, err
	}
	schema := strings.TrimSpace(req.Schema)
	if schema == "" {
		schema = strings.TrimSpace(t.Database)
	}
	const q = `SELECT COALESCE(PARAMETER_NAME,''), ORDINAL_POSITION, PARAMETER_MODE, DTD_IDENTIFIER
FROM information_schema.PARAMETERS
WHERE SPECIFIC_SCHEMA = ? AND SPECIFIC_NAME = ? AND ORDINAL_POSITION > 0
ORDER BY ORDINAL_POSITION`
	rows, err := db.QueryContext(ctx, q, schema, req.Name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []browse.ProcParam
	for rows.Next() {
		var (
			name   string
			pos    int
			mode   sqlNullString
			dtd    sqlNullString
		)
		if err := rows.Scan(&name, &pos, &mode, &dtd); err != nil {
			return nil, err
		}
		dir := browse.ProcParamIn
		switch strings.ToUpper(strings.TrimSpace(mode.String)) {
		case "OUT":
			dir = browse.ProcParamOut
		case "INOUT":
			dir = browse.ProcParamInOut
		}
		out = append(out, browse.ProcParam{
			Name:      name,
			Position:  pos,
			Direction: dir,
			DataType:  strings.TrimSpace(dtd.String),
		})
	}
	return out, rows.Err()
}

// sqlNullString 轻量包装，避免直接依赖 database/sql 的 NullString 语义差异。
type sqlNullString struct {
	String string
	Valid  bool
}

func (n *sqlNullString) Scan(v any) error {
	if v == nil {
		n.String, n.Valid = "", false
		return nil
	}
	switch x := v.(type) {
	case string:
		n.String, n.Valid = x, true
	case []byte:
		n.String, n.Valid = string(x), true
	default:
		n.Valid = false
	}
	return nil
}
