package mysql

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

type mysqlMultiSet struct {
	columns []string
	types   []string
	values  [][]driver.Value
}

type mysqlMultiConnector struct{ sets []mysqlMultiSet }

func (c *mysqlMultiConnector) Connect(context.Context) (driver.Conn, error) {
	return &mysqlMultiConn{owner: c}, nil
}
func (c *mysqlMultiConnector) Driver() driver.Driver { return mysqlMultiDriver{} }

type mysqlMultiDriver struct{}

func (mysqlMultiDriver) Open(string) (driver.Conn, error) { return nil, errors.New("use connector") }

type mysqlMultiConn struct{ owner *mysqlMultiConnector }

func (*mysqlMultiConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not supported") }
func (*mysqlMultiConn) Close() error                        { return nil }
func (*mysqlMultiConn) Begin() (driver.Tx, error)           { return nil, errors.New("not supported") }
func (c *mysqlMultiConn) QueryContext(context.Context, string, []driver.NamedValue) (driver.Rows, error) {
	return &mysqlMultiRows{sets: c.owner.sets}, nil
}

type mysqlMultiRows struct {
	sets []mysqlMultiSet
	cur  int
	row  int
}

func (r *mysqlMultiRows) Columns() []string {
	if r.cur >= len(r.sets) {
		return nil
	}
	return r.sets[r.cur].columns
}
func (r *mysqlMultiRows) Close() error { return nil }
func (r *mysqlMultiRows) Next(dest []driver.Value) error {
	if r.cur >= len(r.sets) {
		return io.EOF
	}
	s := r.sets[r.cur]
	if r.row >= len(s.values) {
		return io.EOF
	}
	copy(dest, s.values[r.row])
	r.row++
	return nil
}
func (r *mysqlMultiRows) ColumnTypeDatabaseTypeName(i int) string {
	if r.cur < len(r.sets) && i < len(r.sets[r.cur].types) {
		return r.sets[r.cur].types[i]
	}
	return ""
}
func (r *mysqlMultiRows) HasNextResultSet() bool { return r.cur+1 < len(r.sets) }
func (r *mysqlMultiRows) NextResultSet() error {
	if r.cur+1 >= len(r.sets) {
		return io.EOF
	}
	r.cur++
	r.row = 0
	return nil
}

func mysqlMultiAdapter(c *mysqlMultiConnector) *Adapter {
	return &Adapter{openDB: func(context.Context, core.Target, core.Secrets) (*sql.DB, error) {
		return sql.OpenDB(c), nil
	}}
}

func TestMySQLScanRowsMultipleResultSets(t *testing.T) {
	c := &mysqlMultiConnector{sets: []mysqlMultiSet{
		{columns: []string{"id", "name"}, types: []string{"bigint", "varchar"},
			values: [][]driver.Value{{int64(1), "甲"}, {int64(2), "乙"}}},
		{columns: []string{"total"}, types: []string{"int"}, values: [][]driver.Value{{int64(5)}}},
		{columns: []string{"flag", "note"}, types: []string{"tinyint", "varchar"},
			values: [][]driver.Value{{int64(1), "末集"}}},
	}}
	snap, err := mysqlMultiAdapter(c).RunQuery(context.Background(), core.Target{}, nil, "CALL multi()", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Columns) != 2 || snap.Columns[1].Name != "name" || len(snap.Rows) != 2 ||
		snap.ReadRows != 2 || snap.Rows[1][1].Text != "乙" {
		t.Fatalf("first set wrong: cols=%v rows=%d", snap.Columns, len(snap.Rows))
	}
	if len(snap.AdditionalSets) != 2 {
		t.Fatalf("additional sets=%d want 2", len(snap.AdditionalSets))
	}
	if got := snap.AdditionalSets[0]; len(got.Columns) != 1 || got.Columns[0].Name != "total" ||
		got.ReadRows != 1 || got.Rows[0][0].Text != "5" {
		t.Fatalf("second set wrong: %+v", got)
	}
	if got := snap.AdditionalSets[1]; len(got.Columns) != 2 || got.Columns[0].Name != "flag" ||
		got.ReadRows != 1 || got.Rows[0][1].Text != "末集" {
		t.Fatalf("third set wrong: %+v", got)
	}
}

func TestMySQLScanRowsMultipleResultSetLimits(t *testing.T) {
	row := func(i int) []driver.Value { return []driver.Value{int64(i)} }
	c := &mysqlMultiConnector{sets: []mysqlMultiSet{
		{columns: []string{"id"}, types: []string{"bigint"}, values: [][]driver.Value{row(1), row(2), row(3)}},
		{columns: []string{"id"}, types: []string{"bigint"}, values: [][]driver.Value{row(1), row(2), row(3), row(4)}},
		{columns: []string{"id"}, types: []string{"bigint"}, values: [][]driver.Value{row(1)}},
	}}
	snap, err := mysqlMultiAdapter(c).RunQuery(context.Background(), core.Target{}, nil, "CALL multi()", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.AdditionalSets) != 2 || len(snap.Rows) != 2 || !snap.Truncated ||
		snap.AdditionalSets[0].ReadRows != 2 || !snap.AdditionalSets[0].Truncated || snap.AdditionalSets[1].ReadRows != 1 {
		t.Fatalf("per-set limit wrong: add=%d rows=%d add0=%d/%v add1=%d", len(snap.AdditionalSets), len(snap.Rows),
			snap.AdditionalSets[0].ReadRows, snap.AdditionalSets[0].Truncated, snap.AdditionalSets[1].ReadRows)
	}

	next := make([]mysqlMultiSet, 16)
	for i := range next {
		next[i] = mysqlMultiSet{columns: []string{"n"}, types: []string{"int"}, values: [][]driver.Value{{int64(i)}}}
	}
	capC := &mysqlMultiConnector{sets: append([]mysqlMultiSet{{columns: []string{"n"}, types: []string{"int"}, values: [][]driver.Value{{int64(-1)}}}}, next...)}
	snap, err = mysqlMultiAdapter(capC).RunQuery(context.Background(), core.Target{}, nil, "CALL multi()", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.AdditionalSets) != maxResultSets-1 || !snap.Truncated || !strings.Contains(snap.Notice, "结果集数量") {
		t.Fatalf("cap wrong: add=%d truncated=%v notice=%q", len(snap.AdditionalSets), snap.Truncated, snap.Notice)
	}

	big := strings.Repeat("x", 600*1024)
	budget := &mysqlMultiConnector{sets: []mysqlMultiSet{
		{columns: []string{"v"}, types: []string{"varchar"}, values: [][]driver.Value{{big}}},
		{columns: []string{"v"}, types: []string{"varchar"}, values: [][]driver.Value{{big}}},
	}}
	snap, err = mysqlMultiAdapter(budget).RunQuery(context.Background(), core.Target{}, nil, "CALL multi()", 10)
	if err != nil {
		t.Fatal(err)
	}
	if !snap.Truncated || len(snap.AdditionalSets) != 1 || len(snap.AdditionalSets[0].Rows) != 0 || !strings.Contains(snap.Notice, "总字节上限") {
		t.Fatalf("shared budget wrong: add=%d rows=%d truncated=%v notice=%q", len(snap.AdditionalSets),
			len(snap.AdditionalSets[0].Rows), snap.Truncated, snap.Notice)
	}
}
