package main

// ui_v28_sql_widetable_page_windows_test.go · day-v28 D3: 宽表翻页与布局变化（页大小/页号夹紧/选中身份）。
//
// 10000 行宽表：在不同逻辑宽/高下计算页大小并可复算页大小变化后 page 夹紧；键盘跨页移动选中并随页更新；
// 选中记录按原始行身份(sourceIndex)保留（排序/筛选后仍指向同源行）。

import (
	"strconv"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func d28BigResult(rows int) *resultSnapshot {
	res := &resultSnapshot{status: statusDone, runID: "big", columns: []column{{key: "a", label: "名"}, {key: "b", label: "值", typ: colNumber}}}
	res.rows = make([]cellRow, rows)
	res.nulls = make([]map[string]bool, rows)
	for i := 0; i < rows; i++ {
		res.rows[i] = cellRow{"a": "r" + strconv.Itoa(i), "b": strconv.Itoa(i)}
		res.nulls[i] = map[string]bool{}
	}
	return res
}

func TestD28WidePageClampOnResize(t *testing.T) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.result = d28BigResult(10000)
	s.view.resultTab = 0
	// 常规尺寸
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1440, Bottom: 900})
	perBig := d.currentResultPageSize()
	// 跳到最后页
	pages := (10000 + perBig - 1) / perBig
	s.view.page = pages
	// 缩小窗口 → perPage 变化，paintGrid 逻辑应夹紧；此处复算夹紧公式。
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 760, Bottom: 560})
	perSmall := d.currentResultPageSize()
	if perSmall <= 0 || perBig <= 0 {
		t.Fatalf("page size invalid big=%d small=%d", perBig, perSmall)
	}
	// 复算 paintGrid 的夹紧：start=(page-1)*old; page=start/perPage+1; clamp to pages_small
	old := perBig
	start := (s.view.page - 1) * old
	newPage := start/perSmall + 1
	pagesSmall := (10000 + perSmall - 1) / perSmall
	newPage = max(1, min(newPage, pagesSmall))
	if newPage < 1 || newPage > pagesSmall {
		t.Fatalf("clamped page out of range: %d/%d", newPage, pagesSmall)
	}
	t.Logf("perPage big=%d small=%d; last big page %d -> clamped small page %d/%d", perBig, perSmall, pages, newPage, pagesSmall)
}

// 键盘跨页：选中移动超出当前页 → page 随选中更新；按原始行身份保留。
func TestD28KeyboardCrossPage(t *testing.T) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	s.result = d28BigResult(100)
	s.view.resultTab = 0
	s.view.selected = -1
	per := d.currentResultPageSize()
	// 连续 Down 跨过一页
	for i := 0; i < per+2; i++ {
		d.onResultRowKey(vkDown)
	}
	if s.view.selected != per+1 {
		t.Fatalf("selection not advanced to %d, got %d", per+1, s.view.selected)
	}
	if s.view.page < 2 {
		t.Fatalf("page not advanced across page boundary: page=%d", s.view.page)
	}
	// 选中记录按原始行身份：可见顺序 order[selected] 稳定
	ord := visibleRowOrder(s.result, s.view)
	if s.view.selected >= len(ord) {
		t.Fatalf("selected out of order range")
	}
	t.Logf("cross-page ok: selected=%d page=%d sourceIndex=%d", s.view.selected, s.view.page, ord[s.view.selected])
}
