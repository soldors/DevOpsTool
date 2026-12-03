package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"opstool/internal/core/browse"
	"opstool/internal/core/datatransfer"
)

func TestPhaseFollowupColumnHitRequiresMatchingParent(t *testing.T) {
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
	orders := &explorerNode{id: "orders", asset: "asset", open: true, loaded: true,
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Name: "orders", Schema: "dbo", Database: "demo", OID: 500}}
	archived := &explorerNode{id: "archived", asset: "asset", open: true, loaded: true,
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Name: "archive_orders", Schema: "dbo", Database: "demo", OID: 600}}
	columns := &explorerNode{id: orders.id + "/group:" + string(browse.ExplorerColumn), asset: "asset", open: true, loaded: true}
	correct := &explorerNode{id: "correct-col", asset: "asset", parent: columns.id,
		entry: browse.ExplorerEntry{Kind: browse.ExplorerColumn, Name: "customer", Schema: "dbo", Database: "demo", Parent: "orders", ParentOID: 500, OID: 2, Ordinal: 2}}
	wrong := &explorerNode{id: "wrong-col", asset: "asset", parent: archived.id,
		entry: browse.ExplorerEntry{Kind: browse.ExplorerColumn, Name: "customer", Schema: "dbo", Database: "demo", Parent: "archive_orders", ParentOID: 600, OID: 2, Ordinal: 2}}
	root.children = []string{db.id}
	db.children = []string{schema.id}
	schema.children = []string{tables.id}
	tables.children = []string{orders.id, archived.id}
	orders.children = []string{columns.id}
	archived.children = []string{wrong.id}
	columns.children = []string{correct.id}
	for _, n := range []*explorerNode{root, db, schema, tables, orders, archived, columns, correct, wrong} {
		nodes[n.id] = n
	}
	// Only the unrelated column is present when the fast path checks loaded nodes.
	delete(nodes, correct.id)
	columns.loaded = false
	d.openSearchHit(searchHit{Kind: "COLUMN", Qualified: "dbo.orders.customer", Name: "customer", Database: "demo", Schema: "dbo", ObjectName: "orders", ParentName: "orders", ObjectID: 500})
	if s.explorer.selected == wrong.id || s.explorer.inspected == archived.id {
		t.Fatalf("column hit navigated to a different table: selected=%q inspected=%q", s.explorer.selected, s.explorer.inspected)
	}
}

func TestPhaseFollowupSourceChangedSinceWizardPreviewRequiresNewApproval(t *testing.T) {
	d, n, dir := importUITestWindow(t)
	source := filepath.Join(dir, "rows.csv")
	if err := os.WriteFile(source, []byte("id,name\n1,old\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runner := &fakeImportRunner{result: datatransfer.ImportResult{State: datatransfer.ImportSucceeded,
		Transaction: datatransfer.TransactionCommitted, RowsCommitted: 1}}
	d.importInspector = fakeImportInspector{description: datatransfer.TableDescription{Exists: false}}
	d.importRunner = runner
	d.modal = modalDialog{open: true, kind: modalWizard, hwnd: d.hwnd, edit: wizardEdit(t, d.hwnd, "target"),
		wizardNode: n, wizardPath: source, wizardHeaders: []string{"id", "name"}, wizardPreview: [][]string{{"1", "old"}},
		wizardWrite: true, wizardBatch: 500, wizardTx: true, wizardInclude: []bool{true, true},
		wizardTargets: []string{"id", "name"}, wizardTypes: []string{"BIGINT", "TEXT"}}
	if err := os.WriteFile(source, []byte("id,name\n1,new\n"), 0600); err != nil {
		t.Fatal(err)
	}
	d.startWizardImport()
	deadline := time.Now().Add(2 * time.Second)
	for d.modal.wizardBusy && time.Now().Before(deadline) {
		d.drainPending()
		time.Sleep(5 * time.Millisecond)
	}
	d.drainPending()
	if d.modal.wizardBusy {
		t.Fatal("wizard did not settle")
	}
	if runner.request.Plan != nil {
		t.Fatalf("wizard started import with changed data despite no second approval: preview=%+v terminal=%q", runner.request.Plan.Preview(), d.modal.wizardTerminal)
	}
}
