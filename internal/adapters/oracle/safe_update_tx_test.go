package oracle

// safe_update_tx_test.go · ExecSafeUpdateTx 的错误分类与行数门禁（不依赖真库）。

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"

	"opstool/internal/core"
)

type fakeTxConnector struct {
	execErr     error
	affected    int64
	affectedErr error
	execs       int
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

func (f *fakeTxConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return &fakeTxState{c: f.c}, nil
}

func (f *fakeTxConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	f.c.execs++
	if f.c.execErr != nil {
		return nil, f.c.execErr
	}
	return fakeTxResult{n: f.c.affected, err: f.c.affectedErr}, nil
}

type fakeTxState struct{ c *fakeTxConnector }

func (t *fakeTxState) Commit() error   { t.c.committed = true; return nil }
func (t *fakeTxState) Rollback() error { t.c.rolledBack = true; return nil }

type fakeTxResult struct {
	n   int64
	err error
}

func (r fakeTxResult) LastInsertId() (int64, error) { return 0, nil }
func (r fakeTxResult) RowsAffected() (int64, error) { return r.n, r.err }

func oracleAdapterWithConnector(t *testing.T, c *fakeTxConnector) *Adapter {
	t.Helper()
	a := New()
	db := sql.OpenDB(c)
	a.openDB = func(context.Context, core.Target, core.Secrets) (*sql.DB, error) { return db, nil }
	t.Cleanup(func() { _ = db.Close() })
	return a
}

// 空 Schema 时 withOracleSchema 直接复用连接，不触发 ALTER SESSION。
func TestOracleExecSafeUpdateTxHappyPath(t *testing.T) {
	c := &fakeTxConnector{affected: 1}
	a := oracleAdapterWithConnector(t, c)
	n, err := a.ExecSafeUpdateTx(context.Background(), core.Target{}, nil, "UPDATE t SET a=1 WHERE id=2", 1)
	if err != nil || n != 1 {
		t.Fatalf("happy path: n=%d err=%v", n, err)
	}
	if !c.committed || c.rolledBack {
		t.Fatalf("must commit: committed=%v rolledBack=%v", c.committed, c.rolledBack)
	}
}

func TestOracleExecSafeUpdateTxRowMismatchRollsBack(t *testing.T) {
	c := &fakeTxConnector{affected: 2}
	a := oracleAdapterWithConnector(t, c)
	n, err := a.ExecSafeUpdateTx(context.Background(), core.Target{}, nil, "UPDATE t SET a=1", 1)
	if err == nil || !strings.Contains(err.Error(), "影响行数不一致") {
		t.Fatalf("mismatch must error: n=%d err=%v", n, err)
	}
	if n != 2 || c.committed || !c.rolledBack {
		t.Fatalf("mismatch handling wrong: n=%d committed=%v rolledBack=%v", n, c.committed, c.rolledBack)
	}
}

func TestOracleExecSafeUpdateTxRowsAffectedError(t *testing.T) {
	c := &fakeTxConnector{affected: 1, affectedErr: errors.New("rows affected unavailable")}
	a := oracleAdapterWithConnector(t, c)
	_, err := a.ExecSafeUpdateTx(context.Background(), core.Target{}, nil, "UPDATE t SET a=1", 1)
	if err == nil {
		t.Fatal("RowsAffected error must surface")
	}
	if !core.IsKind(err, core.ErrInternal) {
		t.Fatalf("want ErrInternal, got %v: %v", core.KindOf(err), err)
	}
	if !c.rolledBack || c.committed {
		t.Fatalf("must roll back: committed=%v rolledBack=%v", c.committed, c.rolledBack)
	}
}

// 行锁/资源忙（ORA-00054）与死锁（ORA-00060）必须可识别为 ErrTimeout，且不泄露凭据。
func TestOracleExecSafeUpdateTxLockClassified(t *testing.T) {
	for _, msg := range []string{
		"ORA-00054: resource busy and acquire with NOWAIT specified or timeout expired",
		"ORA-00060: deadlock detected while waiting for resource",
	} {
		c := &fakeTxConnector{execErr: errors.New(msg)}
		a := oracleAdapterWithConnector(t, c)
		secrets := core.Secrets{"password": "ora-s3cr3t", "dsn": "oracle://u:ora-s3cr3t@h/svc"}
		_, err := a.ExecSafeUpdateTx(context.Background(), core.Target{}, secrets, "UPDATE t SET a=1", 1)
		if err == nil {
			t.Fatalf("%s: exec error must surface", msg)
		}
		if !core.IsKind(err, core.ErrTimeout) {
			t.Fatalf("%s must map to ErrTimeout, got %v: %v", msg, core.KindOf(err), err)
		}
		if strings.Contains(err.Error(), "ora-s3cr3t") {
			t.Fatalf("%s leaks credentials: %v", msg, err)
		}
		if !c.rolledBack {
			t.Fatalf("%s: must roll back", msg)
		}
	}
}

func TestOracleExecSafeUpdateTxContextTimeout(t *testing.T) {
	c := &fakeTxConnector{execErr: context.DeadlineExceeded}
	a := oracleAdapterWithConnector(t, c)
	_, err := a.ExecSafeUpdateTx(context.Background(), core.Target{}, nil, "UPDATE t SET a=1", 1)
	if !core.IsKind(err, core.ErrTimeout) {
		t.Fatalf("deadline must map to ErrTimeout, got %v: %v", core.KindOf(err), err)
	}
}
