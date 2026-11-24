package main

// ui_v28_sql_runstates_windows_test.go · day-v28 D7: 消息页与执行状态恢复。
//
// 依次 running/empty/fail/timeout/cancel 终态 + 恢复成功：核对运行按钮复位、消息页状态、结果保留口径、
// 迟到终态归属（旧 runID 不改变当前）、失败后可继续工作（重跑进入运行）。

import "testing"

func d28RunWin() (*nativeWindow, *session) {
	d := &nativeWindow{app: newAppState(), mock: newMockService()}
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	return d, s
}

func d28Terminal(d *nativeWindow, s *session, runID string, st status, msg string, withResult bool) {
	ev := runEvent{sessionID: s.id, runID: runID, kind: evtResult, status: st, message: msg}
	if withResult {
		ev.result = &resultSnapshot{status: st, runID: runID, eivedRows: 3}
	}
	d.app.runningSession = s.id
	s.runID = runID
	s.status = statusRunning
	d.onRunEvent(ev)
}

// 五类终态：按钮复位、状态记录、结果保留/终态、历史追加。
func TestD28RunTerminalStates(t *testing.T) {
	cases := []struct{ name string; st status; msg string; withRes bool }{
		{"done", statusDone, "", true},
		{"empty", statusDone, "", true},
		{"fail", statusFailed, "syntax error", false},
		{"timeout", statusTimeout, "timeout 30s", false},
		{"cancel", statusCanceled, "", false},
	}
	for _, c := range cases {
		d, s := d28RunWin()
		s.result = &resultSnapshot{status: statusDone, runID: "prev", columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "old"}}}
		d28Terminal(d, s, "run-"+c.name, c.st, c.msg, c.withRes)
		if s.status != c.st { t.Fatalf("%s status=%d", c.name, s.status) }
		if s.runID != "" { t.Fatalf("%s runID not cleared", c.name) }
		if d.app.runningSession != -1 { t.Fatalf("%s run button not reset", c.name) }
		if s.status != statusDone && s.result == nil { t.Fatalf("%s failed should keep result/message", c.name) }
		if len(d.app.history) == 0 || d.app.history[0].status != c.st { t.Fatalf("%s history terminal", c.name) }
	}
}

// 失败后恢复：编辑草稿重跑进入运行。
func TestD28RunRecoverAfterFail(t *testing.T) {
	d, s := d28RunWin()
	d28Terminal(d, s, "run-f", statusFailed, "perm", false)
	s.text = "SELECT 1;"
	d.runCurrent()
	if d.app.runningSession != s.id || s.status != statusConnecting {
		t.Fatalf("recover after fail did not re-enter running: running=%d status=%d", d.app.runningSession, s.status)
	}
}

// 迟到旧终态不改变当前会话状态。
func TestD28RunLateTerminalIgnored(t *testing.T) {
	d, s := d28RunWin()
	s.runID, s.status = "run-new", statusRunning
	d.app.runningSession = s.id
	before := len(d.app.history)
	d.onRunEvent(runEvent{sessionID: s.id, runID: "run-old", kind: evtResult, status: statusFailed, message: "old"})
	if s.status != statusRunning || len(d.app.history) != before {
		t.Fatalf("late old terminal changed state")
	}
}
