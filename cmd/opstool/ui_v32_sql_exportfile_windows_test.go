package main

// ui_v32_sql_exportfile_windows_test.go · v32 D32-03 导出文件与状态 (D3476–D3480)
import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
)

func v32exp(t *testing.T) (*nativeWindow, *session, string) {
	t.Helper()
	d := makeAnchorWindow()
	d.mock = newMockService()
	d.hwnd = 1
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "R",
		columns: []column{{key: "txt", label: "文本"}, {key: "num", label: "数值"}},
		rows: []cellRow{
			{"txt": `含"引号"与,逗号`, "num": "12345678901234567890.5"},
			{"txt": "第一行\n第二行", "num": "-1"},
			{"txt": "", "num": "2"},
		}}
	s.result.nulls = []map[string]bool{{}, {}, {"txt": true}}
	return d, s, t.TempDir()
}

func v32export(t *testing.T, d *nativeWindow, tgt string) {
	t.Helper()
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
}

// D3476: 独立 CSV 读取器核对 UTF-8 BOM、CRLF 与转义。
func TestV32ExportBOMCRLFEscape(t *testing.T) {
	d, _, dir := v32exp(t)
	tgt := filepath.Join(dir, "a.csv")
	v32export(t, d, tgt)
	raw, err := os.ReadFile(tgt)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if len(raw) < 3 || raw[0] != 0xEF || raw[1] != 0xBB || raw[2] != 0xBF {
		t.Fatalf("missing UTF-8 BOM")
	}
	if !strings.Contains(string(raw), "\r\n") {
		t.Fatalf("missing CRLF")
	}
	f, err := os.Open(tgt)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatalf("csv parse: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("rows=%d want 4", len(rows))
	}
	if !strings.Contains(rows[1][0], `"引号"`) || !strings.Contains(rows[1][0], ",") {
		t.Fatalf("escape lost: %q", rows[1][0])
	}
	if rows[2][0] != "第一行\n第二行" {
		t.Fatalf("embedded newline not preserved: %q", rows[2][0])
	}
}

// D3477: 高精度值、公式保护与 NULL/空串契约。
func TestV32ExportPrecisionFormulaNull(t *testing.T) {
	d, s, dir := v32exp(t)
	s.result.rows[0]["txt"] = "=SUM(A1:A2)" // 公式前缀需保护
	s.result.rows[1]["txt"] = "+86 13800000000"
	s.result.rows[2]["txt"] = "@user"
	tgt := filepath.Join(dir, "p.csv")
	v32export(t, d, tgt)
	f, _ := os.Open(tgt)
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, _ := r.ReadAll()
	// 高精度：数值不被 float 化
	if rows[1][1] != "12345678901234567890.5" {
		t.Fatalf("precision altered: %q", rows[1][1])
	}
	// 公式保护：以 = + @ 开头的文本不得原样成为公式
	for _, cell := range []string{rows[1][0], rows[2][0], rows[3][0]} {
		if strings.HasPrefix(cell, "=") || strings.HasPrefix(cell, "+") || strings.HasPrefix(cell, "@") {
			t.Fatalf("formula not protected: %q", cell)
		}
	}
	// NULL 与空串仍可区分
	if rows[3][0] == "NULL" {
		t.Fatalf("empty string written as NULL")
	}
	// 被保护的单元格应保留原文（去掉保护前缀）
	if got := strings.TrimPrefix(rows[2][0], "'"); got != "+86 13800000000" {
		t.Fatalf("row2 protected value=%q", got)
	}
	if got := strings.TrimPrefix(rows[1][0], "'"); got != "=SUM(A1:A2)" {
		t.Fatalf("row1 formula value=%q", got)
	}
}

// D3478: 进度与导出 ID 归属，旧终态不得关闭新任务。
func TestV32ExportIDAttribution(t *testing.T) {
	d, _, dir := v32exp(t)
	tgt := filepath.Join(dir, "i.csv")
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	// 新任务开启
	d.exportUI = exportProgress{id: "new-task", phase: exportRunning}
	// 旧任务终态事件到达：不得关闭新任务
	d.onExportEvent(core.Event{ID: "old-task", State: "succeeded"})
	if d.exportUI.phase == exportIdle {
		t.Fatalf("stale terminal closed new export task")
	}
	if d.exportUI.id != "new-task" {
		t.Fatalf("export id overwritten: %q", d.exportUI.id)
	}
}

// D3479: 取消或失败不修改旧文件，读取同路径真实字节。
func TestV32ExportCancelKeepsOldBytes(t *testing.T) {
	d, _, dir := v32exp(t)
	tgt := filepath.Join(dir, "keep.csv")
	old := []byte("OLD,BYTES\r\n")
	if err := os.WriteFile(tgt, old, 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	d.exportDialogTarget = func(_, _ string) string { return "" } // 取消
	d.dispatch(act("export", "", 0))
	got, err := os.ReadFile(tgt)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(got) != string(old) {
		t.Fatalf("cancel modified old file: %q", string(got))
	}
}

// D3480: 导出不重复查询，原 runID 与执行次数保持。
func TestV32ExportNoRerun(t *testing.T) {
	d, s, dir := v32exp(t)
	s.text = "SELECT 1;"
	before := d.app.runningSession
	runIDBefore := s.result.runID
	tgt := filepath.Join(dir, "n.csv")
	v32export(t, d, tgt)
	if d.app.runningSession != before {
		t.Fatalf("export started a query")
	}
	if s.result.runID != runIDBefore {
		t.Fatalf("export changed result runID")
	}
}




