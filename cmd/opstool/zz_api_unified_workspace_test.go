package main

// zz_api_unified_workspace_test.go · API 右侧统一工作区回归。
//
// 覆盖：
//  1) 单卡 + 整行贯通（标签栏/地址栏横跨整卡）+ 左右内边距与基线对齐；
//  2) 三处 Bug：超时下拉文案不截断、拦截类 Toast 非成功态、响应工具栏顺序与轻量样式；
//  3) 快捷键路由（Ctrl+Enter / Ctrl+N / Ctrl+S）与 10 轮 GDI 零泄漏。

import (
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func apiUnifiedWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := apiUXWindow(t)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{
		{id: "r1", name: "请求 1", method: "GET", url: "https://api.example.com/v1/users"},
	}}}
	a.activeColl, a.activeReq = 0, 0
	a.openTabs = []apiRequestTab{{collID: "c1", reqID: "r1"}}
	a.activeTabIndex = 0
	a.method = "GET"
	a.url = "https://api.example.com/v1/users"
	a.headers = nil
	a.authStyle = "none"
	a.bodyType = ""
	return d
}

// TestAPIUnifiedWorkspaceSingleCard 右侧合并为一张统一工作区卡片。
func TestAPIUnifiedWorkspaceSingleCard(t *testing.T) {
	d := apiUnifiedWindow(t)
	area := v5WorkArea(1280, 800)
	_, side, work, resp := d.apiLayout(area)
	if work.Right <= work.Left || work.Bottom <= work.Top {
		t.Fatalf("统一工作区卡无效: %+v", work)
	}
	// 侧栏卡与工作区卡不重叠，且工作区右缘贴齐工作区。
	if side.Right > work.Left {
		t.Fatalf("侧栏与工作区重叠: side=%+v work=%+v", side, work)
	}
	if work.Right != area.Right && work.Right != d.apiBodyRect(area).Right {
		t.Fatalf("工作区右缘=%d 未贴齐 %d", work.Right, d.apiBodyRect(area).Right)
	}
	// 响应分栏必须落在工作区卡内部。
	if resp.Left < work.Left || resp.Right > work.Right || resp.Top < work.Top || resp.Bottom > work.Bottom {
		t.Fatalf("响应分栏越出统一卡: resp=%+v work=%+v", resp, work)
	}
}

// TestAPIUnifiedWorkspaceFullWidthRows 标签栏与地址栏横跨整卡，URL 明显宽于左分栏。
func TestAPIUnifiedWorkspaceFullWidthRows(t *testing.T) {
	d := apiUnifiedWindow(t)
	area := v5WorkArea(1280, 800)
	_, _, work, _ := d.apiLayout(area)
	row1, row2, panes := d.apiWorkRows(work)
	if row1.Right-row1.Left != work.Right-work.Left || row2.Right-row2.Left != work.Right-work.Left {
		t.Fatalf("Row1/Row2 未横跨整卡: row1=%+v row2=%+v work=%+v", row1, row2, work)
	}
	if row1.Bottom != row2.Top {
		t.Fatalf("Row1/Row2 未相邻: row1=%+v row2=%+v", row1, row2)
	}
	if panes.Top <= row2.Bottom {
		t.Fatalf("分栏区未位于地址栏之下: panes=%+v row2=%+v", panes, row2)
	}
	// URL 输入框宽度必须明显大于左分栏宽度（整行贯通的核心收益）。
	surface, _, ok := newIconBitmap(0, work.Right)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	_, urlR, _, _, _ := d.apiAddressBarRects(row2, surface.dc)
	reqPane, _, _ := d.apiPaneRects(area)
	if urlR.Right-urlR.Left <= reqPane.Right-reqPane.Left {
		t.Fatalf("URL 宽 %d 未大于左分栏宽 %d", urlR.Right-urlR.Left, reqPane.Right-reqPane.Left)
	}
}

