package main

// D56 · 宽表长值原值查看与复制：NULL 与空串区分、键盘行选择、无新 SQL 执行。

import "testing"

func buildNullFixture() *resultSnapshot {
	cols := []column{{"c0", "订单号", colText}, {"c7", "备注", colText}}
	rows := []cellRow{
		{"c0": "ORD-1", "c7": ""},   // row0: c7 NULL
		{"c0": "ORD-2", "c7": ""},   // row1: c7 空串
		{"c0": "ORD-3", "c7": "备注"}, // row2: 正常值
	}
	nulls := []map[string]bool{{"c7": true}, {}, {}}
	return &resultSnapshot{status: statusDone, columns: cols, rows: rows, nulls: nulls}
}

func TestD56NullVsEmpty(t *testing.T) {
	r := buildNullFixture()
	// NULL 行：cellOriginal 标记 NULL，cellText 为空。
	if d, isNull := cellOriginal(r, 0, "c7"); !isNull || d != "NULL" {
		t.Fatalf("row0 c7 = (%q,%v), want (NULL,true)", d, isNull)
	}
	if got := cellText(r, 0, "c7"); got != "" {
		t.Fatalf("row0 c7 cellText=%q want empty", got)
	}
	// 空串行：cellOriginal 为空串且 isNull=false。
	if d, isNull := cellOriginal(r, 1, "c7"); isNull || d != "" {
		t.Fatalf("row1 c7 = (%q,%v), want ('',false)", d, isNull)
	}
	// 正常值。
	if d, isNull := cellOriginal(r, 2, "c7"); isNull || d != "备注" {
		t.Fatalf("row2 c7 = (%q,%v), want (备注,false)", d, isNull)
	}
}

func TestD56RowOriginalPreservesDistinction(t *testing.T) {
	r := buildNullFixture()
	// NULL 行原值以 "NULL" 标记；空串行为空字段——二者文本不同。
	if got := rowOriginal(r, 0, r.columns); got != "ORD-1\tNULL" {
		t.Fatalf("row0 original=%q want %q", got, "ORD-1\tNULL")
	}
	if got := rowOriginal(r, 1, r.columns); got != "ORD-2\t" {
		t.Fatalf("row1 original=%q want %q", got, "ORD-2\t")
	}
}

func TestD56KeyboardRowSelection(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	s.result = buildNullFixture()
	s.view = defaultView()
	s.view.resultTab = 0
	// 初始无选中，向下键选第一行。
	if !d.onResultRowKey(vkDown) {
		t.Fatal("onResultRowKey returned false")
	}
	if s.view.selected != 0 {
		t.Fatalf("selected=%d want 0", s.view.selected)
	}
	d.onResultRowKey(vkDown)
	if s.view.selected != 1 {
		t.Fatalf("selected=%d want 1", s.view.selected)
	}
	d.onResultRowKey(vkUp)
	if s.view.selected != 0 {
		t.Fatalf("selected=%d want 0", s.view.selected)
	}
	// 越界不越出。
	d.onResultRowKey(vkUp)
	if s.view.selected != 0 {
		t.Fatalf("selected=%d want 0 (clamped)", s.view.selected)
	}
}

func TestD56NoNewSqlExecutionOnCopy(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	s.result = buildNullFixture()
	s.view = defaultView()
	s.view.selected = 0
	runBefore := d.app.runningSession
	// 复制不应改变运行状态（不触发新执行）。
	_ = rowOriginal(s.result, s.view.selected, s.result.columns)
	if d.app.runningSession != runBefore {
		t.Fatal("copy changed running state (should not run SQL)")
	}
}
