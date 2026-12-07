package main

// ui_v34_sql_summary_windows_test.go · v34 D34-03 结果概要与列详情（D3951–D3960）
import (
	"fmt"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
)

func v34resWin(t *testing.T) (*nativeWindow, *session, uintptr) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme)}
	t.Cleanup(d.painter.release)
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	return d, s, dc
}

func v34rows(n int) (*resultSnapshot, []map[string]bool) {
	res := &resultSnapshot{status: statusDone, runID: "R", eivedRows: n,
		columns: []column{{key: "id", label: "ID", typ: colNumber}, {key: "name", label: "名称"}}}
	rows := make([]cellRow, n)
	nulls := make([]map[string]bool, n)
	for i := 0; i < n; i++ {
		rows[i] = cellRow{"id": fmt.Sprintf("%d", i), "name": fmt.Sprintf("名%d", i)}
		nulls[i] = map[string]bool{}
	}
	res.rows = rows
	return res, nulls
}

// D3951: 空结果概要与展示范围。
func TestV34SummaryEmpty(t *testing.T) {
	_, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	res, nulls := v34rows(0)
	s.result, s.result.nulls = res, nulls
	if got := len(visibleRowOrder(s.result, s.view)); got != 0 {
		t.Fatalf("visible=%d", got)
	}
	if s.result.eivedRows != 0 {
		t.Fatalf("rows=%d", s.result.eivedRows)
	}
}

// D3952: 部分返回（少于预览上限）展示为全部已加载。
func TestV34SummaryPartialReturn(t *testing.T) {
	_, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	res, nulls := v34rows(7)
	s.result, s.result.nulls = res, nulls
	if got := len(visibleRowOrder(s.result, s.view)); got != 7 {
		t.Fatalf("visible=%d", got)
	}
	if s.result.eivedRows != 7 {
		t.Fatalf("eivedRows=%d", s.result.eivedRows)
	}
}

// D3953: 超过预览上限时以已加载行数为准（不虚报总量）。
func TestV34SummaryOverLimit(t *testing.T) {
	d, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	res, nulls := v34rows(10000)
	s.result, s.result.nulls = res, nulls
	if got := len(visibleRowOrder(s.result, s.view)); got != 10000 {
		t.Fatalf("visible=%d", got)
	}
	if s.result.eivedRows != 10000 {
		t.Fatalf("eivedRows=%d", s.result.eivedRows)
	}
	res.truncated = true
	d.layout = d.computeLayout(box(0, 0, 1650, 800))
	buffer := popupBackBuffer(0, d.layout.client.Right, d.layout.client.Bottom)
	if buffer == nil {
		t.Skip("no memory DIB")
	}
	defer releasePopupBuffer(0)
	d.paintResults(buffer.mem, d.layout)
	var hints []wapi.RECT
	for _, hit := range d.hits.regions {
		if hit.action.kind == "result-trunc-hint" {
			hints = append(hints, hit.rect)
		}
	}
	footerTop := d.layout.results.Bottom - d.px(31)
	if len(hints) != 1 || hints[0].Top < footerTop {
		t.Fatalf("truncation hint must appear once in the footer, got %+v", hints)
	}
}

// D3954: 过滤后展示范围按当前筛选结果计算。
func TestV34SummaryFiltered(t *testing.T) {
	_, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	res, nulls := v34rows(50)
	s.result, s.result.nulls = res, nulls
	all := len(visibleRowOrder(s.result, s.view))
	s.view.filter = "名1"
	d := &nativeWindow{}
	_ = d
	filtered := len(visibleRowOrder(s.result, s.view))
	if filtered >= all || filtered == 0 {
		t.Fatalf("filtered=%d all=%d", filtered, all)
	}
	for _, idx := range visibleRowOrder(s.result, s.view) {
		if !strings.Contains(cellText(s.result, idx, "name"), "名1") {
			t.Fatalf("row %d not matching filter", idx)
		}
	}
}

