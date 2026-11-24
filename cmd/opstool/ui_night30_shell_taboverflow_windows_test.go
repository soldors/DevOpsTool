package main

// ui_night30_shell_taboverflow_windows_test.go · night-v30 D35: 标签溢出。
//
// 批量会话：Ctrl+Tab 环绕、活动标签高亮有效、关闭中/前/后相邻回落(activeAfterRemove)、左侧导航环绕。
import (
	"strconv"
	"testing"
)

func n30Tabs(n int) *nativeWindow {
	d := &nativeWindow{app: newAppState()}
	d.app.module = moduleSQL
	d.app.sessions = nil
	d.app.nextID = 1
	for i := 0; i < n; i++ {
		d.app.sessions = append(d.app.sessions, &session{id: i + 1, name: "q" + strconv.Itoa(i), view: defaultView()})
	}
	d.app.active = 0
	return d
}

// Ctrl+Tab 环绕（含左右导航）。
func TestN30TabCycle(t *testing.T) {
	d := n30Tabs(5)
	d.cycleTab(1)
	if d.app.active != 1 { t.Fatalf("fwd -> %d", d.app.active) }
	d.app.active = 4
	d.cycleTab(1)
	if d.app.active != 0 { t.Fatalf("wrap last->first %d", d.app.active) }
	d.cycleTab(-1)
	if d.app.active != 4 { t.Fatalf("back first->last %d", d.app.active) }
}

// 关闭相邻回落（newLen 语义）。
func TestN30TabCloseNeighbour(t *testing.T) {
	if got := activeAfterRemove(2, 2, 4); got < 0 || got >= 4 { t.Fatalf("mid close %d", got) }
	if got := activeAfterRemove(0, 0, 4); got != 0 { t.Fatalf("front close %d", got) }
	if got := activeAfterRemove(4, 4, 4); got != 3 { t.Fatalf("last close %d", got) }
}

// 关闭后活动标签有效。
func TestN30TabRemoveActiveValid(t *testing.T) {
	d := n30Tabs(5)
	d.app.active = 2
	d.removeQuerySession(2)
	if len(d.app.sessions) != 4 { t.Fatalf("count %d", len(d.app.sessions)) }
	if d.app.active < 0 || d.app.active >= len(d.app.sessions) { t.Fatalf("active invalid %d", d.app.active) }
}
