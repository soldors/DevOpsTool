package mssql

// proc.go · SQL Server 存储过程清单与参数解析（browse.ProcCatalogReader 实现）。

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func (a *Adapter) ListProcedures(ctx context.Context, t core.Target, s core.Secrets, req browse.ProcRequest) (result []browse.ProcSummary, retErr error) {
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return nil, err
	}
	defer watchProcPool(ctx, t, s, db)(&retErr)
	q := `SELECT SCHEMA_NAME(o.schema_id) AS sch, o.name
FROM sys.procedures o
WHERE o.is_ms_shipped = 0`
	var args []any
	if schema := strings.TrimSpace(req.Schema); schema != "" {
		q += " AND SCHEMA_NAME(o.schema_id) = @p1"
		args = append(args, sql.Named("p1", schema))
	}
	q += " ORDER BY sch, o.name"
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, classify(err, "mssql.proc.list", s)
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

// ListProceduresWithParams 在小清单中合并参数读取。较大的清单或参数集按选择加载。
func (a *Adapter) ListProceduresWithParams(ctx context.Context, t core.Target, s core.Secrets, req browse.ProcRequest) (result []browse.ProcSummary, prefetched map[browse.ProcSummary][]browse.ProcParam, retErr error) {
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return nil, nil, err
	}
	defer watchProcPool(ctx, t, s, db)(&retErr)
	const maxProcedures, maxParams = 12, 128
	const q = `
DECLARE @listed TABLE (object_id int PRIMARY KEY, sch sysname, name sysname);
INSERT INTO @listed
SELECT o.object_id, sc.name, o.name
FROM sys.procedures o
JOIN sys.schemas sc ON sc.schema_id = o.schema_id
WHERE o.is_ms_shipped = 0 AND (@schema = N'' OR sc.name = @schema);
SELECT object_id, sch, name FROM @listed ORDER BY sch, name;

IF (SELECT COUNT(*) FROM @listed) <= @maxProcedures
BEGIN
    SELECT TOP (@rowLimit) p.object_id, ` + procParamFields + `
    FROM @listed o
    JOIN sys.parameters p ON p.object_id = o.object_id
    JOIN sys.types ty ON ty.user_type_id = p.user_type_id
    WHERE p.parameter_id > 0
    ORDER BY p.object_id, p.parameter_id;
END;`
	rows, err := db.QueryContext(ctx, q, sql.Named("schema", strings.TrimSpace(req.Schema)),
		sql.Named("maxProcedures", maxProcedures), sql.Named("rowLimit", maxParams+1))
	if err != nil {
		return nil, nil, classify(err, "mssql.proc.list", s)
	}
	defer rows.Close()
	var procs []browse.ProcSummary
	byID := make(map[int]browse.ProcSummary, maxProcedures)
	for rows.Next() {
		var id int
		var proc browse.ProcSummary
		if err := rows.Scan(&id, &proc.Schema, &proc.Name); err != nil {
			return nil, nil, err
		}
		procs = append(procs, proc)
		if len(procs) <= maxProcedures {
			byID[id] = proc
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if !rows.NextResultSet() {
		return procs, nil, rows.Err()
	}
	params := make(map[browse.ProcSummary][]browse.ProcParam, len(byID))
	for _, proc := range byID {
		params[proc] = nil
	}
	count := 0
	for rows.Next() {
		count++
		if count > maxParams {
			return procs, nil, nil
		}
		var id int
		param, err := scanProcParam(rows, &id)
		if err != nil {
			return nil, nil, err
		}
		proc := byID[id]
		params[proc] = append(params[proc], param)
	}
	return procs, params, rows.Err()
}

const procParamFields = `p.name, p.parameter_id, p.is_output, p.is_nullable, p.has_default_value,
       ty.name, p.max_length, p.precision, p.scale`

func (a *Adapter) ProcedureParams(ctx context.Context, t core.Target, s core.Secrets, req browse.ProcRequest) (result []browse.ProcParam, retErr error) {
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return nil, err
	}
	defer watchProcPool(ctx, t, s, db)(&retErr)
	query, args := procParamsQuery(req)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, classify(err, "mssql.proc.params", s)
	}
	defer rows.Close()
	var out []browse.ProcParam
	for rows.Next() {
		param, err := scanProcParam(rows, nil)
		if err != nil {
			return nil, err
		}
		out = append(out, param)
	}
	return out, rows.Err()
}

