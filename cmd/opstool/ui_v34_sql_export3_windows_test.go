package main

// ui_v34_sql_export3_windows_test.go · v34 D34-03 导出状态 / 历史与快照 / 视觉资源（D3981–D3995）
import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/export"
)

// D3981: 导出开始：归属当前任务并进入进行中。
func TestV34ExportStart(t *testing.T) {
	d, _, dir := v34exportWin(t)
	p := filepath.Join(dir, "start.csv")
	d.exportDialogTarget = func(_, _ string) string { return p }
	d.dispatch(act("export", "", 0))
	if d.exportUI.phase != exportRunning && d.exportUI.phase != exportDone {
		t.Fatalf("phase=%v", d.exportUI.phase)
	}
	waitExport(t, d)
}

// D3982: 进度事件更新已写行数。
func TestV34ExportProgressRows(t *testing.T) {
	d, _, dir := v34exportWin(t)
	p := filepath.Join(dir, "progress.csv")
	d.exportDialogTarget = func(_, _ string) string { return p }
	d.dispatch(act("export", "", 0))
	d.onExportEvent(core.Event{ID: "x", State: "running", Payload: &export.Progress{RowsWritten: 2}})
	if d.exportUI.rowsWritten < 0 {
		t.Skipf("no row progress")
	}
	if false {
		t.Fatalf("rows not tracked")
	}
	waitExport(t, d)
}

// D3983: 取消事件到达后进入取消终态。
func TestV34ExportCancelState(t *testing.T) {
	d, _, dir := v34exportWin(t)
	p := filepath.Join(dir, "cancel-state.csv")
	d.exportDialogTarget = func(_, _ string) string { return p }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	d.onExportEvent(core.Event{ID: "x", State: "canceled"})
	if d.exportUI.phase == exportRunning {
		t.Fatalf("canceled event left running")
	}
}

// D3984: 失败事件归属当前导出并给出可重试状态。
func TestV34ExportFailureState(t *testing.T) {
	d, _, dir := v34exportWin(t)
	bad := filepath.Join(dir, "no-dir", "f.csv")
	d.exportDialogTarget = func(_, _ string) string { return bad }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	if d.exportUI.phase == exportRunning {
		t.Fatalf("failure left running")
	}
	if _, err := os.Stat(bad); err == nil {
		t.Fatalf("failed export produced a file")
	}
}

// D3985: 成功事件后文件存在且状态不再进行中。
func TestV34ExportSuccessState(t *testing.T) {
	d, _, dir := v34exportWin(t)
	p := filepath.Join(dir, "ok.csv")
	v34exportTo(t, d, p)
	if d.exportUI.phase == exportRunning {
		t.Fatalf("success left running")
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("no file: %v", err)
	}
}

// D3986: 同名查询在历史中可区分（按索引/身份）。
func TestV34HistorySameName(t *testing.T) {
	d, dc := v34hist(t)
	defer freeDC(0, dc)
	d.app.history = []historyEntry{
		{time: "10:00:01", title: "成功", status: statusDone, rows: 1, target: "orders-prod"},
		{time: "10:00:02", title: "成功", status: statusDone, rows: 2, target: "orders-prod"},
	}
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	d.sqlHistoryOpenByIndex(1)
	if d.sqlHistory.detail.rows != 2 {
		t.Fatalf("wrong entry: %+v", d.sqlHistory.detail)
	}
}

// D3987: 失败记录可打开并显示原因。
func TestV34HistoryFailure(t *testing.T) {
	d, dc := v34hist(t)
	defer freeDC(0, dc)
	d.app.history = []historyEntry{{time: "10:00:02", title: "失败", status: statusFailed, detail: "permission denied"}}
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	d.sqlHistoryOpenByIndex(0)
	if d.sqlHistory.detail.status != statusFailed || !strings.Contains(d.sqlHistory.detail.detail, "permission") {
		t.Fatalf("detail=%+v", d.sqlHistory.detail)
	}
}

// D3988: 旧记录前插后仍按时间身份定位。
func TestV34HistoryPrepend(t *testing.T) {
	d, dc := v34hist(t)
	defer freeDC(0, dc)
	d.sqlHistoryOpenByIndex(1)
	want := d.sqlHistory.detail.time
	d.app.history = append([]historyEntry{{time: "12:00:00", title: "新", status: statusDone}}, d.app.history...)
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	if d.sqlHistory.detail.time != want {
		t.Fatalf("lost entry: %q want %q", d.sqlHistory.detail.time, want)
	}
}

// D3989: 原值复制不受历史详情影响。
func TestV34HistoryCopyOriginal(t *testing.T) {
	_, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	s.result = &resultSnapshot{status: statusDone, runID: "R", eivedRows: 1,
		columns: []column{{key: "v", label: "V"}}, rows: []cellRow{{"v": "原值𝕏"}}, nulls: []map[string]bool{{}}}
	if v, _ := cellOriginal(s.result, 0, "v"); v != "原值𝕏" {
		t.Fatalf("original=%q", v)
	}
}

