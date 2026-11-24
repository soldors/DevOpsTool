package main

// ui_v26_sql_export_swapsafe_windows_test.go · day-v26 D5: 导出对话框期间结果替换与关窗。
//
// 经注入选择器 exportDialogTarget 在“对话框期间”替换同页结果 / 切标签 / 关窗，验证快照契约：
//  - 结果替换(index/runID 变)后仍写“进入对话框时的原快照”内容，不写新结果；
//  - 结果替换后不把焦点回已失效导出按钮(s.result 指针不等)；
//  - 关窗(d.closed)期间不落盘；
//  - 正常确认仍写原快照 + 回焦；临时文件 0。核心导出/CSV 归 Core（本线不改）。

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func d26ExWin() *nativeWindow {
	d := &nativeWindow{app: newAppState(), mock: newMockService(), hwnd: 1}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "OLD",
		columns: []column{{key: "a", label: "名"}}, rows: []cellRow{{"a": "OLDDATA"}}}
	return d
}
func d26Sha(t *testing.T, p string) string { b, e := os.ReadFile(p); if e != nil { t.Fatalf("%v", e) }; s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// 对话框期间结果替换 → 仍写原快照(OLDDATA)，不含新数据(NEWDATA)。
func TestD26ExportSwapsWritesOriginalSnapshot(t *testing.T) {
	d := d26ExWin()
	dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv")
	d.exportDialogTarget = func(_, _ string) string {
		// 对话框期间同页结果换代
		s := d.app.currentSession()
		s.result = &resultSnapshot{status: statusDone, runID: "NEW",
			columns: s.result.columns, rows: []cellRow{{"a": "NEWDATA"}}}
		return tgt
	}
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	b, _ := os.ReadFile(tgt)
	if !strings.Contains(string(b), "OLDDATA") {
		t.Fatalf("export did not write original snapshot: %q", string(b))
	}
	if strings.Contains(string(b), "NEWDATA") {
		t.Fatalf("export wrote NEW data despite snapshot contract: %q", string(b))
	}
	if d.exportUI.phase != exportDone { t.Fatalf("phase=%d", d.exportUI.phase) }
}

// 对话框期间切标签(结果 tab 变) → 不把焦点回失效导出按钮。
func TestD26ExportSwapsNoFocusRestore(t *testing.T) {
	d := d26ExWin()
	dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv")
	d.exportDialogTarget = func(_, _ string) string {
		d.app.currentSession().view.resultTab = 1 // 离开结果页
		return tgt
	}
	d.focusAfterPaint = action{}
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	if d.focusAfterPaint.kind == "export" {
		t.Fatalf("focus wrongly restored to export after result page changed")
	}
}

// 对话框期间关窗 → 不落盘(无文件)。
func TestD26ExportClosedDuringDialog(t *testing.T) {
	d := d26ExWin()
	dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv")
	d.exportDialogTarget = func(_, _ string) string { d.closed = true; return tgt }
	d.dispatch(act("export", "", 0))
	if _, err := os.Stat(tgt); !os.IsNotExist(err) {
		t.Fatalf("file written though closed during dialog")
	}
}
