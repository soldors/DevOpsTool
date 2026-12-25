package mssql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/golang-sql/sqlexp"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

type previewConnector struct {
	queries     []string
	args        [][]driver.NamedValue
	execs       []string
	permission  []driver.Value
	metadata    []previewColumn
	columns     []string
	types       []string
	values      [][]driver.Value
	planValues  [][]driver.Value
	planColumns []string
	planTypes   []string
	queryErr    error
	queryErrors []error
	rowsErr     error
	planRowsErr error
	enableErr   error
	cleanupErr  error
	execHook    func(context.Context, string)
	wait        bool
	planWait    bool
	onNext      func()
	onPlanQuery func()
	opened      int
	connects    int
	closed      int
	nextSets    []previewResultSet
	notices     []string
}

type previewResultSet struct {
	columns []string
	types   []string
	values  [][]driver.Value
}

func (c *previewConnector) Connect(context.Context) (driver.Conn, error) {
	c.connects++
	return &previewConn{owner: c}, nil
}
func (c *previewConnector) Driver() driver.Driver { return previewDriver{} }

type previewDriver struct{}

func (previewDriver) Open(string) (driver.Conn, error) { return nil, errors.New("use connector") }

type previewConn struct {
	owner         *previewConnector
	plan          bool
	returnMessage *sqlexp.ReturnMessage
}

