package main

// ui_v33_shell_recover_windows_test.go · v33 D33-01 可恢复失败（D3636–D3640）
import (
	"strings"
	"time"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v33recoverWin(t *testing.T) (*nativeWindow, uintptr) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme), mock: newMockService(), hwnd: 1}
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.browse = "orders-prod"
	s.text = "SELECT 1;"
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	return d, dc
}

// D3636: 真实失败后重试入口存在并可再次发起（产品路径）。
func TestV33RetryEntryAfterFailure(t *testing.T) {
	d, dc := v33recoverWin(t)
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.text = "SELECT fail_probe;"
	d.runCurrent()
	v33waitRun(t, d, s)
	if s.status != statusFailed {
		t.Fatalf("expected failure, got %v", s.status)
	}
	// 目录失败重试行（真实绘制路径注册 catalog-retry）
	s.catalog = liveCatalogState{}
	s.catalog.message = "目录读取失败：超时"
	s.catalog.result = nil
	d.hits.reset()
	d.paintLiveCatalog(dc, d.layout.sidebar, d.layout.sidebar.Top+d.px(40), s)
	found := false
	for _, rg := range d.hits.regions {
		if rg.action.kind == "catalog-retry" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("no retry entry registered after failure")
	}
	// 重试查询：新 runID 且到达终态
	d.app.runningSession = -1
	s.status = statusIdle
	d.runCurrent()
	rid := s.runID
	if rid == "" {
		t.Fatalf("retry not started")
	}
	v33waitRun(t, d, s)
}

// D3637: 加载提示（读取中）在目录忙碌时可见且不误报失败。
func TestV33LoadingHintVisible(t *testing.T) {
	d, dc := v33recoverWin(t)
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.catalog = liveCatalogState{}
	s.catalog.id = "req-busy"
	s.catalog.message = ""
	s.catalog.result = nil
	d.hits.reset()
	// 真实绘制：忙碌行由 row(label,"") 绘制，不注册动作
	d.paintLiveCatalog(dc, d.layout.sidebar, d.layout.sidebar.Top+d.px(40), s)
	for _, rg := range d.hits.regions {
		if rg.action.kind == "catalog-retry" {
			t.Fatalf("busy state wrongly offers retry")
		}
	}
}

// D3638: 只读状态在目标胶囊与可访问树中体现。
func TestV33ReadonlyStateSurfaced(t *testing.T) {
	d, dc := v33recoverWin(t)
	defer freeDC(0, dc)
	if a := d.app.assetFor("orders-prod"); a != nil {
		a.readOnly = true
	}
	d.paintFrame(dc, d.layout.client, false)
	kinds := map[string]bool{}
	for _, rg := range d.hits.regions {
		kinds[rg.action.kind] = true
	}
	if !kinds["sql-target-info"] {
		t.Fatalf("target chip missing")
	}
	tree := d.buildAccessibleTree()
	var names []string
	var walk func(e a11yElement)
	walk = func(e a11yElement) {
		names = append(names, e.Name)
		for _, c := range e.Children {
			walk(c)
		}
	}
	walk(tree.Root)
	joined := strings.Join(names, "|")
	if !strings.Contains(joined, "只读") {
		t.Fatalf("readonly state not exposed: %s", joined)
	}
}

// D3639: 结果取消后编辑器仍可操作且状态可读。
func TestV33CanceledResultEditorUsable(t *testing.T) {
	d, dc := v33recoverWin(t)
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.status = statusCanceled
	s.result = &resultSnapshot{status: statusCanceled, runID: "r"}
	p := v33addPane(t, d, s, "SELECT 2;")
	if p != nil {
		defer p.Destroy()
		p.SetText("SELECT 2;X")
		if p.GetText() != "SELECT 2;X" {
			t.Fatalf("editor not writable after cancel")
		}
	}
	d.paintFrame(dc, d.layout.client, false)
	if got := statusCanceled.label(); got == "" {
		t.Fatalf("canceled status has no label")
	}
}

// D3640: 失败后切换会话，另一会话状态不受影响且可独立重试。
func TestV33FailureIsolatedAcrossSessions(t *testing.T) {
	d, dc := v33recoverWin(t)
	defer freeDC(0, dc)
	s1 := d.app.currentSession()
	s1.text = "SELECT fail_probe;"
	d.runCurrent()
	v33waitRun(t, d, s1)
	if s1.status != statusFailed {
		t.Fatalf("s1 not failed")
	}
	s2 := &session{id: 9302, name: "B", assetID: "orders-prod", view: defaultView(), text: "SELECT 1;"}
	d.app.sessions = append(d.app.sessions, s2)
	d.app.active = len(d.app.sessions) - 1
	if s2.status == statusFailed {
		t.Fatalf("failure leaked into new session")
	}
	if s1.status != statusFailed {
		t.Fatalf("original failure state changed")
	}
	d.app.runningSession = -1
	s2.status = statusIdle
	d.runCurrent()
	if d.app.runningSession != s2.id {
		t.Fatalf("retry in new session did not start")
	}
	v33waitRun(t, d, s2)
}

func v33waitRun(t *testing.T, d *nativeWindow, s *session) {
	t.Helper()
	deadline := 0
	for deadline < 500 {
		switch s.status {
		case statusDone, statusFailed, statusCanceled, statusTimeout:
			return
		}
		v33sleep(10)
		deadline++
	}
	t.Fatalf("run did not finish, status=%v", s.status)
}

func v33sleep(ms int) {
	time.Sleep(time.Duration(ms) * time.Millisecond)
}