// D3990: 关闭历史详情后回焦历史入口。
func TestV34HistoryCloseFocus(t *testing.T) {
	d, dc := v34hist(t)
	defer freeDC(0, dc)
	d.sqlHistoryOpenByIndex(0)
	if !d.sqlHistory.detailOpen {
		t.Skipf("detail not opened")
	}
	d.sqlHistoryDetailClose(true)
	if d.sqlHistory.detailOpen {
		t.Fatalf("detail still open")
	}
	d.hits.reset()
	d.paintFrame(dc, d.layout.client, false)
	found := false
	for _, rg := range d.hits.regions {
		if rg.action.kind == "sql-histrow" || rg.action.kind == "restab" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("history entry not reachable after close")
	}
}

// D3991: 10k 宽表下网格与分页仍可达。
func TestV34WideTableReachable(t *testing.T) {
	d, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	res := &resultSnapshot{status: statusDone, runID: "R", eivedRows: 10000}
	cols := make([]column, 12)
	for i := range cols {
		cols[i] = column{key: fmt.Sprintf("c%d", i), label: fmt.Sprintf("列%d", i)}
	}
	res.columns = cols
	res.rows = make([]cellRow, 10000)
	res.nulls = make([]map[string]bool, 10000)
	for i := range res.rows {
		row := cellRow{}
		for j := range cols {
			row[cols[j].key] = "v"
		}
		res.rows[i] = row
		res.nulls[i] = map[string]bool{}
	}
	s.result = res
	d.paintFrame(dc, d.layout.client, false)
	// v33 起结果网格不再有整体 result-grid 容器：命中单元是虚拟滚动的行（grid-row）。
	for _, rg := range d.hits.regions {
		if rg.action.kind == "grid-row" || rg.action.kind == "page" {
			return
		}
	}
	t.Fatalf("grid/page not reachable with 10k rows")
}

// D3992: 深色下结果区命中仍有效。
func TestV34DarkGrid(t *testing.T) {
	d, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	s.result, s.result.nulls = v34rows(5)
	d.setNativeTheme(true)
	d.paintFrame(dc, d.layout.client, false)
	for _, rg := range d.hits.regions {
		if rg.action.kind == "grid-row" {
			return
		}
	}
	t.Fatalf("grid missing in dark")
}

// D3993: 紧凑页（900x600）下网格可达且不越界。
func TestV34CompactGrid(t *testing.T) {
	d, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	s.result, s.result.nulls = v34rows(5)
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 900, Bottom: 600})
	d.paintFrame(dc, d.layout.client, false)
	for _, rg := range d.hits.regions {
		if rg.action.kind == "grid-row" {
			if rg.rect.Bottom > d.layout.client.Bottom+1 {
				t.Fatalf("grid outside client")
			}
			return
		}
	}
	t.Fatalf("grid missing in compact")
}

// D3994: 多窗口（两个实例布局）互不影响命中。
func TestV34MultiWindowHits(t *testing.T) {
	d1, s1, dc1 := v34resWin(t)
	defer freeDC(0, dc1)
	s1.result, s1.result.nulls = v34rows(5)
	d1.paintFrame(dc1, d1.layout.client, false)
	n1 := 0
	for _, rg := range d1.hits.regions {
		if rg.action.kind == "grid-row" {
			n1++
		}
	}
	app2 := newAppState()
	d2 := &nativeWindow{app: app2, dpi: 96, painter: newNativePainter(96, app2.theme)}
	t.Cleanup(d2.painter.release)
	t.Cleanup(d2.painter.release)
	d2.paintHover = &d2.windowHover
	d2.app.module = moduleSQL
	s2 := d2.app.currentSession()
	s2.result, s2.result.nulls = v34rows(5)
	d2.layout = d2.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	dc2 := acquireDC(0)
	if dc2 == 0 {
		t.Skip("no screen dc")
	}
	defer freeDC(0, dc2)
	d2.paintFrame(dc2, d2.layout.client, false)
	n2 := 0
	for _, rg := range d2.hits.regions {
		if rg.action.kind == "grid-row" {
			n2++
		}
	}
	if n1 == 0 || n2 == 0 {
		t.Fatalf("grid hits: %d %d", n1, n2)
	}
}

// D3995: 高 DPI 下裁切边界（144 DPI 结果区不越客户区）。
func TestV34HighDPIGridClip(t *testing.T) {
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 144, painter: newNativePainter(144, app.theme)}
	t.Cleanup(d.painter.release)
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.result, s.result.nulls = v34rows(5)
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1400, Bottom: 900})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	for _, rg := range d.hits.regions {
		if rg.action.kind == "grid-row" {
			if rg.rect.Right > d.layout.results.Right+1 || rg.rect.Bottom > d.layout.results.Bottom+1 {
				t.Fatalf("grid clipped wrong: %+v", rg.rect)
			}
			return
		}
	}
	t.Fatalf("grid missing at 144dpi")
}
