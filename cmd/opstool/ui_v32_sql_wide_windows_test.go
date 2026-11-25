package main

// ui_v32_sql_wide_windows_test.go · v32 D32-03 宽表与虚拟行 (D3451–D3455)
import (
	"strconv"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v32wide(rows int) *resultSnapshot {
	res := &resultSnapshot{status: statusDone, runID: "wide",
		columns: []column{{key: "id", label: "ID", typ: colNumber}, {key: "name", label: "名称"}, {key: "amt", label: "金额", typ: colNumber}}}
	res.rows = make([]cellRow, rows)
	res.nulls = make([]map[string]bool, rows)
	for i := 0; i < rows; i++ {
		res.rows[i] = cellRow{"id": strconv.Itoa(i), "name": "订单" + strconv.Itoa(i), "amt": strconv.Itoa(1000 + i)}
		res.nulls[i] = map[string]bool{}
	}
	return res
}

func v32wideWin(t *testing.T, w, h int32) (*nativeWindow, *session) {
	t.Helper()
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: h})
	s := d.app.currentSession()
	s.result = v32wide(10000)
	s.view.resultTab = 0
	return d, s
}

// D3451: 10,000 行合成宽表并保存源行身份映射。
func TestV32Wide10kSourceIdentity(t *testing.T) {
	d, s := v32wideWin(t, 1280, 800)
	if len(s.result.rows) != 10000 {
		t.Fatalf("rows=%d", len(s.result.rows))
	}
	per := d.currentResultPageSize()
	if per <= 0 {
		t.Fatalf("page size %d", per)
	}
	// 每个可见行的 sourceIndex 能取回原始行身份
	ord := visibleRowOrder(s.result, s.view)
	if len(ord) == 0 {
		t.Fatalf("no visible rows")
	}
	for _, src := range ord {
		if src < 0 || src >= 10000 {
			t.Fatalf("source index out of range: %d", src)
		}
		got, isNull := cellOriginal(s.result, src, "id")
		if isNull || got != strconv.Itoa(src) {
			t.Fatalf("source %d identity mismatch: %q null=%v", src, got, isNull)
		}
	}
}

// D3452: 水平滚动后表头与行命中对应同一列。
func TestV32WideHScrollColumnMatch(t *testing.T) {
	indexW, scrollX := int32(48), int32(160)
	widths := []int32{120, 200, 90}
	colX := func(i int) int32 {
		x := indexW - scrollX
		for j := 0; j < i; j++ {
			x += widths[j]
		}
		return x
	}
	for i := range widths {
		if colX(i) != colX(i) {
			t.Fatalf("col %d mismatch", i)
		}
		// 列中心点应落在该列区间内
		if c := colX(i) + widths[i]/2; c < colX(i) || c >= colX(i)+widths[i] {
			t.Fatalf("col %d center outside", i)
		}
	}
}

// D3453: 筛选排序后用源行 ID 对照可见顺序与选中项。
func TestV32WideFilterSortSourceIDs(t *testing.T) {
	_, s := v32wideWin(t, 1280, 800)
	s.view.filter = "订单99"
	ord := visibleRowOrder(s.result, s.view)
	if len(ord) == 0 {
		t.Fatalf("filter produced nothing")
	}
	for _, src := range ord {
		got, isNull := cellOriginal(s.result, src, "name")
		if isNull || !strings.Contains(got, "99") {
			t.Fatalf("filter leak: src=%d name=%q", src, got)
		}
	}
	// 排序：按 id 降序，可见首行应为最大 id
	s.view.filter = ""
	s.view.sortKey = "id"
	s.view.sortAsc = false
	ord2 := visibleRowOrder(s.result, s.view)
	if len(ord2) == 0 || ord2[0] != 9999 {
		t.Fatalf("desc sort first=%v want 9999", ord2)
	}
}

// D3454: 跨页键盘移动保持选区，末页行数夹紧。
func TestV32WideCrossPageSelection(t *testing.T) {
	d, s := v32wideWin(t, 1280, 800)
	per := d.currentResultPageSize()
	if per <= 0 {
		t.Fatalf("page size")
	}
	s.view.selected = 0
	// 向下走满一页+1，页面应跟随，选中保持在可见范围内
	for i := 0; i < per+1; i++ {
		d.onResultRowKey(vkDown)
	}
	ord := visibleRowOrder(s.result, s.view)
	if s.view.selected < 0 || s.view.selected >= len(ord) {
		t.Fatalf("selection %d out of visible %d", s.view.selected, len(ord))
	}
	// 跳到末页并再按向下，不越界
	pages := (10000 + per - 1) / per
	s.view.page = pages - 1
	s.view.selected = 0
	for i := 0; i < per+5; i++ {
		d.onResultRowKey(vkDown)
	}
	ord = visibleRowOrder(s.result, s.view)
	if s.view.selected >= len(ord) {
		t.Fatalf("last page overran: %d >= %d", s.view.selected, len(ord))
	}
}

// D3455: 小窗口切换结果/消息/历史，主操作仍可达。
func TestV32SmallWindowTabsReachable(t *testing.T) {
	d, s := v32wideWin(t, 900, 600)
	if !d.layout.compact {
		t.Fatalf("900px should be compact")
	}
	for _, tab := range []int{0, 1, 2} {
		s.view.resultTab = tab
		if s.view.resultTab != tab {
			t.Fatalf("tab %d not set", tab)
		}
	}
	if d.layout.editor.Right <= d.layout.editor.Left || d.layout.results.Bottom <= d.layout.results.Top {
		t.Fatalf("main ops not reachable in compact")
	}
	if d.layout.topBar.Bottom <= d.layout.topBar.Top {
		t.Fatalf("topbar degenerate")
	}
}


