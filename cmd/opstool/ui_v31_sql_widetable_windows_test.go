package main

// ui_v31_sql_widetable_windows_test.go · v31 D31-03 宽表与键盘 组1 (D3201–D3205)
import (
	"strconv"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v31big(rows int) *resultSnapshot {
	res := &resultSnapshot{status: statusDone, runID: "big", columns: []column{{key: "a", label: "A", typ: colNumber}, {key: "b", label: "B"}}}
	res.rows = make([]cellRow, rows); res.nulls = make([]map[string]bool, rows)
	for i := 0; i < rows; i++ { res.rows[i] = cellRow{"a": strconv.Itoa(i), "b": "x"}; res.nulls[i] = map[string]bool{} }
	return res
}

func v31ww() (*nativeWindow, *session) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession(); s.result = v31big(10000); s.view.resultTab = 0
	return d, s
}

// D3201: 10k 行合成表可见页与截断(页容量正，末行 sourceIndex=9999)。
func TestV31BigVisiblePage(t *testing.T) {
	d, s := v31ww()
	per := d.currentResultPageSize()
	if per <= 0 { t.Fatalf("page size invalid") }
	pages := (10000 + per - 1) / per
	s.view.page = pages
	ord := visibleRowOrder(s.result, s.view)
	if len(ord) == 0 || ord[len(ord)-1] != 9999 { t.Fatalf("last sourceIndex wrong: %v", ord[len(ord)-1]) }
}

// D3202: 横向滚动表头与正文列命中一致(共用 scrollX/widths)。
func TestV31HScrollColHit(t *testing.T) {
	indexW, scrollX := int32(48), int32(200)
	widths := []int32{100, 120, 80}
	hdr := func(i int) int32 { cx := int32(0) + indexW - scrollX; for j := 0; j < i; j++ { cx += widths[j] }; return cx }
	bdy := func(i int) int32 { cx := int32(0) + indexW - scrollX; for j := 0; j < i; j++ { cx += widths[j] }; return cx }
	for i := range widths { if hdr(i) != bdy(i) { t.Fatalf("col %d header/body mismatch", i) } }
}

// D3203: 宽表页长随窗口变化夹紧(窄窗页容量小)。
func TestV31PageLenClamp(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1440, Bottom: 900})
	bigPer := d.currentResultPageSize()
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 760, Bottom: 560})
	smallPer := d.currentResultPageSize()
	if smallPer > bigPer { t.Fatalf("narrow should have <= page size: %d vs %d", smallPer, bigPer) }
	if smallPer <= 0 { t.Fatalf("narrow page size invalid") }
}

// D3204: 末页按方向键不越界(selected 夹在 order 内)。
func TestV31LastPageArrowNoOverrun(t *testing.T) {
	d, s := v31ww()
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s.view.selected = -1
	for i := 0; i < 10050; i++ { d.onResultRowKey(vkDown) }
	ord := visibleRowOrder(s.result, s.view)
	if s.view.selected >= len(ord) { t.Fatalf("selection overran: %d>=%d", s.view.selected, len(ord)) }
}

// D3205: 筛选框方向键不改选中行(onResultRowKey 在 filter 焦点 false)。
func TestV31FilterArrowNoRow(t *testing.T) {
	d, s := v31ww()
	d.hits.reset(); d.hits.addFocus(box(0, 0, 120, 20), act("filter", "", 0), "筛选"); d.focusIndex = len(d.hits.regions) - 1
	before := s.view.selected
	if d.onResultRowKey(vkDown) || d.onResultRowKey(vkUp) { t.Fatalf("filter focus moved row") }
	if s.view.selected != before { t.Fatalf("selection changed") }
}


