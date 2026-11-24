package main

// ui_v16_sql_tabs_windows_test.go · night-v16 D5: 多编辑器会话标签溢出与回落。
//
// 参考 DevTools R05/R09。驱动既有入口 activateSession / cycleTab / removeQuerySession /
// activeAfterRemove（不改共享）：鼠标激活 + Ctrl+Tab 环绕、活动标签、前/中/后关闭的邻居回落、
// 每个编辑器各自草稿/光标锚点在切换与关闭后保留、以及会话-面板实例计数一致（资源）。
// 纯 UI 模型（hwnd==0 时 activateSession 提前返回，不触真实 Scintilla）。

import "testing"

func d5Window(n int) *nativeWindow {
	d := &nativeWindow{app: newAppState(), hwnd: 0}
	d.app.module = moduleSQL
	d.app.sessions = nil
	for i := 0; i < n; i++ {
		d.app.sessions = append(d.app.sessions, &session{
			id: i, name: "会话" + string(rune('A'+i)), text: "SELECT " + string(rune('A'+i)) + ";",
			cursor: 3 + i, assetID: "orders-prod", view: defaultView(),
		})
	}
	d.app.active = 0
	return d
}

// 鼠标激活 + Ctrl+Tab 环绕切换活动标签。
func TestD5ActivateAndCycle(t *testing.T) {
	d := d5Window(4)
	d.activateSession(2)
	if d.app.active != 2 {
		t.Fatalf("activate(2) -> %d", d.app.active)
	}
	// Ctrl+Tab 前进环绕：2→3→0。
	d.cycleTab(1)
	if d.app.active != 3 {
		t.Fatalf("cycle+1 -> %d want 3", d.app.active)
	}
	d.cycleTab(1)
	if d.app.active != 0 {
		t.Fatalf("cycle wrap -> %d want 0", d.app.active)
	}
	// Ctrl+Shift+Tab 后退环绕：0→3。
	d.cycleTab(-1)
	if d.app.active != 3 {
		t.Fatalf("cycle-1 wrap -> %d want 3", d.app.active)
	}
}

// 前/中/后关闭的邻居回落（activeAfterRemove）+ removeQuerySession 实际删除后活动正确。
func TestD5CloseNeighborFallback(t *testing.T) {
	// 纯函数矩阵。
	if activeAfterRemove(2, 0, 2) != 1 { // 关前面非活动
		t.Fatal("close before active")
	}
	if activeAfterRemove(0, 2, 2) != 0 { // 关后面非活动
		t.Fatal("close after active")
	}
	if activeAfterRemove(1, 1, 2) != 1 { // 关当前(中)→原位置
		t.Fatal("close active mid")
	}
	if activeAfterRemove(2, 2, 2) != 1 { // 关最后→夹末位
		t.Fatal("close last")
	}
	// 实际 removeQuerySession：活动的前/中/后三种关闭。
	d := d5Window(3)
	d.app.active = 1
	d.removeQuerySession(0) // 关前（非活动）
	if d.app.active != 0 || len(d.app.sessions) != 2 {
		t.Fatalf("after close front: active=%d len=%d", d.app.active, len(d.app.sessions))
	}
	d2 := d5Window(3)
	d2.app.active = 1
	d2.removeQuerySession(1) // 关当前中
	if d2.app.active != 1 || len(d2.app.sessions) != 2 {
		t.Fatalf("after close active-mid: active=%d len=%d", d2.app.active, len(d2.app.sessions))
	}
	d3 := d5Window(3)
	d3.app.active = 2
	d3.removeQuerySession(2) // 关最后
	if d3.app.active != 1 || len(d3.app.sessions) != 2 {
		t.Fatalf("after close last: active=%d len=%d", d3.app.active, len(d3.app.sessions))
	}
}

// 每个会话的草稿文本与光标锚点在切换/关闭其它标签后保留。
func TestD5PerEditorDraftCaretPreserved(t *testing.T) {
	d := d5Window(3)
	// 记录各会话草稿与光标。
	want := map[int]struct {
		text   string
		cursor int
	}{}
	for _, s := range d.app.sessions {
		want[s.id] = struct {
			text   string
			cursor int
		}{s.text, s.cursor}
	}
	// 来回切换 + 关闭一个其它标签。
	d.activateSession(1)
	d.cycleTab(1)
	d.activateSession(0)
	d.removeQuerySession(2) // 关最后一个（非当前）
	for _, s := range d.app.sessions {
		exp := want[s.id]
		if s.text != exp.text || s.cursor != exp.cursor {
			t.Fatalf("session %d draft/caret changed: %q/%d want %q/%d", s.id, s.text, s.cursor, exp.text, exp.cursor)
		}
	}
}

// 资源：会话数==理论面板数（删除后不残留）。hwnd==0 下无真实 pane，校验会话-面板映射一致性口径。
func TestD5SessionCountTracksPanes(t *testing.T) {
	d := d5Window(5)
	for len(d.app.sessions) > 1 {
		d.removeQuerySession(len(d.app.sessions) - 1)
	}
	if len(d.app.sessions) != 1 {
		t.Fatalf("sessions=%d want 1", len(d.app.sessions))
	}
	if d.app.active != 0 {
		t.Fatalf("active=%d want 0", d.app.active)
	}
}
