package oracle

// proc.go · Oracle 存储过程清单与参数解析（browse.ProcCatalogReader 实现）。

import (
	"context"
	"database/sql"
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
	var out []browse.ProcSummary
	err = withOracleSchema(ctx, db, schema, func(conn *sql.Conn) error {
		owner := schema
		if owner == "" {
			if e := conn.QueryRowContext(ctx, "SELECT USER FROM DUAL").Scan(&owner); e != nil {
				return e
			}
		}
		// ALL_PROCEDURES 覆盖独立 PROCEDURE 与 PACKAGE.PROCEDURE（PROCEDURE_NAME 非空）。
		const q = `SELECT OWNER, OBJECT_NAME, PROCEDURE_NAME
FROM ALL_PROCEDURES
WHERE OWNER = :1 AND PROCEDURE_NAME IS NOT NULL
UNION ALL
SELECT OWNER, OBJECT_NAME, NULL
FROM ALL_OBJECTS
WHERE OWNER = :2 AND OBJECT_TYPE = 'PROCEDURE'
ORDER BY 1,2,3`
		rows, e := conn.QueryContext(ctx, q, owner, owner)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var own, obj string
			var pkg sql.NullString
			if e := rows.Scan(&own, &obj, &pkg); e != nil {
				return e
			}
			ps := browse.ProcSummary{Schema: own, Name: obj}
			if pkg.Valid && pkg.String != "" && !strings.EqualFold(pkg.String, obj) {
				ps.Package = obj
				ps.Name = pkg.String
			}
			// 去重
			dup := false
			for _, existing := range out {
				if existing.Schema == ps.Schema && existing.Package == ps.Package && existing.Name == ps.Name {
					dup = true
					break
				}
			}
			if !dup {
				out = append(out, ps)
			}
		}
		return rows.Err()
	})
	return out, err
}

func (a *Adapter) ProcedureParams(ctx context.Context, t core.Target, s core.Secrets, req browse.ProcRequest) ([]browse.ProcParam, error) {
	db, err := a.db(ctx, t, s)
	if err != nil {
		return nil, err
	}
	schema := strings.TrimSpace(req.Schema)
	var out []browse.ProcParam
	err = withOracleSchema(ctx, db, schema, func(conn *sql.Conn) error {
		owner := schema
		if owner == "" {
			if e := conn.QueryRowContext(ctx, "SELECT USER FROM DUAL").Scan(&owner); e != nil {
				return e
			}
		}
		const q = `SELECT ARGUMENT_NAME, POSITION, IN_OUT, DATA_TYPE, DATA_LENGTH, DATA_PRECISION, DATA_SCALE
FROM ALL_ARGUMENTS
WHERE OWNER = :1 AND OBJECT_NAME = :2 AND (PACKAGE_NAME = :3 OR (:3 IS NULL AND PACKAGE_NAME IS NULL))
  AND POSITION > 0
ORDER BY POSITION`
		var pkg any
		if req.Package != "" {
			pkg = req.Package
		}
		rows, e := conn.QueryContext(ctx, q, owner, req.Name, pkg)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var (
				argName  sql.NullString
				pos      int
				inOut    string
				dataType sql.NullString
				dataLen  sql.NullInt64
				prec     sql.NullInt64
				scale    sql.NullInt64
			)
			if e := rows.Scan(&argName, &pos, &inOut, &dataType, &dataLen, &prec, &scale); e != nil {
				return e
			}
			dir := browse.ProcParamIn
			switch strings.ToUpper(strings.TrimSpace(inOut)) {
			case "OUT":
				dir = browse.ProcParamOut
			case "IN/OUT", "INOUT":
				dir = browse.ProcParamInOut
			}
			dt := strings.TrimSpace(dataType.String)
			if strings.EqualFold(dt, "REF CURSOR") {
				dt = "SYS_REFCURSOR"
			}
			out = append(out, browse.ProcParam{
				Name:      argName.String,
				Position:  pos,
				Direction: dir,
				DataType:  formatOracleParamType(dt, dataLen.Int64, prec.Int64, scale.Int64),
			})
		}
		return rows.Err()
	})
	return out, err
}

func formatOracleParamType(dt string, dataLen, prec, scale int64) string {
	switch strings.ToUpper(dt) {
	case "VARCHAR2", "NVARCHAR2", "CHAR", "NCHAR", "RAW":
		if dataLen > 0 {
			return strings.ToUpper(dt) + "(" + itoa64(dataLen) + ")"
		}
	case "NUMBER":
		if prec > 0 {
			if scale >= 0 {
				return "NUMBER(" + itoa64(prec) + "," + itoa64(scale) + ")"
			}
			return "NUMBER(" + itoa64(prec) + ")"
		}
	}
	return dt
}

func itoa64(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
