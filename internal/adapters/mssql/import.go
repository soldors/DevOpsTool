package mssql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"opstool/internal/core"
	"opstool/internal/core/datatransfer"
	"opstool/internal/core/sqlident"
)

func classifyImportError(err error, op string, secrets core.Secrets) *core.Error {
	if err == nil {
		return nil
	}
	kind := core.ErrInternal
	var existing *core.Error
	if errors.As(err, &existing) {
		kind = existing.Kind
	} else if classified := classify(err, op, secrets); classified != nil {
		kind = classified.Kind
	}
	message := "导入操作失败"
	switch kind {
	case core.ErrAuth:
		message = "数据库认证失败，请检查用户名与密码"
	case core.ErrAddress:
		message = "无法连接到目标数据库"
	case core.ErrTLS:
		message = "TLS/证书校验失败，请检查服务器证书配置"
	case core.ErrPermission:
		message = "导入操作被目标数据库拒绝"
	case core.ErrNotFound:
		message = "导入目标不存在或已失效"
	case core.ErrInvalid:
		message = "导入目标或数据校验失败"
	case core.ErrCanceled:
		message = "导入已取消"
	case core.ErrTimeout:
		message = "导入已超时"
	case core.ErrState:
		message = "导入状态异常，请独立核对目标表"
	}
	return core.NewError(kind, op, message, err)
}

type importQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (a *Adapter) InspectImportTable(ctx context.Context, target core.Target, secrets core.Secrets, schema, table string) (datatransfer.TableDescription, error) {
	db, err := a.open(ctx, target, secrets)
	if err != nil {
		return datatransfer.TableDescription{}, classifyImportError(err, "mssql.import.open", secrets)
	}
	defer db.Close()
	description, err := inspectImportTable(ctx, db, target, schema, table)
	if err != nil {
		return datatransfer.TableDescription{}, classifyImportError(err, "mssql.import.inspect", secrets)
	}
	return description, nil
}

func inspectImportTable(ctx context.Context, querier importQuerier, target core.Target, schema, table string) (datatransfer.TableDescription, error) {
	qualified := sqlident.QuoteQualified(string(target.Driver), schema, table)
	var objectID sql.NullInt64
	if err := querier.QueryRowContext(ctx, "SELECT OBJECT_ID(@qualified)", sql.Named("qualified", qualified)).Scan(&objectID); err != nil {
		return datatransfer.TableDescription{}, fmt.Errorf("mssql.import.inspect: %w", err)
	}
	if !objectID.Valid {
		return datatransfer.TableDescription{Exists: false}, nil
	}
	var kind string
	if err := querier.QueryRowContext(ctx, "SELECT type_desc FROM sys.objects WHERE object_id = @id", sql.Named("id", objectID.Int64)).Scan(&kind); err != nil {
		return datatransfer.TableDescription{}, fmt.Errorf("mssql.import.inspect: %w", err)
	}
	rows, err := querier.QueryContext(ctx, `SELECT c.name, TYPE_NAME(t.user_type_id), c.column_id,
       c.is_nullable, c.is_identity, c.is_computed,
       CASE WHEN c.default_object_id <> 0 THEN 1 ELSE 0 END,
       COALESCE(HAS_PERMS_BY_NAME(@qualified, 'OBJECT', 'INSERT'), 0)
FROM sys.columns c
JOIN sys.types t ON t.user_type_id = c.user_type_id
WHERE c.object_id = @id
ORDER BY c.column_id`, sql.Named("qualified", qualified), sql.Named("id", objectID.Int64))
	if err != nil {
		return datatransfer.TableDescription{}, fmt.Errorf("mssql.import.inspect: %w", err)
	}
	defer rows.Close()
	description := datatransfer.TableDescription{Exists: true, Kind: "other"}
	if kind == "USER_TABLE" {
		description.Kind = "table"
	}
	for rows.Next() {
		var column datatransfer.TableColumn
		var defaultValue int
		if err := rows.Scan(&column.Name, &column.TypeName, &column.Ordinal, &column.Nullable, &column.Identity, &column.Generated, &defaultValue, &column.CanInsert); err != nil {
			return datatransfer.TableDescription{}, fmt.Errorf("mssql.import.inspect: %w", err)
		}
		column.HasDefault = defaultValue != 0
		description.Columns = append(description.Columns, column)
	}
	if err := rows.Err(); err != nil {
		return datatransfer.TableDescription{}, fmt.Errorf("mssql.import.inspect: %w", err)
	}
	return description, nil
}

