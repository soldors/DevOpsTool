package main

import (
	"context"
	"opstool/internal/core/datatransfer"
	"strings"
	"testing"

	"opstool/internal/core/browse"
)

func TestPhaseCloseoutReviewColumnSearchKeepsColumnSelected(t *testing.T) {
	d := &nativeWindow{app: newAppState(), dpi: 96}
	s := d.app.currentSession()
	s.browse, s.assetID = "asset", "asset"
	nodes := s.explorerState().nodes
	root := &explorerNode{id: explorerRootID("asset"), asset: "asset", open: true, loaded: true}
	db := &explorerNode{id: "db", asset: "asset", open: true, loaded: true,
		entry: browse.ExplorerEntry{Kind: browse.ExplorerDatabase, Name: "demo", Database: "demo"}}
	schema := &explorerNode{id: "schema", asset: "asset", open: true, loaded: true,
		entry: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Name: "dbo", Schema: "dbo", Database: "demo"}}
	tables := &explorerNode{id: schema.id + "/group:" + string(browse.ExplorerTable), asset: "asset", open: true, loaded: true}
	table := &explorerNode{id: "table", asset: "asset", open: true, loaded: true,
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Name: "orders", Schema: "dbo", Database: "demo", OID: 500}}
	columns := &explorerNode{id: table.id + "/group:" + string(browse.ExplorerColumn), asset: "asset", open: true, loaded: true}
	column := &explorerNode{id: "col", asset: "asset",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerColumn, Name: "customer", Schema: "dbo", Database: "demo", Parent: "orders", ParentOID: 500, OID: 2, Ordinal: 2}}
	root.children = []string{db.id}
	db.children = []string{schema.id}
	schema.children = []string{tables.id}
	tables.children = []string{table.id}
	table.children = []string{columns.id}
	columns.children = []string{column.id}
	for _, n := range []*explorerNode{root, db, schema, tables, table, columns, column} {
		nodes[n.id] = n
	}
	d.openSearchHit(searchHit{Kind: "COLUMN", Qualified: "dbo.orders.customer", Name: "customer", Database: "demo", Schema: "dbo", ObjectName: "orders", ParentName: "orders", ObjectID: 500})
	if s.explorer.selected != column.id {
		t.Fatalf("column hit selected %q rather than %q", s.explorer.selected, column.id)
	}
}

func TestPhaseCloseoutReviewCancelBeforeTransactionDoesNotClaimRollback(t *testing.T) {
	result := datatransfer.ImportResult{State: datatransfer.ImportCanceled, Transaction: datatransfer.TransactionNotStarted}
	message := importTerminalText(result, context.Canceled)
	if strings.Contains(message, "已回滚") {
		t.Fatalf("UI claimed rollback when no transaction was opened: %q", message)
	}
}
