package mssql

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
	"opstool/internal/core/sqltext"
)

var procedureParamName = regexp.MustCompile(`^@?[\pL_][\pL\pN_]*$`)
var procedureOutputType = regexp.MustCompile(`(?i)^[a-z][a-z0-9_]*(?:\((?:max|[0-9]{1,6})(?:,[0-9]{1,6})?\))?$`)

// RunProcedure keeps direct object operations separate from the read-only SQL runner.
func (a *Adapter) RunProcedure(ctx context.Context, t core.Target, s core.Secrets, op browse.ProcedureAction, limit int) (*core.ResultSnapshot, error) {
	if t.ReadOnly {
		return nil, core.NewError(core.ErrPermission, "mssql.procedure", "当前连接只读", nil)
	}
	if op.Schema == "" || op.Name == "" || strings.ContainsRune(op.Schema+op.Name, 0) {
		return nil, core.NewError(core.ErrInvalid, "mssql.procedure", "存储过程身份不完整", nil)
	}
	q := sqlident.QuoteQualified(sqlident.MSSQL, op.Schema, op.Name)
	if op.Verb == "call" {
		db, err := pooledDB(ctx, t, s)
		if err != nil {
			return nil, err
		}
		var id uint32
		if err = db.QueryRowContext(ctx, "SELECT object_id FROM sys.procedures WHERE object_id=OBJECT_ID(@target) AND (@oid=0 OR object_id=@oid)", sql.Named("target", q), sql.Named("oid", int64(op.OID))).Scan(&id); err != nil {
			return nil, classify(err, "mssql.procedure.identity", s)
		}
		spec := op.Call
		spec.Dialect, spec.Schema, spec.Name = sqlident.MSSQL, op.Schema, op.Name
		for _, param := range spec.Params {
			if !procedureParamName.MatchString(param.Name) || param.Direction != "IN" && !procedureOutputType.MatchString(param.DataType) {
				return nil, core.NewError(core.ErrInvalid, "mssql.procedure", "参数目录含不支持的标识符或输出类型", nil)
			}
		}
		text, err := sqlident.BuildProcExecSQL(spec)
		if err != nil {
			return nil, err
		}
		if limit <= 0 {
			limit = core.PreviewRowLimit
		}
		snapshot, _, err := a.runQueryOnce(ctx, t, s, text, min(limit, core.PreviewRowLimit), nil)
		if snapshot != nil {
			snapshot.Permission = core.PermissionReadWrite
		}
		return snapshot, err
	}
	if op.OID == 0 || strings.ContainsRune(op.NewName, 0) {
		return nil, core.NewError(core.ErrInvalid, "mssql.procedure", "请刷新目录后再修改过程", nil)
	}
	db, err := pooledDB(ctx, t, s)
	if err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, classify(err, "mssql.procedure.begin", s)
	}
	defer tx.Rollback()
	var source sql.NullString
	if err = tx.QueryRowContext(ctx, "SELECT OBJECT_DEFINITION(object_id) FROM sys.procedures WHERE object_id=OBJECT_ID(@target) AND object_id=@oid",
		sql.Named("target", q), sql.Named("oid", int64(op.OID))).Scan(&source); err != nil {
		return nil, classify(err, "mssql.procedure.identity", s)
	}
	switch op.Verb {
	case "rename":
		if op.NewName == "" {
			return nil, fmt.Errorf("新名称不能为空")
		}
		_, err = tx.ExecContext(ctx, "EXEC sys.sp_rename @objname=@target,@newname=@newname,@objtype=N'OBJECT'", sql.Named("target", q), sql.Named("newname", op.NewName))
	case "drop":
		_, err = tx.ExecContext(ctx, "DROP PROCEDURE "+q)
	case "clone", "alter":
		next, body := op.NewName, source.String
		if op.Verb == "alter" {
			next, body = op.Name, op.Definition
		} else {
			body, err = sqltext.RewriteSQLServerProcedureDefinition(body, op.Schema, op.Name)
			if err != nil {
				return nil, err
			}
		}
		ddl, parseErr := sqltext.ProcedureCloneSQL(body, sqlident.MSSQL, op.Schema, op.Name, next)
		if parseErr != nil {
			return nil, parseErr
		}
		if op.Verb == "alter" {
			ddl = "ALTER" + strings.TrimPrefix(ddl, "CREATE")
		}
		_, err = tx.ExecContext(ctx, ddl)
	default:
		return nil, core.NewError(core.ErrInvalid, "mssql.procedure", "不支持的存储过程操作", nil)
	}
	if err != nil {
		return nil, classify(err, "mssql.procedure.write", s)
	}
	if err = tx.Commit(); err != nil {
		return nil, classify(err, "mssql.procedure.commit", s)
	}
	return &core.ResultSnapshot{Target: t, Permission: core.PermissionReadWrite}, nil
}
