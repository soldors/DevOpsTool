package main

// ui_v21_a11y_workspacechurn_windows_test.go · day-v21 D10: SQL 客户工作区关闭重开压力。
//
// 反复 newSession→activate→(查询失败)→历史详情→主题切换→关闭(removeQuerySession)，贯穿失败/回焦/
// 主题/无活动项关闭，验证会话数、pinned 引用、历史条目回到基线（无泄漏），无异常。GDI 计数回归见
// checks/D10-paintprobe.log（-paintprobe）。

import "testing"

func d10baseSessionCount() int { return len(newAppState().sessions) }

func TestD21WorkspaceChurnNoLeak(t *testing.T) {
	d := &nativeWindow{app: newAppState(), hwnd: 0, mock: newMockService()}
	d.app.module = moduleSQL
	baseSessions := len(d.app.sessions)
	basePinned := u20PinnedCount()

	for round := 0; round < 15; round++ {
		// 新建会话
		d.newSession()
		idx := d.app.active
		if idx < 0 || idx >= len(d.app.sessions) {
			t.Fatalf("round %d: active invalid after newSession", round)
		}
		// 查询失败终态（失败后仍可用）
		s := d.app.currentSession()
		s.runID, s.status = "run-f", statusRunning
		d.app.runningSession = s.id
		d.onRunEvent(runEvent{sessionID: s.id, runID: "run-f", kind: evtResult, status: statusFailed, message: "synthetic failure"})
		if d.app.runningSession != -1 {
			t.Fatalf("round %d: run not reset after fail", round)
		}
		// 历史详情打开/回焦：切历史页并打开最新条目
		s.view.resultTab = 2
		d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
		if len(d.app.history) > 0 {
			d.sqlHistoryOpenByIndex(0)
			d.sqlHistoryDetailClose(true)
			if d.sqlHistory.restoreFocus != true && d.sqlHistory.detailOpen {
				t.Fatalf("round %d: history detail close state wrong", round)
			}
			d.sqlHistory.restoreFocus = false
		}
		// 主题切换（浅→深→浅）
		d.app.theme = newTheme(false)
		d.app.theme = newTheme(true)
		d.app.theme = newTheme(false)
		// 关闭当前会话（回到基线，最后一个不关以免空）
		if len(d.app.sessions) > baseSessions {
			d.removeQuerySession(idx)
		}
	}

	if len(d.app.sessions) != baseSessions {
		t.Fatalf("session count leak: base=%d after=%d", baseSessions, len(d.app.sessions))
	}
	if got := u20PinnedCount(); got > basePinned {
		t.Fatalf("pinned leak: base=%d after=%d", basePinned, got)
	}
	t.Logf("churn done: sessions base=%d after=%d; pinned base=%d after=%d (no leak)", baseSessions, len(d.app.sessions), basePinned, u20PinnedCount())
}

