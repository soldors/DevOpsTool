package mssql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

type explorerPageResponse struct {
	columns []string
	values  [][]driver.Value
}

type explorerPageConnector struct {
	mu        sync.Mutex
	queries   []string
	args      [][]driver.NamedValue
	responses []explorerPageResponse
}

func (c *explorerPageConnector) Connect(context.Context) (driver.Conn, error) {
	return &explorerPageConn{owner: c}, nil
}

func (c *explorerPageConnector) Driver() driver.Driver { return explorerPageDriver{} }

type explorerPageDriver struct{}

func (explorerPageDriver) Open(string) (driver.Conn, error) { return nil, errors.New("use connector") }

type explorerPageConn struct{ owner *explorerPageConnector }

func (c *explorerPageConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("not supported")
}

func (c *explorerPageConn) Close() error { return nil }

func (c *explorerPageConn) Begin() (driver.Tx, error) { return nil, errors.New("not supported") }

func (c *explorerPageConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	c.owner.mu.Lock()
	defer c.owner.mu.Unlock()
	index := len(c.owner.queries)
	c.owner.queries = append(c.owner.queries, query)
	c.owner.args = append(c.owner.args, append([]driver.NamedValue(nil), args...))
	if index >= len(c.owner.responses) {
		return nil, errors.New("unexpected catalog query")
	}
	response := c.owner.responses[index]
	return &completionRows{columns: response.columns, values: response.values}, nil
}

type explorerPageResolver struct{}

func (explorerPageResolver) Resolve(context.Context, core.CredentialRef) (core.Secrets, error) {
	return core.Secrets{}, nil
}

