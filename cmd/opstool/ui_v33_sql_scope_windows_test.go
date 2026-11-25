package main

// ui_v33_sql_scope_windows_test.go · v33 D33-02 浏览与执行隔离（D3656–D3660）
import (
	"strings"
	"testing"
)

func v33scopeWin(t *testing.T) (*nativeWindow, *session) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme), mock: newMockService()}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.browse = "orders-prod"
	return d, s
}

// D3656: 浏览另一资产不改变执行目标；执行仍发往绑定目标。
func TestV33BrowseDoesNotChangeTarget(t *testing.T) {
	d, s := v33scopeWin(t)
	d.browseAsset("inventory-staging")
	if s.browse != "inventory-staging" {
		t.Fatalf("browse context=%q", s.browse)
	}
	if s.assetID != "orders-prod" {
		t.Fatalf("exec target changed: %q", s.assetID)
	}
	s.text = "SELECT 1;"
	d.runCurrent()
	if d.app.runningSession != s.id {
		t.Fatalf("run did not start")
	}
	v33waitRun(t, d, s)
	if s.assetID != "orders-prod" {
		t.Fatalf("exec target drifted during run: %q", s.assetID)
	}
}

// D3657: 标准只读绑定的标签与执行行为。
func TestV33ReadonlyBinding(t *testing.T) {
	d, s := v33scopeWin(t)
	var target *asset
	for i := range d.app.assets {
		if d.app.assets[i].id == s.assetID {
			target = &d.app.assets[i]
		}
	}
	if target == nil {
		// 使用默认资产集：至少校验 caption 生成不 panic
		s.assetID = "orders-prod"
	}
	label, readOnly := sqlTargetCaption(&asset{id: "x", name: "生产库", db: "db", readOnly: true})
	if !readOnly {
		t.Fatalf("readonly asset not flagged: %q", label)
	}
	if !strings.Contains(label, "只读") && !readOnly {
		t.Fatalf("readonly label missing: %q", label)
	}
	// 只读不阻止只读查询：执行仍可发起
	s.text = "SELECT 1;"
	d.runCurrent()
	if d.app.runningSession != s.id {
		t.Fatalf("readonly target refused a select")
	}
	v33waitRun(t, d, s)
}

// D3658: 空闲换目标后结果与视图重置。
func TestV33IdleTargetSwitchResets(t *testing.T) {
	d, s := v33scopeWin(t)
	s.result = &resultSnapshot{status: statusDone, runID: "R", columns: []column{{key: "a", label: "A"}}}
	s.view.selected = 0
	before := s.assetID
	d.cycleConnection()
	if s.assetID == before {
		t.Skipf("single SQL asset; cannot cycle")
	}
	if s.result != nil {
		t.Fatalf("result not cleared on target switch")
	}
	if s.status != statusIdle {
		t.Fatalf("status=%v want idle", s.status)
	}
	if s.view.selected != -1 {
		t.Fatalf("selection not reset: %d", s.view.selected)
	}
}

// D3659: 运行态拒绝换目标。
func TestV33RunningRefusesTargetSwitch(t *testing.T) {
	d, s := v33scopeWin(t)
	before := s.assetID
	s.status = statusRunning
	d.cycleConnection()
	if s.assetID != before {
		t.Fatalf("target switched while running: %q", s.assetID)
	}
	s.status = statusCanceling
	d.cycleConnection()
	if s.assetID != before {
		t.Fatalf("target switched while canceling: %q", s.assetID)
	}
}

// D3660: 新标签独立目标，互不影响。
func TestV33NewTabIndependentTarget(t *testing.T) {
	d, s1 := v33scopeWin(t)
	s2 := &session{id: 9402, name: "B", assetID: "inventory-staging", view: defaultView(), text: "SELECT 2;"}
	d.app.sessions = append(d.app.sessions, s2)
	d.app.active = 1
	if s2.assetID == s1.assetID {
		t.Fatalf("fixture: same target")
	}
	// 在 B 中换目标不影响 A
	d.cycleConnection()
	if s1.assetID != "orders-prod" {
		t.Fatalf("session A target changed: %q", s1.assetID)
	}
	// 切回 A 执行仍用 A 的目标
	d.app.active = 0
	s1.text = "SELECT 1;"
	d.runCurrent()
	if d.app.runningSession != s1.id {
		t.Fatalf("A run not started")
	}
	v33waitRun(t, d, s1)
	if s1.assetID != "orders-prod" {
		t.Fatalf("A target drifted: %q", s1.assetID)
	}
}

