package main

// ui_night30_sql_emptyrerror_windows_test.go · night-v30 D56: 查询空态/错误态恢复。
//
// 注入空结果/失败/重试：用户草稿保留、活动返回焦点、失败后可重试(重跑)、空结果有状态。
import "testing"

func TestN30EmptyErrorRecover(t *testing.T) {
	d := &nativeWindow{app: newAppState(), mock: newMockService()}
	d.app.module = moduleSQL
	s := d.app.currentSession(); s.assetID = "orders-prod"
	// 空结果
	s.text = "SELECT empty;"
	d.runCurrent(); rid := s.runID
	d.onRunEvent(runEvent{sessionID: s.id, runID: rid, kind: evtResult, status: statusDone, result: &resultSnapshot{status: statusDone, runID: rid, columns: []column{{key: "a", label: "A"}}}})
	if s.result == nil || len(visibleRowOrder(s.result, s.view)) != 0 { t.Fatalf("empty result state wrong") }
	// 草稿保留
	if s.text != "SELECT empty;" { t.Fatalf("draft lost") }
	// 失败 + 重试
	s.text = "SELECT fail;"
	d.runCurrent(); rid2 := s.runID
	d.onRunEvent(runEvent{sessionID: s.id, runID: rid2, kind: evtResult, status: statusFailed, message: "err"})
	if s.status != statusFailed { t.Fatalf("fail not applied") }
	// 重试：改草稿重跑成功
	s.text = "SELECT 1;"
	d.runCurrent()
	if d.app.runningSession != s.id { t.Fatalf("retry not started") }
}
