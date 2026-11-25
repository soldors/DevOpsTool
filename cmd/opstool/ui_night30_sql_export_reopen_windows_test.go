package main

// ui_night30_sql_export_reopen_windows_test.go · night-v30 D19: 原生 SQL 另存为回焦（注入层）。
//
// 注入选择器：取消/拒绝覆盖/确认覆盖/Enter 再开 + 对话框期间换代(写原快照)/切页不回焦/关窗不落盘。
// 真实原生前台(PID/HWND/owner 绑定)需专用桌面(PARTIAL)。
import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func n30ExWin() *nativeWindow {
	d := &nativeWindow{app: newAppState(), mock: newMockService(), hwnd: 1}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"; s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "OLD", columns: []column{{key: "a", label: "名"}}, rows: []cellRow{{"a": "OLDDATA"}}}
	return d
}
func n30sha(t *testing.T, p string) string { b, e := os.ReadFile(p); if e != nil { t.Fatalf("%v", e) }; s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func TestN30ExportCancelRefuse(t *testing.T) {
	d := n30ExWin()
	dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv"); os.WriteFile(tgt, []byte("KEEP\n"), 0o600)
	before := n30sha(t, tgt)
	d.exportDialogTarget = func(_, _ string) string { return "" }
	d.dispatch(act("export", "", 0))
	if d.exportUI.phase != exportCanceled || n30sha(t, tgt) != before { t.Fatalf("cancel/refuse altered") }
	if d.focusAfterPaint.kind != "export" { t.Fatalf("no refocus") }
}

func TestN30ExportConfirmReopen(t *testing.T) {
	d := n30ExWin()
	dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv"); os.WriteFile(tgt, []byte("OLD\n"), 0o600)
	before := n30sha(t, tgt); calls := 0
	d.exportDialogTarget = func(_, _ string) string { calls++; return "" }
	d.dispatch(act("export", "", 0))
	d.exportDialogTarget = func(_, _ string) string { calls++; return tgt }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	if calls != 2 || d.exportUI.phase != exportDone || n30sha(t, tgt) == before { t.Fatalf("confirm/reopen wrong calls=%d", calls) }
}

func TestN30ExportSnapshotSwap(t *testing.T) {
	d := n30ExWin()
	dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv")
	d.exportDialogTarget = func(_, _ string) string {
		s := d.app.currentSession()
		s.result = &resultSnapshot{status: statusDone, runID: "NEW", columns: s.result.columns, rows: []cellRow{{"a": "NEWDATA"}}}
		return tgt
	}
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	b, _ := os.ReadFile(tgt)
	if !strings.Contains(string(b), "OLDDATA") || strings.Contains(string(b), "NEWDATA") { t.Fatalf("snapshot contract broken: %q", string(b)) }
}

func TestN30ExportClosed(t *testing.T) {
	d := n30ExWin()
	dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv")
	d.exportDialogTarget = func(_, _ string) string { d.closed = true; return tgt }
	d.dispatch(act("export", "", 0))
	if _, err := os.Stat(tgt); !os.IsNotExist(err) { t.Fatalf("closed still wrote") }
}