func (c *previewConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("not supported") }
func (c *previewConn) Close() error {
	c.owner.closed++
	return nil
}
func (c *previewConn) Begin() (driver.Tx, error)  { return nil, errors.New("not supported") }
func (c *previewConn) Ping(context.Context) error { return nil }
func (c *previewConn) CheckNamedValue(nv *driver.NamedValue) error {
	if m, ok := nv.Value.(*sqlexp.ReturnMessage); ok {
		sqlexp.ReturnMessageInit(m)
		c.returnMessage = m
	}
	return nil
}
func (c *previewConn) ExecContext(ctx context.Context, query string, _ []driver.NamedValue) (driver.Result, error) {
	c.owner.execs = append(c.owner.execs, query)
	if c.owner.execHook != nil {
		c.owner.execHook(ctx, query)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch {
	case query == "SET SHOWPLAN_TEXT ON" || query == "SET SHOWPLAN_ALL ON":
		if c.owner.enableErr != nil {
			return nil, c.owner.enableErr
		}
		c.plan = true
	case query == "SET SHOWPLAN_TEXT OFF" || query == "SET SHOWPLAN_ALL OFF":
		if c.owner.cleanupErr != nil {
			return nil, c.owner.cleanupErr
		}
		c.plan = false
	}
	return driver.RowsAffected(0), nil
}
func (c *previewConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.owner.queries = append(c.owner.queries, query)
	c.owner.args = append(c.owner.args, append([]driver.NamedValue(nil), args...))
	if c.plan && c.owner.onPlanQuery != nil {
		c.owner.onPlanQuery()
	}
	if c.owner.wait || (c.plan && c.owner.planWait) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if len(c.owner.queryErrors) > 0 {
		err := c.owner.queryErrors[0]
		c.owner.queryErrors = c.owner.queryErrors[1:]
		return nil, err
	}
	if c.owner.queryErr != nil {
		return nil, c.owner.queryErr
	}
	if strings.Contains(query, "HAS_PERMS_BY_NAME") {
		var values [][]driver.Value
		if c.owner.permission != nil {
			values = [][]driver.Value{c.owner.permission}
		}
		return &previewRows{columns: []string{"object_id", "type", "allowed"}, types: []string{"int", "nvarchar", "bit"}, values: values}, nil
	}
	if strings.Contains(query, "sys.columns") {
		metadata := c.owner.metadata
		if metadata == nil {
			metadata = make([]previewColumn, len(c.owner.columns))
			for i := range metadata {
				typeName := "int"
				if i < len(c.owner.types) {
					typeName = c.owner.types[i]
				}
				metadata[i] = previewColumn{Name: c.owner.columns[i], TypeName: typeName, MaxLength: 64, ID: int64(i + 1)}
			}
		}
		values := make([][]driver.Value, len(metadata))
		for i, column := range metadata {
			values[i] = []driver.Value{column.Name, column.TypeName, column.MaxLength, column.ID}
		}
		return &previewRows{columns: []string{"name", "type", "max_length", "column_id"}, types: []string{"nvarchar", "nvarchar", "int", "int"}, values: values}, nil
	}
	if c.plan {
		columns, types := c.owner.planColumns, c.owner.planTypes
		if len(columns) == 0 {
			columns, types = []string{"执行计划"}, []string{"nvarchar"}
		}
		return &previewRows{columns: columns, types: types, values: c.owner.planValues, err: c.owner.planRowsErr}, nil
	}
	if c.returnMessage != nil {
		for _, notice := range c.owner.notices {
			_ = sqlexp.ReturnMessageEnqueue(ctx, c.returnMessage, sqlexp.MsgNotice{Message: testNotice(notice)})
		}
	}
	return &previewRows{columns: c.owner.columns, types: c.owner.types, values: c.owner.values, onNext: c.owner.onNext, err: c.owner.rowsErr, nextSets: c.owner.nextSets}, nil
}

type testNotice string

func (n testNotice) String() string { return string(n) }

type previewRows struct {
	columns  []string
	types    []string
	values   [][]driver.Value
	index    int
	onNext   func()
	err      error
	nextSets []previewResultSet
	setIndex int
}

func (r *previewRows) Columns() []string { return r.columns }
func (r *previewRows) Close() error      { return nil }
func (r *previewRows) Next(dest []driver.Value) error {
	if r.onNext != nil {
		r.onNext()
		r.onNext = nil
	}
	if r.index >= len(r.values) {
		if r.err != nil {
			return r.err
		}
		return io.EOF
	}
	copy(dest, r.values[r.index])
	r.index++
	return nil
}
func (r *previewRows) ColumnTypeDatabaseTypeName(index int) string {
	if index < len(r.types) {
		return r.types[index]
	}
	return ""
}

func (r *previewRows) HasNextResultSet() bool { return r.setIndex < len(r.nextSets) }

func (r *previewRows) NextResultSet() error {
	if r.setIndex >= len(r.nextSets) {
		return io.EOF
	}
	next := r.nextSets[r.setIndex]
	r.setIndex++
	r.columns, r.types, r.values = next.columns, next.types, next.values
	r.index, r.err, r.onNext = 0, nil, nil
	return nil
}

func previewAdapter(c *previewConnector) *Adapter {
	return &Adapter{openDB: func(context.Context, core.Target, core.Secrets) (*sql.DB, error) {
		c.opened++
		return sql.OpenDB(c), nil
	}}
}

func previewTarget() core.Target {
	return core.Target{AssetID: "asset-1", Driver: core.DriverMSSQL, Host: "127.0.0.1", Port: 1433,
		Database: "db]中文", CredentialRef: "cred"}
}

func previewRequest() browse.ObjectPreviewRequest {
	return browse.ObjectPreviewRequest{Object: browse.ObjectRef{AssetID: "asset-1", Driver: core.DriverMSSQL,
		Database: "db]中文", Schema: "sales 空间", Relation: "order]s", Kind: browse.ObjectTable, OID: 42}, Limit: 2}
}

func TestObjectPreviewTypesPrecisionAndTruncation(t *testing.T) {
	zone := time.FixedZone("UTC+08", 8*60*60)
	connector := &previewConnector{
		permission: []driver.Value{int64(42), "U ", true},
		columns:    []string{"big", "amount", "local_time", "offset_time", "flag", "text", "nullable", "empty"},
		types:      []string{"bigint", "decimal", "datetime2", "datetimeoffset", "bit", "nvarchar", "nvarchar", "nvarchar"},
		values: [][]driver.Value{
			{int64(9223372036854775807), []byte("12345678901234567890.123456789"), time.Date(2026, 11, 27, 1, 2, 3, 123456700, time.UTC), time.Date(2026, 11, 27, 1, 2, 3, 0, zone), true, "中文", nil, ""},
			{int64(2), []byte("-0.000000001"), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 1, 0, 0, 0, 0, zone), false, "second", nil, ""},
			{int64(3), []byte("3"), time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 1, 1, 0, 0, 0, 0, zone), true, "extra", nil, ""},
		},
	}
	adapter := previewAdapter(connector)
	snapshot, err := adapter.RunObjectPreview(context.Background(), previewTarget(), core.Secrets{}, previewRequest())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Rows) != 2 || snapshot.ReadRows != 2 || !snapshot.Truncated || snapshot.Notice == "" {
		t.Fatalf("row-limit truncation: %+v", snapshot)
	}
	if snapshot.SQL != "SELECT TOP (3) [big], [amount], [local_time], [offset_time], [flag], [text], [nullable], [empty] FROM [db]]中文].[sales 空间].[order]]s]" || len(connector.queries) != 3 {
		t.Fatalf("unsafe preview SQL or query count: %q %+v", snapshot.SQL, connector.queries)
	}
	row := snapshot.Rows[0]
	if row[0].Value != int64(9223372036854775807) || row[1].Value != "12345678901234567890.123456789" || row[1].Text != row[1].Value {
		t.Fatalf("integer/decimal precision changed: %+v", row)
	}
	if _, ok := row[2].Value.(time.Time); !ok || row[2].Text != "2026-11-27 01:02:03.1234567" {
		t.Fatalf("datetime2 mapping: %+v", row[2])
	}
	if _, ok := row[3].Value.(time.Time); !ok || !strings.HasSuffix(row[3].Text, "+08:00") {
		t.Fatalf("datetimeoffset mapping: %+v", row[3])
	}
	if row[4].Value != true || row[5].Value != "中文" || row[6].Value != nil || row[6].Text != "" || row[7].Value != "" {
		t.Fatalf("bit/text/NULL/empty mapping: %+v", row)
	}
	if len(snapshot.Columns) != 8 || snapshot.Columns[0].TypeName != "bigint" || snapshot.Permission != core.PermissionReadOnly {
		t.Fatalf("column order or permission state changed: %+v", snapshot)
	}
}

