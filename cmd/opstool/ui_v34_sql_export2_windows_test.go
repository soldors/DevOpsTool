package main

// ui_v34_sql_export2_windows_test.go · v34 D34-03 源行交互 / 导出确认范围 / 导出前提示（D3961–D3975）
import (
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/export"
)

func v34exportWin(t *testing.T) (*nativeWindow, *session, string) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme), mock: newMockService(), hwnd: 1}
	t.Cleanup(d.painter.release)
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "R", eivedRows: 3,
		columns: []column{{key: "id", label: "ID"}, {key: "name", label: "名称"}},
		rows:    []cellRow{{"id": "1", "name": "甲"}, {"id": "2", "name": "乙"}, {"id": "3", "name": "丙"}}}
	s.result.nulls = []map[string]bool{{}, {}, {}}
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	return d, s, t.TempDir()
}

func v34exportTo(t *testing.T, d *nativeWindow, path string) {
	t.Helper()
	d.exportDialogTarget = func(_, _ string) string { return path }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
}

func v34readCSV(t *testing.T, path string) [][]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return rows
}

// D3961: 超大整数按原值复制。
func TestV34CopyBigInteger(t *testing.T) {
	_, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	big := "123456789012345678901234567890"
	s.result = &resultSnapshot{status: statusDone, runID: "R", eivedRows: 1,
		columns: []column{{key: "n", label: "N"}}, rows: []cellRow{{"n": big}}, nulls: []map[string]bool{{}}}
	if v, _ := cellOriginal(s.result, 0, "n"); v != big {
		t.Fatalf("big int=%q", v)
	}
}

// D3962: Decimal 原值复制（含负小数与高精度）。
func TestV34CopyDecimalValue(t *testing.T) {
	_, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	vals := []string{"12345678901234567890.123456789", "-0.000001"}
	s.result = &resultSnapshot{status: statusDone, runID: "R", eivedRows: 2,
		columns: []column{{key: "d", label: "D"}},
		rows:    []cellRow{{"d": vals[0]}, {"d": vals[1]}},
		nulls:   []map[string]bool{{}, {}}}
	for i, want := range vals {
		if v, _ := cellOriginal(s.result, i, "d"); v != want {
			t.Fatalf("row %d decimal=%q want %q", i, v, want)
		}
	}
}

// D3963: 中文混合（CJK+代理对）原值复制。
func TestV34CopyMixedCJK(t *testing.T) {
	_, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	val := "订单甲𝕏😀-备注"
	s.result = &resultSnapshot{status: statusDone, runID: "R", eivedRows: 1,
		columns: []column{{key: "t", label: "T"}}, rows: []cellRow{{"t": val}}, nulls: []map[string]bool{{}}}
	if v, _ := cellOriginal(s.result, 0, "t"); v != val {
		t.Fatalf("cjk=%q", v)
	}
}

// D3964: 空串与 NULL 在整行复制中可区分。
func TestV34CopyEmptyAndNull(t *testing.T) {
	_, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	s.result = &resultSnapshot{status: statusDone, runID: "R", eivedRows: 1,
		columns: []column{{key: "a", label: "A"}, {key: "b", label: "B"}},
		rows:    []cellRow{{"a": "", "b": "x"}},
		nulls:   []map[string]bool{{"a": true}}}
	row := rowOriginal(s.result, 0, s.result.columns)
	if !strings.HasPrefix(row, "NULL\t") {
		t.Fatalf("row=%q", row)
	}
	s.result.nulls[0] = map[string]bool{}
	if row2 := rowOriginal(s.result, 0, s.result.columns); !strings.HasPrefix(row2, "\t") {
		t.Fatalf("empty-string row=%q", row2)
	}
}

// D3965: 过滤后旧行（已不在当前集合）复制被拒。
func TestV34CopyFilteredOutRow(t *testing.T) {
	d, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	res, nulls := v34rows(10)
	s.result, s.result.nulls = res, nulls
	s.view.filter = "名1"
	old := selectedResultRow(s)
	old = resultRowHit{snapshot: res, sessionID: s.id, sourceIndex: 0} // 源行0已被过滤掉
	before := d.app.toast
	d.hits.reset()
	d.dispatch(action{kind: "result-copy-row", resultRow: old})
	if d.app.toast != before && strings.Contains(d.app.toast, "复制") {
		t.Fatalf("stale copy reported success: %q", d.app.toast)
	}
}

// D3966: 全部预览：导出全部已加载行。
func TestV34ExportAllPreview(t *testing.T) {
	d, _, dir := v34exportWin(t)
	p := filepath.Join(dir, "all.csv")
	v34exportTo(t, d, p)
	rows := v34readCSV(t, p)
	if len(rows) != 4 {
		t.Fatalf("rows=%d want header+3", len(rows))
	}
}