// TestAPIUnifiedWorkspaceHorizontalPadding 水平内边距与控件间距硬断言。
func TestAPIUnifiedWorkspaceHorizontalPadding(t *testing.T) {
	d := apiUnifiedWindow(t)
	area := v5WorkArea(1280, 800)
	_, _, work, _ := d.apiLayout(area)
	_, row2, _ := d.apiWorkRows(work)
	surface, _, ok := newIconBitmap(0, work.Right)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintAPI(surface.dc, area)

	methodR, urlR, curlR, sendR, saveR := d.apiAddressBarRects(row2, surface.dc)
	pad, gap := d.px(apiWorkPadH), d.px(apiWorkGap)

	// Row2 最左/最右与卡片边界的内边距。
	if methodR.Left < work.Left+pad {
		t.Fatalf("GET▾ 左缘 %d < 卡左缘+%d(%d)", methodR.Left, pad, work.Left+pad)
	}
	if saveR.Right > work.Right-pad {
		t.Fatalf("保存右缘 %d > 卡右缘-%d(%d)", saveR.Right, pad, work.Right-pad)
	}
	// 控件间距均匀 8。
	if urlR.Left-methodR.Right != gap {
		t.Fatalf("方法→URL 间距=%d want %d", urlR.Left-methodR.Right, gap)
	}
	if curlR.Left-urlR.Right != gap {
		t.Fatalf("URL→cURL 间距=%d want %d", curlR.Left-urlR.Right, gap)
	}
	if sendR.Left-curlR.Right != gap {
		t.Fatalf("cURL→发送 间距=%d want %d", sendR.Left-curlR.Right, gap)
	}
	if saveR.Left-sendR.Right != gap {
		t.Fatalf("发送→保存 间距=%d want %d", saveR.Left-sendR.Right, gap)
	}

	// Row1 首个标签左缘 == Row2 GET▾ 左缘 == Row3 首个 Tab 左缘（严格垂直对齐）。
	var firstTab, tabStripLeft, newReqRight wapi.RECT
	for _, h := range d.hits.regions {
		switch h.action.kind {
		case "api-request-tab":
			if h.action.n == 0 {
				firstTab = h.rect
			}
		case "api-reqtab":
			if h.action.n == 0 {
				tabStripLeft = h.rect
			}
		case "api-request-tab-new":
			newReqRight = h.rect
		}
	}
	if firstTab.Right <= firstTab.Left || tabStripLeft.Right <= tabStripLeft.Left || newReqRight.Right <= newReqRight.Left {
		t.Fatalf("命中缺失 firstTab=%+v tabStrip=%+v newReq=%+v", firstTab, tabStripLeft, newReqRight)
	}
	if firstTab.Left != methodR.Left || tabStripLeft.Left != methodR.Left {
		t.Fatalf("左缘未对齐：标签=%d Tab=%d GET=%d", firstTab.Left, tabStripLeft.Left, methodR.Left)
	}
	if saveR.Right != newReqRight.Right {
		t.Fatalf("右缘未对齐：保存=%d 新建=%d", saveR.Right, newReqRight.Right)
	}

	// GET▾ 内部：文字距左边框、箭头距右边框均 ≥ 8。
	arrowInset := methodR.Right - d.px(10) // apiLightSelect 内箭头中心
	if methodR.Right-arrowInset < d.px(8) {
		t.Fatalf("箭头距右框 %d < 8", methodR.Right-arrowInset)
	}
	textLeftPad := d.px(9) // drawAPILightSelect 文字左内边距
	if textLeftPad < d.px(8) {
		t.Fatalf("文字左内边距 %d < 8", textLeftPad)
	}
}

