package mssql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"

	msdriver "github.com/microsoft/go-mssqldb"

	"opstool/internal/core"
)

type importRowsConnector struct {
	maxArgs int
	batches int
}

func (c *importRowsConnector) Connect(context.Context) (driver.Conn, error) {
	return &importRowsConn{owner: c}, nil
}
func (c *importRowsConnector) Driver() driver.Driver { return importRowsDriver{} }

type importRowsDriver struct{}

func (importRowsDriver) Open(string) (driver.Conn, error) { return nil, errors.New("use connector") }

type importRowsConn struct{ owner *importRowsConnector }

func (c *importRowsConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("not supported")
}
func (c *importRowsConn) Close() error               { return nil }
func (c *importRowsConn) Begin() (driver.Tx, error)  { return importRowsTx{}, nil }
func (c *importRowsConn) Ping(context.Context) error { return nil }
func (c *importRowsConn) ExecContext(_ context.Context, _ string, args []driver.NamedValue) (driver.Result, error) {
	c.owner.batches++
	if len(args) > c.owner.maxArgs {
		c.owner.maxArgs = len(args)
	}
	return driver.RowsAffected(1), nil
}

type importRowsTx struct{}

func (importRowsTx) Commit() error   { return nil }
func (importRowsTx) Rollback() error { return nil }

func TestImportRowsHonorsParameterBudget(t *testing.T) {
	connector := &importRowsConnector{}
	oldOpen := openPoolDB
	openPoolDB = func(string) (*sql.DB, error) { return sql.OpenDB(connector), nil }
	t.Cleanup(func() {
		closePools()
		openPoolDB = oldOpen
	})
	columns := make([]string, 10)
	for i := range columns {
		columns[i] = "c" + string(rune('a'+i))
	}
	rows := make([][]string, 500)
	for i := range rows {
		rows[i] = make([]string, len(columns))
		for j := range rows[i] {
			rows[i][j] = "value"
		}
	}
	target := core.Target{AssetID: "import", Driver: core.DriverMSSQL, Host: "127.0.0.1", Port: 1433, Database: "db"}
	written, err := New().ImportRows(context.Background(), target, core.Secrets{}, "[dbo].[wide]", columns, rows, 500, true, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if written != len(rows) || connector.maxArgs != 2000 || connector.batches != 3 {
		t.Fatalf("written=%d maxArgs=%d batches=%d", written, connector.maxArgs, connector.batches)
	}
}

func TestImportDriverErrorDoesNotExposeServerValue(t *testing.T) {
	original := msdriver.Error{Number: 2627, LineNo: 1, Message: "duplicate key value SECRET-VALUE"}
	err := classifyImportError(original, "mssql.import.exec", core.Secrets{})
	if err == nil || strings.Contains(err.Error(), "SECRET-VALUE") {
		t.Fatalf("err=%v", err)
	}
	var diagnosed msdriver.Error
	if !errors.As(err, &diagnosed) || diagnosed.Number != 2627 {
		t.Fatalf("diagnostic chain lost: %v", err)
	}
}

func TestImportRowsRejectsContinueOnErrorBeforeConnect(t *testing.T) {
	oldOpen := openPoolDB
	opened := false
	openPoolDB = func(string) (*sql.DB, error) {
		opened = true
		return nil, errors.New("must not connect")
	}
	t.Cleanup(func() { openPoolDB = oldOpen })
	_, err := New().ImportRows(context.Background(), core.Target{}, core.Secrets{}, "[dbo].[t]", []string{"id"}, [][]string{{"1"}}, 1, true, true, nil)
	if err == nil || !core.IsKind(err, core.ErrInvalid) || !strings.Contains(err.Error(), "continueOnError") || opened {
		t.Fatalf("err=%v opened=%v", err, opened)
	}
}
