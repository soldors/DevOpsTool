package main

// ui_v32_sql_perf_windows_test.go · v32 D32-03 可见性与性能 (D3491–D3492)
import (
	"strconv"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// D3491: 宽表滚动、筛选与详情开关的重绘与资源峰值。
func TestV32WideScrollFilterDetailPeak(t *testing.T) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	res := &resultSnapshot{status: statusDone, runID: "R",
		columns: []column{{key: "id", label: "ID", typ: colNumber}, {key: "name", label: "名称"}}}
	res.rows = make([]cellRow, 10000)
	res.nulls = make([]map[string]bool, 10000)
	for i := 0; i < 10000; i++ {
		res.rows[i] = cellRow{"id": strconv.Itoa(i), "name": "名称" + strconv.Itoa(i)}
		res.nulls[i] = map[string]bool{}
	}
	s.result = res
	base := gdiObjectCount()
	if base < 0 {
		t.Skip("gdi unavailable")
	}
	peak := base
	for round := 0; round < 3; round++ {
		// 滚动（翻页）
		for p := 1; p <= 8; p++ {
			s.view.page = p
			_ = visibleRowOrder(s.result, s.view)
		}
		// 筛选
		s.view.filter = "名称99"
		_ = visibleRowOrder(s.result, s.view)
		s.view.filter = ""
		// 详情开关
		s.view.selected = 3
		d.app.inspector = true
		d.relayout()
		d.closeInspector()
		if n := gdiObjectCount(); n > peak {
			peak = n
		}
	}
	if peak-base > 40 {
		t.Fatalf("gdi peak grew: base=%d peak=%d", base, peak)
	}
}

// D3492: 相同数据反复切主题、切标签、缩放并检查输入焦点。
func TestV32RepeatThemeTabZoomFocus(t *testing.T) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "R",
		columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "1"}, {"a": "2"}}}
	s.result.nulls = []map[string]bool{{}, {}}
	s.text = "SELECT 1;"
	// 输入焦点在搜索域
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 24), act("sql-obj-search", "", 0), "搜索")
	d.focusIndex = 0
	for i := 0; i < 4; i++ {
		d.setNativeTheme(i%2 == 1)
		d.cycleTab(1)
		d.cycleTab(-1)
		d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280 - int32(i*20), Bottom: 800})
		d.clampFocusIndex()
		if got := d.inputTarget().field.kind; got != "sql-obj-search" {
			t.Fatalf("round %d focus lost: %q", i, got)
		}
	}
	if s.text != "SELECT 1;" {
		t.Fatalf("draft changed across theme/tab/zoom: %q", s.text)
	}
	_ = wapi.RECT{}
}