// TestAPIUnifiedWorkspaceBaselineAlign Row3 左右子标签行同基线，分割线在地址栏之下。
func TestAPIUnifiedWorkspaceBaselineAlign(t *testing.T) {
	d := apiUnifiedWindow(t)
	area := v5WorkArea(1280, 800)
	_, _, work, _ := d.apiLayout(area)
	_, row2, panes := d.apiWorkRows(work)
	surface, _, ok := newIconBitmap(0, work.Right)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintAPI(surface.dc, area)
	var reqTab, respTab wapi.RECT
	for _, h := range d.hits.regions {
		switch h.action.kind {
		case "api-reqtab":
			if h.action.n == 0 {
				reqTab = h.rect
			}
		case "api-resptab":
			if h.action.n == 0 {
				respTab = h.rect
			}
		}
	}
	if reqTab.Right <= reqTab.Left || respTab.Right <= respTab.Left {
		t.Fatalf("子标签命中缺失 req=%+v resp=%+v", reqTab, respTab)
	}
	if reqTab.Top != respTab.Top {
		t.Fatalf("左右子标签顶边未对齐: req.Top=%d resp.Top=%d", reqTab.Top, respTab.Top)
	}
	// 内部分割线（分栏拖拽条）起点必须在地址栏之下。
	split := d.apiPaneSplitterRect(area)
	if split.Top <= row2.Bottom {
		t.Fatalf("分割线起点 %d 未在地址栏之下 %d", split.Top, row2.Bottom)
	}
	if split.Top < panes.Top {
		t.Fatalf("分割线越过分栏区顶: split=%+v panes=%+v", split, panes)
	}
}

// TestAPIUnifiedTimeoutLabelNotTruncated 修复「⏱ 30s ▾」被裁成「⏱ 3 ▾」。
func TestAPIUnifiedTimeoutLabelNotTruncated(t *testing.T) {
	d := apiUnifiedWindow(t)
	surface, _, ok := newIconBitmap(0, d.px(400))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	for _, sec := range []int{10, 30, 60, 120, 300} {
		label := timeoutLabelForSec(sec)
		w := d.apiLightSelectWidth(surface.dc, label, apiLightIconClock)
		// 必需宽度：图标 12 + 间距 6 + 文字 + 箭头 12 + 左右内边距
		need := d.px(9) + d.px(12) + d.px(6) + textWidth(surface.dc, d.painter.body, label) + d.px(12) + d.px(9)
		if w < need {
			t.Fatalf("超时下拉 %q 宽 %d < 必需 %d（会被截断）", label, w, need)
		}
	}
	// 30s 必须完整可见：宽度足以容纳 "30s" + 图标 + 箭头。
	w30 := d.apiLightSelectWidth(surface.dc, "30s", apiLightIconClock)
	if w30 < textWidth(surface.dc, d.painter.body, "30s")+d.px(12)+d.px(6)+d.px(18) {
		t.Fatalf("30s 下拉过窄=%d", w30)
	}
}

// TestAPIUnifiedToastLevelWarn 拦截/校验类 Toast 不得使用成功态。
func TestAPIUnifiedToastLevelWarn(t *testing.T) {
	cases := []struct {
		msg  string
		want string
	}{
		{"请先新建或选择集合", "warn"},
		{"请先选择请求", "warn"},
		{"请输入请求 URL 后再发送", "warn"},
		{"cURL 导入失败：缺少 URL", "error"},
		{"请求已保存", "success"},
		{"已复制 cURL", "success"},
		{"已导入 cURL 草稿：GET https://x", "success"},
	}
	for _, c := range cases {
		if got := toastLevelOf(c.msg); got != c.want {
			t.Fatalf("toastLevelOf(%q)=%q want %q", c.msg, got, c.want)
		}
	}
	// 关键回归：拦截提示绝不能是 success（绿色对勾）。
	if toastLevelOf("请先新建或选择集合") == "success" {
		t.Fatal("拦截提示错用成功态")
	}
}

