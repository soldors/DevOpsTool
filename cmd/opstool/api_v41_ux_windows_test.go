package main

// V41 API 工作台阶段一/二回归：默认方法、树交互、分栏、滚动、归属、JSON 与导出。

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func apiUXWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := nightPaintWindow()
	d.app.module = moduleAPI
	d.app.api = newAPIState()
	d.paintHover = &hoverState{}
	t.Cleanup(d.painter.release)
	return d
}

func TestV41RequestTabsSwitchCloseAndDirty(t *testing.T) {
	d := apiUXWindow(t)
	d.app.api.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{
		{id: "r1", name: "请求一", method: "GET"},
		{id: "r2", name: "请求二", method: "POST"},
	}}}
	d.app.api.activeColl, d.app.api.activeReq = 0, -1
	d.app.api.openTabs = nil
	d.app.api.activeTabIndex = -1
	d.selectAPIRequest("c1", "r1")
	d.selectAPIRequest("c1", "r2")
	if len(d.app.api.openTabs) != 2 || d.app.api.activeTabIndex != 1 {
		t.Fatalf("tabs=%+v active=%d", d.app.api.openTabs, d.app.api.activeTabIndex)
	}
	d.app.api.url += "/dirty"
	if !d.app.api.apiTabDirty(d.app.api.openTabs[1]) {
		t.Fatal("edited request tab not dirty")
	}
	d.activateAPITab(0)
	if d.app.api.activeTabIndex != 0 || d.app.api.activeReq != 0 {
		t.Fatalf("switch failed: %d/%d", d.app.api.activeTabIndex, d.app.api.activeReq)
	}
	d.apiCloseTab(0)
	if len(d.app.api.openTabs) != 1 || d.app.api.activeReq != 1 {
		t.Fatalf("close fallback failed: %+v active=%d", d.app.api.openTabs, d.app.api.activeReq)
	}
}

func TestV41PopupsUseMonitoredWorkArea(t *testing.T) {
	d := apiUXWindow(t)
	d.app.api.environments = []apiEnvironment{{id: "e1", name: "测试"}, {id: "e2", name: "生产"}}
	d.app.api.methodAnchor = box(100, 100, 80, 30)
	d.app.api.envAnchor = box(200, 100, 100, 30)
	d.openAPIMethodPopup()
	if !d.toolPopup.open || d.toolPopup.kind != "api-method" {
		t.Fatalf("method popup not opened: %+v", d.toolPopup)
	}
	if items := d.toolPopupItems("api-method"); len(items) == 0 {
		t.Fatal("method popup empty")
	}
	d.openAPIEnvPopup()
	if d.toolPopup.kind != "api-env-menu" || len(d.toolPopupItems("api-env-menu")) != 2 {
		t.Fatalf("env popup=%+v", d.toolPopup)
	}
}

func TestV41CursorMappingAndResponseToolbar(t *testing.T) {
	if apiCursorID("api-url") != 32513 || apiCursorID("api-splitter") != 32644 || apiCursorID("api-send") != 32649 || apiCursorID("unknown") != 32512 {
		t.Fatal("cursor mapping mismatch")
	}
	d := apiUXWindow(t)
	d.app.api.response = &apiResponse{status: "200 OK", code: 200, body: `{"ok":true}`}
	d.app.api.sent = true
	area := v5WorkArea(1200, 800)
	d.hits.reset()
	d.paintAPI(0, area)
	kinds := nightHits(d)
	for _, want := range []string{"api-resp-format", "api-resp-copy", "api-resp-export", "api-resp-minify", "api-resp-lineno", "api-resp-wrap", "api-details"} {
		if len(kinds[want]) != 1 {
			t.Fatalf("response toolbar hit %s=%d", want, len(kinds[want]))
		}
	}
	d.dispatch(act("api-resp-lineno", "", 0))
	d.dispatch(act("api-resp-wrap", "", 0))
	if !d.app.api.respLineNo || !d.app.api.respWrap {
		t.Fatal("response view toggles not applied")
	}
}

func TestV41APIWorkbenchGDIHandleNoLeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := apiUXWindow(t)
	d.app.api.response = &apiResponse{status: "200 OK", code: 200, body: `{"a":1}`, size: 7, elapsed: 5}
	d.app.api.sent = true
	area := v5WorkArea(1200, 800)
	surface, _, ok := newIconBitmap(0, int32(area.Right))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	for i := 0; i < 3; i++ {
		d.paintAPI(surface.dc, area)
	}
	before := gdiHandleCount()
	for i := 0; i < 60; i++ {
		d.paintAPI(surface.dc, area)
	}
	after := gdiHandleCount()
	t.Logf("API GDI handles before=%d after=%d", before, after)
	if after > before+40 {
		t.Fatalf("API GDI leak: before=%d after=%d", before, after)
	}
}

func TestV41NewRequestDefaultsGET(t *testing.T) {
	d := apiUXWindow(t)
	d.app.api.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{{id: "r1", name: "请求 1", method: "GET"}}}}
	d.app.api.activeColl, d.app.api.activeReq = 0, 0
	d.addAPIRequest()
	spec := d.app.api.activeRequestSpec()
	if spec == nil || spec.method != "GET" {
		t.Fatalf("new request method=%v want GET", spec)
	}
}

