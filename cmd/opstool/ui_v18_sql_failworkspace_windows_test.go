package main

// ui_v18_sql_failworkspace_windows_test.go · day-v18 D7: 查询失败后仍可用的工作区。
//
// 参考 DevTools R05，承接 night-v17 D2 的回环失败到恢复流程。本测试聚焦"失败后工作区仍可用"：
// 失败终态后消息可见、run 按钮复位可再用、草稿(s.text)保留；低可用尺寸(紧凑布局)下工具栏/消息
// 不阻塞；编辑草稿后重跑重新进入运行态。底层真实错误由 LOOPBACK TestLiveLoopbackWriteDenied 提供。

import (
	"github.com/twgh/xcgui/wapi"
	"testing"
)

func TestD18FailLeavesUsableWorkspace(t *testing.T) {
	d := &nativeWindow{app: newAppState(), mock: newMockService()}
	// Match the real UI dispatch order. The mock worker must not change
	// statusConnecting to statusRunning while this UI turn is asserting it.
	d.mock.emitToUI = d.postToUI
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.text = "SELECT * FROM secret" // 将失败但草稿须保留
	d.app.runningSession = s.id
	s.runID, s.status = "run-f", statusRunning
	d.onRunEvent(runEvent{sessionID: s.id, runID: "run-f", kind: evtResult, status: statusFailed,
		message: "permission denied for table secret"})
	// 失败终态：run 按钮复位（runningSession=-1）、草稿保留、消息可读。
	if d.app.runningSession != -1 {
		t.Fatalf("run button not reset after failure")
	}
	if s.text != "SELECT * FROM secret" {
		t.Fatalf("draft lost after failure: %q", s.text)
	}
	if resultMessage(s) == "" {
		t.Fatalf("failure message missing")
	}
	if s.status != statusFailed {
		t.Fatalf("status=%d want failed", s.status)
	}
	// 编辑草稿→重跑进入运行态。
	s.text = "SELECT 1;"
	d.runCurrent()
	defer d.mock.Cancel(s.runID)
	if d.app.runningSession != s.id || s.status != statusConnecting {
		t.Fatalf("rerun after failure did not re-enter running: running=%d status=%d", d.app.runningSession, s.status)
	}
}

// 紧凑布局（低可用尺寸）下失败工作区几何仍有效（结果区/工具栏/状态栏非空），不因失败塌陷。
func TestD18FailCompactLayoutValid(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1000, Bottom: 720})
	if d.layout.toolbar.Bottom <= d.layout.toolbar.Top || d.layout.results.Bottom <= d.layout.results.Top || d.layout.statusBar.Bottom <= d.layout.statusBar.Top {
		t.Fatalf("compact layout collapsed")
	}
	// 失败态结果快照存在（消息面板可用）。
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusFailed, runID: "f", message: "err"}
	if s.result.status != statusFailed || resultMessage(s) != "err" {
		t.Fatalf("failure message snapshot wrong")
	}
}
