package main

// ui_v33_sql_ime2_windows_test.go · v33 D33-02 IME 输入归属（D3676–D3678）
import (
	"testing"

	"opstool/internal/editor"
)

func v33imeWin(t *testing.T, kind string) *nativeWindow {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme)}
	d.panes = map[int]*editor.Pane{}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 24), act(kind, "", 0), "字段")
	d.focusIndex = 0
	return d
}

// D3676: 切到查找后的组合归属与写入目标。
func TestV33IMEToFind(t *testing.T) {
	d := v33imeWin(t, "sql-obj-search")
	if !d.beginInputComposition() {
		t.Fatalf("composition not started on search")
	}
	d.applyIMECommit("甲")
	if d.app.sidebarFilter != "甲" {
		t.Fatalf("search commit=%q", d.app.sidebarFilter)
	}
	// 切到查找输入
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 24), act("sql-find-input", "", 0), "查找")
	d.focusIndex = 0
	if got := d.inputTarget().field.kind; got != "sql-find-input" {
		t.Fatalf("target=%q", got)
	}
	if !d.beginInputComposition() {
		t.Fatalf("composition not started on find")
	}
	if !d.applyIMECommit("乙") {
		t.Fatalf("find commit rejected")
	}
	if d.find.query != "乙" {
		t.Fatalf("find query=%q", d.find.query)
	}
	if d.app.sidebarFilter != "甲" {
		t.Fatalf("search field polluted: %q", d.app.sidebarFilter)
	}
}

// D3677: 切到结果过滤后的组合归属与写入目标。
func TestV33IMEToFilter(t *testing.T) {
	d := v33imeWin(t, "sql-find-input")
	d.beginInputComposition()
	d.applyIMECommit("查")
	if d.find.query != "查" {
		t.Fatalf("find query=%q", d.find.query)
	}
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 24), act("filter", "", 0), "筛选结果")
	d.focusIndex = 0
	if got := d.inputTarget().field.kind; got != "filter" {
		t.Fatalf("filter target=%q", got)
	}
	if !d.beginInputComposition() {
		t.Fatalf("composition not started on filter")
	}
	d.applyIMECommit("丙")
	if got := d.app.currentSession().view.filter; got != "丙" {
		t.Fatalf("filter=%q", got)
	}
	if d.find.query != "查" {
		t.Fatalf("find query polluted: %q", d.find.query)
	}
}

// D3678: 取消组合后保留原输入，新字可继续输入。
func TestV33IMECancelKeepsInput(t *testing.T) {
	d := v33imeWin(t, "filter")
	s := d.app.currentSession()
	s.view.filter = "原"
	d.beginInputComposition()
	d.ime.comp = "组合中"
	d.cancelInputComposition()
	if s.view.filter != "原" {
		t.Fatalf("cancel changed filter: %q", s.view.filter)
	}
	if d.ime.active || d.ime.comp != "" {
		t.Fatalf("cancel left composition state")
	}
	if !d.beginInputComposition() || !d.applyIMECommit("新") {
		t.Fatalf("typing after cancel rejected")
	}
	if s.view.filter != "原新" {
		t.Fatalf("typing after cancel lost: %q", s.view.filter)
	}
}

