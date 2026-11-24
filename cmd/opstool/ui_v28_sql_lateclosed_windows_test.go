package main

// ui_v28_sql_lateclosed_windows_test.go · day-v28 D29: 两会话关闭时迟到的终态。
//
// 会话 A 取消并关闭，会话 B 继续；A 的迟到终态(runID 归属 A)不得改变 B 的按钮/草稿/结果/历史。
// onRunEvent 以 sessionID+runID 归属，closed/不属于当前即忽略。

import "testing"

func TestD29LateTerminalAfterClose(t *testing.T) {
	d := &nativeWindow{app: newAppState(), mock: newMockService()}
	d.app.module = moduleSQL
	// 会话 A
	a := d.app.currentSession()
	a.assetID = "orders-prod"
	a.text = "SELECT A;"
	a.runID, a.status = "run-A", statusRunning
	aID := a.id
	// 会话 B
	b := &session{id: aID + 1, name: "b.sql", assetID: "orders-prod", view: defaultView()}
	b.text = "SELECT B;"
	b.result = &resultSnapshot{status: statusDone, runID: "run-B", columns: []column{{key: "x", label: "X"}}, rows: []cellRow{{"x": "bval"}}}
	b.result.nulls = []map[string]bool{{}}
	b.runID, b.status = "run-B2", statusRunning
	d.app.sessions = append(d.app.sessions, b)
	d.app.active = 1 // 看待 B
	bHistBefore := len(d.app.history)

	// A 取消并关闭
	a.status = statusCanceled
	d.removeQuerySession(0) // 移除 A（索引 0）
	// A 迟到终态（sessionID=aID, runID=run-A）
	d.onRunEvent(runEvent{sessionID: aID, runID: "run-A", kind: evtResult, status: statusFailed, message: "late"})

	// B 不受影响
	if b.status != statusRunning || b.runID != "run-B2" {
		t.Fatalf("B state changed by A late terminal: status=%d runID=%q", b.status, b.runID)
	}
	if b.result == nil || b.result.rows[0]["x"] != "bval" {
		t.Fatalf("B result changed")
	}
	if d.app.runningSession == aID {
		t.Fatalf("runningSession became closed A")
	}
	if len(d.app.history) != bHistBefore {
		t.Fatalf("history changed by late closed terminal: %d -> %d", bHistBefore, len(d.app.history))
	}
	if b.text != "SELECT B;" {
		t.Fatalf("B draft changed")
	}
}
