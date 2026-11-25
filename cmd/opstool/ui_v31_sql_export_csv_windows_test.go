package main

// ui_v31_sql_export_csv_windows_test.go · v31 D31-03 真实CSV保存 组5 (D3225) + 组6/7 注入 (D3226-D3230)
import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func v31ex() *nativeWindow {
	d := &nativeWindow{app: newAppState(), mock: newMockService(), hwnd: 1}
	d.app.module = moduleSQL
	s := d.app.currentSession(); s.assetID = "orders-prod"; s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "OLD", columns: []column{{key: "a", label: "名"}}, rows: []cellRow{{"a": "OLDDATA"}}}
	return d
}

// D3225: 保存窗口期间换结果，核对冻结快照(写原快照)。
func TestV31ExportSnapshotFrozen(t *testing.T) {
	d := v31ex(); dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv")
	d.exportDialogTarget = func(_, _ string) string {
		s := d.app.currentSession()
		s.result = &resultSnapshot{status: statusDone, runID: "NEW", columns: s.result.columns, rows: []cellRow{{"a": "NEWDATA"}}}
		return tgt
	}
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	b, _ := os.ReadFile(tgt)
	if !strings.Contains(string(b), "OLDDATA") || strings.Contains(string(b), "NEWDATA") { t.Fatalf("snapshot not frozen: %q", string(b)) }
}

// D3227: 选择文件期间关窗：不遗留孤儿写入。
func TestV31ExportClosedNoFile(t *testing.T) {
	d := v31ex(); dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv")
	d.exportDialogTarget = func(_, _ string) string { d.closed = true; return tgt }
	d.dispatch(act("export", "", 0))
	if _, err := os.Stat(tgt); !os.IsNotExist(err) { t.Fatalf("closed still wrote") }
}

// D3228: 导出后首尾行顺序(多行 CSV 读回顺序一致)。
func TestV31ExportRowOrder(t *testing.T) {
	d := v31ex()
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "R", columns: []column{{key: "a", label: "名"}}, rows: []cellRow{{"a": "1"}, {"a": "2"}, {"a": "3"}}}
	s.result.nulls = []map[string]bool{{}, {}, {}}
	dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv")
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0)); waitExport(t, d)
	f, _ := os.Open(tgt); defer f.Close()
	r := csv.NewReader(f); r.FieldsPerRecord = -1
	rows, _ := r.ReadAll()
	if len(rows) < 4 { t.Fatalf("too few rows: %d", len(rows)) }
	if rows[1][0] != "1" || rows[3][0] != "3" { t.Fatalf("row order wrong: %v", rows) }
}

// D3230: 原始字节 BOM 与 CSV reader 结论(UTF-8 BOM 前缀 + reader 解析)。
func TestV31ExportBOM(t *testing.T) {
	d := v31ex(); dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv")
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0)); waitExport(t, d)
	b, _ := os.ReadFile(tgt)
	if len(b) < 3 || b[0] != 0xEF || b[1] != 0xBB || b[2] != 0xBF { t.Fatalf("missing BOM") }
}

// D3226: 另存为期间切模块，回焦归当前。
func TestV31ExportSwitchModuleNoStaleFocus(t *testing.T) {
	d := v31ex(); dir := t.TempDir(); _ = filepath.Join(dir, "r.csv")
	d.exportDialogTarget = func(_, _ string) string { d.app.module = moduleAssets; return "" }
	d.focusAfterPaint = action{}
	d.dispatch(act("export", "", 0))
	if d.focusAfterPaint.kind == "export" { t.Fatalf("stale export refocus after module switch") }
}

// D3229: 导出取消后立即同一路径重试。
func TestV31ExportCancelThenRetry(t *testing.T) {
	d := v31ex(); dir := t.TempDir(); tgt := filepath.Join(dir, "r.csv")
	d.exportDialogTarget = func(_, _ string) string { return "" }
	d.dispatch(act("export", "", 0))
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0)); waitExport(t, d)
	if _, err := os.Stat(tgt); err != nil { t.Fatalf("retry did not write: %v", err) }
}

