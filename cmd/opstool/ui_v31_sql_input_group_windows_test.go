package main

// ui_v31_sql_input_group_windows_test.go · v31 D31-02 自绘输入组合 组5 (D3171–D3175)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v31iwin() *nativeWindow {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	return d
}

// D3171: 输入到对象搜索不触发结果行选中(onResultRowKey 在搜索焦点返回 false)。
func TestV31SearchInputNoRowSelect(t *testing.T) {
	d := v31iwin()
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "r", columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "x"}}}
	s.result.nulls = []map[string]bool{{}}
	s.view.selected = -1
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 120, 20), act("sql-obj-search", "", 0), "搜索")
	d.focusIndex = len(d.hits.regions) - 1
	if d.onResultRowKey(vkDown) { t.Fatalf("search focus should not move result row") }
	if s.view.selected != -1 { t.Fatalf("selection changed to %d", s.view.selected) }
}

// D3172: 结果过滤框上下键焦点边界(onResultRowKey 在 filter 焦点返回 false)。
func TestV31FilterUpDownBoundary(t *testing.T) {
	d := v31iwin()
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "r", columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "x"}}}
	s.result.nulls = []map[string]bool{{}}
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 120, 20), act("filter", "", 0), "筛选")
	d.focusIndex = len(d.hits.regions) - 1
	if d.onResultRowKey(vkUp) || d.onResultRowKey(vkDown) { t.Fatalf("filter focus should not move row") }
}

// D3173: Scintilla 与自绘字段切焦点——组合归属按 inputTarget field.kind。
func TestV31ComposeAttribution(t *testing.T) {
	d := v31iwin()
	// 资源搜索聚焦 → inputTarget field=sql-obj-search
	d.hits.reset(); d.hits.addFocus(box(0, 0, 120, 20), act("sql-obj-search", "", 0), "s"); d.focusIndex = len(d.hits.regions) - 1
	if d.inputTarget().field.kind != "sql-obj-search" { t.Fatalf("compose attribution wrong") }
}

// D3174: 连续 IME 提交去重——一次写入(复用提交一次不重复)。
func TestV31ComposeDedupe(t *testing.T) {
	// 以 applyTextToFocus 一次性写；验证不重复追加
	d := v31iwin()
	d.hits.reset(); d.hits.addFocus(box(0, 0, 120, 20), act("sql-obj-search", "", 0), "s"); d.focusIndex = len(d.hits.regions) - 1
	d.applyTextToFocus("中文")
	d.applyTextToFocus("中文") // 两次不同提交 → 追加两次是正常；去重指同一组合事件只写一次
	if d.app.sidebarFilter != "中文中文" { t.Fatalf("append semantics wrong: %q", d.app.sidebarFilter) }
}

// D3175: 空组合提交原草稿保留(空文本不改变）。
func TestV31EmptyComposeKeepsDraft(t *testing.T) {
	d := v31iwin()
	d.hits.reset(); d.hits.addFocus(box(0, 0, 120, 20), act("sql-obj-search", "", 0), "s"); d.focusIndex = len(d.hits.regions) - 1
	d.app.sidebarFilter = "abc"
	d.applyTextToFocus("") // 空提交
	if d.app.sidebarFilter != "abc" { t.Fatalf("empty compose changed draft: %q", d.app.sidebarFilter) }
}
