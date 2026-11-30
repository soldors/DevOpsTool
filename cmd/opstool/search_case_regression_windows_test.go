package main

// search_case_regression_windows_test.go · PostgreSQL 目录名称区分大小写。

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/assets"
	"opstool/internal/core/browse"
)

func newCaseSearchWindow(t *testing.T) (*nativeWindow, *session) {
	t.Helper()
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(assets.Record{ID: "imp", Name: "fixture", Environment: core.EnvTesting,
		Driver: core.DriverPostgres, Host: "127.0.0.1", Port: 5432, Database: "db",
		CredentialRef: "fixture", ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	catalog := browse.NewService(events, v7CatalogCredentials{})
	t.Cleanup(catalog.Close)
	catalog.RegisterReader(core.DriverPostgres, explorerTestReader{})
	d := &nativeWindow{dpi: 96, app: newAppState(), live: &liveWorkbench{
		ctx: context.Background(), assets: store, catalog: catalog,
	}}
	s := d.app.currentSession()
	s.browse, s.assetID = "imp", "imp"
	s.explorerState()
	return d, s
}

type caseSearchTable struct {
	schema  string
	name    string
	oid     uint32
	columns []string
	kind    browse.ExplorerKind
}

func buildCaseSearchTree(d *nativeWindow, s *session, tables []caseSearchTable) {
	nodes := s.explorer.nodes
	root := &explorerNode{id: explorerRootID("imp"), asset: "imp", open: true, loaded: true}
	db := &explorerNode{id: "db", asset: "imp", open: true, loaded: true,
		entry: browse.ExplorerEntry{Kind: browse.ExplorerDatabase, Name: "db", Database: "db"}}
	root.children = []string{db.id}
	db.parent = root.id
	nodes[root.id], nodes[db.id] = root, db
	schemas := map[string]*explorerNode{}
	groups := map[string]*explorerNode{}
	for _, table := range tables {
		kind := table.kind
		if kind == "" {
			kind = browse.ExplorerTable
		}
		schema := schemas[table.schema]
		if schema == nil {
			schema = &explorerNode{id: "schema:" + table.schema, asset: "imp", parent: db.id, open: true, loaded: true,
				entry: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Name: table.schema, Schema: table.schema, Database: "db"}}
			db.children = append(db.children, schema.id)
			nodes[schema.id] = schema
			schemas[table.schema] = schema
		}
		groupKey := table.schema + "|" + string(kind)
		group := groups[groupKey]
		if group == nil {
			group = &explorerNode{id: schema.id + "/group:" + string(kind), asset: "imp", parent: schema.id, open: true, loaded: true}
			schema.children = append(schema.children, group.id)
			nodes[group.id] = group
			groups[groupKey] = group
		}
		tableID := "table:" + table.schema + "." + table.name
		relationKind := browse.ObjectTable
		if kind == browse.ExplorerView {
			relationKind = browse.ObjectView
		}
		tableNode := &explorerNode{id: tableID, asset: "imp", parent: group.id, open: true, loaded: true,
			entry: browse.ExplorerEntry{Kind: kind, RelationKind: relationKind,
				Database: "db", Schema: table.schema, Name: table.name, OID: table.oid}}
		columnGroup := &explorerNode{id: tableID + "/group:column", asset: "imp", parent: tableID,
			request: browse.ExplorerRequest{Kind: browse.ExplorerColumn}, open: true, loaded: true}
		tableNode.children = []string{columnGroup.id}
		for _, name := range table.columns {
			column := &explorerNode{id: tableID + "/column:" + name, asset: "imp", parent: columnGroup.id,
				entry: browse.ExplorerEntry{Kind: browse.ExplorerColumn, Database: "db", Schema: table.schema,
					Name: name, Parent: table.name, ParentOID: table.oid}}
			columnGroup.children = append(columnGroup.children, column.id)
			nodes[column.id] = column
		}
		group.children = append(group.children, tableID)
		nodes[tableID], nodes[columnGroup.id] = tableNode, columnGroup
	}
}

func TestPostgreSQLColumnSearchRequiresExactParentCase(t *testing.T) {
	d, s := newCaseSearchWindow(t)
	buildCaseSearchTree(d, s, []caseSearchTable{{schema: "public", name: "orders", oid: 400, columns: []string{"customer"}}})
	d.openSearchHit(searchHit{Kind: "COLUMN", Qualified: `public."Orders".customer`, Name: "customer",
		Database: "db", Schema: "public", ObjectName: "Orders", ParentName: "Orders"})
	if s.explorer.selected != "" || s.explorer.inspected != "" {
		t.Fatalf("lower-case orders was selected for quoted Orders: selected=%q inspected=%q",
			s.explorer.selected, s.explorer.inspected)
	}
	if !strings.Contains(d.app.toast, "未找到") {
		t.Fatalf("missing not-found feedback: %q", d.app.toast)
	}
}

func TestPostgreSQLColumnSearchSeparatesSameNameByExactCaseAndSchema(t *testing.T) {
	t.Run("case", func(t *testing.T) {
		d, s := newCaseSearchWindow(t)
		buildCaseSearchTree(d, s, []caseSearchTable{
			{schema: "public", name: "orders", oid: 400, columns: []string{"customer"}},
			{schema: "public", name: "Orders", oid: 500, columns: []string{"customer"}},
		})
		d.openSearchHit(searchHit{Kind: "COLUMN", Qualified: `public."Orders".customer`, Name: "customer",
			Database: "db", Schema: "public", ObjectName: "Orders", ParentName: "Orders"})
		if s.explorer.selected != "table:public.Orders/column:customer" {
			t.Fatalf("selected=%q", s.explorer.selected)
		}
		if s.explorer.inspected != "table:public.Orders" {
			t.Fatalf("inspected=%q", s.explorer.inspected)
		}
	})
	t.Run("schema", func(t *testing.T) {
		d, s := newCaseSearchWindow(t)
		buildCaseSearchTree(d, s, []caseSearchTable{
			{schema: "public", name: "Orders", oid: 500, columns: []string{"customer"}},
			{schema: "sales", name: "Orders", oid: 600, columns: []string{"customer"}},
		})
		d.openSearchHit(searchHit{Kind: "COLUMN", Qualified: `sales."Orders".customer`, Name: "customer",
			Database: "db", Schema: "sales", ObjectName: "Orders", ParentName: "Orders"})
		if s.explorer.selected != "table:sales.Orders/column:customer" {
			t.Fatalf("selected=%q", s.explorer.selected)
		}
		if s.explorer.inspected != "table:sales.Orders" {
			t.Fatalf("inspected=%q", s.explorer.inspected)
		}
	})
}

func TestPostgreSQLColumnSearchOpensViewParent(t *testing.T) {
	d, s := newCaseSearchWindow(t)
	buildCaseSearchTree(d, s, []caseSearchTable{{schema: "public", name: "Orders", oid: 700,
		columns: []string{"customer"}, kind: browse.ExplorerView}})
	d.openSearchHit(searchHit{Kind: "COLUMN", Qualified: `public."Orders".customer`, Name: "customer",
		Database: "db", Schema: "public", ObjectName: "Orders", ParentName: "Orders"})
	if s.explorer.selected != "table:public.Orders/column:customer" {
		t.Fatalf("selected=%q", s.explorer.selected)
	}
	if s.explorer.inspected != "table:public.Orders" {
		t.Fatalf("inspected=%q", s.explorer.inspected)
	}
}

func TestPostgreSQLColumnSearchOIDMismatchDoesNotFallBackToName(t *testing.T) {
	d, s := newCaseSearchWindow(t)
	buildCaseSearchTree(d, s, []caseSearchTable{{schema: "public", name: "orders", oid: 400, columns: []string{"customer"}}})
	d.openSearchHit(searchHit{Kind: "COLUMN", Qualified: `public."orders".customer`, Name: "customer",
		Database: "db", Schema: "public", ObjectName: "orders", ParentName: "orders", ObjectID: 500})
	if s.explorer.selected != "" || s.explorer.inspected != "" {
		t.Fatalf("OID mismatch fell back to same-name parent: selected=%q inspected=%q",
			s.explorer.selected, s.explorer.inspected)
	}
}

type pagedCaseReader struct {
	core.CatalogReader
}

func (pagedCaseReader) Explore(_ context.Context, target core.Target, _ core.Secrets, req browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	var rows []browse.ExplorerEntry
	switch req.Kind {
	case browse.ExplorerDatabase:
		rows = []browse.ExplorerEntry{{Kind: req.Kind, Name: "db", Database: "db"}}
	case browse.ExplorerSchema:
		rows = []browse.ExplorerEntry{{Kind: req.Kind, Name: "public", Schema: "public", Database: req.Parent.Database}}
	case browse.ExplorerTable:
		page.Total = 2
		if page.Offset == 0 {
			rows = []browse.ExplorerEntry{{Kind: req.Kind, RelationKind: browse.ObjectTable,
				Database: req.Parent.Database, Schema: req.Parent.Schema, Name: "orders", OID: 400}}
		} else if page.Offset == 1 {
			rows = []browse.ExplorerEntry{{Kind: req.Kind, RelationKind: browse.ObjectTable,
				Database: req.Parent.Database, Schema: req.Parent.Schema, Name: "Orders", OID: 500}}
		}
	case browse.ExplorerColumn:
		page.Total = 1
		rows = []browse.ExplorerEntry{{Kind: req.Kind, Database: req.Parent.Database, Schema: req.Parent.Schema,
			Name: "customer", Parent: req.Parent.Name, ParentOID: req.Parent.OID, OID: 2, Ordinal: 1}}
	}
	if page.Total == 0 {
		page.Total = int64(len(rows))
	}
	return rows, page, nil
}

func (pagedCaseReader) ColumnsForRef(_ context.Context, _ core.Target, _ core.Secrets, ref browse.ObjectRef, page core.Paging) (browse.ColumnPage, error) {
	page.Total = 1
	return browse.ColumnPage{Object: ref, Page: page, Columns: []browse.ColumnDetail{{
		Object: ref, ColumnInfo: core.ColumnInfo{Name: "customer", Position: 1},
	}}}, nil
}

func (pagedCaseReader) Databases(context.Context, core.Target, core.Secrets, core.Paging) ([]core.DatabaseInfo, core.Paging, error) {
	return nil, core.Paging{}, nil
}
func (pagedCaseReader) Schemas(context.Context, core.Target, core.Secrets, string, core.Paging) ([]core.SchemaInfo, core.Paging, error) {
	return nil, core.Paging{}, nil
}
func (pagedCaseReader) Relations(context.Context, core.Target, core.Secrets, string, string, core.Paging) ([]core.RelationInfo, core.Paging, error) {
	return nil, core.Paging{}, nil
}
func (pagedCaseReader) Columns(context.Context, core.Target, core.Secrets, string, string, string, core.Paging) ([]core.ColumnInfo, core.Paging, error) {
	return nil, core.Paging{}, nil
}

func TestPostgreSQLColumnSearchPagesUntilExactParent(t *testing.T) {
	store, err := assets.Open(filepath.Join(t.TempDir(), "assets.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(assets.Record{ID: "imp", Name: "fixture", Environment: core.EnvTesting,
		Driver: core.DriverPostgres, Host: "127.0.0.1", Port: 5432, Database: "db",
		CredentialRef: "fixture", ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	events := core.NewDispatcher()
	terminal := make(chan core.Event, 32)
	defer events.Subscribe(func(e core.Event) {
		if e.Kind == core.EventBrowse && core.BrowseState(e.State).Terminal() {
			terminal <- e
		}
	})()
	catalog := browse.NewService(events, v7CatalogCredentials{})
	defer catalog.Close()
	catalog.RegisterReader(core.DriverPostgres, pagedCaseReader{})
	d := &nativeWindow{dpi: 96, app: newAppState(), live: &liveWorkbench{
		ctx: context.Background(), assets: store, catalog: catalog,
	}}
	d.explorerPageLimit = 1
	s := d.app.currentSession()
	s.browse, s.assetID = "imp", "imp"
	d.reloadLiveAssets()
	d.openSearchHit(searchHit{Kind: "COLUMN", Qualified: `public."Orders".customer`, Name: "customer",
		Database: "db", Schema: "public", ObjectName: "Orders", ParentName: "Orders"})
	deadline := time.Now().Add(5 * time.Second)
	for d.searchNav.active && time.Now().Before(deadline) {
		select {
		case event := <-terminal:
			d.onLiveBrowse(event)
		case <-time.After(5 * time.Millisecond):
		}
	}
	if d.searchNav.active {
		t.Fatalf("paged search navigation did not finish: %+v", d.searchNav)
	}
	selected := s.explorer.nodes[s.explorer.selected]
	if selected == nil || selected.entry.Kind != browse.ExplorerColumn || selected.entry.Parent != "Orders" {
		t.Fatalf("selected=%+v", selected)
	}
	parent := s.explorer.nodes[s.explorer.inspected]
	if parent == nil || parent.entry.Name != "Orders" || parent.entry.OID != 500 {
		t.Fatalf("inspected=%+v", parent)
	}
}