// D3967: 筛选结果：只导出当前筛选后的行。
func TestV34ExportFiltered(t *testing.T) {
	d, s, dir := v34exportWin(t)
	s.view.filter = "1"
	p := filepath.Join(dir, "filtered.csv")
	visible := len(visibleRowOrder(s.result, s.view))
	v34exportTo(t, d, p)
	rows := v34readCSV(t, p)
	if len(rows)-1 != visible {
		t.Fatalf("filtered export rows=%d visible=%d", len(rows)-1, visible)
	}
}

// D3968: 列投影：文件表头严格来自结果列，不夹带内部 key。
func TestV34ExportHiddenColumn(t *testing.T) {
	d, s, dir := v34exportWin(t)
	p := filepath.Join(dir, "projection.csv")
	v34exportTo(t, d, p)
	rows := v34readCSV(t, p)
	if len(rows) == 0 || len(rows[0]) != len(s.result.columns) {
		t.Fatalf("projection header=%v want %d cols", rows, len(s.result.columns))
	}
	for i, col := range s.result.columns {
		if strings.TrimPrefix(rows[0][i], "\ufeff") != col.label {
			t.Fatalf("col %d header=%q want %q", i, rows[0][i], col.label)
		}
	}
}

// D3969: 零行导出仍生成表头。
func TestV34ExportZeroRows(t *testing.T) {
	d, s, dir := v34exportWin(t)
	s.result.rows = nil
	s.result.nulls = nil
	s.result.eivedRows = 0
	p := filepath.Join(dir, "zero.csv")
	v34exportTo(t, d, p)
	rows := v34readCSV(t, p)
	if len(rows) != 1 || len(rows[0]) != 2 {
		t.Fatalf("zero-row export=%v", rows)
	}
}

// D3970: 导出期间切换标签不改本次导出参数（使用开始时的快照）。
func TestV34ExportTabSwitchKeepsSnapshot(t *testing.T) {
	d, s, dir := v34exportWin(t)
	first := s.result
	p := filepath.Join(dir, "snap.csv")
	d.exportDialogTarget = func(_, _ string) string { return p }
	d.dispatch(act("export", "", 0))
	// 切换结果标签
	d.dispatch(act("restab", "", 1))
	waitExport(t, d)
	rows := v34readCSV(t, p)
	if len(rows) != 4 {
		t.Fatalf("snapshot export rows=%d (result=%p)", len(rows), first)
	}
}

// D3971: 合法路径成功写出。
func TestV34ExportLegalPath(t *testing.T) {
	d, _, dir := v34exportWin(t)
	p := filepath.Join(dir, "ok.csv")
	v34exportTo(t, d, p)
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("no file: %v", err)
	}
}

// D3972: 已有目标：覆盖后内容为本次导出。
func TestV34ExportExistingTarget(t *testing.T) {
	d, _, dir := v34exportWin(t)
	p := filepath.Join(dir, "exists.csv")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}
	v34exportTo(t, d, p)
	b, _ := os.ReadFile(p)
	if strings.HasPrefix(string(b), "old") {
		t.Fatalf("target not overwritten: %q", string(b))
	}
}

// D3973: 目录占用/不可写时失败终态且无半成品。
func TestV34ExportDirBusy(t *testing.T) {
	d, _, dir := v34exportWin(t)
	bad := filepath.Join(dir, "missing-dir", "x.csv")
	v34exportTo(t, d, bad)
	if _, err := os.Stat(bad); err == nil {
		t.Fatalf("wrote into missing directory")
	}
	if d.exportUI.phase == exportRunning {
		t.Fatalf("failure left running phase")
	}
}

// D3974: 非活动结果不导出（切到历史标签时按钮不可用）。
func TestV34ExportInactiveResult(t *testing.T) {
	d, s, dir := v34exportWin(t)
	d.paintFrame(0, d.layout.client, false)
	d.dispatch(act("restab", "", 2))
	p := filepath.Join(dir, "inactive.csv")
	d.exportDialogTarget = func(_, _ string) string { return p }
	d.dispatch(act("export", "", 0))
	if _, err := os.Stat(p); err == nil {
		t.Fatalf("exported while history tab active")
	}
	_ = s
}

// D3975: 导出取消：不产生文件且状态不残留在进行中。
func TestV34ExportCancelThenRetry(t *testing.T) {
	d, _, dir := v34exportWin(t)
	d.exportDialogTarget = func(_, _ string) string { return "" }
	d.dispatch(act("export", "", 0))
	if d.exportUI.phase == exportRunning {
		t.Fatalf("cancel left running phase")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("cancel created %d files", len(entries))
	}
	_ = export.Progress{}
	_ = core.Event{}
}