func explorerSearchThroughService(t *testing.T, offset, limit int, responses ...explorerPageResponse) (*browse.BrowseResult, *explorerPageConnector) {
	t.Helper()
	connector := &explorerPageConnector{responses: responses}
	db := sql.OpenDB(connector)
	t.Cleanup(func() { _ = db.Close() })
	adapter := &Adapter{openDB: func(context.Context, core.Target, core.Secrets) (*sql.DB, error) { return db, nil }}
	events := core.NewDispatcher()
	service := browse.NewService(events, explorerPageResolver{})
	t.Cleanup(service.Close)
	service.RegisterReader(core.DriverMSSQL, adapter)
	terminal := make(chan core.Event, 2)
	events.Subscribe(func(event core.Event) {
		if core.BrowseState(event.State).Terminal() {
			terminal <- event
		}
	})
	target := core.Target{AssetID: "asset-mssql", Driver: core.DriverMSSQL, Host: "fixture", Database: "demo", CredentialRef: "cred"}
	request := browse.BrowseRequest{
		Kind: browse.KindExplorer,
		Explorer: &browse.ExplorerRequest{
			Kind:   browse.ExplorerSearch,
			Parent: browse.ExplorerEntry{Database: "demo", Schema: "dbo"},
			Search: `item%_[]\`,
		},
		Page: core.Paging{Offset: offset, Limit: limit},
	}
	id, err := service.Start(context.Background(), target, "session", 1, request)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-terminal:
		if event.ID != string(id) || event.State != string(core.BrowseReady) || event.Err != nil {
			t.Fatalf("search terminal: %+v", event)
		}
		result, ok := event.Payload.(*browse.BrowseResult)
		if !ok {
			t.Fatalf("payload type: %T", event.Payload)
		}
		depth := 0
		for _, r := range connector.queries[0] {
			if r == '(' {
				depth++
			} else if r == ')' {
				depth--
			}
		}
		if depth != 0 {
			t.Fatalf("unbalanced catalog query: %s", connector.queries[0])
		}
		return result, connector
	case <-time.After(2 * time.Second):
		t.Fatal("search did not reach a terminal state")
		return nil, nil
	}
}

func explorerEmptySearchPage() explorerPageResponse {
	return explorerPageResponse{columns: []string{"schema", "name", "object_id", "type", "parent", "parent_oid", "total"}}
}

func explorerSearchRow(total int64) explorerPageResponse {
	return explorerPageResponse{
		columns: []string{"schema", "name", "object_id", "type", "parent", "parent_oid", "total"},
		values:  [][]driver.Value{{"dbo", "item_1", int64(42), "U", "", int64(0), total}},
	}
}

func explorerCountRow(total int64) explorerPageResponse {
	return explorerPageResponse{columns: []string{"total"}, values: [][]driver.Value{{total}}}
}

func TestExplorerQueryTargetUsesRequestedDatabase(t *testing.T) {
	for _, tc := range []struct {
		name, targetDatabase, parentDatabase string
		kind                                 browse.ExplorerKind
		wantDatabase                         string
		wantParentDatabase                   string
	}{
		{name: "object tree", targetDatabase: "master", parentDatabase: "sales", kind: browse.ExplorerTable, wantDatabase: "sales", wantParentDatabase: "sales"},
		{name: "scoped search", targetDatabase: "master", parentDatabase: "sales", kind: browse.ExplorerSearch, wantDatabase: "sales", wantParentDatabase: "sales"},
		{name: "cross-database search", targetDatabase: "master", kind: browse.ExplorerSearch, wantDatabase: "master"},
		{name: "database list", targetDatabase: "master", kind: browse.ExplorerDatabase, wantDatabase: "master"},
		{name: "connection fallback", targetDatabase: "default_db", kind: browse.ExplorerTable, wantDatabase: "default_db", wantParentDatabase: "default_db"},
		{name: "master fallback", kind: browse.ExplorerTable, wantDatabase: "master", wantParentDatabase: "master"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := core.Target{Database: tc.targetDatabase}
			queryTarget, req := explorerQueryTarget(target, browse.ExplorerRequest{
				Kind: tc.kind, Parent: browse.ExplorerEntry{Database: tc.parentDatabase},
			})
			if queryTarget.Database != tc.wantDatabase || req.Parent.Database != tc.wantParentDatabase {
				t.Fatalf("query target=%q parent=%q, want %q/%q", queryTarget.Database, req.Parent.Database, tc.wantDatabase, tc.wantParentDatabase)
			}
			if target.Database != tc.targetDatabase {
				t.Fatalf("caller target was mutated: %+v", target)
			}
		})
	}
}

func TestCatalogFunctionAccessUsesTypeSpecificPermissions(t *testing.T) {
	access := catalogFunctionAccess("demo", "s", "o")
	for _, want := range []string{"o.type IN ('IF','TF','FT')", "'OBJECT', 'SELECT'", "o.type IN ('FN','FS','AF')", "'OBJECT', 'EXECUTE'"} {
		if !strings.Contains(access, want) {
			t.Fatalf("function access missing %q: %s", want, access)
		}
	}
}

func TestExplorerChildEntriesRetainParentOID(t *testing.T) {
	parent := browse.ExplorerEntry{Database: "demo", Schema: "dbo", Name: "items", OID: 42}
	cases := []struct {
		name     string
		response explorerPageResponse
		read     func(context.Context, *Adapter, *sql.DB, browse.ExplorerRequest) ([]browse.ExplorerEntry, core.Paging, error)
	}{
		{name: "trigger", response: explorerPageResponse{columns: []string{"name", "object_id", "parent", "parent_oid", "parent_schema", "is_disabled", "total"}, values: [][]driver.Value{{"trg", int64(77), "items", int64(42), "base_schema", true, int64(1)}}},
			read: func(ctx context.Context, a *Adapter, db *sql.DB, req browse.ExplorerRequest) ([]browse.ExplorerEntry, core.Paging, error) {
				return a.triggers(ctx, db, req, 10, 0)
			}},
		{name: "index", response: explorerPageResponse{columns: []string{"name", "index_id", "type_desc", "is_unique", "is_primary_key", "total"}, values: [][]driver.Value{{"ix", int64(2), "NONCLUSTERED", false, false, int64(1)}}},
			read: func(ctx context.Context, a *Adapter, db *sql.DB, req browse.ExplorerRequest) ([]browse.ExplorerEntry, core.Paging, error) {
				return a.indexes(ctx, db, req, 10, 0)
			}},
		{name: "constraint", response: explorerPageResponse{columns: []string{"name", "object_id", "type_desc", "total"}, values: [][]driver.Value{{"pk", int64(78), "PRIMARY_KEY", int64(1)}}},
			read: func(ctx context.Context, a *Adapter, db *sql.DB, req browse.ExplorerRequest) ([]browse.ExplorerEntry, core.Paging, error) {
				return a.constraints(ctx, db, req, 10, 0)
			}},
		{name: "partition", response: explorerPageResponse{columns: []string{"label", "partition_number", "rows", "total"}, values: [][]driver.Value{{"1", int64(1), int64(10), int64(1)}}},
			read: func(ctx context.Context, a *Adapter, db *sql.DB, req browse.ExplorerRequest) ([]browse.ExplorerEntry, core.Paging, error) {
				return a.partitions(ctx, db, req, 10, 0)
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			connector := &explorerPageConnector{responses: []explorerPageResponse{tc.response}}
			db := sql.OpenDB(connector)
			defer db.Close()
			entries, _, err := tc.read(context.Background(), New(), db, browse.ExplorerRequest{Parent: parent})
			if err != nil || len(entries) != 1 {
				t.Fatalf("entries=%+v err=%v", entries, err)
			}
			if entries[0].ParentOID != parent.OID {
				t.Fatalf("parent OID lost: %+v", entries[0])
			}
			if tc.name == "trigger" && (entries[0].ParentSchema != "base_schema" || entries[0].TriggerStatus != "已禁用") {
				t.Fatalf("trigger metadata lost: %+v", entries[0])
			}
			recreated := entries[0]
			recreated.ParentOID++
			if entries[0].CatalogKey("asset") == recreated.CatalogKey("asset") {
				t.Fatalf("recreated parent reused child key: %+v", entries[0])
			}
		})
	}

	for _, tc := range []struct {
		name, parent string
		parentOID    int64
	}{
		{name: "table trigger", parent: "items", parentOID: 42},
		{name: "schema trigger", parent: "", parentOID: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			connector := &explorerPageConnector{responses: []explorerPageResponse{{
				columns: []string{"name", "object_id", "parent", "parent_oid", "parent_schema", "is_disabled", "total"},
				values:  [][]driver.Value{{"trg", int64(77), tc.parent, tc.parentOID, "dbo", false, int64(1)}},
			}}}
			db := sql.OpenDB(connector)
			defer db.Close()
			entries, _, err := New().triggers(context.Background(), db, browse.ExplorerRequest{Parent: browse.ExplorerEntry{
				Kind: browse.ExplorerSchema, Database: "demo", Schema: "dbo", Name: "dbo", OID: 99,
			}}, 10, 0)
			if err != nil || len(entries) != 1 {
				t.Fatalf("entries=%+v err=%v", entries, err)
			}
			if entries[0].Parent != tc.parent || entries[0].ParentOID != uint32(tc.parentOID) {
				t.Fatalf("schema trigger used schema as parent: %+v", entries[0])
			}
		})
	}

	result, _ := explorerSearchThroughService(t, 0, 10, explorerPageResponse{
		columns: []string{"schema", "name", "object_id", "type", "parent", "parent_oid", "total"},
		values:  [][]driver.Value{{"dbo", "trg", int64(77), "TR", "items", int64(42), int64(1)}},
	})
	if len(result.Entries) != 1 || result.Entries[0].ParentOID != parent.OID {
		t.Fatalf("search trigger lost parent OID: %+v", result.Entries)
	}
	treeTrigger := browse.ExplorerEntry{Kind: browse.ExplorerTrigger, Database: "demo", Schema: "dbo", Name: "trg", Parent: "items", ParentOID: 42, OID: 77}
	if result.Entries[0].CatalogKey("asset") != treeTrigger.CatalogKey("asset") {
		t.Fatalf("tree/search trigger keys differ: %+v", result.Entries[0])
	}
}

func TestCatalogTailPagesQueryExactTotal(t *testing.T) {
	parent := browse.ExplorerEntry{Database: "demo", Schema: "dbo", Name: "items", OID: 42}
	request := browse.ExplorerRequest{Parent: parent, Search: "item"}
	cases := []struct {
		name       string
		permission string
		run        func(context.Context, *Adapter, *sql.DB) (core.Paging, error)
	}{
		{name: "databases", run: func(ctx context.Context, a *Adapter, db *sql.DB) (core.Paging, error) {
			_, page, err := a.databases(ctx, db, 1, 1)
			return page, err
		}},
		{name: "schemas", run: func(ctx context.Context, a *Adapter, db *sql.DB) (core.Paging, error) {
			_, page, err := a.schemas(ctx, db, "demo", 1, 1)
			return page, err
		}},
		{name: "objects", permission: "'COLUMN'", run: func(ctx context.Context, a *Adapter, db *sql.DB) (core.Paging, error) {
			_, page, err := a.objects(ctx, db, request, "U", browse.ExplorerTable, browse.ObjectTable, 1, 1)
			return page, err
		}},
		{name: "functions", permission: "'OBJECT', 'EXECUTE'", run: func(ctx context.Context, a *Adapter, db *sql.DB) (core.Paging, error) {
			_, page, err := a.functions(ctx, db, request, 1, 1)
			return page, err
		}},
		{name: "triggers", permission: "'COLUMN'", run: func(ctx context.Context, a *Adapter, db *sql.DB) (core.Paging, error) {
			_, page, err := a.triggers(ctx, db, request, 1, 1)
			return page, err
		}},
		{name: "sequences", permission: "'OBJECT', 'VIEW DEFINITION'", run: func(ctx context.Context, a *Adapter, db *sql.DB) (core.Paging, error) {
			_, page, err := a.sequences(ctx, db, request, 1, 1)
			return page, err
		}},
		{name: "columns", permission: "'COLUMN'", run: func(ctx context.Context, _ *Adapter, db *sql.DB) (core.Paging, error) {
			_, page, err := readColumns(ctx, db, request, 1, 1)
			return page, err
		}},
		{name: "indexes", permission: "'COLUMN'", run: func(ctx context.Context, a *Adapter, db *sql.DB) (core.Paging, error) {
			_, page, err := a.indexes(ctx, db, request, 1, 1)
			return page, err
		}},
		{name: "constraints", permission: "'COLUMN'", run: func(ctx context.Context, a *Adapter, db *sql.DB) (core.Paging, error) {
			_, page, err := a.constraints(ctx, db, request, 1, 1)
			return page, err
		}},
		{name: "partitions", permission: "'COLUMN'", run: func(ctx context.Context, a *Adapter, db *sql.DB) (core.Paging, error) {
			_, page, err := a.partitions(ctx, db, request, 1, 1)
			return page, err
		}},
		{name: "search", permission: "'COLUMN'", run: func(ctx context.Context, _ *Adapter, db *sql.DB) (core.Paging, error) {
			_, page, err := searchDatabase(ctx, db, request, "demo", 1, 1)
			return page, err
		}},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			connector := &explorerPageConnector{responses: []explorerPageResponse{
				{columns: []string{"unused"}},
				explorerCountRow(7),
			}}
			db := sql.OpenDB(connector)
			defer db.Close()
			page, err := test.run(context.Background(), &Adapter{}, db)
			if err != nil {
				t.Fatal(err)
			}
			if page.Total != 7 || page.Offset != 1 || page.Limit != 1 {
				t.Fatalf("tail page: %+v", page)
			}
			if len(connector.queries) != 2 || strings.Contains(connector.queries[1], "OFFSET") || !strings.Contains(connector.queries[1], "FROM (") {
				t.Fatalf("independent total query: %+v", connector.queries)
			}
			if test.permission != "" && !strings.Contains(connector.queries[0], test.permission) {
				t.Fatalf("catalog query is not permission-bound by %q: %s", test.permission, connector.queries[0])
			}
			for _, arg := range connector.args[1] {
				if arg.Name == "offset" || arg.Name == "limit" {
					t.Fatalf("count query retained paging argument: %+v", arg)
				}
			}
		})
	}
}

func TestExplorerSearchTailKeepsExactTotal(t *testing.T) {
	for _, offset := range []int{7, 9} {
		t.Run(strconv.Itoa(offset), func(t *testing.T) {
			result, connector := explorerSearchThroughService(t, offset, 1, explorerEmptySearchPage(), explorerCountRow(7))
			if len(result.Entries) != 0 || result.Page.Total != 7 || result.Page.Offset != offset {
				t.Fatalf("tail page lost total: entries=%+v page=%+v", result.Entries, result.Page)
			}
			if len(connector.queries) != 2 || !strings.Contains(connector.queries[1], "COUNT_BIG(*)") {
				t.Fatalf("tail total was not queried independently: %+v", connector.queries)
			}
			if !strings.Contains(connector.queries[0], "QUOTENAME(N'demo')") || !strings.Contains(connector.queries[0], "c.name, 'COLUMN'") {
				t.Fatalf("cross-database permission check lost its object or column scope: %s", connector.queries[0])
			}
			for _, args := range connector.args {
				named := make(map[string]driver.Value, len(args))
				for _, arg := range args {
					named[arg.Name] = arg.Value
				}
				if named["pattern"] != `%item\%\_\[\]\\%` || named["escape"] != `\` {
					t.Fatalf("literal search arguments changed: %+v", named)
				}
			}
		})
	}
}

func TestExplorerSearchLastValidPageKeepsWindowTotal(t *testing.T) {
	result, connector := explorerSearchThroughService(t, 6, 1, explorerSearchRow(7))
	if len(result.Entries) != 1 || result.Entries[0].OID != 42 || result.Page.Total != 7 {
		t.Fatalf("last valid page: %+v", result)
	}
	if len(connector.queries) != 1 {
		t.Fatalf("non-empty page issued an extra count query: %+v", connector.queries)
	}
}

func TestExplorerSearchEmptyFirstPageIsExactZero(t *testing.T) {
	result, connector := explorerSearchThroughService(t, 0, 1, explorerEmptySearchPage())
	if len(result.Entries) != 0 || result.Page.Total != 0 {
		t.Fatalf("empty first page: %+v", result)
	}
	if len(connector.queries) != 1 {
		t.Fatalf("empty first page issued an unnecessary count query: %+v", connector.queries)
	}
}

var _ driver.Connector = (*explorerPageConnector)(nil)
