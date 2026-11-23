package main

// V903 · SQL 会话/只读执行可靠性可测判定回归。

import "testing"

func TestV903ActiveAfterRemove(t *testing.T) {
	// 删除非活动（前）标签：活动左移一。
	if got := activeAfterRemove(2, 0, 2); got != 1 {
		t.Fatalf("remove before active: %d want 1", got)
	}
	// 删除非活动（后）标签：活动不变。
	if got := activeAfterRemove(0, 2, 2); got != 0 {
		t.Fatalf("remove after active: %d want 0", got)
	}
	// 删除当前活动（中间）：落在原位置（下一个邻居）。
	if got := activeAfterRemove(1, 1, 2); got != 1 {
		t.Fatalf("remove active mid: %d want 1", got)
	}
	// 删除最后一个：夹到新末位。
	if got := activeAfterRemove(2, 2, 2); got != 1 {
		t.Fatalf("remove last: %d want 1", got)
	}
	// 删空。
	if got := activeAfterRemove(0, 0, 0); got != -1 {
		t.Fatalf("empty: %d want -1", got)
	}
}

func TestV903LateEventOwnership(t *testing.T) {
	// 同会话同 runID：属于。
	if !lateEventBelongsTo(3, "run-a", 3, "run-a") {
		t.Fatal("matching session+run should belong")
	}
	// 会话不匹配：不属于（避免误关其他标签）。
	if lateEventBelongsTo(4, "run-a", 3, "run-a") {
		t.Fatal("different session should not belong")
	}
	// runID 不匹配（旧任务迟到）：不属于。
	if lateEventBelongsTo(3, "run-old", 3, "run-new") {
		t.Fatal("stale runID should not belong")
	}
}

func TestV903CloseDialogReacquiresTabAndKeepsActiveInput(t *testing.T) {
	d := &nativeWindow{app: newAppState(), mock: newMockService()}
	first, running := d.app.sessions[0], d.app.sessions[1]
	active := &session{id: 88, view: defaultView()}
	d.app.sessions = append(d.app.sessions, active)
	d.app.active = 2
	d.app.runningSession = running.id
	running.runID, running.status = "run-current", statusRunning
	d.find = findState{open: true, query: "keep this field"}
	d.closeQuerySession(1, func() bool {
		// A native dialog pumps messages. Another tab can disappear meanwhile.
		d.removeQuerySession(0)
		return true
	})
	if !running.closeAfterRun || running.status != statusCanceling ||
		d.app.currentSession() != active || d.app.sessions[0] == first || !d.find.open {
		t.Fatal("closing the background run touched the active draft or focus")
	}
	d.onRunEvent(runEvent{sessionID: running.id, runID: "run-stale", kind: evtResult, status: statusDone})
	if len(d.app.sessions) != 2 {
		t.Fatal("stale result closed a tab")
	}
	d.onRunEvent(runEvent{sessionID: running.id, runID: "run-current", kind: evtResult, status: statusCanceled})
	if len(d.app.sessions) != 1 || d.app.currentSession() != active || !d.find.open || d.app.runningSession != -1 {
		t.Fatal("cancellation did not close precisely the original running tab")
	}
}

func TestV903NewTabDoesNotInheritBrowseAsExecutionTarget(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	s := d.app.currentSession()
	s.assetID, s.browse = "orders-prod", "inventory-staging"
	d.newSession()
	n := d.app.currentSession()
	if n == s || n.assetID != "orders-prod" || n.browse != "inventory-staging" {
		t.Fatalf("new tab mixed browse and execution: %+v", n)
	}
}
