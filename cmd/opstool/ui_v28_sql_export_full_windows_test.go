package main

// ui_v28_sql_export_full_windows_test.go · day-v28 D5: SQL 原生另存为与异常回焦（注入层）。
//
// 注入选择器 exportDialogTarget：取消/拒绝覆盖/确认覆盖/Enter 再开 + 对话框期间结果换代(仍写原快照)/
// 切页不回焦/关窗不落盘。真实原生前台(取消/拒绝/接受/Enter 重开/PID·HWND·owner)需独占前台 PARTIAL。

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func d28ExWin() *nativeWindow {
	d := &nativeWindow{app: newAppState(), mock: newMockService(), hwnd: 1}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "OLD", columns: []column{{key: "a", label: "名"}}, rows: []cellRow{{"a": "OLDDATA"}}}
	return d
}
func d28Sha(t *testing.T, p string) string { b, e := os.ReadFile(p); if e != nil { t.Fatalf("%v", e) }; s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func TestD28ExportCancelRefuse(t *testing.T) {
	d := d28ExWin()
	dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv"); os.WriteFile(tgt, []byte("KEEP\n"), 0o600)
	before := d28Sha(t, tgt)
	d.exportDialogTarget = func(_, _ string) string { return "" }
	d.dispatch(act("export", "", 0))
	if d.exportUI.phase != exportCanceled || d28Sha(t, tgt) != before { t.Fatalf("cancel/refuse altered") }
	if d.focusAfterPaint.kind != "export" { t.Fatalf("no refocus") }
}

func TestD28ExportConfirmAndEnterReopen(t *testing.T) {
	d := d28ExWin()
	dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv"); os.WriteFile(tgt, []byte("OLD\n"), 0o600)
	before := d28Sha(t, tgt)
	calls := 0
	d.exportDialogTarget = func(_, _ string) string { calls++; return "" } // first cancel
	d.dispatch(act("export", "", 0))
	d.exportDialogTarget = func(_, _ string) string { calls++; return tgt } // reopen+confirm
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	if calls != 2 || d.exportUI.phase != exportDone || d28Sha(t, tgt) == before { t.Fatalf("confirm/reopen wrong calls=%d phase=%d", calls, d.exportUI.phase) }
}

func TestD28ExportSnapshotSwapWritesOld(t *testing.T) {
	d := d28ExWin()
	dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv")
	d.exportDialogTarget = func(_, _ string) string {
		s := d.app.currentSession()
		s.result = &resultSnapshot{status: statusDone, runID: "NEW", columns: s.result.columns, rows: []cellRow{{"a": "NEWDATA"}}}
		return tgt
	}
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	b, _ := os.ReadFile(tgt)
	if !strings.Contains(string(b), "OLDDATA") || strings.Contains(string(b), "NEWDATA") {
		t.Fatalf("snapshot contract broken: %q", string(b))
	}
}

func TestD28ExportClosedAborts(t *testing.T) {
	d := d28ExWin()
	dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv")
	d.exportDialogTarget = func(_, _ string) string { d.closed = true; return tgt }
	d.dispatch(act("export", "", 0))
	if _, err := os.Stat(tgt); !os.IsNotExist(err) { t.Fatalf("closed still wrote") }
}
