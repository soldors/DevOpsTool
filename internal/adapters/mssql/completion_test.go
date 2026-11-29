package mssql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

type completionConnector struct {
	queries []string
	args    [][]driver.NamedValue
	columns []string
	values  [][]driver.Value
	err     error
	wait    bool
}

func (c *completionConnector) Connect(context.Context) (driver.Conn, error) {
	return &completionConn{owner: c}, nil
}
func (c *completionConnector) Driver() driver.Driver { return completionDriver{} }

type completionDriver struct{}

func (completionDriver) Open(string) (driver.Conn, error) { return nil, errors.New("use connector") }

type completionConn struct{ owner *completionConnector }

func (c *completionConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("not supported")
}
func (c *completionConn) Close() error              { return nil }
func (c *completionConn) Begin() (driver.Tx, error) { return nil, errors.New("not supported") }
func (c *completionConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.owner.queries = append(c.owner.queries, query)
	c.owner.args = append(c.owner.args, append([]driver.NamedValue(nil), args...))
	if c.owner.wait {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if c.owner.err != nil {
		return nil, c.owner.err
	}
	return &completionRows{columns: c.owner.columns, values: c.owner.values}, nil
}

type completionRows struct {
	columns []string
	values  [][]driver.Value
	index   int
}

func (r *completionRows) Columns() []string { return r.columns }
func (r *completionRows) Close() error      { return nil }
func (r *completionRows) Next(dest []driver.Value) error {
	if r.index >= len(r.values) {
		return io.EOF
	}
	copy(dest, r.values[r.index])
	r.index++
	return nil
}

func completionAdapter(c *completionConnector) (*Adapter, *sql.DB) {
	db := sql.OpenDB(c)
	return &Adapter{openDB: func(context.Context, core.Target, core.Secrets) (*sql.DB, error) { return db, nil }}, db
}

func TestCompletionQueriesAndStableIdentity(t *testing.T) {
	target := core.Target{AssetID: core.NewAssetID(), Driver: core.DriverMSSQL, Database: "db]中文"}
	for _, tt := range []struct {
		list    browse.CompletionList
		columns []string
		values  [][]driver.Value
		names   []string
	}{
		{list: browse.CompletionRelations, columns: []string{"schema", "name", "id", "type"},
			values: [][]driver.Value{{"sales", "订单", int64(42), "U"}, {"sales", "订单", int64(43), "V"}}, names: []string{"订单", "订单"}},
		{list: browse.CompletionFunctions, columns: []string{"schema", "name", "id", "type"},
			values: [][]driver.Value{{"sales", "计算", int64(44), "TF"}}, names: []string{"计算"}},
		{list: browse.CompletionProcedures, columns: []string{"schema", "name", "id", "type"},
			values: [][]driver.Value{{"sales", "保存", int64(45), "P"}}, names: []string{"保存"}},
		{list: browse.CompletionColumns, columns: []string{"schema", "table", "object", "column", "id", "type", "nullable", "comment"},
			values: [][]driver.Value{{"sales", "订单", int64(42), "编号", int64(1), "bigint", false, nil}}, names: []string{"编号"}},
	} {
		t.Run(string(tt.list), func(t *testing.T) {
			connector := &completionConnector{columns: tt.columns, values: tt.values}
			adapter, db := completionAdapter(connector)
			defer db.Close()
			items, err := adapter.Complete(context.Background(), target, core.Secrets{}, browse.CompletionRequest{
				List: tt.list, Schema: "销售 空间", Table: "订单", Prefix: "订单_%",
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(items) != len(tt.names) {
				t.Fatalf("items %+v", items)
			}
			for i, name := range tt.names {
				if items[i].Name != name || items[i].Key == "" {
					t.Fatalf("item %d lost name or identity: %+v", i, items[i])
				}
				if items[i].Database != "db]中文" || items[i].ObjectOID == 0 {
					t.Fatalf("item %d lost catalog ownership: %+v", i, items[i])
				}
			}
			if tt.list == browse.CompletionRelations {
				tableKey := (browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "db]中文", Schema: "sales", Name: "订单", OID: 42}).CatalogKey(target.AssetID)
				viewKey := (browse.ExplorerEntry{Kind: browse.ExplorerView, Database: "db]中文", Schema: "sales", Name: "订单", OID: 43}).CatalogKey(target.AssetID)
				if items[0].Key != tableKey || items[1].Key != viewKey {
					t.Fatalf("completion did not use canonical catalog keys: %+v", items)
				}
			}
			if tt.list == browse.CompletionRelations && items[0].Key == items[1].Key {
				t.Fatalf("same-name objects shared identity: %+v", items)
			}
			if len(connector.queries) != 1 {
				t.Fatalf("queries %+v", connector.queries)
			}
			query := connector.queries[0]
			if !strings.Contains(query, "[db]]中文].sys.") || !strings.Contains(query, "TOP (@limit)") ||
				!strings.Contains(query, "SCHEMA_NAME(SCHEMA_ID())") || !strings.Contains(query, "ESCAPE @escape") {
				t.Fatalf("unsafe or unbounded query: %s", query)
			}
			if tt.list != browse.CompletionColumns && strings.Contains(query, "@table") {
				t.Fatalf("object list unexpectedly constrained by a table: %s", query)
			}
			if tt.list == browse.CompletionColumns && (!strings.Contains(query, "cp.PRIVILEGE_TYPE = 'SELECT'") || !strings.Contains(query, "cp.COLUMN_NAME = c.name") || !strings.Contains(query, "INFORMATION_SCHEMA.COLUMN_PRIVILEGES")) {
				t.Fatalf("column scope is not SELECT-permission-bound: %s", query)
			}
			if tt.list == browse.CompletionRelations && !strings.Contains(query, "cp.PRIVILEGE_TYPE = 'SELECT'") {
				t.Fatalf("relation scope is not SELECT-permission-bound: %s", query)
			}
			if (tt.list == browse.CompletionFunctions || tt.list == browse.CompletionProcedures) && !strings.Contains(query, "'OBJECT', 'EXECUTE'") {
				t.Fatalf("routine scope is not EXECUTE-bound: %s", query)
			}
			if tt.list == browse.CompletionColumns && !strings.Contains(query, "o.name = @table") {
				t.Fatalf("column scope is not parameterized: %s", query)
			}
			named := make(map[string]driver.Value)
			for _, arg := range connector.args[0] {
				named[arg.Name] = arg.Value
			}
			if named["schema"] != "销售 空间" || named["table"] != "订单" || named["pattern"] != `%订单\_\%%` || named["escape"] != `\` || named["limit"] != int64(mssqlCompletionLimit) {
				t.Fatalf("wrong named arguments: %+v", named)
			}
		})
	}
}

func TestCompletionRejectsInvalidScope(t *testing.T) {
	adapter := New()
	if _, err := adapter.Complete(context.Background(), core.Target{Driver: core.DriverMSSQL}, nil, browse.CompletionRequest{List: browse.CompletionColumns}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("missing table: %v", err)
	}
	if _, err := adapter.Complete(context.Background(), core.Target{Driver: core.DriverPostgres}, nil, browse.CompletionRequest{List: browse.CompletionRelations}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("wrong driver: %v", err)
	}
	if _, err := adapter.Complete(context.Background(), core.Target{Driver: core.DriverMSSQL, Database: "bad\x00db"}, nil, browse.CompletionRequest{List: browse.CompletionRelations}); !core.IsKind(err, core.ErrInvalid) {
		t.Fatalf("NUL database: %v", err)
	}
}

func TestCompletionCancellationAndFailureClassification(t *testing.T) {
	connector := &completionConnector{wait: true}
	adapter, db := completionAdapter(connector)
	defer db.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := adapter.Complete(ctx, core.Target{Driver: core.DriverMSSQL, Database: "demo"}, nil, browse.CompletionRequest{List: browse.CompletionRelations})
	if !core.IsKind(err, core.ErrCanceled) {
		t.Fatalf("cancellation: %v", err)
	}

	connector = &completionConnector{err: errors.New("permission denied for secret-value")}
	adapter, db = completionAdapter(connector)
	defer db.Close()
	_, err = adapter.Complete(context.Background(), core.Target{Driver: core.DriverMSSQL, Database: "demo"}, core.Secrets{"password": "secret-value"}, browse.CompletionRequest{List: browse.CompletionRelations})
	if !core.IsKind(err, core.ErrPermission) || strings.Contains(err.Error(), "secret-value") {
		t.Fatalf("classified/redacted error: %v", err)
	}
}
