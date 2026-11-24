package main

// ui_v24_sql_exportfocus_windows_test.go · day-v24 D5: SQL 另存为取消/拒绝/确认/回焦。
//
// 经注入选择器 exportDialogTarget + dispatch(act("export")) 验证：取消、确认覆盖、拒绝覆盖(返回空串
// 等价取消)、会话页失效守卫；焦点回导出控件、文件哈希、临时文件。原生前台（真实模态/Enter 重开/
// Esc/关窗）需独占授权前台，PARTIAL 单列。核心导出/CSV/结果归 Core（不改）。

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func d24ExportWin() *nativeWindow {
	d := &nativeWindow{app: newAppState(), mock: newMockService(), hwnd: 1}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "d5",
		columns: []column{{key: "a", label: "名称"}}, rows: []cellRow{{"a": "v"}}}
	return d
}

func d24sha(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// 取消：旧文件不变、phase=canceled、焦点回导出控件。
func TestD24ExportCancel(t *testing.T) {
	d := d24ExportWin()
	dir := t.TempDir()
	old := filepath.Join(dir, "r.csv")
	os.WriteFile(old, []byte("OLD\n"), 0o600)
	before := d24sha(t, old)
	d.exportDialogTarget = func(_, _ string) string { return "" }
	d.dispatch(act("export", "", 0))
	if d.exportUI.phase != exportCanceled {
		t.Fatalf("cancel phase=%d", d.exportUI.phase)
	}
	if d24sha(t, old) != before {
		t.Fatalf("cancel altered old file")
	}
	if d.focusAfterPaint.kind != "export" {
		t.Fatalf("cancel no refocus: %q", d.focusAfterPaint.kind)
	}
}

// 确认覆盖：目标 SHA 变化、phase=done、焦点回导出控件。
func TestD24ExportConfirmOverwrite(t *testing.T) {
	d := d24ExportWin()
	dir := t.TempDir()
	target := filepath.Join(dir, "r.csv")
	os.WriteFile(target, []byte("OLD,BYTES\n"), 0o600)
	before := d24sha(t, target)
	d.exportDialogTarget = func(_, _ string) string { return target }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	if d.exportUI.phase != exportDone {
		t.Fatalf("confirm phase=%d", d.exportUI.phase)
	}
	if d24sha(t, target) == before {
		t.Fatalf("overwrite did not change target")
	}
	if d.focusAfterPaint.kind != "export" {
		t.Fatalf("confirm no refocus: %q", d.focusAfterPaint.kind)
	}
}

// 拒绝覆盖（选择器返回空 → 视为取消，旧文件保留）：焦点回导出控件。
func TestD24ExportRefuseOverwrite(t *testing.T) {
	d := d24ExportWin()
	dir := t.TempDir()
	target := filepath.Join(dir, "r.csv")
	os.WriteFile(target, []byte("KEEP\n"), 0o600)
	before := d24sha(t, target)
	d.exportDialogTarget = func(_, _ string) string { return "" } // 拒绝覆盖
	d.dispatch(act("export", "", 0))
	if d24sha(t, target) != before {
		t.Fatalf("refuse overwrite altered target")
	}
	if d.focusAfterPaint.kind != "export" {
		t.Fatalf("refuse no refocus: %q", d.focusAfterPaint.kind)
	}
}

// 选择器返回期间离开结果集页 → 守卫不成立，不强制回焦。
func TestD24ExportNoRefocusAfterViewChanged(t *testing.T) {
	d := d24ExportWin()
	d.exportDialogTarget = func(_, _ string) string {
		d.app.currentSession().view.resultTab = 1
		return ""
	}
	d.focusAfterPaint = action{}
	d.dispatch(act("export", "", 0))
	if d.focusAfterPaint.kind == "export" {
		t.Fatalf("focus wrongly forced after result page changed")
	}
}
