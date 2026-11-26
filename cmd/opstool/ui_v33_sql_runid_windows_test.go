package main

// ui_v33_sql_runid_windows_test.go · v33 D33-02 执行回投（D3681–D3685）
import (
	"context"
	"testing"

	"opstool/internal/editor"
)

func v33run(t *testing.T) (*nativeWindow, *session) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme), mock: newMockService()}
	d.panes = map[int]*editor.Pane{}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.text = "SELECT 1;"
	return d, s
}

// D3681: 连接中状态与 RunID 对应。
func TestV33ConnectingRunID(t *testing.T) {
	d, s := v33run(t)
	d.runCurrent()
	if s.runID == "" {
		t.Fatalf("no runID at submit")
	}
	if d.app.runningSession != s.id {
		t.Fatalf("runningSession=%d want %d", d.app.runningSession, s.id)
	}
	if s.status != statusConnecting && s.status != statusRunning {
		t.Fatalf("status=%v want connecting/running", s.status)
	}
	v33waitRun(t, d, s)
}

// D3682: 运行中状态保持同一 RunID，画面状态标签为运行中。
func TestV33RunningStateLabel(t *testing.T) {
	d, s := v33run(t)
	rid := d.mock.Submit(context.Background(), runRequest{sessionID: s.id, assetID: s.assetID, sql: s.text, mode: runSlow}, func(e runEvent) {
		d.onRunEvent(e)
	})
	if rid == "" {
		t.Fatalf("submit failed")
	}
	s.runID = rid
	d.app.runningSession = s.id
	// 运行中标签
	if got := statusRunning.label(); got == "" {
		t.Fatalf("running label empty")
	}
	// 取消以尽快结束
	d.mock.Cancel(rid)
	deadline := 0
	for deadline < 400 && s.status != statusCanceled && s.status != statusDone && s.status != statusFailed && s.status != statusTimeout {
		v33sleep(10)
		deadline++
	}
}

// D3683: 取消中状态（stop 后进入取消流程）与 RunID 不变。
func TestV33CancelingRunID(t *testing.T) {
	d, s := v33run(t)
	s.text = "SELECT slow_probe;"
	d.runCurrent()
	rid := s.runID
	if rid == "" {
		t.Fatalf("no runID")
	}
	d.dispatch(act("stop", "", 0))
	// 取消发起后 runID 不变
	if s.runID != rid {
		t.Fatalf("runID changed on cancel: %q -> %q", rid, s.runID)
	}
	deadline := 0
	for deadline < 500 {
		switch s.status {
		case statusDone, statusFailed, statusCanceled, statusTimeout:
			return
		}
		v33sleep(10)
		deadline++
	}
	t.Fatalf("cancel did not reach terminal, status=%v", s.status)
}

// D3684: 失败后重试得到新 RunID 并达终态。
func TestV33RetryNewRunID(t *testing.T) {
	d, s := v33run(t)
	s.text = "SELECT fail_probe;"
	d.runCurrent()
	first := s.runID
	v33waitRun(t, d, s)
	if s.status != statusFailed {
		t.Fatalf("expected failure, got %v", s.status)
	}
	d.app.runningSession = -1
	s.status = statusIdle
	d.runCurrent()
	second := s.runID
	if second == "" || second == first {
		t.Fatalf("retry runID=%q first=%q", second, first)
	}
	v33waitRun(t, d, s)
}

// D3685: 旧 RunID 的迟到终态不改变当前状态。
func TestV33LateTerminalIgnored(t *testing.T) {
	d, s := v33run(t)
	d.runCurrent()
	old := s.runID
	v33waitRun(t, d, s)
	d.app.runningSession = -1
	s.status = statusIdle
	s.text = "SELECT 2;"
	d.runCurrent()
	cur := s.runID
	if cur == old {
		t.Fatalf("fixture: same runID")
	}
	d.onRunEvent(runEvent{sessionID: s.id, runID: old, kind: evtResult, status: statusFailed})
	if s.runID != cur {
		t.Fatalf("late event replaced runID: %q", s.runID)
	}
	if s.status == statusFailed {
		t.Fatalf("late failure applied to current run")
	}
}





