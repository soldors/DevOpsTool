package main

// ui_v25_sql_export_interaction_windows_test.go · day-v25 D5: SQL 原生另存为完整交互（注入层）。
//
// 经注入选择器 exportDialogTarget + dispatch(act("export")) 验证取消、拒绝覆盖、确认覆盖、进入保存前页切换
// 守卫，以及"Enter 再开"= 再次 dispatch 导出能重新进入选择器（计数）。焦点回导出控件、文件哈希/临时文件。
// 真实原生前台（PID/HWND/owner 绑定模态）需独占授权，PARTIAL 单列。共享导出/CSV 归 Core。

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func d25ExportWin() *nativeWindow {
	d := &nativeWindow{app: newAppState(), mock: newMockService(), hwnd: 1}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "d5", columns: []column{{key: "a", label: "名"}}, rows: []cellRow{{"a": "v"}}}
	return d
}

func d25sha(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil { t.Fatalf("read %s: %v", p, err) }
	s := sha256.Sum256(b); return hex.EncodeToString(s[:])
}

func TestD25ExportCancelFocus(t *testing.T) {
	d := d25ExportWin()
	dir := t.TempDir(); old := filepath.Join(dir, "r.csv"); os.WriteFile(old, []byte("OLD\n"), 0o600)
	before := d25sha(t, old)
	d.exportDialogTarget = func(_, _ string) string { return "" }
	d.dispatch(act("export", "", 0))
	if d.exportUI.phase != exportCanceled || d25sha(t, old) != before {
		t.Fatalf("cancel: phase=%d changedOld=%v", d.exportUI.phase, d25sha(t, old) != before)
	}
	if d.focusAfterPaint.kind != "export" { t.Fatalf("cancel no refocus: %q", d.focusAfterPaint.kind) }
}

func TestD25ExportRefuseOverwrite(t *testing.T) {
	d := d25ExportWin()
	dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv"); os.WriteFile(tgt, []byte("KEEP\n"), 0o600)
	before := d25sha(t, tgt)
	d.exportDialogTarget = func(_, _ string) string { return "" } // 拒绝覆盖=不选目标
	d.dispatch(act("export", "", 0))
	if d25sha(t, tgt) != before { t.Fatalf("refuse altered target") }
	if d.focusAfterPaint.kind != "export" { t.Fatalf("refuse no refocus") }
}

func TestD25ExportConfirmOverwrite(t *testing.T) {
	d := d25ExportWin()
	dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv"); os.WriteFile(tgt, []byte("OLD\n"), 0o600)
	before := d25sha(t, tgt)
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	if d.exportUI.phase != exportDone || d25sha(t, tgt) == before { t.Fatalf("confirm: phase=%d unchanged=%v", d.exportUI.phase, d25sha(t, tgt) == before) }
	if d.focusAfterPaint.kind != "export" { t.Fatalf("confirm no refocus") }
}

// Enter 再开：第一次取消后再次 dispatch 导出 → 选择器再次被调用（计数 2），可重新保存。
func TestD25ExportEnterReopen(t *testing.T) {
	d := d25ExportWin()
	calls := 0
	dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv")
	d.exportDialogTarget = func(_, _ string) string { calls++; return "" } // 第一次取消
	d.dispatch(act("export", "", 0))
	if calls != 1 || d.exportUI.phase != exportCanceled { t.Fatalf("first open calls=%d phase=%d", calls, d.exportUI.phase) }
	// 再次导出（等价 Enter 重开）→ 选择器再次打开，确认保存。
	d.exportDialogTarget = func(_, _ string) string { calls++; return tgt }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	if calls != 2 { t.Fatalf("reopen did not reopen picker: calls=%d", calls) }
	if d.exportUI.phase != exportDone { t.Fatalf("reopen confirm phase=%d", d.exportUI.phase) }
}

// 选择器返回期间离开结果页 → 守卫不成立，不强制回焦。
func TestD25ExportViewGuard(t *testing.T) {
	d := d25ExportWin()
	d.exportDialogTarget = func(_, _ string) string { d.app.currentSession().view.resultTab = 1; return "" }
	d.focusAfterPaint = action{}
	d.dispatch(act("export", "", 0))
	if d.focusAfterPaint.kind == "export" { t.Fatalf("focus forced after result page changed") }
}
