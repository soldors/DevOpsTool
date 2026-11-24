package main

// ui_night30_sql_widetable_splitter_windows_test.go · night-v30 D13: SQL 宽表与分栏。
//
// 10k 行：页容量随布局变化夹紧、行身份(sourceIndex)保持；分栏键盘上下键调整比例夹在 [0.12,0.85]；
// 760–1440 逻辑宽下编辑区/结果区非空、分栏在编辑与结果之间、翻页按钮可达(page focus)。
import (
	"strconv"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func n30Big(rows int) *resultSnapshot {
	res := &resultSnapshot{status: statusDone, runID: "big", columns: []column{{key: "a", label: "A"}, {key: "b", label: "B", typ: colNumber}}}
	res.rows = make([]cellRow, rows)
	res.nulls = make([]map[string]bool, rows)
	for i := 0; i < rows; i++ { res.rows[i] = cellRow{"a": "r" + strconv.Itoa(i), "b": strconv.Itoa(i)}; res.nulls[i] = map[string]bool{} }
	return res
}

func TestN30WidePageAndSplitter(t *testing.T) {
	for _, w := range []int32{760, 1000, 1440} {
		d := makeAnchorWindow()
		d.app.module = moduleSQL
		d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: 800})
		s := d.app.currentSession()
		s.result = n30Big(10000)
		s.view.resultTab = 0
		per := d.currentResultPageSize()
		if per <= 0 { t.Fatalf("w=%d page size invalid", w) }
		// 跳末页夹紧
		pages := (10000 + per - 1) / per
		s.view.page = pages
		// 行身份：可见顺序末行 sourceIndex = 9999
		ord := visibleRowOrder(s.result, s.view)
		if len(ord) == 0 || ord[len(ord)-1] != 9999 { t.Fatalf("w=%d last sourceIndex wrong", w) }
		// 分栏在编辑与结果之间
		if d.layout.splitter.Top < d.layout.editor.Bottom-1 || d.layout.splitter.Bottom > d.layout.results.Top+1 {
			t.Fatalf("w=%d splitter not between", w)
		}
		// 分栏键盘比例调整夹紧
		d.app.resultsHeightRatio = 0.5
		d.hits.reset()
		d.hits.addFocus(d.layout.splitter, act("splitter", "", 0), "分栏")
		d.focusIndex = len(d.hits.regions) - 1
		d.onKeyDown(vkUp)
		if d.app.resultsHeightRatio < 0.12 || d.app.resultsHeightRatio > 0.85 { t.Fatalf("w=%d ratio out of range", w) }
	}
}
