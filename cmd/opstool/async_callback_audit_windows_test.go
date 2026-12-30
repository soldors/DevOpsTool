package main

import (
	"testing"

	"opstool/internal/core"
)

func TestAsyncAuditCloseModalCancelsBusyExportAndImport(t *testing.T) {
	d := tracerTestWindow(t)
	defer p17ReleaseWindowGDI(d, d.painter)
	for _, kind := range []modalKind{modalExport, modalWizard} {
		canceled := 0
		d.modal = modalDialog{open: true, kind: kind, onCancel: func() { canceled++ }}
		if kind == modalExport {
			d.modal.exportBusy = true
		} else {
			d.modal.wizardBusy = true
		}
		d.closeModal()
		if canceled != 1 {
			t.Fatalf("kind=%v onCancel calls=%d want1", kind, canceled)
		}
	}
}

func TestAsyncAuditTransferGenerationGuard(t *testing.T) {
	d := tracerTestWindow(t)
	defer p17ReleaseWindowGDI(d, d.painter)
	tr := &sftpTransfer{name: "new.log", pending: true, id: "t1", progress: 0.5}
	d.app.ssh.sessions = []*sshSession{{id: 1, gen: 2, sftpTrans: tr}}
	d.onLiveTransferState(1, core.TransferID("t1"), "succeeded", nil, nil, nil, 1)
	if !tr.pending || tr.progress != 0.5 {
		t.Fatal("old generation transfer callback was applied")
	}
	d.onLiveTransferState(1, core.TransferID("t1"), "succeeded", nil, nil, nil, 2)
	if tr.pending {
		t.Fatal("current generation transfer callback was dropped")
	}
}

func TestAsyncAuditSearchSequenceBumpsOnEmptyQuery(t *testing.T) {
	d := tracerTestWindow(t)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.modal.open = true
	d.modal.kind = modalSearch
	d.modal.searchNode = &explorerNode{}
	before := d.modal.searchSeq
	d.runGlobalSearch()
	if d.modal.searchSeq != before+1 {
		t.Fatalf("searchSeq=%d want %d", d.modal.searchSeq, before+1)
	}
}
