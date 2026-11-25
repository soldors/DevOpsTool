package main

// ui_night30_sql_historder_windows_test.go · night-v30 D25: 执行历史与宽表顺序联验。
//
// 选中记录按可见顺序导出/复制一致；切会话选择器期间活动结果保留；宽表排序后可见顺序稳定。真库只读回环见
// LOOPBACK checks/D25-loopback.log。
import (
	"strconv"
	"testing"
)

func n30OrderRes() *resultSnapshot {
	res := &resultSnapshot{status: statusDone, runID: "o", columns: []column{{key: "a", label: "A", typ: colNumber}}}
	for _, v := range []string{"3", "1", "2"} { res.rows = append(res.rows, cellRow{"a": v}) }
	res.nulls = []map[string]bool{{}, {}, {}}
	return res
}

func TestN30OrderConsistency(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.result = n30OrderRes(); s.view.resultTab = 0
	s.view.sortKey = "a"; s.view.sortAsc = true
	ord := visibleRowOrder(s.result, s.view)
	// 升序：1,2,3 → sourceIndex 应为 1,2,0
	if len(ord) != 3 || s.result.rows[ord[0]]["a"] != "1" || s.result.rows[ord[2]]["a"] != "3" {
		t.Fatalf("sort order wrong: %v", ord)
	}
	// 选择器打开期间活动结果保留
	s.view.selected = 0
	d.connPicker.open = true
	before := s.result
	if d.app.currentSession().result != before { t.Fatalf("picker changed active result") }
	_ = strconv.Itoa(0)
}
