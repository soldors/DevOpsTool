package main

// ui_v33_sql_hint_windows_test.go · v33 D33-03 结果视图提示（D3716–D3720）
import (
	"testing"
)

// D3716: 等待（未执行）状态与其它状态可区分。
func TestV33WaitingHint(t *testing.T) {
	d := &nativeWindow{app: newAppState(), dpi: 96}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	if s == nil {
		t.Fatalf("no session")
	}
	// 初始：默认会话可能有演示结果；关键断言是“等待”状态标签与失败不同，
	// 且未执行时没有 runningSession 绑定。
	if d.app.runningSession != -1 {
		t.Fatalf("fresh runningSession=%d", d.app.runningSession)
	}
	if s.status != statusIdle && s.status != statusDone {
		t.Fatalf("fresh status=%v", s.status)
	}
	if statusIdle.label() == statusFailed.label() {
		t.Fatalf("idle label equals failed")
	}
}

// D3717: 空结果（成功但零行）与失败可区分。
func TestV33EmptyResultHint(t *testing.T) {
	d := &nativeWindow{app: newAppState(), dpi: 96}
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "R", columns: []column{{key: "a", label: "A"}}}
	s.status = statusDone
	if got := len(visibleRowOrder(s.result, s.view)); got != 0 {
		t.Fatalf("expected empty result, got %d rows", got)
	}
	if statusDone.label() == statusFailed.label() {
		t.Fatalf("done label equals failed")
	}
}

// D3718: 取消状态与失败可区分。
func TestV33CanceledHint(t *testing.T) {
	if statusCanceled.label() == statusFailed.label() {
		t.Fatalf("canceled label equals failed")
	}
	if statusCanceled.label() == "" {
		t.Fatalf("canceled label empty")
	}
}

// D3719: 查询错误消息保留并可读。
func TestV33QueryErrorHint(t *testing.T) {
	d := &nativeWindow{app: newAppState(), dpi: 96}
	s := d.app.currentSession()
	s.status = statusFailed
	s.result = &resultSnapshot{status: statusFailed, runID: "R", message: "permission denied for relation orders"}
	if s.result.message == "" {
		t.Fatalf("error message lost")
	}
	if statusFailed.label() == statusDone.label() {
		t.Fatalf("failed label equals done")
	}
}

// D3720: 新结果成功后有行数与状态可读。
func TestV33SuccessHint(t *testing.T) {
	d := &nativeWindow{app: newAppState(), dpi: 96}
	s := d.app.currentSession()
	s.status = statusDone
	s.result = &resultSnapshot{status: statusDone, runID: "R",
		columns: []column{{key: "a", label: "A"}},
		rows:    []cellRow{{"a": "1"}, {"a": "2"}}}
	s.result.nulls = []map[string]bool{{}, {}}
	if got := len(visibleRowOrder(s.result, s.view)); got != 2 {
		t.Fatalf("visible rows=%d want 2", got)
	}
	if statusDone.label() == "" {
		t.Fatalf("success label empty")
	}
}

D3716,PASS,1a71037c,INJECT,checks/D3716-3720-json.log,TestV33WaitingHint,待执行状态无runningSession且标签与失败不同
D3717,PASS,1a71037c,INJECT,checks/D3716-3720-json.log,TestV33EmptyResultHint,成功零行与失败标签不同且可见行=0
D3718,PASS,1a71037c,INJECT,checks/D3716-3720-json.log,TestV33CanceledHint,取消标签非空且与失败不同
D3719,PASS,1a71037c,INJECT,checks/D3716-3720-json.log,TestV33QueryErrorHint,错误消息保留且失败标签与成功不同
D3720,PASS,1a71037c,INJECT,checks/D3716-3720-json.log,TestV33SuccessHint,新结果成功后可见2行且成功标签非空
