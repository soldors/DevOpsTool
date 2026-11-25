package main

// ui_v33_shell_compact_windows_test.go · v33 D33-01 紧凑交互（D3611–D3615）
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// v33hasAction 检查动作是否出现在命中表且矩形落在客户区内。
func v33hasAction(t *testing.T, d *nativeWindow, kind string) wapi.RECT {
	t.Helper()
	c := d.layout.client
	for _, region := range d.hits.regions {
		r, ok := region, true
		if !ok || r.action.kind != kind {
			continue
		}
		if r.rect.Right <= r.rect.Left || r.rect.Bottom <= r.rect.Top {
			t.Fatalf("%s rect degenerate: %+v", kind, r.rect)
		}
		if r.rect.Left < c.Left-1 || r.rect.Top < c.Top-1 || r.rect.Right > c.Right+1 || r.rect.Bottom > c.Bottom+1 {
			t.Fatalf("%s outside client: %+v vs %+v", kind, r.rect, c)
		}
		return r.rect
	}
	t.Fatalf("%s not reachable", kind)
	return wapi.RECT{}
}

func v33compactWin(t *testing.T, w, h int32) (*nativeWindow, uintptr) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme)}
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.result = &resultSnapshot{status: statusDone, runID: "R",
		columns: []column{{key: "id", label: "ID"}, {key: "name", label: "名称"}},
		rows:    []cellRow{{"id": "1", "name": "甲"}, {"id": "2", "name": "乙"}}}
	s.result.nulls = []map[string]bool{{}, {}}
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: h})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	return d, dc
}

// D3611: 760x560 最小窗口下主按钮实际可达。
func TestV33Compact760Reachable(t *testing.T) {
	d, dc := v33compactWin(t, 760, 560)
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	for _, kind := range []string{"run", "export", "filter", "result-grid", "tab-new", "theme"} {
		v33hasAction(t, d, kind)
	}
	if !d.layout.compact {
		t.Fatalf("760 should be compact")
	}
}

// D3612: 1000x720 下主按钮可达（紧凑阈值边界）。
func TestV33Compact1000Reachable(t *testing.T) {
	d, dc := v33compactWin(t, 1000, 720)
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	for _, kind := range []string{"run", "export", "filter", "result-grid", "sql-target-info"} {
		v33hasAction(t, d, kind)
	}
}

// D3613: 详情展开时主按钮仍可达（编辑区收窄后）。
func TestV33DetailExpandedReachable(t *testing.T) {
	d, dc := v33compactWin(t, 1000, 720)
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.object, s.objectAsset = "sales.orders", "orders-prod"
	d.app.inspector = true
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1000, Bottom: 720})
	d.paintFrame(dc, d.layout.client, false)
	for _, kind := range []string{"run", "export", "filter", "result-grid"} {
		v33hasAction(t, d, kind)
	}
	if d.layout.editor.Right > d.layout.inspector.Left+1 {
		t.Fatalf("editor overlaps inspector")
	}
}

// D3614: 长标签溢出时页签与关闭按钮仍可达且不越界。
func TestV33LongLabelOverflow(t *testing.T) {
	d, dc := v33compactWin(t, 1000, 720)
	defer freeDC(0, dc)
	d.app.sessions[0].name = strings.Repeat("超长查询名称", 12)
	d.paintFrame(dc, d.layout.client, false)
	tab := v33hasAction(t, d, "tab")
	if tab.Right > d.layout.client.Right+1 {
		t.Fatalf("tab overflows client: %+v", tab)
	}
	v33hasAction(t, d, "tab-close")
	v33hasAction(t, d, "tab-new")
}

// D3615: 失去分栏捕获后主按钮仍可达，恢复调整能力。
func TestV33SplitterCaptureLossReachable(t *testing.T) {
	d, dc := v33compactWin(t, 1000, 720)
	defer freeDC(0, dc)
	d.splitterCaptured = true
	d.dragSplit = true
	d.endSplitDrag()
	if d.dragSplit || d.splitterCaptured {
		t.Fatalf("capture state not reset")
	}
	d.paintFrame(dc, d.layout.client, false)
	v33hasAction(t, d, "splitter")
	for _, kind := range []string{"run", "export", "result-grid"} {
		v33hasAction(t, d, kind)
	}
	// 键盘仍可调整分栏
	before := d.app.resultsHeightRatio
	d.hits.reset()
	d.hits.addFocus(d.layout.splitter, act("splitter", "", 0), "分栏")
	d.focusIndex = 0
	d.onKeyDown(vkUp)
	if d.app.resultsHeightRatio == before {
		t.Fatalf("splitter not adjustable after capture loss")
	}
}