func TestObjectPreviewEmptyAndExactLimit(t *testing.T) {
	for _, tt := range []struct {
		name      string
		values    [][]driver.Value
		truncated bool
	}{
		{name: "empty"},
		{name: "exact", values: [][]driver.Value{{int64(1)}, {int64(2)}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			connector := &previewConnector{permission: []driver.Value{int64(42), "U", true},
				columns: []string{"id"}, types: []string{"bigint"}, values: tt.values}
			snapshot, err := previewAdapter(connector).RunObjectPreview(context.Background(), previewTarget(), nil, previewRequest())
			if err != nil {
				t.Fatal(err)
			}
			if len(snapshot.Rows) != len(tt.values) || snapshot.Truncated != tt.truncated || len(snapshot.Columns) != 1 {
				t.Fatalf("empty/exact-limit semantics: %+v", snapshot)
			}
		})
	}
}

func TestObjectPreviewRejectsInvalidScope(t *testing.T) {
	connector := &previewConnector{}
	adapter := previewAdapter(connector)
	for _, mutate := range []func(*browse.ObjectPreviewRequest){
		func(req *browse.ObjectPreviewRequest) { req.Object.AssetID = "other" },
		func(req *browse.ObjectPreviewRequest) { req.Object.Database = "other" },
		func(req *browse.ObjectPreviewRequest) { req.Object.Kind = browse.ObjectMaterializedView },
		func(req *browse.ObjectPreviewRequest) { req.Limit = core.PreviewRowLimit + 1 },
	} {
		req := previewRequest()
		mutate(&req)
		if _, err := adapter.RunObjectPreview(context.Background(), previewTarget(), nil, req); !core.IsKind(err, core.ErrInvalid) {
			t.Fatalf("invalid preview scope accepted: %+v %v", req, err)
		}
	}
	if connector.opened != 0 {
		t.Fatalf("invalid requests opened connections: %d", connector.opened)
	}
}

func TestObjectPreviewPermissionIdentityAndConnectionErrors(t *testing.T) {
	for _, tt := range []struct {
		name       string
		permission []driver.Value
		queryErr   error
		kind       core.ErrorKind
	}{
		{name: "denied", permission: []driver.Value{int64(42), "U", false}, kind: core.ErrPermission},
		{name: "hidden", kind: core.ErrPermission},
		{name: "wrong-kind", permission: []driver.Value{int64(42), "P", true}, kind: core.ErrInvalid},
		{name: "wrong-oid", permission: []driver.Value{int64(43), "U", true}, kind: core.ErrInvalid},
		{name: "disconnect", queryErr: errors.New("tcp connection reset"), kind: core.ErrAddress},
	} {
		t.Run(tt.name, func(t *testing.T) {
			connector := &previewConnector{permission: tt.permission, queryErr: tt.queryErr}
			_, err := previewAdapter(connector).RunObjectPreview(context.Background(), previewTarget(), nil, previewRequest())
			if !core.IsKind(err, tt.kind) {
				t.Fatalf("error kind %v want %v: %v", core.KindOf(err), tt.kind, err)
			}
		})
	}
}

func TestObjectPreviewCancellationAndByteBound(t *testing.T) {
	connector := &previewConnector{wait: true}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := previewAdapter(connector).RunObjectPreview(ctx, previewTarget(), nil, previewRequest())
	if !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("cancellation: %v", err)
	}

	connector = &previewConnector{permission: []driver.Value{int64(42), "U", true},
		columns: []string{"payload"}, types: []string{"nvarchar"}, values: [][]driver.Value{{strings.Repeat("x", core.PreviewByteLimit+1)}}}
	snapshot, err := previewAdapter(connector).RunObjectPreview(context.Background(), previewTarget(), nil, previewRequest())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Rows) != 0 || !snapshot.Truncated || !strings.Contains(snapshot.Notice, "字节上限") {
		t.Fatalf("byte bound: %+v", snapshot)
	}
}

func TestSnapshotCellUnknownBinaryAndDecimal(t *testing.T) {
	if got := snapshotCell([]byte{0xff, 0x00}, "unknown"); got.Text != "0xff00" {
		t.Fatalf("unknown binary degradation: %+v", got)
	}
	if got := snapshotCell([]byte("0.00000000000000000001"), "numeric"); got.Value != "0.00000000000000000001" {
		t.Fatalf("numeric precision: %+v", got)
	}
}
