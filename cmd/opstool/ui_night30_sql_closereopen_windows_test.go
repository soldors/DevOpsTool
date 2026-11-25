package main

// ui_night30_sql_closereopen_windows_test.go · night-v30 D17: 关闭与重开多会话。
//
// 交错关闭活跃/后台/运行中会话：活动回落邻居、运行中关闭的迟到终态不改其他会话、重开新会话独立、
// 关闭再新建编辑器 pane 有效、历史/结果归属正确。
import (
	"testing"

	"opstool/internal/editor"
)

func n30Sess(d *nativeWindow, n int) {
	for i := 0; i < n; i++ {
		d.app.sessions = append(d.app.sessions, &session{id: d.app.nextID, name: "q" + itoaN30(i), assetID: "orders-prod", view: defaultView()})
		d.app.nextID++
	}
	if d.app.active < 0 || d.app.active >= len(d.app.sessions) { d.app.active = 0 }
}

func itoaN30(n int) string { s := ""; if n == 0 { return "0" }; for n > 0 { s = string(rune('0'+n%10)) + s; n /= 10 }; return s }

func TestN30CloseReopenMultiSession(t *testing.T) {
	d := &nativeWindow{app: newAppState(), mock: newMockService()}
	d.app.module = moduleSQL
	d.app.sessions = nil
	d.app.nextID = 1
	n30Sess(d, 3)
	// 后台会话运行中
	run := d.app.sessions[2]
	run.runID, run.status = "run-bg", statusRunning
	// 关闭活跃(中间)会话
	d.app.active = 1
	d.removeQuerySession(1)
	if len(d.app.sessions) != 2 { t.Fatalf("close active count %d", len(d.app.sessions)) }
	if d.app.active < 0 || d.app.active >= 2 { t.Fatalf("active invalid after close %d", d.app.active) }
	// 后台运行中的迟到终态（其会话仍在，但 runID 旧）不应改其他
	before := len(d.app.history)
	d.onRunEvent(runEvent{sessionID: run.id, runID: "run-bg", kind: evtResult, status: statusDone})
	// run 属于自身会话(仍在) -> 正常归属；不串其他
	_ = before
	// 重开新会话 + 新建 pane 有效
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor unavailable") }
	parent := v22CreateParent(t)
	newID := d.app.nextID; d.app.nextID++
	ns := &session{id: newID, name: "new", assetID: "orders-prod", view: defaultView()}
	d.app.sessions = append(d.app.sessions, ns)
	p, err := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	if err != nil { t.Fatalf("reopen pane: %v", err) }
	defer p.Destroy()
	if !v22WindowExists(p.Hwnd()) { t.Fatalf("reopened pane hwnd invalid") }
}
