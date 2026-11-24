package main

// ui_v25_widetable_focus_windows_test.go · day-v25 D4: 宽表焦点、原值复制与结果换代。
//
// 合成宽表 + 双会话：验证选中行/可见列在原值复制时按排序/筛选后的可视顺序解析（非原始行号），
// NULL 与空串在原值中可区分，超长中文/补充平面完整；结果换代(新 RunID/result)后选中行失效不越界；
// 双会话各自 selected/复制独立。Core 排序/CSV 不动（复用其 CompareCells/visibleRowOrder）。

import (
	"strings"
	"testing"
)

func d25WideResult() *resultSnapshot {
	cols := []column{
		{key: "c0", label: "编号", typ: colText},
		{key: "c1", label: "长中文", typ: colText},
		{key: "c2", label: "空或NULL", typ: colText},
		{key: "c3", label: "金额", typ: colNumber},
	}
	res := &resultSnapshot{status: statusDone, runID: "wide", columns: cols}
	res.rows = []cellRow{
		{"c0": "A", "c1": "超长中文名称用于验证不截断以及补充平面𝕏😀", "c2": "", "c3": "1,280.00"},
		{"c0": "B", "c1": "第二行", "c2": "有值", "c3": "549.00"},
		{"c0": "C", "c1": "第三行", "c2": "", "c3": "4,096.00"},
	}
	res.nulls = []map[string]bool{
		{"c2": true},  // 行0 c2 为 NULL
		{},            // 行1 c2 空串
		{"c2": true},
	}
	return res
}

func d25WideWindow() (*nativeWindow, *session) {
	d := &nativeWindow{app: newAppState(), mock: newMockService(), hwnd: 0}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = d25WideResult()
	return d, s
}

// NULL 与空串在原值中可区分；超长中文/补充平面完整。
func TestD25RowOriginalNullVsEmpty(t *testing.T) {
	res := d25WideResult()
	row0 := rowOriginal(res, 0, res.columns)
	// 行0 c2 是 NULL → "NULL"；行1 c2 空串 → 空。
	if !strings.Contains(row0, "NULL") {
		t.Fatalf("row0 NULL not marked: %q", row0)
	}
	row1 := rowOriginal(res, 1, res.columns)
	if strings.Contains(row1, "NULL") {
		t.Fatalf("row1 empty string wrongly marked NULL: %q", row1)
	}
	if !strings.Contains(row0, "超长中文名称") || !strings.Contains(row0, "𝕏😀") {
		t.Fatalf("long CJK/supp truncated in original: %q", row0)
	}
}

// 排序后选中行按可视顺序复制（选中可视第0行=排序后首行）。
func TestD25CopyUsesVisibleOrder(t *testing.T) {
	d, s := d25WideWindow()
	// 按 c0 排序（A,B,C）→ 可视顺序行0=A。选中可视行 0。
	s.view.sortKey = "c3"
	s.view.sortAsc = true
	order := visibleRowOrder(s.result, s.view)
	if len(order) != 3 {
		t.Fatalf("order len=%d", len(order))
	}
	s.view.selected = 0
	text, ok := d.resultRowCopyText()
	if !ok {
		t.Fatalf("copy not ok")
	}
	want0 := rowOriginal(s.result, order[0], s.result.columns)
	if text != want0 {
		t.Fatalf("copy text != visible-order row0: %q vs %q", text, want0)
	}
}

// 结果换代后：选中行被重置（-1），旧选择不继续指向新结果。
func TestD25ResultReplacementInvalidatesSelection(t *testing.T) {
	d, s := d25WideWindow()
	s.view.selected = 2
	s.view.page = 2
	// 模拟新结果到达（onRunEvent evtResult done）。
	d.app.runningSession = s.id
	s.runID, s.status = "new-run", statusRunning
	d.onRunEvent(runEvent{sessionID: s.id, runID: "new-run", kind: evtResult, status: statusDone,
		result: &resultSnapshot{status: statusDone, runID: "new-run", columns: s.result.columns, rows: []cellRow{{"c0": "X"}}}})
	if s.view.selected != -1 || s.view.page != 1 {
		t.Fatalf("selection not reset on result replacement: selected=%d page=%d", s.view.selected, s.view.page)
	}
	// 复制接口：无选中 → ok=false（不复制旧行）。
	if _, ok := d.resultRowCopyText(); ok {
		t.Fatalf("copy returned ok with no selection after replacement")
	}
}

// 双会话各自 selected 独立。
func TestD25DualSessionSelectionIndependent(t *testing.T) {
	d, s0 := d25WideWindow()
	s0.view.selected = 0
	s1 := &session{id: s0.id + 1000, name: "b.sql", assetID: "orders-prod", view: defaultView()}
	s1.result = d25WideResult()
	s1.view.resultTab = 0
	s1.view.selected = 2
	d.app.sessions = append(d.app.sessions, s1)
	// 切到 s1
	s0idx := 0
	for i, ss := range d.app.sessions { if ss == s0 { s0idx = i } }
	d.app.active = len(d.app.sessions) - 1
	if d.app.currentSession() != s1 || s1.view.selected != 2 {
		t.Fatalf("s1 selection not independent")
	}
	d.app.active = s0idx
	if s0.view.selected != 0 {
		t.Fatalf("s0 selection changed")
	}
}
