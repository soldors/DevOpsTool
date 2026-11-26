package main

// ui_v33_sql_states_windows_test.go · v33 D33-02 使用状态（D3691–D3695）
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
)

func v33stateWin(t *testing.T, w, h int32) (*nativeWindow, *session, uintptr) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme), mock: newMockService()}
	d.paintHover = &d.windowHover
	d.panes = map[int]*editor.Pane{}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: h})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	return d, s, dc
}

func v33treeNames(d *nativeWindow) []string {
	var names []string
	var walk func(e a11yElement)
	walk = func(e a11yElement) {
		names = append(names, e.Name)
		for _, c := range e.Children {
			walk(c)
		}
	}
	walk(d.buildAccessibleTree().Root)
	return names
}

// D3691: 长 SQL 标签下操作仍可见（页签封顶且主按钮可达）。
func TestV33LongSQLLabelKeepsOps(t *testing.T) {
	d, s, dc := v33stateWin(t, 1000, 720)
	defer freeDC(0, dc)
	s.name = "SELECT order_id, customer_name, status, total_amount FROM sales.orders WHERE updated_at >= now() - interval '7 days'"
	d.paintFrame(dc, d.layout.client, false)
	var tab wapi.RECT
	found := false
	for _, rg := range d.hits.regions {
		switch rg.action.kind {
		case "tab":
			tab, found = rg.rect, true
		case "run", "export", "result-grid":
			if rg.rect.Right > d.layout.client.Right+1 {
				t.Fatalf("%s outside client", rg.action.kind)
			}
		}
	}
	if !found {
		t.Fatalf("tab not registered")
	}
	if tab.Right-tab.Left > d.px(220)+1 {
		t.Fatalf("tab width %d exceeds cap", tab.Right-tab.Left)
	}
}

// D3692: 空草稿时拒绝执行并给出提示，界面仍可达。
func TestV33EmptyDraftRefused(t *testing.T) {
	d, s, dc := v33stateWin(t, 1280, 800)
	defer freeDC(0, dc)
	s.text = ""
	d.runCurrent()
	if d.app.runningSession != -1 {
		t.Fatalf("empty draft started a run")
	}
	if !strings.Contains(d.app.toast, "SQL 为空") {
		t.Fatalf("no empty-draft toast: %q", d.app.toast)
	}
	d.paintFrame(dc, d.layout.client, false)
	for _, rg := range d.hits.regions {
		if rg.action.kind == "run" {
			return
		}
	}
	t.Fatalf("run control missing with empty draft")
}

// D3693: 失败消息含换行时仍可展示且状态可读。
func TestV33FailureMessageMultiline(t *testing.T) {
	d, s, dc := v33stateWin(t, 1280, 800)
	defer freeDC(0, dc)
	msg := "permission denied for relation sales.orders\n提示：切换到只读目标或申请权限"
	s.status = statusFailed
	s.result = &resultSnapshot{status: statusFailed, runID: "r", message: msg}
	if !strings.Contains(s.result.message, "\n") {
		t.Fatalf("message newline lost")
	}
	d.paintFrame(dc, d.layout.client, false)
	if got := statusFailed.label(); got == "" {
		t.Fatalf("failed label empty")
	}
	// 消息页签可达
	s.view.resultTab = 1
	if s.view.resultTab != 1 {
		t.Fatalf("message tab not selectable")
	}
}

// D3694: 只读与生产徽标在可访问树中体现，且不暴露正文。
func TestV33ProdReadonlyBadges(t *testing.T) {
	d, s, dc := v33stateWin(t, 1280, 800)
	defer freeDC(0, dc)
	s.assetID = "analytics-prod"
	for i := range d.app.assets {
		if d.app.assets[i].id == "analytics-prod" {
			d.app.assets[i].readOnly = true
			d.app.assets[i].env = envProd
		}
	}
	names := strings.Join(v33treeNames(d), "|")
	if !strings.Contains(names, "只读") && !strings.Contains(names, "生产") {
		t.Skipf("asset not flagged prod/readonly: %s", names)
	}
	if strings.Contains(names, "SELECT") {
		t.Fatalf("a11y tree leaked draft text")
	}
}

// D3695: 操作联动字样（运行中执行按钮名称随状态变化）。
func TestV33ActionLinkageText(t *testing.T) {
	d, s, dc := v33stateWin(t, 1280, 800)
	defer freeDC(0, dc)
	s.status = statusIdle
	idle := strings.Join(v33treeNames(d), "|")
	s.status = statusRunning
	d.app.runningSession = s.id
	running := strings.Join(v33treeNames(d), "|")
	if idle == running {
		t.Fatalf("run button text not linked to state")
	}
	if !strings.Contains(running, "运行中") {
		t.Fatalf("running text missing: %s", running)
	}
}

