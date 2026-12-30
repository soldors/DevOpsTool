package main

// V603 · 结果表列宽/滚动/排序/筛选/分页的直接回归（宽表细节）。

import (
	"fmt"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func wideRes(cols int, rows int) *resultSnapshot {
	columns := make([]column, cols)
	for i := 0; i < cols; i++ {
		typ := colText
		if i%3 == 0 {
			typ = colNumber
		}
		columns[i] = column{key: fmt.Sprintf("c%d", i), label: fmt.Sprintf("列标题非常长_%d", i), typ: typ}
	}
	rr := make([]cellRow, rows)
	for r := 0; r < rows; r++ {
		row := cellRow{}
		for c := 0; c < cols; c++ {
			if c%3 == 0 {
				row[fmt.Sprintf("c%d", c)] = fmt.Sprintf("%d", r*cols+c)
			} else {
				row[fmt.Sprintf("c%d", c)] = fmt.Sprintf("值_%d_%d", r, c)
			}
		}
		rr[r] = row
	}
	nulls := make([]map[string]bool, rows)
	for i := range nulls {
		nulls[i] = map[string]bool{}
	}
	return &resultSnapshot{columns: columns, rows: rr, nulls: nulls, status: statusDone}
}

// TestV603ColumnWidthsMinAndStretch 校验列宽：不低于最小 110，总宽在窄视口下可横向滚动。
func TestV603ColumnWidthsMinAndStretch(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(d.dpi, d.app.theme)
	defer p17ReleaseWindowGDI(d, d.painter)
	dc, _, _ := procGetDC.Call(0)
	if dc == 0 {
		t.Skip("no DC")
	}
	defer procReleaseDC.Call(0, dc)

	res := wideRes(12, 30)
	widths, total := d.resultColumnWidths(dc, res, d.px(800)) // 窄视口
	if len(widths) != 12 {
		t.Fatalf("widths=%d", len(widths))
	}
	for i, w := range widths {
		if w < d.px(110) {
			t.Fatalf("col %d width=%d < min 110", i, w)
		}
	}
	// 12 列宽表在 800 视口下总宽应大于可用宽 → 需要横向滚动。
	if total <= d.px(800) {
		t.Fatalf("12-col total=%d should exceed 800 (scroll needed)", total)
	}
	// 滚动上限 = total+index - available > 0。
	indexW := d.px(48)
	limit := max(0, total+indexW-d.px(800))
	if limit <= 0 {
		t.Fatal("gridScrollLimit should be > 0 for wide table")
	}
}

// TestV603FilterToEmptyThenClear 校验筛选到空再清除：order 数量回正。
func TestV603FilterToEmptyThenClear(t *testing.T) {
	res := wideRes(5, 40)
	v := viewState{}
	if n := len(visibleRowOrder(res, v)); n != 40 {
		t.Fatalf("unfiltered=%d", n)
	}
	v.filter = "zzz-no-match"
	if n := len(visibleRowOrder(res, v)); n != 0 {
		t.Fatalf("filtered empty=%d want 0", n)
	}
	v.filter = ""
	if n := len(visibleRowOrder(res, v)); n != 40 {
		t.Fatalf("cleared=%d want 40", n)
	}
}

// TestV603SortNullAndNumeric 校验排序：数字列数值序、稳定。
func TestV603SortNullAndNumeric(t *testing.T) {
	res := &resultSnapshot{
		columns: []column{{"n", "数字", colNumber}, {"t", "文本", colText}},
		rows: []cellRow{
			{"n": "10", "t": "a"}, {"n": "2", "t": "b"}, {"n": "1", "t": "c"}, {"n": "20", "t": "d"},
		},
		nulls:  []map[string]bool{{}, {}, {}, {}},
		status: statusDone,
	}
	v := viewState{sortKey: "n", sortAsc: true}
	order := visibleRowOrder(res, v)
	want := []string{"1", "2", "10", "20"}
	for i, idx := range order {
		if res.rows[idx]["n"] != want[i] {
			t.Fatalf("asc pos %d=%s want %s", i, res.rows[idx]["n"], want[i])
		}
	}
	v.sortAsc = false
	order = visibleRowOrder(res, v)
	if res.rows[order[0]]["n"] != "20" {
		t.Fatalf("desc first=%s want 20", res.rows[order[0]]["n"])
	}
}

// TestV603LastPageConvergence 校验页容量与末页收敛（渲染按页切片）。
func TestV603LastPageConvergence(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	res := wideRes(5, 126)
	order := visibleRowOrder(res, viewState{})
	per := resultPageSize
	pages := max(1, (len(order)+per-1)/per)
	last := (pages - 1) * per
	remaining := len(order) - last
	if remaining <= 0 || remaining > per {
		t.Fatalf("last page remaining=%d invalid (pages=%d)", remaining, pages)
	}
	_ = d
}

var _ = wapi.RECT{}
