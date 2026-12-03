package mssql

// proc.go · SQL Server 存储过程清单与参数解析（browse.ProcCatalogReader 实现）。

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func (a *Adapter) ListProcedures(ctx context.Context, t core.Target, s core.Secrets, req browse.ProcRequest) ([]browse.ProcSummary, error) {
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return nil, err
	}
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
		return nil, classifyDBErr(err, "mssql.proc.list")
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
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return nil, err
	}
	// 参数元数据：sys.parameters + sys.types。nvarchar/nchar 字节长度折半、-1 -> MAX。
	const q = `
SELECT p.name, p.parameter_id, p.is_output, p.is_nullable, p.has_default_value,
       ty.name AS type_name, p.max_length, p.precision, p.scale,
       ty.is_user_defined
FROM sys.parameters p
JOIN sys.types ty ON ty.user_type_id = p.user_type_id
JOIN sys.objects o ON o.object_id = p.object_id
JOIN sys.schemas sc ON sc.schema_id = o.schema_id
WHERE o.name = @name AND (@schema = '' OR sc.name = @schema)
  AND p.parameter_id > 0
ORDER BY p.parameter_id`
	rows, err := db.QueryContext(ctx, q,
		sql.Named("name", req.Name), sql.Named("schema", strings.TrimSpace(req.Schema)))
	if err != nil {
		return nil, classifyDBErr(err, "mssql.proc.params")
	}
	defer rows.Close()
	var out []browse.ProcParam
	for rows.Next() {
		var (
			name       sql.NullString
			pos        int
			isOutput   bool
			isNullable bool
			hasDefault bool
			typeName   string
			maxLen     int64
			precision  int
			scale      int
			userDef    bool
		)
		if err := rows.Scan(&name, &pos, &isOutput, &isNullable, &hasDefault, &typeName, &maxLen, &precision, &scale, &userDef); err != nil {
			return nil, err
		}
		dir := browse.ProcParamIn
		if isOutput {
			dir = browse.ProcParamOut
		}
		if name.String == "" {
			// 位置参数（RETURN 或匿名）：以 #<pos> 占位。
			name.String = fmt.Sprintf("#%d", pos)
		}
		out = append(out, browse.ProcParam{
			Name:       name.String,
			Position:   pos,
			Direction:  dir,
			DataType:   formatMSSQLParamType(typeName, maxLen, precision, scale),
			IsNullable: isNullable,
			HasDefault: hasDefault,
		})
	}
	return out, rows.Err()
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

func classifyDBErr(err error, stage string) error {
	if err == nil {
		return nil
	}
	return core.NewError(core.ErrState, stage, err.Error(), err)
}

var _ = strconv.Itoa

