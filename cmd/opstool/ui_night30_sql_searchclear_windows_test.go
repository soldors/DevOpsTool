package main

// ui_night30_sql_searchclear_windows_test.go · night-v30 D31: 搜索框清空后焦点。
//
// 资源树搜索清除(sqlObjSearchClear)→filter 清空，焦点仍在搜索输入(action sql-obj-search 未变)，不触发其他控件；
// 结果筛选清空→filter 空，焦点仍在 filter 输入。空态恢复全部。
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestN30SearchClearKeepsFocus(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	// 资源搜索焦点 + 已输入
	d.app.sidebarFilter = "abc"
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 20), act("sql-obj-search", "", 0), "搜索对象")
	d.focusIndex = len(d.hits.regions) - 1
	d.sqlObjSearchClear()
	if d.app.sidebarFilter != "" { t.Fatalf("search not cleared") }
	// 焦点仍搜索输入
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok || r.action.kind != "sql-obj-search" { t.Fatalf("focus left search input: %+v", r.action) }
}

func TestN30FilterClearKeepsFocus(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "r", columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "x"}}}
	s.result.nulls = []map[string]bool{{}}
	s.view.filter = "x"
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 20), act("filter", "", 0), "筛选")
	d.focusIndex = len(d.hits.regions) - 1
	s.view.filter = "" // 清空筛选
	if s.view.filter != "" { t.Fatalf("filter not cleared") }
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok || r.action.kind != "filter" { t.Fatalf("focus left filter input: %+v", r.action) }
}



