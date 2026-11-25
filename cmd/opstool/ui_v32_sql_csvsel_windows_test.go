package main

// ui_v32_sql_csvsel_windows_test.go · v32 D32-03 CSV 选择与焦点 (D3466–D3470)
import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v32csvWin(t *testing.T) (*nativeWindow, *session, string) {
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
		columns: []column{{key: "id", label: "ID", typ: colNumber}, {key: "name", label: "名称"}},
		rows:    []cellRow{{"id": "3", "name": "丙"}, {"id": "1", "name": "甲"}, {"id": "2", "name": "乙"}}}
	s.result.nulls = []map[string]bool{{}, {}, {}}
	return d, s, t.TempDir()
}

// D3466: 选择器取消后回焦且文件零副作用。
func TestV32CSVSelectorCancel(t *testing.T) {
	d, _, dir := v32csvWin(t)
	tgt := filepath.Join(dir, "out.csv")
	d.exportDialogTarget = func(_, _ string) string { return "" }
	d.dispatch(act("export", "", 0))
	if _, err := os.Stat(tgt); !os.IsNotExist(err) {
		t.Fatalf("cancel created file")
	}
	if d.focusAfterPaint.kind != "export" {
		t.Fatalf("cancel did not refocus export: %q", d.focusAfterPaint.kind)
	}
}

// D3467: 选择路径过程中替换结果，导出仍用冻结快照。
func TestV32CSVPathSwapUsesFrozen(t *testing.T) {
	d, s, dir := v32csvWin(t)
	tgt := filepath.Join(dir, "out.csv")
	d.exportDialogTarget = func(_, _ string) string {
		// 对话框期间结果被替换
		s.result = &resultSnapshot{status: statusDone, runID: "R2",
			columns: []column{{key: "id", label: "ID"}}, rows: []cellRow{{"id": "999"}}}
		s.result.nulls = []map[string]bool{{}}
		return tgt
	}
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	b, err := os.ReadFile(tgt)
	if err != nil {
		t.Fatalf("no file: %v", err)
	}
	text := string(b)
	if !strings.Contains(text, "甲") {
		t.Fatalf("frozen snapshot not used: %q", text)
	}
	if strings.Contains(text, "999") {
		t.Fatalf("new result leaked into export: %q", text)
	}
}

// D3468: 选择路径过程中切模块，回焦不落到旧模块。
func TestV32CSVPathModuleSwitch(t *testing.T) {
	d, _, _ := v32csvWin(t)
	d.exportDialogTarget = func(_, _ string) string {
		d.app.module = moduleAssets
		return ""
	}
	d.focusAfterPaint = action{}
	d.dispatch(act("export", "", 0))
	if d.focusAfterPaint.kind == "export" {
		t.Fatalf("refocus targeted export after module switch")
	}
}

// D3469: 选择路径过程中关窗，不留孤儿任务或临时文件。
func TestV32CSVPathCloseNoOrphan(t *testing.T) {
	d, _, dir := v32csvWin(t)
	d.exportDialogTarget = func(_, _ string) string {
		d.closed = true
		return ""
	}
	d.dispatch(act("export", "", 0))
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("orphan files: %v", entries)
	}
}

// D3470: 排序筛选后导出，独立读回可见列顺序与首尾行。
func TestV32CSVSortFilterReadback(t *testing.T) {
	d, s, dir := v32csvWin(t)
	s.view.sortKey = "id"
	s.view.sortAsc = true
	s.view.filter = ""
	d.updateResultOrder(s, s.view)
	tgt := filepath.Join(dir, "sorted.csv")
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	f, err := os.Open(tgt)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatalf("csv: %v", err)
	}
	if len(rows) < 4 {
		t.Fatalf("rows=%d", len(rows))
	}
	// 表头顺序 = 列顺序
	if strings.TrimPrefix(rows[0][0], "\ufeff") != "ID" || rows[0][1] != "名称" {
		t.Fatalf("header order wrong: %v", rows[0])
	}
	// 升序首行 id=1，末行 id=3
	if rows[1][0] != "1" || rows[3][0] != "3" {
		t.Fatalf("sorted order wrong: %v", rows[1:])
	}
}

