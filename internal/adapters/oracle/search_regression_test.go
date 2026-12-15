package oracle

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

type searchProbeCapture struct {
	query string
	args  []driver.NamedValue
	rows  [][]driver.Value
}

type searchProbeConnector struct {
	capture *searchProbeCapture
}

func (c searchProbeConnector) Connect(context.Context) (driver.Conn, error) {
	return &searchProbeConn{capture: c.capture}, nil
}

func (searchProbeConnector) Driver() driver.Driver { return searchProbeDriver{} }

type searchProbeDriver struct{}

func (searchProbeDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("search probe driver is connector-only")
}

type searchProbeConn struct {
	capture *searchProbeCapture
}

func (*searchProbeConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("search probe does not prepare")
}

func (*searchProbeConn) Close() error { return nil }

func (*searchProbeConn) Begin() (driver.Tx, error) {
	return nil, errors.New("search probe does not begin transactions")
}

func (c *searchProbeConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.capture.query = query
	c.capture.args = append([]driver.NamedValue(nil), args...)
	return &searchProbeRows{rows: c.capture.rows, columns: strings.Contains(query, "ALL_TAB_COLUMNS")}, nil
}

type searchProbeRows struct {
	columns bool
	rows    [][]driver.Value
	next    int
}

func (r *searchProbeRows) Columns() []string {
	if r.columns {
		return []string{"COLUMN_NAME", "DATA_TYPE"}
	}
	return []string{"OWNER", "OBJECT_NAME", "OBJECT_TYPE"}
}

func (*searchProbeRows) Close() error { return nil }

func (r *searchProbeRows) Next(dest []driver.Value) error {
	if r.next >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.next])
	r.next++
	return nil
}

func newSearchProbeAdapter(t *testing.T, capture *searchProbeCapture) *Adapter {
	t.Helper()
	db := sql.OpenDB(searchProbeConnector{capture: capture})
	t.Cleanup(func() { _ = db.Close() })
	a := New()
	a.openDB = func(context.Context, core.Target, core.Secrets) (*sql.DB, error) { return db, nil }
	return a
}

func TestOracleSearchLowercaseObjectAndOwnerUseCaseInsensitiveBinds(t *testing.T) {
	capture := &searchProbeCapture{rows: [][]driver.Value{
		{"BIZ", "BIZ_VISIT_INFO", "TABLE"},
	}}
	a := newSearchProbeAdapter(t, capture)
	target := core.Target{
		AssetID: "ora", Driver: core.DriverOracle, Host: "127.0.0.1", Port: 1521,
		Database: "ORCLPDB1", ReadOnly: true, ConnectUser: "biz",
	}
	secrets := core.Secrets{"username": "biz", "password": "synthetic"}
	entries, page, err := a.Explore(context.Background(), target, secrets,
		browse.ExplorerRequest{Kind: browse.ExplorerSearch, Search: "biz_visit_info"}, core.Paging{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || page.Total != 1 {
		t.Fatalf("entries=%+v page=%+v", entries, page)
	}
	entry := entries[0]
	if entry.Name != "BIZ_VISIT_INFO" || entry.Schema != "BIZ" || entry.Database != "ORCLPDB1" ||
		entry.Kind != browse.ExplorerTable || entry.RelationKind != browse.ObjectTable {
		t.Fatalf("entry=%+v", entry)
	}
	if !strings.Contains(capture.query, "OWNER=NVL(:1, USER)") ||
		!strings.Contains(capture.query, "UPPER(OBJECT_NAME) LIKE :2 ESCAPE '\\'") {
		t.Fatalf("query lost session owner or case-insensitive name matching or escape clause: %s", capture.query)
	}
	if len(capture.args) != 2 {
		t.Fatalf("bound args=%+v", capture.args)
	}
	if capture.args[0].Value != "" {
		t.Fatalf("owner bind=%v, want session user", capture.args[0].Value)
	}
	if capture.args[1].Value != `BIZ\_VISIT\_INFO%` {
		t.Fatalf("pattern bind=%v", capture.args[1].Value)
	}
}

func TestOracleSearchExplicitSchemaOwnerAndServiceName(t *testing.T) {
	capture := &searchProbeCapture{rows: [][]driver.Value{
		{"App", "BIZ_VISIT_INFO", "VIEW"},
	}}
	a := newSearchProbeAdapter(t, capture)
	target := core.Target{
		AssetID: "ora", Driver: core.DriverOracle, Host: "127.0.0.1", Port: 1521,
		Database: "ORCLPDB1", ReadOnly: true, ConnectUser: "reader",
	}
	secrets := core.Secrets{"username": "reader", "password": "synthetic"}
	request := browse.ExplorerRequest{
		Kind:   browse.ExplorerSearch,
		Parent: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: "ORCLPDB1", Schema: "App"},
		Search: "biz_visit_info",
	}
	entries, _, err := a.Explore(context.Background(), target, secrets, request, core.Paging{Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("entries=%+v", entries)
	}
	if entries[0].Database != "ORCLPDB1" || entries[0].Schema != "App" ||
		entries[0].Kind != browse.ExplorerView || entries[0].RelationKind != browse.ObjectView {
		t.Fatalf("entry=%+v", entries[0])
	}
	if len(capture.args) != 2 || capture.args[0].Value != "App" {
		t.Fatalf("explicit schema owner bind=%+v", capture.args)
	}
}

func TestOracleSearchEmptyQueryReturnsNoRowsWithoutQuerying(t *testing.T) {
	capture := &searchProbeCapture{}
	a := newSearchProbeAdapter(t, capture)
	target := core.Target{
		AssetID: "ora", Driver: core.DriverOracle, Host: "127.0.0.1", Port: 1521,
		Database: "ORCLPDB1", ReadOnly: true,
	}
	entries, page, err := a.Explore(context.Background(), target, core.Secrets{"username": "biz"},
		browse.ExplorerRequest{Kind: browse.ExplorerSearch, Search: "   "}, core.Paging{Limit: 50})
	if err != nil || len(entries) != 0 || page.Total != 0 || capture.query != "" {
		t.Fatalf("entries=%+v page=%+v query=%q err=%v", entries, page, capture.query, err)
	}
}

func TestOracleCompletionColumnBinds(t *testing.T) {
	capture := &searchProbeCapture{rows: [][]driver.Value{{"VISIT_NO", "NUMBER"}}}
	a := newSearchProbeAdapter(t, capture)
	for _, owner := range []string{"", "ICSHIS6", "MixedCase"} {
		items, err := a.Complete(context.Background(), core.Target{Database: "HISEMR", Schema: owner}, core.Secrets{"username": "icshis6"}, browse.CompletionRequest{List: browse.CompletionColumns, Table: "BIZ_VISIT_INFO", Prefix: "visi"})
		if err != nil || len(items) != 1 || items[0].Name != "VISIT_NO" || !strings.Contains(capture.query, "OWNER=NVL(:1, USER)") || len(capture.args) != 3 || capture.args[0].Value != owner || capture.args[1].Value != "BIZ_VISIT_INFO" || capture.args[2].Value != "VISI%" {
			t.Fatalf("owner=%q args=%v items=%v error=%v", owner, capture.args, items, err)
		}
	}
}
