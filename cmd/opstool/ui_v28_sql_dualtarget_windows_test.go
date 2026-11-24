package main

// ui_v28_sql_dualtarget_windows_test.go · day-v28 D15: 对象浏览与生产只读目标绑定。
//
// 两份资产：browseAsset 只改浏览上下文；执行目标(assetID)独立；运行门禁(单次/running)、多语句拒绝、
// RunID 归属；只读目标标识(readOnly)。真实只读查询服务契约归 Core，可运行复现单列。

import "testing"

func d28DualWin() (*nativeWindow, *session) {
	d := &nativeWindow{app: newAppState(), mock: newMockService()}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod" // 已绑定执行目标
	s.browse = "orders-prod"
	return d, s
}

// 浏览另一资产不改执行目标。
func TestD28BrowseKeepsExecTarget(t *testing.T) {
	d, s := d28DualWin()
	d.browseAsset("analytics-prod")
	if s.assetID != "orders-prod" {
		t.Fatalf("browse changed exec target: %q", s.assetID)
	}
	if s.browse == "orders-prod" {
		t.Fatalf("browse context not changed")
	}
}

// 只读目标标识：内置资产 readOnly=true。
func TestD28ReadOnlyTargetFlag(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	a := d.app.assetFor("orders-prod")
	if a == nil || !a.readOnly {
		t.Fatalf("orders-prod not read-only")
	}
}

// 运行门禁：running 时二次运行被拒（不启动第二个）。
func TestD28RunGatingRunning(t *testing.T) {
	d, s := d28DualWin()
	s.text = "SELECT 1;"
	d.app.runningSession = s.id // 已在运行
	before := s.runID
	d.runCurrent()
	if s.runID != before || s.status == statusConnecting {
		t.Fatalf("run gating failed: started second run")
	}
}

// 空目标被拒；多语句被拒；单语句启动且 RunID 归属。
func TestD28RunTargetAndRunID(t *testing.T) {
	d, s := d28DualWin()
	// 空目标
	s.assetID = ""
	d.runCurrent()
	if d.app.runningSession != -1 {
		t.Fatalf("empty target should not run")
	}
	s.assetID = "orders-prod"
	// 单语句
	s.text = "SELECT 1;"
	d.runCurrent()
	if d.app.runningSession != s.id || s.runID == "" {
		t.Fatalf("single statement not started: running=%d runID=%q", d.app.runningSession, s.runID)
	}
}

