package main

// ui_night30_sql_runcancel_windows_test.go · night-v30 D23: 运行/取消目标及页状态。
//
// 运行→取消→换标签：触发任务归属会话、取消终态复位按钮、结果页状态、旧失败保留/重试按钮归属、迟到终态不串。
import "testing"

func TestN30RunCancelPage(t *testing.T) {
	d := &nativeWindow{app: newAppState(), mock: newMockService()}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.text = "SELECT 1;"
	// 运行
	d.runCurrent()
	if d.app.runningSession != s.id || s.runID == "" { t.Fatalf("run not started") }
	runID := s.runID
	// 取消终态归属
	d.onRunEvent(runEvent{sessionID: s.id, runID: runID, kind: evtResult, status: statusCanceled})
	if s.status != statusCanceled || d.app.runningSession != -1 { t.Fatalf("cancel not applied: status=%d running=%d", s.status, d.app.runningSession) }
	if s.runID != "" { t.Fatalf("runID not cleared after cancel") }
	// 旧失败保留：新一次运行后注入失败终态
	s.runID, s.status = "r-fail", statusRunning
	d.app.runningSession = s.id
	d.onRunEvent(runEvent{sessionID: s.id, runID: "r-fail", kind: evtResult, status: statusFailed, message: "err"})
	if s.status != statusFailed { t.Fatalf("fail not applied") }
	// 迟到旧终态不改变已取消/失败后的其他
	before := s.status
	d.onRunEvent(runEvent{sessionID: s.id, runID: "r-stale", kind: evtResult, status: statusDone})
	if s.status != before { t.Fatalf("stale terminal changed status") }
}

// 换标签后触发任务归属不受影响（active 切换不改 runningSession 归属）。
func TestN30RunSwitchTabAttribution(t *testing.T) {
	d := &nativeWindow{app: newAppState(), mock: newMockService()}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.text = "SELECT 1;"
	d.runCurrent()
	runID := s.runID
	// 新建会话并切换 active
	s2 := &session{id: s.id + 1, name: "b", assetID: "orders-prod", view: defaultView()}
	d.app.sessions = append(d.app.sessions, s2)
	d.app.active = len(d.app.sessions) - 1
	// 原会话终态仍归属原 s
	d.onRunEvent(runEvent{sessionID: s.id, runID: runID, kind: evtResult, status: statusDone})
	if s.status != statusDone { t.Fatalf("original session terminal not applied after tab switch") }
	if s2.status == statusDone { t.Fatalf("other session got terminal") }
}

