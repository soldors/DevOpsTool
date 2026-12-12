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
	// 统一工作区后，元数据与工具栏同处响应 Tab 行：常规宽度（1200）按核心优先 +
	// ··· 溢出，宽窗口（1600）展示全部 7 项。
	area := v5WorkArea(1200, 800)
	d.hits.reset()
	d.paintAPI(0, area)
	kinds := nightHits(d)
	for _, want := range []string{"api-resp-find-open", "api-resp-copy", "api-details"} {
		if len(kinds[want]) != 1 {
			t.Fatalf("response toolbar 核心项 %s=%d", want, len(kinds[want]))
		}
	}
	// 详情抽屉展开后响应区进一步变窄：次要操作折叠为 ··· 溢出菜单。
	d.app.api.detailsOpen = true
	d.hits.reset()
	d.paintAPI(0, v5WorkArea(1200, 800))
	if n := len(nightHits(d)["api-resp-overflow"]); n != 1 {
		t.Fatalf("详情抽屉展开后应出现溢出菜单 ···，实得 %d", n)
	}
	d.app.api.detailsOpen = false
	wideArea := v5WorkArea(1600, 900)
	d.hits.reset()
	d.paintAPI(0, wideArea)
	wideHits := nightHits(d)
	for _, want := range []string{"api-resp-format", "api-resp-copy", "api-resp-export", "api-resp-minify", "api-resp-lineno", "api-resp-wrap", "api-details"} {
		if len(wideHits[want]) != 1 {
			t.Fatalf("宽窗口 response toolbar hit %s=%d", want, len(wideHits[want]))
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

func TestV41SidebarHeaderAndFooterAlignment(t *testing.T) {
	d := apiUXWindow(t)
	area := v5WorkArea(1440, 900)
	d.hits.reset()
	d.paintAPI(0, area)
	hits := nightHits(d)
	if len(hits["api-new-menu"]) != 1 || len(hits["api-sidebar-refresh"]) != 1 {
		t.Fatalf("header icons refresh=%d new=%d", len(hits["api-sidebar-refresh"]), len(hits["api-new-menu"]))
	}
	if len(hits["api-coll-new"]) != 0 || len(hits["api-req-new"]) != 0 {
		t.Fatal("header still exposes duplicate plus buttons")
	}
	if len(hits["api-env"]) != 0 {
		t.Fatal("sidebar still exposes duplicate environment select")
	}
	d.dispatch(act("api-new-menu", "", 0))
	if !d.explorerMenu.open || len(d.explorerMenu.items) != 2 || d.explorerMenu.items[0].icon != menuIconPlus || d.explorerMenu.items[1].icon != menuIconFolder {
		t.Fatalf("new menu=%+v", d.explorerMenu)
	}
	beforeCollections := len(d.app.api.collections)
	d.explorerMenuChoose(1) // 新建集合
	if len(d.app.api.collections) != beforeCollections+1 {
		t.Fatalf("new collection menu did not create: %d -> %d", beforeCollections, len(d.app.api.collections))
	}
	_, side, _, _ := d.apiLayout(area)
	var tabs []wapi.RECT
	for _, h := range d.hits.regions {
		if h.action.kind == "api-sidebar-tab" {
			tabs = append(tabs, h.rect)
		}
	}
	if len(tabs) != 3 {
		t.Fatalf("capsule tabs=%d", len(tabs))
	}
	for i := 1; i < len(tabs); i++ {
		if tabs[i].Left < tabs[i-1].Right {
			t.Fatalf("capsule tabs overlap: %+v", tabs)
		}
	}
	if tabs[0].Bottom > side.Bottom || tabs[0].Top < side.Bottom-d.px(v4TabbarPadV*2+v4TabBtnH) {
		t.Fatalf("capsule tab outside footer: %+v", tabs[0])
	}
}

func TestV41RightSideSpacing(t *testing.T) {
	d := apiUXWindow(t)
	d.app.api.response = &apiResponse{status: "200 OK", code: 200, body: `{"ok":true}`}
	d.app.api.sent = true
	area := v5WorkArea(1440, 900)
	d.hits.reset()
	d.paintAPI(0, area)
	var auth, tab, format wapi.RECT
	for _, h := range d.hits.regions {
		switch h.action.kind {
		case "api-auth":
			auth = h.rect
		case "api-resptab":
			if h.action.n == 0 {
				tab = h.rect
			}
		case "api-resp-format":
			format = h.rect
		}
	}
	if auth.Right <= auth.Left || auth.Right-auth.Left < d.px(96) {
		t.Fatalf("auth dropdown too narrow: %+v", auth)
	}
	if tab.Right <= tab.Left || format.Right <= format.Left {
		t.Fatalf("response tab/toolbar missing: tab=%+v format=%+v", tab, format)
	}
	if tab.Top != format.Top || tab.Bottom != format.Bottom {
		t.Fatalf("response toolbar not on tab row: tab=%+v format=%+v", tab, format)
	}
	if tab.Right > format.Left {
		t.Fatalf("response tab overlaps toolbar: tab=%+v format=%+v", tab, format)
	}
}

func TestV41SelectedCollectionCapsulePixels(t *testing.T) {
	d := apiUXWindow(t)
	d.app.api.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{{id: "r1", name: "请求", method: "GET"}}}}
	d.app.api.activeColl, d.app.api.activeReq = 0, -1
	d.app.api.expandedCollections = map[string]bool{"c1": false}
	_, side, _, _ := d.apiLayout(v5WorkArea(1440, 900))
	edge := max(side.Right-side.Left, side.Bottom-side.Top)
	surface, pixels, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.paintAPISidebar(surface.dc, box(0, 0, side.Right-side.Left, side.Bottom-side.Top))
	rowY := d.px(v4HeaderH+v4SearchPadV+v4SearchH+v4SearchPadV+v4ContentPadTop) + d.px(v4TreeRowH)/2
	x := d.px(v4ContentPadH) + d.px(3)
	if got, want := pixels[rowY*edge+x]&0xffffff, lightTheme.AccentSoft&0xffffff; got != want {
		t.Fatalf("selected capsule pixel=%06X want=%06X", got, want)
	}
	if got := pixels[rowY*edge+d.px(v4ContentPadH)-2] & 0xffffff; got == lightTheme.Accent&0xffffff {
		t.Fatal("legacy left accent bar still painted")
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
	// 命中区以 SQL 树缩进后的实际 chevron 中心为基准。
	wantCX := side.Left + d.px(v4ContentPadH) + d.px(8) + d.px(7)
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
	reqBefore, _, _ := d.apiPaneRects(area)
	d.apiSplitterDragTo(reqBefore.Right+int32(d.px(120)), area)
	reqAfter, _, _ := d.apiPaneRects(area)
	if reqAfter.Right-reqAfter.Left <= reqBefore.Right-reqBefore.Left {
		t.Fatalf("splitter drag did not widen request: %d -> %d", reqBefore.Right-reqBefore.Left, reqAfter.Right-reqAfter.Left)
	}
	d.apiSplitterDragTo(area.Right, area)
	if r := d.app.api.apiSplitRatio; r > apiSplitMax || r < apiSplitMin {
		t.Fatalf("ratio not clamped: %v", r)
	}
}

func TestV41APISidebarResize(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	d := apiUXWindow(t)
	d.layout = d.computeLayout(box(0, 0, 1200, 800))
	area := d.layout.workArea
	d.paintAPI(0, area)
	_, before, _, _ := d.apiLayout(area)
	var sash wapi.RECT
	for _, hit := range d.hits.regions {
		if hit.action.kind == "api-sidebar-resize" {
			sash = hit.rect
			break
		}
	}
	if sash == (wapi.RECT{}) {
		t.Fatal("API sidebar resize hit missing")
	}
	x, y := (sash.Left+sash.Right)/2, (sash.Top+sash.Bottom)/2
	d.onMouseDown(packPoint(x, y))
	d.onMouseMove(packPoint(x+90, y))
	d.onMouseUp(packPoint(x+90, y))
	_, after, _, _ := d.apiLayout(area)
	if after.Right-before.Right != 90 || d.explorerDragging {
		t.Fatalf("sidebar width did not follow the mouse: %d -> %d", before.Right, after.Right)
	}
	reopened := apiUXWindow(t)
	loadUIConfig(reopened)
	_, restored, _, _ := reopened.apiLayout(area)
	if restored != after {
		t.Fatalf("reopened sidebar = %+v, want %+v", restored, after)
	}
	reopened.app.api.detailsOpen = true
	narrowArea := v5WorkArea(1000, 800)
	_, compact, _, _ := reopened.apiLayout(narrowArea)
	req, _, resp := reopened.apiPaneRects(narrowArea)
	if compact.Right >= restored.Right || req.Right-req.Left < d.px(apiRequestMin) ||
		resp.Right-resp.Left < d.px(160) {
		t.Fatalf("sidebar did not leave room for the request and response: side=%+v req=%+v resp=%+v", compact, req, resp)
	}
}

func TestV41APISidebarScrollbarsPaintAndReachEnd(t *testing.T) {
	d := apiUXWindow(t)
	d.app.api.collections = nil
	for i := 0; i < 36; i++ {
		d.app.api.collections = append(d.app.api.collections, apiCollection{
			id: itoa(i), name: strings.Repeat("Long collection name ", 16) + itoa(i),
		})
	}
	d.app.api.activeColl = 0
	const edge int32 = 1000
	_, side, _, _ := d.apiLayout(v5WorkArea(edge, 650))
	surface, pixels, ok := newIconBitmap(0, edge)
	if !ok {
		t.Fatal("create API sidebar paint surface")
	}
	defer surface.release()
	d.paintAPISidebar(surface.dc, side)
	flushIconGDI.Call()
	var scrollbars int
	for _, hit := range d.hits.regions {
		track := hit.rect
		x, y := track.Left+d.px(8), (track.Top+track.Bottom)/2
		endX, endY := track.Right, y
		scroll, limit := &d.app.api.sidebarScrollX, d.app.api.sidebarScrollXLimit
		switch hit.action.kind {
		case "api-side-sb-v":
			x, y = (track.Left+track.Right)/2, track.Top+d.px(8)
			endX, endY = x, track.Bottom
			scroll, limit = &d.app.api.sidebarScroll, d.app.api.sidebarScrollLimit
		case "api-side-sb-h":
		default:
			continue
		}
		scrollbars++
		if got, want := pixels[y*edge+x]&0xffffff, v4SlimThumbColor(d.v4Panel(), d.app.theme.dark, false, false); got != want {
			t.Errorf("%s thumb pixel=%06x, want %06x", hit.action.kind, got, want)
		}
		d.onMouseDown(packPoint(x, y))
		d.onMouseMove(packPoint(endX, endY))
		d.onMouseUp(packPoint(endX, endY))
		if *scroll != limit || limit == 0 {
			t.Errorf("%s stopped at %d, want %d", hit.action.kind, *scroll, limit)
		}
	}
	if scrollbars != 2 || d.app.api.activeColl != 0 {
		t.Fatalf("scrollbar hits=%d, selected collection=%d", scrollbars, d.app.api.activeColl)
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
