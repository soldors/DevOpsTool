package main

// ui_v33_sql_exportview_windows_test.go · v33 D33-03 文件与视图对照（D3726–D3730）
import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v33expWin(t *testing.T) (*nativeWindow, *session, string) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme), mock: newMockService(), hwnd: 1}
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "R",
		columns: []column{{key: "id", label: "ID"}, {key: "name", label: "名称"}, {key: "note", label: "备注"}},
		rows: []cellRow{
			{"id": "3", "name": "丙", "note": "=SUM(A1:A2)"},
			{"id": "1", "name": "甲", "note": "2026-11-26T08:00:00+08:00"},
			{"id": "2", "name": "乙", "note": "12345678901234567890.123456789"},
		}}
	s.result.nulls = []map[string]bool{{}, {}, {}}
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	return d, s, t.TempDir()
}

func v33export(t *testing.T, d *nativeWindow, tgt string) {
	t.Helper()
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
}

// D3726: 可见列与导出顺序一致（按可见排序列）。
func TestV33ExportVisibleColumns(t *testing.T) {
	d, s, dir := v33expWin(t)
	s.view.sortKey = "id"
	s.view.sortAsc = true
	d.updateResultOrder(s, s.view)
	tgt := filepath.Join(dir, "vis.csv")
	v33export(t, d, tgt)
	f, err := os.Open(tgt)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, _ := r.ReadAll()
	if len(rows) != 4 {
		t.Fatalf("rows=%d", len(rows))
	}
	if strings.TrimPrefix(rows[0][0], "\ufeff") != "ID" || rows[0][1] != "名称" || rows[0][2] != "备注" {
		t.Fatalf("header=%v", rows[0])
	}
	if rows[1][0] != "1" || rows[3][0] != "3" {
		t.Fatalf("order=%v", rows[1:])
	}
}

// D3727: 重复列名按列位置分别导出且值不串。
func TestV33ExportDuplicateColumns(t *testing.T) {
	d, s, dir := v33expWin(t)
	s.result.columns = []column{{key: "a", label: "值"}, {key: "b", label: "值"}}
	s.result.rows = []cellRow{{"a": "A1", "b": "B1"}}
	s.result.nulls = []map[string]bool{{}}
	tgt := filepath.Join(dir, "dup.csv")
	v33export(t, d, tgt)
	f, _ := os.Open(tgt)
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, _ := r.ReadAll()
	if len(rows) < 2 || len(rows[1]) != 2 {
		t.Fatalf("dup columns lost: %v", rows)
	}
	if rows[1][0] != "A1" || rows[1][1] != "B1" {
		t.Fatalf("dup values crossed: %v", rows[1])
	}
}

// D3728: 公式保护（= 前缀）在文件中不成为公式。
func TestV33ExportFormulaGuard(t *testing.T) {
	d, _, dir := v33expWin(t)
	tgt := filepath.Join(dir, "f.csv")
	v33export(t, d, tgt)
	b, _ := os.ReadFile(tgt)
	text := string(b)
	if !strings.Contains(text, "=SUM(A1:A2)") {
		t.Fatalf("value lost: %q", text)
	}
	f, _ := os.Open(tgt)
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, _ := r.ReadAll()
	for _, row := range rows[1:] {
		if strings.HasPrefix(row[2], "=") {
			t.Fatalf("formula not guarded: %q", row[2])
		}
	}
}

// D3729: 时区精度（时间戳字符串原样保留，不做本地化改写）。
func TestV33ExportTimezonePrecision(t *testing.T) {
	d, _, dir := v33expWin(t)
	tgt := filepath.Join(dir, "tz.csv")
	v33export(t, d, tgt)
	b, _ := os.ReadFile(tgt)
	if !strings.Contains(string(b), "2026-11-26T08:00:00+08:00") {
		t.Fatalf("timestamp altered: %q", string(b))
	}
}

// D3730: 空投影（零列/零行）导出仍生成合法表头且不崩溃。
func TestV33ExportEmptyProjection(t *testing.T) {
	d, s, dir := v33expWin(t)
	s.result.columns = []column{{key: "only", label: "仅列"}}
	s.result.rows = nil
	s.result.nulls = nil
	tgt := filepath.Join(dir, "empty.csv")
	v33export(t, d, tgt)
	b, err := os.ReadFile(tgt)
	if err != nil {
		t.Fatalf("no file: %v", err)
	}
	text := string(b)
	if !strings.Contains(text, "仅列") {
		t.Fatalf("header missing: %q", text)
	}
	if strings.Count(strings.TrimSpace(text), "\n") > 2 {
		t.Fatalf("unexpected rows: %q", text)
	}
	_ = wapi.RECT{}
}