var _ datatransfer.TargetInspector = (*Adapter)(nil)
var _ datatransfer.ImportRunner = (*Adapter)(nil)

type mssqlImportSession struct {
	db      *sql.DB
	tx      *sql.Tx
	target  core.Target
	secrets core.Secrets
}

func (a *Adapter) OpenImport(ctx context.Context, plan *datatransfer.Plan, secrets core.Secrets, transactional bool) (datatransfer.ImportSession, error) {
	target := plan.Target()
	db, err := pooledDB(ctx, target, secrets)
	if err != nil {
		return nil, classifyImportError(err, "mssql.import.open", secrets)
	}
	session := &mssqlImportSession{db: db, target: target, secrets: secrets}
	if transactional {
		tx, err := db.BeginTx(context.WithoutCancel(ctx), nil)
		if err != nil {
			return nil, classifyImportError(err, "mssql.import.begin", secrets)
		}
		session.tx = tx
	}
	return session, nil
}

func (a *Adapter) RunImport(ctx context.Context, request datatransfer.ImportRequest, progress func(datatransfer.ImportProgress)) (datatransfer.ImportResult, error) {
	return datatransfer.ExecuteImport(ctx, request, a, progress)
}

func (s *mssqlImportSession) InspectImportTable(ctx context.Context, schema, table string) (datatransfer.TableDescription, error) {
	var querier importQuerier = s.db
	if s.tx != nil {
		querier = s.tx
	}
	description, err := inspectImportTable(ctx, querier, s.target, schema, table)
	if err != nil {
		return datatransfer.TableDescription{}, classifyImportError(err, "mssql.import.inspect", s.secrets)
	}
	return description, nil
}

func (s *mssqlImportSession) LockImportTable(ctx context.Context, schema, table string) error {
	if s.tx == nil {
		return core.NewError(core.ErrState, "mssql.import.lock", "导入锁需要事务连接", nil)
	}
	qualified := sqlident.QuoteQualified(string(s.target.Driver), schema, table)
	_, err := s.tx.ExecContext(ctx, "SELECT TOP (0) 1 FROM "+qualified+" WITH (TABLOCKX,HOLDLOCK)")
	if err != nil {
		return classifyImportError(err, "mssql.import.lock", s.secrets)
	}
	return nil
}

func (s *mssqlImportSession) ExecImport(ctx context.Context, statement string, args []any) error {
	var err error
	if s.tx != nil {
		_, err = s.tx.ExecContext(ctx, statement, args...)
	} else {
		_, err = s.db.ExecContext(ctx, statement, args...)
	}
	if err != nil {
		return classifyImportError(err, "mssql.import.exec", s.secrets)
	}
	return nil
}

func (s *mssqlImportSession) CommitImport(ctx context.Context) error {
	if s.tx == nil {
		return core.NewError(core.ErrState, "mssql.import.commit", "导入事务未启动", nil)
	}
	if err := s.tx.Commit(); err != nil {
		return classifyImportError(err, "mssql.import.commit", s.secrets)
	}
	return nil
}

func (s *mssqlImportSession) RollbackImport(ctx context.Context) error {
	if s.tx == nil {
		return nil
	}
	if err := s.tx.Rollback(); err != nil {
		return classifyImportError(err, "mssql.import.rollback", s.secrets)
	}
	return nil
}

func (s *mssqlImportSession) CloseImport() error { return nil }