func scanProcParam(rows *sql.Rows, objectID *int) (browse.ProcParam, error) {
	var name sql.NullString
	var param browse.ProcParam
	var isOutput bool
	var typeName string
	var maxLen int64
	var precision, scale int
	fields := []any{&name, &param.Position, &isOutput, &param.IsNullable, &param.HasDefault, &typeName, &maxLen, &precision, &scale}
	if objectID != nil {
		fields = append([]any{objectID}, fields...)
	}
	if err := rows.Scan(fields...); err != nil {
		return browse.ProcParam{}, err
	}
	param.Direction = browse.ProcParamIn
	if isOutput {
		param.Direction = browse.ProcParamOut
	}
	param.Name = name.String
	if param.Name == "" {
		param.Name = fmt.Sprintf("#%d", param.Position)
	}
	param.DataType = formatMSSQLParamType(typeName, maxLen, precision, scale)
	return param, nil
}

// formatMSSQLParamType 处理 nvarchar/nchar 长度折半与 -1 -> MAX，并拼接 precision/scale。
func formatMSSQLParamType(typeName string, maxLen int64, precision, scale int) string {
	lower := strings.ToLower(typeName)
	switch lower {
	case "nvarchar", "nchar":
		if maxLen == -1 {
			return strings.ToUpper(typeName[:1]) + typeName[1:] + "(MAX)"
		}
		n := maxLen / 2
		if n < 1 {
			n = 1
		}
		return fmt.Sprintf("%s(%d)", typeName, n)
	case "varchar", "char", "varbinary", "binary":
		if maxLen == -1 {
			return fmt.Sprintf("%s(MAX)", typeName)
		}
		return fmt.Sprintf("%s(%d)", typeName, maxLen)
	case "decimal", "numeric":
		return fmt.Sprintf("%s(%d,%d)", typeName, precision, scale)
	case "datetime2", "datetimeoffset", "time":
		return fmt.Sprintf("%s(%d)", typeName, scale)
	}
	return typeName
}

func procParamsQuery(req browse.ProcRequest) (string, []any) {
	q := `SELECT ` + procParamFields + `
FROM sys.procedures o
JOIN sys.schemas sc ON sc.schema_id = o.schema_id
JOIN sys.parameters p ON p.object_id = o.object_id
JOIN sys.types ty ON ty.user_type_id = p.user_type_id
WHERE o.is_ms_shipped = 0`
	args := []any{sql.Named("name", req.Name)}
	if schema := strings.TrimSpace(req.Schema); schema != "" {
		q += " AND sc.name = @schema"
		args = append(args, sql.Named("schema", schema))
	}
	return q + ` AND o.name = @name AND p.parameter_id > 0
ORDER BY p.parameter_id
OPTION (RECOMPILE)`, args
}

// Detach the pool even if the driver is still waiting for cancellation.
// discardPool checks db identity so a late callback cannot retire a replacement.
func watchProcPool(ctx context.Context, t core.Target, s core.Secrets, db *sql.DB) func(*error) {
	discard := func() { discardPool(t, s, db) }
	stop := context.AfterFunc(ctx, discard)
	return func(ret *error) {
		if !stop() {
			return
		}
		err := *ret
		if ctx.Err() != nil {
			discard()
			return
		}
		if err == nil {
			return
		}
		var transport net.Error
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, driver.ErrBadConn) ||
			errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.As(err, &transport) ||
			core.IsKind(err, core.ErrAddress) || core.IsKind(err, core.ErrTimeout) ||
			classify(err, "mssql.proc", s).Kind == core.ErrAddress {
			discard()
		}
	}
}
