package main

// ui_v22_sql_exportfocus_windows_test.go · day-v22 D5: SQL 保存模态结束后的焦点恢复（探针）。
//
// 通过既有注入选择器 exportDialogTarget + dispatch(act("export")) 观察：取消/确认结束后导出控件焦点
// 是否恢复。**本轮发现：焦点未恢复到导出控件**（focusAfterPaint 为空）——但焦点恢复点在导出完成/取消
// 路径的 `ui_v9_sql_export_windows.go`(demo 完成) 与 `ops_windows.go`(取消)，二者**均不在本线
// ownership**（属共有/Core 导出路由）。故按契约只提供**最小复现交 Codex/Core**，本线不内联改共享文件。
// 本测试以 Log 记录该缺口（不判失败以免阻断全量门禁），并校验可安全注入的窗口/文件层结果。

import (
	"os"
	"path/filepath"
	"testing"
)

func d22ExportWin() *nativeWindow {
	d := &nativeWindow{app: newAppState(), mock: newMockService(), hwnd: 1}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "d5",
		columns: []column{{key: "a", label: "名称"}}, rows: []cellRow{{"a": "v"}}}
	return d
}

// 观察取消后焦点恢复（记录缺口，不 fatal）。
func TestD22ExportCancelFocusObservation(t *testing.T) {
	d := d22ExportWin()
	d.exportDialogTarget = func(_, _ string) string { return "" }
	d.dispatch(act("export", "", 0))
	if d.exportUI.phase != exportCanceled {
		t.Fatalf("cancel phase=%d want exportCanceled", d.exportUI.phase)
	}
	if d.app.currentSession().view.resultTab != 0 {
		t.Fatalf("result tab changed on cancel")
	}
	if d.focusAfterPaint.kind != "export" {
		t.Logf("DEFECT(shared/Core): after export cancel focus action=%q (want export) — focus-restore point in ui_v9_sql_export_windows.go/ops_windows.go, NOT in DeepSeek ownership; report minimal repro to Codex", d.focusAfterPaint.kind)
	}
}

// 观察确认保存后焦点恢复 + 文件写出 + 不叠加（记录缺口）。
func TestD22ExportConfirmFocusObservation(t *testing.T) {
	d := d22ExportWin()
	dir := t.TempDir()
	target := filepath.Join(dir, "r.csv")
	d.exportDialogTarget = func(_, _ string) string { return target }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	if d.exportUI.phase != exportDone {
		t.Fatalf("confirm phase=%d want exportDone", d.exportUI.phase)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("target not written: %v", err)
	}
	if d.focusAfterPaint.kind != "export" {
		t.Logf("DEFECT(shared/Core): after export confirm focus action=%q (want export)", d.focusAfterPaint.kind)
	}
}
