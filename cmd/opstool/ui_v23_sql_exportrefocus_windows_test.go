package main

// ui_v23_sql_exportrefocus_windows_test.go · day-v23 D5: SQL 另存为原生回焦验收（3461596 已修复）。
//
// 验证集成基线的导出回焦：选择器返回后，仅当仍是同一活动 SQL 会话/结果/结果页时把焦点恢复到导出控件
// （取消与确认路径）；会话被切换时不再强制回焦（保留用户后续焦点）。核心导出/CSV/行序归 Core 不改。

import (
	"os"
	"path/filepath"
	"testing"
)

func d23ExportWin() *nativeWindow {
	d := &nativeWindow{app: newAppState(), mock: newMockService(), hwnd: 1}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "d5",
		columns: []column{{key: "a", label: "名称"}}, rows: []cellRow{{"a": "v"}}}
	return d
}

// 取消：同会话有效 → 焦点回导出控件；phase=canceled。
func TestD23ExportCancelRefocus(t *testing.T) {
	d := d23ExportWin()
	d.exportDialogTarget = func(_, _ string) string { return "" }
	d.dispatch(act("export", "", 0))
	if d.exportUI.phase != exportCanceled {
		t.Fatalf("cancel phase=%d want canceled", d.exportUI.phase)
	}
	if d.focusAfterPaint.kind != "export" {
		t.Fatalf("cancel did not restore focus to export: %q", d.focusAfterPaint.kind)
	}
}

// 确认：文件写出 + 焦点回导出控件。
func TestD23ExportConfirmRefocus(t *testing.T) {
	d := d23ExportWin()
	dir := t.TempDir()
	target := filepath.Join(dir, "r.csv")
	d.exportDialogTarget = func(_, _ string) string { return target }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	if d.exportUI.phase != exportDone {
		t.Fatalf("confirm phase=%d want done", d.exportUI.phase)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("target not written: %v", err)
	}
	if d.focusAfterPaint.kind != "export" {
		t.Fatalf("confirm did not restore focus to export: %q", d.focusAfterPaint.kind)
	}
}

// 选择器返回期间切换会话 → 不再强制回焦（保留用户后续焦点，不误回旧导出按钮）。
func TestD23ExportNoRefocusWhenSessionChanged(t *testing.T) {
	d := d23ExportWin()
	// 选择器回调期间会话视图失效（切到结果消息页）：同会话/结果页守卫不成立 → 不回焦。
	d.exportDialogTarget = func(_, _ string) string {
		d.app.currentSession().view.resultTab = 1 // 离开结果集页
		return ""
	}
	d.focusAfterPaint = action{}
	d.dispatch(act("export", "", 0))
	if d.focusAfterPaint.kind == "export" {
		t.Fatalf("focus wrongly forced to export after session changed during dialog")
	}
}