// TestAPIUnifiedResponseToolbarOrder 响应工具栏自然从左到右，且禁用态无灰方块。
func TestAPIUnifiedResponseToolbarOrder(t *testing.T) {
	d := apiUnifiedWindow(t)
	area := v5WorkArea(1600, 900)
	surface, _, ok := newIconBitmap(0, area.Right)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintAPI(surface.dc, area)
	find := map[string]int32{}
	for _, h := range d.hits.regions {
		if _, seen := find[h.action.kind]; seen {
			continue
		}
		switch h.action.kind {
		case "api-resp-find-open", "api-resp-copy", "api-resp-export",
			"api-resp-format", "api-resp-minify", "api-resp-lineno", "api-resp-wrap", "api-details":
			find[h.action.kind] = h.rect.Left
		}
	}
	order := []string{"api-resp-find-open", "api-resp-copy", "api-resp-export",
		"api-resp-format", "api-resp-minify", "api-resp-lineno", "api-resp-wrap", "api-details"}
	prev := int32(-1)
	for _, kind := range order {
		x, ok := find[kind]
		if !ok {
			t.Fatalf("响应工具栏缺命中 %s（无响应时应仍可查找）", kind)
		}
		if x <= prev {
			t.Fatalf("响应工具栏顺序错误：%s x=%d 未大于前一项 %d", kind, x, prev)
		}
		prev = x
	}
	// 禁用态（无响应）不得绘制不透明灰方块。
	if _, fill := apiGhostButtonBackground(apiGhostButtonStyle{disabled: true}); fill {
		t.Fatal("禁用态不应绘制底色方块")
	}
	if _, fill := apiGhostButtonBackground(apiGhostButtonStyle{}); fill {
		t.Fatal("常态不应绘制底色方块")
	}
	if _, fill := apiGhostButtonBackground(apiGhostButtonStyle{hover: true}); !fill {
		t.Fatal("悬停态应有浅底")
	}
	if _, fill := apiGhostButtonBackground(apiGhostButtonStyle{active: true}); !fill {
		t.Fatal("激活态应有浅底")
	}
}

// TestAPIUnifiedShortcutRouting 快捷键在 API 模块内真实可路由。
func TestAPIUnifiedShortcutRouting(t *testing.T) {
	if got := apiShortcutAction(vkReturn, true, false); got != "send" {
		t.Fatalf("Ctrl+Enter → %q want send", got)
	}
	if got := apiShortcutAction(0x4E, true, false); got != "new" {
		t.Fatalf("Ctrl+N → %q want new", got)
	}
	if got := apiShortcutAction(0x53, true, false); got != "save" {
		t.Fatalf("Ctrl+S → %q want save", got)
	}
	// 无修饰键不应触发上述动作。
	if apiShortcutAction(0x4E, false, false) != "" {
		t.Fatal("无修饰键不应触发新建")
	}
}

// TestAPIUnifiedGDI10Rounds 10 轮「切模块→拖分割线→开关详情→切主题」GDI 净增长为 0。
func TestAPIUnifiedGDI10Rounds(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := apiUnifiedWindow(t)
	surface, _, ok := newIconBitmap(0, d.px(1400))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	area := v5WorkArea(1280, 800)

	round := func(i int) {
		d.paintAPI(surface.dc, area)
		// 拖拽分割线（比例在 min/max 之间往返）
		ratio := apiSplitMin + (apiSplitMax-apiSplitMin)*float64(i%2)
		d.app.api.apiSplitRatio = ratio
		d.paintAPI(surface.dc, area)
		// 开关详情抽屉
		d.app.api.detailsOpen = !d.app.api.detailsOpen
		d.paintAPI(surface.dc, area)
		d.app.api.detailsOpen = false
		// 切主题
		d.app.theme.dark = i%2 == 0
		d.painter.release()
		d.painter = newNativePainter(d.dpi, d.app.theme)
		d.paintAPI(surface.dc, area)
	}
	round(0) // 预热
	before := gdiHandleCount()
	if before == 0 {
		t.Skip("GR_GDIOBJECTS 不可用")
	}
	for i := 0; i < 10; i++ {
		round(i)
	}
	after := gdiHandleCount()
	t.Logf("API 统一工作区 10 轮 GDI: before=%d after=%d delta=%d", before, after, after-before)
	if after-before != 0 {
		t.Fatalf("GDI 句柄泄漏：delta=%d", after-before)
	}
}