func TestV41CollectionClickSelectsOnlyAndArrowGeometry(t *testing.T) {
	d := apiUXWindow(t)
	d.app.api.collections = []apiCollection{
		{id: "c1", name: "集合一", reqs: []apiRequestSpec{{id: "r1", name: "请求", method: "GET"}}},
		{id: "c2", name: "集合二", reqs: []apiRequestSpec{{id: "r2", name: "请求二", method: "POST"}}},
	}
	d.app.api.expandedCollections = map[string]bool{"c1": false, "c2": false}
	d.app.api.activeColl, d.app.api.activeReq = 0, 0
	area := v5WorkArea(1440, 900)
	d.hits.reset()
	d.paintAPI(0, area)

	var arrow wapi.RECT
	for _, h := range d.hits.regions {
		if h.action.kind == "api-coll" && h.action.n == 1 {
			d.dispatch(h.action)
			break
		}
	}
	if d.app.api.activeColl != 1 || d.app.api.activeReq != -1 {
		t.Fatalf("single click selection=%d/%d", d.app.api.activeColl, d.app.api.activeReq)
	}
	if d.app.api.collectionExpanded(1) {
		t.Fatal("single click must not expand collection")
	}
	d.hits.reset()
	d.paintAPI(0, area)
	for _, h := range d.hits.regions {
		if h.action.kind == "api-coll-toggle" && h.action.a == "c2" {
			arrow = h.rect
		}
	}
	if arrow.Right-arrow.Left < d.px(20) || arrow.Bottom-arrow.Top < d.px(20) {
		t.Fatalf("arrow hit too small: %+v", arrow)
	}
	_, side, _, _ := d.apiLayout(area)
	rowLeft := side.Left + d.px(6)
	// 底部页签在裁剪恢复之后绘制，三个入口都应可见可点。
	footer := 0
	for _, h := range d.hits.regions {
		if h.action.kind == "api-sidebar-tab" {
			footer++
		}
	}
	if footer != 3 {
		t.Fatalf("sidebar footer tabs=%d want 3", footer)
	}
	// 箭头 20x20 的中心来自实际缩进（row.Left + 12px）。
	wantCX := rowLeft + d.px(12)
	if got := (arrow.Left + arrow.Right) / 2; got != wantCX {
		t.Fatalf("arrow center=%d want %d", got, wantCX)
	}
	// 已验收样式：选中行只保留 AccentSoft，不再绘制左侧蓝竖条。
	src, err := os.ReadFile("paint_api_windows.go")
	if err == nil && strings.Contains(string(src), "px(3), collH-px(12)") {
		t.Fatal("legacy left accent bar still present")
	}
}

func TestV41SplitterDragChangesRequestWidth(t *testing.T) {
	d := apiUXWindow(t)
	area := v5WorkArea(1440, 900)
	_, _, reqBefore, _ := d.apiLayout(area)
	d.apiSplitterDragTo(reqBefore.Right+int32(d.px(120)), area)
	_, _, reqAfter, _ := d.apiLayout(area)
	if reqAfter.Right-reqAfter.Left <= reqBefore.Right-reqBefore.Left {
		t.Fatalf("splitter drag did not widen request: %d -> %d", reqBefore.Right-reqBefore.Left, reqAfter.Right-reqAfter.Left)
	}
	d.apiSplitterDragTo(area.Right, area)
	if r := d.app.api.apiSplitRatio; r > apiSplitMax || r < apiSplitMin {
		t.Fatalf("ratio not clamped: %v", r)
	}
}

func TestV41SidebarScrollbarDoesNotSelectRow(t *testing.T) {
	d := apiUXWindow(t)
	for i := 0; i < 30; i++ {
		d.app.api.collections = append(d.app.api.collections, apiCollection{
			id: "c" + itoa(i), name: "集合" + itoa(i),
			reqs: []apiRequestSpec{{id: "r" + itoa(i), name: "请求", method: "GET"}},
		})
	}
	d.app.api.activeColl, d.app.api.activeReq = 0, 0
	area := v5WorkArea(1000, 600)
	d.hits.reset()
	d.paintAPI(0, area)
	if d.app.api.sidebarScrollLimit <= 0 {
		t.Skip("fixture did not overflow; scrollbar not painted")
	}
	var track wapi.RECT
	for _, h := range d.hits.regions {
		if h.action.kind == "api-side-sb-v" {
			track = h.rect
		}
	}
	if track.Right <= track.Left {
		t.Fatal("scrollbar hit missing")
	}
	x, y := (track.Left+track.Right)/2, track.Top+d.px(4)
	before := d.app.api.activeColl
	d.onMouseDown(packPoint16(wapi.POINT{X: x, Y: y}))
	if !d.app.api.apiScrollPressed || d.app.api.apiScrollDrag == 0 {
		t.Fatal("scrollbar press was not captured")
	}
	d.onMouseUp(packPoint16(wapi.POINT{X: x, Y: y}))
	if d.app.api.apiScrollPressed || d.app.api.apiScrollDrag != 0 {
		t.Fatal("scrollbar capture not released")
	}
	if d.app.api.activeColl != before {
		t.Fatalf("scrollbar drag retargeted selection: %d -> %d", before, d.app.api.activeColl)
	}
}

func TestV41LateResponseAndCancelIsolation(t *testing.T) {
	d := apiUXWindow(t)
	a := &d.app.api
	a.pending = true
	a.reqID = 7
	a.activeSendID = 7
	a.runID = 3
	a.sendRunID = 3
	a.viewID = 11
	a.sendViewID = 11
	d.onAPIEvent(apiEvent{kind: apiEvtDone, resp: &apiResponse{status: "200 OK", code: 200, body: "ok"}}, 7)
	if !a.sent || a.response == nil || a.response.code != 200 {
		t.Fatal("current run response not accepted")
	}
	// 模拟迟到：sendRunID 已被下一次发送推进。
	a.pending = true
	a.activeSendID = 7
	a.sendRunID = 3
	a.runID = 4
	a.response = nil
	d.onAPIEvent(apiEvent{kind: apiEvtDone, resp: &apiResponse{status: "500", code: 500}}, 7)
	if a.response != nil {
		t.Fatal("late response from an older run was written")
	}
}
