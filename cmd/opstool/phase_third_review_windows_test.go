package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/datatransfer"
)

func TestPhaseThirdReviewConnectionChangeRequiresNewApproval(t *testing.T) {
	d, n, dir := importUITestWindow(t)
	source := filepath.Join(dir, "rows.csv")
	if err := os.WriteFile(source, []byte("id,name\n1,old\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runner := &fakeImportRunner{result: datatransfer.ImportResult{
		State: datatransfer.ImportSucceeded, Transaction: datatransfer.TransactionCommitted, RowsCommitted: 1,
	}}
	d.importInspector = fakeImportInspector{description: datatransfer.TableDescription{Exists: false}}
	d.importRunner = runner
	d.modal = modalDialog{open: true, kind: modalWizard, hwnd: d.hwnd, edit: wizardEdit(t, d.hwnd, "target"),
		wizardNode: n, wizardPath: source, wizardHeaders: []string{"id", "name"}, wizardPreview: [][]string{{"1", "old"}},
		wizardWrite: true, wizardBatch: 500, wizardTx: true, wizardInclude: []bool{true, true},
		wizardTargets: []string{"id", "name"}, wizardTypes: []string{"BIGINT", "TEXT"}}
	fp, err := datatransfer.FingerprintSource(source)
	if err != nil {
		t.Fatal(err)
	}
	d.modal.wizardPreviewFingerprint = fp
	d.modal.wizardPreviewSignature = d.wizardImportSignature(&d.modal, "target")
	record, ok := d.live.assets.Get(core.AssetID(n.asset))
	if !ok {
		t.Fatal("missing fixture asset")
	}
	record.Host = "localhost"
	if err := d.live.assets.Save(record); err != nil {
		t.Fatal(err)
	}
	d.startWizardImport()
	waitWizardSettled(d, 5*time.Second)
	if d.modal.wizardBusy {
		t.Fatal("wizard still busy")
	}
	if runner.request.Plan != nil {
		t.Fatalf("old approval started import against changed connection: host=%s terminal=%q", runner.request.Plan.Target().Host, d.modal.wizardTerminal)
	}
}

func TestPhaseThirdReviewCaseSensitiveColumnFallback(t *testing.T) {
	d, _, _ := importUITestWindow(t)
	d.live.catalog = browse.NewService(core.NewDispatcher(), v7CatalogCredentials{})
	defer d.live.catalog.Close()
	s := d.app.currentSession()
	s.browse, s.assetID = "imp", "imp"
	nodes := s.explorerState().nodes
	wrongParent := &explorerNode{id: "wrong-parent", asset: "imp",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "db", Schema: "public", Name: "orders", OID: 400}}
	wrong := &explorerNode{id: "wrong-col", asset: "imp", parent: wrongParent.id,
		entry: browse.ExplorerEntry{Kind: browse.ExplorerColumn, Database: "db", Schema: "public", Name: "customer", Parent: "orders", ParentOID: 400}}
	nodes[wrongParent.id], nodes[wrong.id] = wrongParent, wrong
	d.openSearchHit(searchHit{Kind: "COLUMN", Qualified: "public.Orders.customer", Name: "customer",
		Database: "db", Schema: "public", ObjectName: "Orders", ParentName: "Orders"})
	if s.explorer.selected == wrong.id || s.explorer.inspected == wrongParent.id {
		t.Fatalf("PostgreSQL search for quoted Orders navigated to different orders: selected=%q inspected=%q", s.explorer.selected, s.explorer.inspected)
	}
}
