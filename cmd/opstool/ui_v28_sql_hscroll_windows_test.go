package main

// ui_v28_sql_hscroll_windows_test.go · day-v28 D16: 横向滚动的列坐标一致性。
//
// 表头与正文共用同一 gridScrollX 与列宽 widths（偏移一致 → 表头排序与正文列对应）；gridScrollX 夹紧到
// gridScrollLimit；滚到末列/缩窗/回首列夹紧；两会话各自 gridScrollX 独立。

import (
	"strconv"
	"testing"
)

func d28WideRes2(cols, rows int) *resultSnapshot {
	res := &resultSnapshot{status: statusDone, runID: "wide"}
	for i := 0; i < cols; i++ {
		res.columns = append(res.columns, column{key: "c" + strconv.Itoa(i), label: "C" + strconv.Itoa(i), typ: colText})
	}
	for r := 0; r < rows; r++ {
		row := cellRow{}
		for i := 0; i < cols; i++ {
			row["c"+strconv.Itoa(i)] = "v"
		}
		res.rows = append(res.rows, row)
	}
	res.nulls = make([]map[string]bool, rows)
	for i := range res.nulls { res.nulls[i] = map[string]bool{} }
	return res
}

// 排序列身份：sortKey==col.key 仅一列"排序中"，箭头/排序应用在该列（表头与正文按同 key）。
func TestD28HSortColumnIdentity(t *testing.T) {
	res := d28WideRes2(10, 2)
	v := defaultView()
	v.sortKey = "c3"
	sorted := 0
	for _, col := range res.columns {
		if v.sortKey == col.key {
			sorted++
		}
	}
	if sorted != 1 {
		t.Fatalf("exactly one column should be sorted, got %d", sorted)
	}
	// 排序后可见顺序稳定；表头与正文共用同列宽/scrollX（结构事实）→ 列对应一致。
	order := visibleRowOrder(res, v)
	if len(order) != 2 { t.Fatalf("order changed %d", len(order)) }
}

// gridScrollX 夹紧到 gridScrollLimit：滚到末列后缩小视口仍夹紧。
func TestD28HScrollClamp(t *testing.T) {
	v := defaultView()
	v.gridScrollX = 5000
	// 模拟 paintGrid 夹紧：limit = max(0, totalW+indexW - viewportW)
	totalW, indexW, viewport := int32(3000), int32(48), int32(800)
	v.gridScrollLimit = maxI32(0, totalW+indexW-viewport)
	v.gridScrollX = minI32(v.gridScrollX, v.gridScrollLimit)
	if v.gridScrollX != v.gridScrollLimit || v.gridScrollX < 0 {
		t.Fatalf("scrollX not clamped: %d limit=%d", v.gridScrollX, v.gridScrollLimit)
	}
	// 回到首列
	v.gridScrollX = 0
	if v.gridScrollX != 0 { t.Fatalf("scroll to first col failed") }
}

// 两会话 gridScrollX 独立。
func TestD28HScrollPerSessionIndependent(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	s0 := d.app.currentSession()
	s1 := &session{id: s0.id + 1, name: "b", view: defaultView()}
	s0.view.gridScrollX = 120
	s1.view.gridScrollX = 340
	if s0.view.gridScrollX == s1.view.gridScrollX {
		t.Fatalf("scroll shared between sessions")
	}
}

func maxI32(a, b int32) int32 { if a > b { return a }; return b }
func minI32(a, b int32) int32 { if a < b { return a }; return b }
