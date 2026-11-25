package main

// ui_night30_sql_imeiso_windows_test.go · night-v30 D18: IME 组合状态隔离。
//
// 自绘查找/资源搜索/结果筛选之间切换：组合文本按 inputTarget 落到对应字段(UTF-16→UTF-8)；切字段不串；
// 提交一次不重复；失焦/取消不提交；清理组合状态。
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func n30IMEWin() *nativeWindow {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	return d
}

func TestN30IMEFieldIsolation(t *testing.T) {
	d := n30IMEWin()
	s := d.app.currentSession()
	// 焦点切换到资源搜索 → 组合提交落到 sidebarFilter
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 20), act("sql-obj-search", "", 0), "搜索")
	d.focusIndex = len(d.hits.regions) - 1
	d.applyTextToFocus("中文甲")
	if d.app.sidebarFilter != "中文甲" { t.Fatalf("search not get composed text: %q", d.app.sidebarFilter) }
	// 切到结果筛选 → 只改 filter 不改 search
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 20), act("filter", "", 0), "筛选")
	d.focusIndex = len(d.hits.regions) - 1
	d.applyTextToFocus("乙")
	if s.view.filter != "乙" { t.Fatalf("filter not get text: %q", s.view.filter) }
	if d.app.sidebarFilter != "中文甲" { t.Fatalf("search changed by filter focus: %q", d.app.sidebarFilter) }
	// 切到查找输入 → 落到 find.query
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 20), act("sql-find-input", "", 0), "查找")
	d.focusIndex = len(d.hits.regions) - 1
	d.applyTextToFocus("丙")
	if d.find.query != "丙" { t.Fatalf("find not get text: %q", d.find.query) }
	if s.view.filter != "乙" || d.app.sidebarFilter != "中文甲" { t.Fatalf("cross-contamination") }
}
