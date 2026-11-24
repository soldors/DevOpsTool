package main

// ui_night30_sql_dualtarget_windows_test.go · night-v30 D5: SQL 连接与执行目标。
//
// 两份合成连接独立切换对象树(browse)与执行绑定(assetID)；生产提示(env=prod)/只读标识；running 禁用二次执行；
// 实际只读在回环(LOOPBACK D5-loopback)验证。UI 绑定/门禁/RunID 归本线，执行服务归 Core(未改)。
import "testing"

func n30DualWin() (*nativeWindow, *session) {
	d := &nativeWindow{app: newAppState(), mock: newMockService()}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.browse = "orders-prod"
	return d, s
}

// 浏览另一连接不改执行绑定。
func TestN30BrowseVsExecBinding(t *testing.T) {
	d, s := n30DualWin()
	d.browseAsset("analytics-prod")
	if s.assetID != "orders-prod" {
		t.Fatalf("browse changed exec target: %q", s.assetID)
	}
	if s.browse == "orders-prod" {
		t.Fatalf("browse context not switched")
	}
}

// 生产提示 + 只读标识。
func TestN30ProdReadOnlyFlag(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	a := d.app.assetFor("orders-prod")
	if a == nil || a.env != envProd || !a.readOnly {
		t.Fatalf("orders-prod should be prod+readonly: %+v", a)
	}
}

// running 禁用二次执行（不启动第二个、不改 RunID）。
func TestN30RunGate(t *testing.T) {
	d, s := n30DualWin()
	s.text = "SELECT 1;"
	s.runID = "run-x"
	d.app.runningSession = s.id
	d.runCurrent()
	if s.runID != "run-x" || s.status == statusConnecting {
		t.Fatalf("run gating failed")
	}
}

// 空目标拒绝；正常单语句启动。
func TestN30EmptyTargetRejected(t *testing.T) {
	d, s := n30DualWin()
	s.assetID = ""
	s.text = "SELECT 1;"
	d.runCurrent()
	if d.app.runningSession != -1 {
		t.Fatalf("empty target should not run")
	}
	s.assetID = "orders-prod"
	d.runCurrent()
	if d.app.runningSession != s.id || s.runID == "" {
		t.Fatalf("single run not started")
	}
}
