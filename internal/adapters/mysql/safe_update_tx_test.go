package mysql

// safe_update_tx_test.go · ExecSafeUpdateTx 的错误分类与行数门禁（不依赖真库）。

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"testing"

	"opstool/internal/core"
)

// fakeTxConnector 是一个最小 driver.Connector：Exec 结果与 RowsAffected 行为可配置。
type fakeTxConnector struct {
	execErr     error
	affected    int64
	affectedErr error
	committed   bool
	rolledBack  bool
}

func (c *fakeTxConnector) Connect(context.Context) (driver.Conn, error) {
	return &fakeTxConn{c: c}, nil
}
func (c *fakeTxConnector) Driver() driver.Driver { return fakeTxDriver{} }

type fakeTxDriver struct{}

func (fakeTxDriver) Open(string) (driver.Conn, error) { return nil, errors.New("not used") }

type fakeTxConn struct{ c *fakeTxConnector }

func (f *fakeTxConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not used") }
func (f *fakeTxConn) Close() error                        { return nil }
func (f *fakeTxConn) Begin() (driver.Tx, error)           { return &fakeTxState{c: f.c}, nil }

type fakeTxState struct{ c *fakeTxConnector }

func (t *fakeTxState) Commit() error   { t.c.committed = true; return nil }
func (t *fakeTxState) Rollback() error { t.c.rolledBack = true; return nil }

func (f *fakeTxConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return &fakeTxState{c: f.c}, nil
}

func (f *fakeTxConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	if f.c.execErr != nil {
		return nil, f.c.execErr
	}
	return fakeTxResult{n: f.c.affected, err: f.c.affectedErr}, nil
}

type fakeTxResult struct {
	n   int64
	err error
}

func (r fakeTxResult) LastInsertId() (int64, error) { return 0, nil }
func (r fakeTxResult) RowsAffected() (int64, error) { return r.n, r.err }

// 可变参数查询路径不可用时的兜底，避免 driver 接口未实现导致 panic。
var _ driver.ExecerContext = (*fakeTxConn)(nil)
var _ io.Closer = (*fakeTxConn)(nil)

func mysqlAdapterWithConnector(t *testing.T, c *fakeTxConnector) *Adapter {
	t.Helper()
	a := New()
	db := sql.OpenDB(c)
	a.openDB = func(context.Context, core.Target, core.Secrets) (*sql.DB, error) { return db, nil }
	t.Cleanup(func() { _ = db.Close() })
	return a
}

func TestMySQLExecSafeUpdateTxHappyPath(t *testing.T) {
	c := &fakeTxConnector{affected: 1}
	a := mysqlAdapterWithConnector(t, c)
	n, err := a.ExecSafeUpdateTx(context.Background(), core.Target{}, nil, "UPDATE t SET a=1 WHERE id=2", 1)
	if err != nil || n != 1 {
		t.Fatalf("happy path: n=%d err=%v", n, err)
	}
	if !c.committed || c.rolledBack {
		t.Fatalf("must commit exactly once: committed=%v rolledBack=%v", c.committed, c.rolledBack)
	}
}

func TestMySQLExecSafeUpdateTxRowMismatchRollsBack(t *testing.T) {
	c := &fakeTxConnector{affected: 3}
	a := mysqlAdapterWithConnector(t, c)
	n, err := a.ExecSafeUpdateTx(context.Background(), core.Target{}, nil, "UPDATE t SET a=1 WHERE id=2", 1)
	if err == nil || !strings.Contains(err.Error(), "影响行数不一致") {
		t.Fatalf("mismatch must error: n=%d err=%v", n, err)
	}
	if n != 3 {
		t.Fatalf("affected reported=%d want 3", n)
	}
	if c.committed || !c.rolledBack {
		t.Fatalf("mismatch must roll back: committed=%v rolledBack=%v", c.committed, c.rolledBack)
	}
}

// RowsAffected() 返回错误时必须回滚并按分类错误上报，不得当成 0 行继续比较。
func TestMySQLExecSafeUpdateTxRowsAffectedError(t *testing.T) {
	c := &fakeTxConnector{affected: 1, affectedErr: errors.New("rows affected unsupported")}
	a := mysqlAdapterWithConnector(t, c)
	_, err := a.ExecSafeUpdateTx(context.Background(), core.Target{}, nil, "UPDATE t SET a=1", 1)
	if err == nil {
		t.Fatal("RowsAffected error must surface")
	}
	if !core.IsKind(err, core.ErrInternal) {
		t.Fatalf("want ErrInternal, got %v (%v)", core.KindOf(err), err)
	}
	if !c.rolledBack || c.committed {
		t.Fatalf("must roll back on unknown row count: committed=%v rolledBack=%v", c.committed, c.rolledBack)
	}
}

// 行锁等待超时必须可识别为 ErrTimeout，且错误文案不含凭据。
func TestMySQLExecSafeUpdateTxLockTimeoutClassified(t *testing.T) {
	c := &fakeTxConnector{execErr: errors.New("Error 1205 (HY000): Lock wait timeout exceeded; try restarting transaction")}
	a := mysqlAdapterWithConnector(t, c)
	secrets := core.Secrets{"password": "s3cr3t-pass", "dsn": "mysql://u:s3cr3t-pass@h/db"}
	_, err := a.ExecSafeUpdateTx(context.Background(), core.Target{}, secrets, "UPDATE t SET a=1", 1)
	if err == nil {
		t.Fatal("exec error must surface")
	}
	if !core.IsKind(err, core.ErrTimeout) {
		t.Fatalf("lock timeout must map to ErrTimeout, got %v: %v", core.KindOf(err), err)
	}
	if strings.Contains(err.Error(), "s3cr3t-pass") {
		t.Fatalf("error leaks credentials: %v", err)
	}
	if !c.rolledBack {
		t.Fatal("must roll back after exec failure")
	}
}

// 上下文超时（驱动返回 deadline exceeded）同样归入 ErrTimeout。
func TestMySQLExecSafeUpdateTxContextTimeout(t *testing.T) {
	c := &fakeTxConnector{execErr: context.DeadlineExceeded}
	a := mysqlAdapterWithConnector(t, c)
	_, err := a.ExecSafeUpdateTx(context.Background(), core.Target{}, nil, "UPDATE t SET a=1", 1)
	if !core.IsKind(err, core.ErrTimeout) {
		t.Fatalf("deadline must map to ErrTimeout, got %v: %v", core.KindOf(err), err)
	}
}
