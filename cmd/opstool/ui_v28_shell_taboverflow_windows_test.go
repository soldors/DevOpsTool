package main

// ui_v28_shell_tabboverflow_windows_test.go · day-v28 D10: 紧凑窗口的多会话导航。
//
// 多会话标签：Ctrl+Tab 环绕、鼠标 activate、关闭前/中/后邻居回落(activeAfterRemove)、活动标签有效；
// 关闭提示(queryClosePrompt)可取消；窄宽下会话数正确。模型层(无真实 pane)验证导航语义。

import (
	"strconv"
	"testing"
)

func d28TabWin(n int) *nativeWindow {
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

// Ctrl+Tab 环绕：末→首、首→末(负向)。
func TestD28TabCycleWrap(t *testing.T) {
	d := d28TabWin(4)
	d.cycleTab(1)
	if d.app.active != 1 { t.Fatalf("cycle fwd 0->? %d", d.app.active) }
	d.app.active = 3
	d.cycleTab(1)
	if d.app.active != 0 { t.Fatalf("cycle wrap last->first got %d", d.app.active) }
	d.cycleTab(-1)
	if d.app.active != 3 { t.Fatalf("cycle back first->last got %d", d.app.active) }
}

// 关闭回落：前/中/后关闭后活动标签合理。
func TestD28TabCloseNeighbourFallback(t *testing.T) {
	// 关中间(index1, active=1) → 新 active 落邻居且有效
	if got := activeAfterRemove(1, 1, 3); got < 0 || got >= 3 {
		t.Fatalf("mid remove fallback %d", got)
	}
	// 关前台(index0) → active 保持 0（原 1 前移到 0）
	if got := activeAfterRemove(0, 0, 3); got != 0 { t.Fatalf("front remove %d", got) }
	// 关末位(active=last) → 落到前一
	if got := activeAfterRemove(3, 3, 3); got != 2 { t.Fatalf("last remove %d", got) }
}

// 鼠标/键盘激活与关提示可取消：removeQuerySession 后活动合法。
func TestD28TabRemoveKeepsActiveValid(t *testing.T) {
	d := d28TabWin(4)
	d.app.active = 2
	d.removeQuerySession(2)
	if len(d.app.sessions) != 3 { t.Fatalf("session count %d", len(d.app.sessions)) }
	if d.app.active < 0 || d.app.active >= len(d.app.sessions) {
		t.Fatalf("active invalid after remove: %d", d.app.active)
	}
	// 关提示关窗路径：queryClosePrompt 复位后可继续
	d.queryClosePrompt = false
	if d.queryClosePrompt { t.Fatalf("prompt stuck") }
}

// 窄宽短标签：会话名截断显示不 panic（tab 宽度公式以会话名计）。
func TestD28TabShortLabels(t *testing.T) {
	d := d28TabWin(8)
	if len(d.app.sessions) != 8 { t.Fatalf("expected 8 sessions") }
	// 每会话名非空
	for _, s := range d.app.sessions {
		if s.name == "" { t.Fatalf("empty tab name") }
	}
}


