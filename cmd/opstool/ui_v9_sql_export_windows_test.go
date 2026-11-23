package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/core/export"
)

func TestV905ExportEventsBelongToTransfer(t *testing.T) {
	d := &nativeWindow{app: newAppState(), exportUI: exportProgress{id: "current", phase: exportRunning, rowsTotal: 10}}
	cancelCount := 0
	d.exportUI.cancel = func() { cancelCount++ }
	progress := func(id string, rows int64) {
		d.onExportEvent(core.Event{ID: id, State: "running", Payload: &export.Progress{RowsWritten: rows}})
	}
	progress("stale-transfer-for-same-query", 10)
	progress("current", 4)
	progress("current", 2)
	if got := exportProgressLabel(d.exportUI); got != "正在导出 40%" {
		t.Fatalf("incorrect progress: %s", got)
	}
	d.cancelExport()
	d.cancelExport()
	progress("current", 8)
	d.onExportEvent(core.Event{ID: "stale-transfer-for-same-query", State: "succeeded"})
	if cancelCount != 1 || d.exportUI.phase != exportCanceling || d.exportUI.rowsWritten != 4 {
		t.Fatal("cancellation did not hold until the matching terminal event")
	}
	d.onExportEvent(core.Event{ID: "current", State: "canceled"})
	if d.exportUI.busy() || exportProgressLabel(d.exportUI) != "已取消导出" {
		t.Fatal("terminal cancellation did not restore the export action")
	}
}

func TestV905DemoExportActionFreezesAndCancelsWithoutRequery(t *testing.T) {
	d := &nativeWindow{app: newAppState(), mock: newMockService(), hwnd: 1}
	s := d.app.currentSession()
	s.result = &resultSnapshot{
		status: statusDone, runID: "saved-result",
		columns: []column{{key: "name", label: "名称"}},
		rows:    []cellRow{{"name": "original"}, {"name": "omit"}},
	}
	s.view.filter = "original"
	dir := t.TempDir()
	target := filepath.Join(dir, "out.csv")
	if err := os.WriteFile(target, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	dialogs := 0
	d.exportDialogTarget = func(_, _ string) string {
		dialogs++
		d.exportCSV() // queued nested messages must not open a second dialog
		s.view.filter = "omit"
		return target
	}

	d.dispatch(act("export", "", 0))
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	if d.exportUI.phase != exportCanceled {
		t.Fatalf("expected canceled phase; actual %d", d.exportUI.phase)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != "existing" {
		t.Fatalf("cancellation altered original target: %q %v", got, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("temporary file leaked: %v %v", files, err)
	}

	s.view.filter = "original"
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	got, err := os.ReadFile(target)
	if err != nil || !strings.Contains(string(got), "original") || strings.Contains(string(got), "omit") ||
		d.exportUI.phase != exportDone || dialogs != 2 || s.result.runID != "saved-result" || s.runID != "" {
		t.Fatalf("bad result snapshot or repeated execution: %q, %v", got, err)
	}
}

func waitExport(t *testing.T, d *nativeWindow) {
	t.Helper()
	select {
	case <-d.exportUI.done:
		d.drainPending()
	case <-time.After(3 * time.Second):
		t.Fatal("demo exporter did not finish")
	}
}
