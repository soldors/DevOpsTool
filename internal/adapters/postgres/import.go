package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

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
	QueryRow(context.Context, string, ...any) pgx.Row
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func (a *Adapter) InspectImportTable(ctx context.Context, target core.Target, secrets core.Secrets, schema, table string) (datatransfer.TableDescription, error) {
	conn, _, err := a.openConn(ctx, target, secrets, 0)
	if err != nil {
		return datatransfer.TableDescription{}, classifyImportError(err, "postgres.import.open", secrets)
	}
	defer conn.Close(context.Background())
	description, err := inspectImportTable(ctx, conn, target, schema, table)
	if err != nil {
		return datatransfer.TableDescription{}, classifyImportError(err, "postgres.import.inspect", secrets)
	}
	return description, nil
}

func inspectImportTable(ctx context.Context, querier importQuerier, target core.Target, schema, table string) (datatransfer.TableDescription, error) {
	qualified := sqlident.QuoteQualified(string(target.Driver), schema, table)
	var exists bool
	if err := querier.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", qualified).Scan(&exists); err != nil {
		return datatransfer.TableDescription{}, err
	}
	if !exists {
		return datatransfer.TableDescription{Exists: false}, nil
	}
	var kind string
	if err := querier.QueryRow(ctx, "SELECT c.relkind::text FROM pg_catalog.pg_class c WHERE c.oid = to_regclass($1)", qualified).Scan(&kind); err != nil {
		return datatransfer.TableDescription{}, err
	}
	rows, err := querier.Query(ctx, `SELECT a.attname, pg_catalog.format_type(a.atttypid, a.atttypmod), a.attnum,
       NOT a.attnotnull, a.atthasdef, a.attidentity <> '', a.attgenerated <> '',
       pg_catalog.has_table_privilege(pg_catalog.format('%I.%I', n.nspname, c.relname), 'INSERT')
         OR pg_catalog.has_column_privilege(pg_catalog.format('%I.%I', n.nspname, c.relname), a.attname, 'INSERT')
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid
WHERE c.oid = pg_catalog.to_regclass($1)
  AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY a.attnum`, qualified)
	if err != nil {
		return datatransfer.TableDescription{}, err
	}
	defer rows.Close()
	description := datatransfer.TableDescription{Exists: true, Kind: "other"}
	if kind == "r" || kind == "p" {
		description.Kind = "table"
	}
	for rows.Next() {
		var column datatransfer.TableColumn
		if err := rows.Scan(&column.Name, &column.TypeName, &column.Ordinal, &column.Nullable, &column.HasDefault, &column.Identity, &column.Generated, &column.CanInsert); err != nil {
			return datatransfer.TableDescription{}, err
		}
		description.Columns = append(description.Columns, column)
	}
	if err := rows.Err(); err != nil {
		return datatransfer.TableDescription{}, err
	}
	return description, nil
}

var _ datatransfer.TargetInspector = (*Adapter)(nil)
var _ datatransfer.ImportRunner = (*Adapter)(nil)

type postgresImportSession struct {
	pool    *Pool
	conn    *pgxpool.Conn
	tx      pgx.Tx
	target  core.Target
	secrets core.Secrets
}

func (a *Adapter) OpenImport(ctx context.Context, plan *datatransfer.Plan, secrets core.Secrets, transactional bool) (datatransfer.ImportSession, error) {
	target := plan.Target()
	pool, err := a.OpenPool(ctx, target, secrets)
	if err != nil {
		return nil, classifyImportError(err, "postgres.import.open", secrets)
	}
	conn, err := pool.Conn(ctx)
	if err != nil {
		pool.Close()
		return nil, classifyImportError(err, "postgres.import.acquire", secrets)
	}
	session := &postgresImportSession{pool: pool, conn: conn, target: target, secrets: secrets}
	if transactional {
		tx, err := conn.Conn().Begin(ctx)
		if err != nil {
			conn.Release()
			pool.Close()
			return nil, classifyImportError(err, "postgres.import.begin", secrets)
		}
		session.tx = tx
	}
	return session, nil
}

func (a *Adapter) RunImport(ctx context.Context, request datatransfer.ImportRequest, progress func(datatransfer.ImportProgress)) (datatransfer.ImportResult, error) {
	return datatransfer.ExecuteImport(ctx, request, a, progress)
}

func (s *postgresImportSession) InspectImportTable(ctx context.Context, schema, table string) (datatransfer.TableDescription, error) {
	var querier importQuerier = s.conn.Conn()
	if s.tx != nil {
		querier = s.tx
	}
	description, err := inspectImportTable(ctx, querier, s.target, schema, table)
	if err != nil {
		return datatransfer.TableDescription{}, classifyImportError(err, "postgres.import.inspect", s.secrets)
	}
	return description, nil
}

func (s *postgresImportSession) LockImportTable(ctx context.Context, schema, table string) error {
	if s.tx == nil {
		return core.NewError(core.ErrState, "postgres.import.lock", "导入锁需要事务连接", nil)
	}
	qualified := sqlident.QuoteQualified(string(s.target.Driver), schema, table)
	if _, err := s.tx.Exec(ctx, "LOCK TABLE "+qualified+" IN ACCESS EXCLUSIVE MODE"); err != nil {
		return classifyImportError(err, "postgres.import.lock", s.secrets)
	}
	return nil
}

func (s *postgresImportSession) ExecImport(ctx context.Context, statement string, args []any) error {
	var err error
	if s.tx != nil {
		_, err = s.tx.Exec(ctx, statement, args...)
	} else {
		_, err = s.conn.Exec(ctx, statement, args...)
	}
	if err != nil {
		return classifyImportError(err, "postgres.import.exec", s.secrets)
	}
	return nil
}

func (s *postgresImportSession) CommitImport(ctx context.Context) error {
	if s.tx == nil {
		return core.NewError(core.ErrState, "postgres.import.commit", "导入事务未启动", nil)
	}
	if err := s.tx.Commit(ctx); err != nil {
		return classifyImportError(err, "postgres.import.commit", s.secrets)
	}
	return nil
}

func (s *postgresImportSession) RollbackImport(ctx context.Context) error {
	if s.tx == nil {
		return nil
	}
	if err := s.tx.Rollback(ctx); err != nil {
		return classifyImportError(err, "postgres.import.rollback", s.secrets)
	}
	return nil
}

func (s *postgresImportSession) CloseImport() error {
	if s.conn != nil {
		s.conn.Release()
		s.conn = nil
	}
	if s.pool != nil {
		s.pool.Close()
		s.pool = nil
	}
	return nil
}
