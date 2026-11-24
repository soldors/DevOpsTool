package main

// ui_v14_sql_dualtarget_windows_test.go · night-v14 D4: 回环 SQL 双目标与迟到事件。
//
// 用纯 UI 模型（onRunEvent 按 sessionID+runID 归属，lateEventBelongsTo 判定）复现可重放时序：
// 两标签 A/B 各自 runID；B 先完成；A 未完成时旧 runID 的迟到终态被丢弃；A 取消后重跑为新 runID；
// A 旧 runID 的迟到回包不污染新运行、也不影响 B。附加真实回环测试作为底层真库支撑（LOOPBACK）。
// 不改共享 onRunEvent/app_windows.go；只驱动既有入口。

import "testing"

func d4Window(t *testing.T) (*nativeWindow, *session, *session) {
	t.Helper()
	d := &nativeWindow{app: newAppState(), mock: newMockService()}
	a := d.app.sessions[0]
	b := d.app.sessions[1]
	a.assetID, a.runID, a.status = "orders-prod", "run-A", statusRunning
	b.assetID, b.runID, b.status = "inventory-staging", "run-B", statusRunning
	return d, a, b
}

func TestD4DualTargetLateEventsIsolated(t *testing.T) {
	d, a, b := d4Window(t)

	// B 先完成：只终结 B，A 仍在跑。
	d.onRunEvent(runEvent{sessionID: b.id, runID: "run-B", kind: evtResult, status: statusDone})
	if b.status != statusDone || b.runID != "" {
		t.Fatalf("B should be done: status=%d runID=%q", b.status, b.runID)
	}
	if a.status != statusRunning || a.runID != "run-A" {
		t.Fatalf("A must still be running after B done: status=%d runID=%q", a.status, a.runID)
	}

	// A 旧 runID 的迟到成功：A 当前 runID 仍是 run-A（尚未取消），此处同 runID 会归属——
	// 为模拟“旧任务迟到”，先让 A 进入取消并重跑得到新 runID，再用旧 run-A 迟到验证丢弃。
	d.onRunEvent(runEvent{sessionID: a.id, runID: "run-A", kind: evtStatus, status: statusCanceling})
	// A 取消终态（原始 run-A）。
	d.onRunEvent(runEvent{sessionID: a.id, runID: "run-A", kind: evtResult, status: statusCanceled})
	if a.status != statusCanceled || a.runID != "" {
		t.Fatalf("A should be canceled: status=%d runID=%q", a.status, a.runID)
	}
	// A 立即重跑：新 runID run-A2。
	a.runID, a.status = "run-A2", statusRunning

	// A 旧 run-A 迟到成功回包：必须被丢弃，不改变 A 的新运行，也不影响已完成的 B。
	termA1 := runEvent{sessionID: a.id, runID: "run-A", kind: evtResult, status: statusDone,
		result: &resultSnapshot{runID: "run-A", status: statusDone, rows: []cellRow{{"x": "STALE"}}}}
	d.onRunEvent(termA1)
	if a.status != statusRunning || a.runID != "run-A2" {
		t.Fatalf("stale run-A result polluted new run: status=%d runID=%q", a.status, a.runID)
	}
	if b.status != statusDone {
		t.Fatalf("B changed by A's stale event: status=%d", b.status)
	}

	// A 新运行 run-A2 正常完成：只终结 A，B 仍 done。
	d.onRunEvent(runEvent{sessionID: a.id, runID: "run-A2", kind: evtResult, status: statusDone,
		result: &resultSnapshot{runID: "run-A2", status: statusDone, rows: []cellRow{{"x": "FRESH"}}}})
	if a.status != statusDone || a.runID != "" {
		t.Fatalf("A run-A2 should complete: status=%d runID=%q", a.status, a.runID)
	}
	if a.result == nil || len(a.result.rows) != 1 || a.result.rows[0]["x"] != "FRESH" {
		t.Fatalf("A result should be FRESH from run-A2, not stale")
	}
	if b.status != statusDone {
		t.Fatalf("B changed at end: status=%d", b.status)
	}
}

func TestD4RunIdOwnershipMatrix(t *testing.T) {
	// 双目标归属矩阵（纯判定）：不同会话/不同 runID 一律不归属。
	cases := []struct {
		es   int
		er   string
		cs   int
		cr   string
		want bool
	}{
		{1, "run-A", 1, "run-A", true},   // 同会话同 run
		{1, "run-A", 1, "run-A2", false}, // 同会话旧 run（迟到）
		{1, "run-A", 2, "run-A", false},  // 不同会话
		{1, "run-A", 1, "", false},       // 当前无 run（已完成）
	}
	for _, c := range cases {
		if got := lateEventBelongsTo(c.es, c.er, c.cs, c.cr); got != c.want {
			t.Fatalf("belong(%d,%s,%d,%s)=%v want %v", c.es, c.er, c.cs, c.cr, got, c.want)
		}
	}
}