// D3955: 切结果标签不影响行集合与选中。
func TestV34SummaryTabSwitch(t *testing.T) {
	d, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	res, nulls := v34rows(20)
	s.result, s.result.nulls = res, nulls
	s.view.selected = 3
	d.paintFrame(dc, d.layout.client, false)
	d.dispatch(act("restab", "", 1))
	d.dispatch(act("restab", "", 0))
	if s.view.resultTab != 0 {
		t.Fatalf("tab=%d", s.view.resultTab)
	}
	if s.view.selected != 3 {
		t.Fatalf("selection changed: %d", s.view.selected)
	}
	if got := len(visibleRowOrder(s.result, s.view)); got != 20 {
		t.Fatalf("visible=%d", got)
	}
}

// D3956: 列类型由稳定列 key 定位。
func TestV34ColumnTypeByIdentity(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.catalog.columns = []core.ColumnInfo{
		{Name: "id", TypeName: "bigint", Position: 1},
		{Name: "amount", TypeName: "numeric(18,2)", Position: 2},
	}
	meta := v34ObjectMetaFor(d)
	if meta.Columns[0].Type != "bigint" || meta.Columns[1].Type != "numeric(18,2)" {
		t.Fatalf("types=%v", meta.Columns)
	}
}

// D3957: NULL 状态的显示与原值区分。
func TestV34ColumnNullState(t *testing.T) {
	_, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	res, nulls := v34rows(1)
	res.nulls = nulls
	res.columns = []column{{key: "a", label: "A"}}
	res.rows[0] = cellRow{"a": ""}
	res.nulls[0] = map[string]bool{"a": true}
	s.result = res
	if v, isNull := cellOriginal(res, 0, "a"); !isNull || v != "NULL" {
		t.Fatalf("null cell=%q %v", v, isNull)
	}
	res.nulls[0] = map[string]bool{}
	if v, isNull := cellOriginal(res, 0, "a"); isNull || v != "" {
		t.Fatalf("empty cell=%q %v", v, isNull)
	}
}

// D3958: 重复列名按列 key 分别取值。
func TestV34DuplicateColumnNames(t *testing.T) {
	_, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	res := &resultSnapshot{status: statusDone, runID: "R", eivedRows: 1,
		columns: []column{{key: "a", label: "值"}, {key: "b", label: "值"}},
		rows:    []cellRow{{"a": "A1", "b": "B1"}},
		nulls:   []map[string]bool{{}}}
	s.result = res
	if v, _ := cellOriginal(res, 0, "a"); v != "A1" {
		t.Fatalf("a=%q", v)
	}
	if v, _ := cellOriginal(res, 0, "b"); v != "B1" {
		t.Fatalf("b=%q", v)
	}
	row := rowOriginal(res, 0, res.columns)
	if row != "A1\tB1" {
		t.Fatalf("row=%q", row)
	}
}

// D3959: 长列名不截断仍可定位。
func TestV34LongColumnName(t *testing.T) {
	_, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	long := strings.Repeat("very_long_column_", 10)
	res := &resultSnapshot{status: statusDone, runID: "R", eivedRows: 1,
		columns: []column{{key: long, label: long}},
		rows:    []cellRow{{long: "v"}},
		nulls:   []map[string]bool{{}}}
	s.result = res
	if v, _ := cellOriginal(res, 0, long); v != "v" {
		t.Fatalf("long column value=%q", v)
	}
}

// D3960: 同名异列（不同表同名列）按各自快照独立。
func TestV34SameNameDifferentColumn(t *testing.T) {
	_, s, dc := v34resWin(t)
	defer freeDC(0, dc)
	res1 := &resultSnapshot{status: statusDone, runID: "R1", eivedRows: 1,
		columns: []column{{key: "id", label: "ID"}}, rows: []cellRow{{"id": "1"}}, nulls: []map[string]bool{{}}}
	res2 := &resultSnapshot{status: statusDone, runID: "R2", eivedRows: 1,
		columns: []column{{key: "id", label: "ID"}}, rows: []cellRow{{"id": "999"}}, nulls: []map[string]bool{{}}}
	s.result = res1
	if v, _ := cellOriginal(res1, 0, "id"); v != "1" {
		t.Fatalf("res1=%q", v)
	}
	if v, _ := cellOriginal(res2, 0, "id"); v != "999" {
		t.Fatalf("res2=%q", v)
	}
}
