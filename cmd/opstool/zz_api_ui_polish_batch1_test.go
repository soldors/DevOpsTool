package main

// zz_api_ui_polish_batch1_test.go · API 模块 UI 优化第 1 批回归。
//
// 覆盖三组结构性断言：
//  1) 侧边栏默认宽度与 SQL 对象浏览器一致（96 DPI 与高 DPI），底部三个切换按钮
//     宽度足以完整容纳图标 + 文字（绝不出现「集… / 历… / 环…」裁切）；
//  2) 顶栏默认「未命名请求」标签与编辑区状态一致、新建请求文案为「+ 新建请求」；
//  3) 分割线默认使用中性边框色（非主题亮蓝），响应正文底边贴齐卡片内缘（无内部冗余底栏）。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// apiPolishWindow 构造指定 DPI 的 API 模块窗口（真实主题色板与字体）。
func apiPolishWindow(t *testing.T, dpi int32) *nativeWindow {
	t.Helper()
	d := &nativeWindow{dpi: dpi, app: newAppState()}
	d.painter = newNativePainter(dpi, d.app.theme)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.module = moduleAPI
	d.app.api = newAPIState()
	return d
}

// TestAPIUIPolishSidebarWidthMatchesSQL 侧边栏默认宽度必须对齐 SQL 对象浏览器宽度。
func TestAPIUIPolishSidebarWidthMatchesSQL(t *testing.T) {
	for _, dpi := range []int32{96, 144} {
		d := apiPolishWindow(t, dpi)
		wide := wapi.RECT{Left: 0, Top: 0, Right: d.px(1400), Bottom: d.px(900)}
		if got, want := d.apiSidebarWidth(wide, 0), d.px(sidebarDefault); got != want {
			t.Fatalf("dpi=%d API 侧栏默认宽度=%d 与 SQL 对象浏览器宽度 %d 不一致", dpi, got, want)
		}
		// 窄窗降级宽度同样对齐 SQL compact。
		narrow := wapi.RECT{Left: 0, Top: 0, Right: d.px(880), Bottom: d.px(700)}
		if got, want := d.apiSidebarWidth(narrow, 0), d.px(sidebarCompact); got != want {
			t.Fatalf("dpi=%d 窄窗 API 侧栏宽度=%d 与 SQL compact %d 不一致", dpi, got, want)
		}
		// 默认宽度必须明显宽于旧的 210 逻辑像素（旧值直接导致底部文字截断）。
		if d.unpx(d.apiSidebarWidth(wide, 0)) <= 240 {
			t.Fatalf("dpi=%d API 侧栏默认宽度仍然过窄（<=240 逻辑 px）", dpi)
		}
	}
}

// TestAPIUIPolishSidebarTabsNotTruncated 底部「集合/历史/环境」按钮宽度必须完整容纳图标与文字。
func TestAPIUIPolishSidebarTabsNotTruncated(t *testing.T) {
	labels := apiSidebarTabLabels()
	if len(labels) != 3 {
		t.Fatalf("侧栏切换按钮数=%d want 3", len(labels))
	}
	for _, dpi := range []int32{96, 144} {
		d := apiPolishWindow(t, dpi)
		sideW := d.apiSidebarWidth(wapi.RECT{Left: 0, Top: 0, Right: d.px(1400), Bottom: d.px(900)}, 0)
		side := box(0, 0, sideW, d.px(800))
		// 真实文字度量需要 DC；无 DIB 时退化为保守下界校验（不使用 t.Skip）。
		surface, _, ok := newIconBitmap(0, sideW)
		for i, label := range labels {
			r := d.v4TabRect(side, i)
			btnW := r.Right - r.Left
			if ok {
				if !d.apiSidebarTabFits(surface.dc, label, btnW) {
					t.Fatalf("dpi=%d 侧栏按钮 %q 宽度 %d < 所需 %d（会截断）",
						dpi, label, btnW, d.apiSidebarTabNeededWidth(surface.dc, label))
				}
			} else {
				// 下界：内边距 + 图标 + 间距 + 两个汉字的保守最小宽度。
				need := d.px(apiSideTabPadL+apiSideTabIcon+apiSideTabGap+apiSideTabPadR) + 2*d.px(11)
				if btnW < need {
					t.Fatalf("dpi=%d 侧栏按钮 %q 宽度 %d < 保守下界 %d", dpi, label, btnW, need)
				}
			}
		}
		if ok {
			surface.release()
		}
	}
}

// TestAPIUIPolishDefaultTabConsistency 初始化 API 模块后必须存在有效默认标签，
// 且草稿标签不冒充已保存请求（避免「未打开请求」文案与编辑表单并存）。
func TestAPIUIPolishDefaultTabConsistency(t *testing.T) {
	d := apiPolishWindow(t, 96)
	// 清空演示种子标签与选中请求，模拟「进入模块时无任何标签/选择」的初始态。
	d.app.api.openTabs = nil
	d.app.api.activeTabIndex = -1
	d.app.api.activeColl, d.app.api.activeReq = -1, -1
	if len(d.app.api.openTabs) != 0 {
		t.Fatalf("前置条件：应无打开标签，实际 %d", len(d.app.api.openTabs))
	}
	if !d.apiEnsureDefaultTab() {
		t.Fatal("无标签时应创建默认标签")
	}
	if len(d.app.api.openTabs) != 1 {
		t.Fatalf("默认标签数=%d want 1", len(d.app.api.openTabs))
	}
	if d.app.api.activeTabIndex != 0 {
		t.Fatalf("默认活动标签=%d want 0", d.app.api.activeTabIndex)
	}
	if !d.app.api.openTabs[0].isDraft() {
		t.Fatal("默认标签必须是草稿标签")
	}
	if got := d.apiTabTitle(d.app.api.openTabs[0]); got != "请求 1" {
		t.Fatalf("默认标签标题=%q want 请求 1", got)
	}
	if d.app.api.activeRequestSpec() != nil {
		t.Fatal("草稿标签不应声明已保存请求")
	}
	if d.app.api.apiTabDirty(d.app.api.openTabs[0]) {
		t.Fatal("草稿标签不应显示脏点")
	}
	// 幂等：已有标签时不重复创建。
	if d.apiEnsureDefaultTab() {
		t.Fatal("已有标签时不应再创建")
	}
	if len(d.app.api.openTabs) != 1 {
		t.Fatalf("幂等后标签数=%d want 1", len(d.app.api.openTabs))
	}
}

// TestAPIUIPolishCloseLastTabKeepsDefault 关闭最后一个标签后进入 0 标签空态页。
//
// 契约更新（API 模块 10 项修复）：允许关闭最后一个标签，标签数归零并呈现空态欢迎页，
// 不再偷偷重建默认草稿标签（否则表现为「关不掉 / 旧标签弹回来」）。
func TestAPIUIPolishCloseLastTabKeepsDefault(t *testing.T) {
	d := apiPolishWindow(t, 96)
	d.app.api.collections = []apiCollection{{id: "c1", name: "集合", reqs: []apiRequestSpec{
		{id: "r1", name: "请求一", method: "GET", url: "http://h/a"},
	}}}
	d.app.api.openTabs = []apiRequestTab{{collID: "c1", reqID: "r1"}}
	d.app.api.activeTabIndex = 0
	// 未选中该请求 → 无脏改动，关闭不触发保存确认（脏标签的行为见新增用例）。
	d.app.api.activeColl, d.app.api.activeReq = -1, -1
	d.apiCloseTab(0)
	if len(d.app.api.openTabs) != 0 {
		t.Fatalf("关闭最后一个标签后标签数应归零，实际 %d", len(d.app.api.openTabs))
	}
	if d.app.api.activeTabIndex != -1 {
		t.Fatalf("空态时 activeTabIndex 应为 -1，实际 %d", d.app.api.activeTabIndex)
	}
	// 空态下 prune 不得重建标签。
	d.apiPruneTabs()
	if len(d.app.api.openTabs) != 0 {
		t.Fatalf("prune 后仍应保持 0 标签，实际 %d", len(d.app.api.openTabs))
	}
}

// TestAPIUIPolishNewRequestLabel 顶栏新建请求文案对齐 SQL「+ 新建查询」。
func TestAPIUIPolishNewRequestLabel(t *testing.T) {
	if apiNewRequestLabel != "+ 新建请求" {
		t.Fatalf("新建请求文案=%q want %q", apiNewRequestLabel, "+ 新建请求")
	}
}

// TestAPIUIPolishSplitterNeutralColor 非悬停/非拖拽时分割线使用中性边框色，仅激活态用主题蓝。
func TestAPIUIPolishSplitterNeutralColor(t *testing.T) {
	for _, dark := range []bool{false, true} {
		d := apiPolishWindow(t, 96)
		d.app.theme.dark = dark
		pal := d.ws()
		if got := apiSplitterLineColor(pal, false); got != pal.Border {
			t.Fatalf("dark=%v 分割线默认色=%#x want 中性 Border=%#x", dark, got, pal.Border)
		}
		if apiSplitterLineColor(pal, false) == pal.Accent {
			t.Fatalf("dark=%v 分割线默认色不应为主题强调色", dark)
		}
		if got := apiSplitterLineColor(pal, true); got != pal.Accent {
			t.Fatalf("dark=%v 激活态分割线色=%#x want 强调色=%#x", dark, got, pal.Accent)
		}
	}
}

// TestAPIUIPolishResponseNoInnerFooter 响应正文底边贴齐卡片内缘，不再为内部状态条预留高度。
func TestAPIUIPolishResponseNoInnerFooter(t *testing.T) {
	d := apiPolishWindow(t, 96)
	card := wapi.RECT{Left: 0, Top: 0, Right: d.px(520), Bottom: d.px(420)}
	inner := inset(card, d.px(14), d.px(10))
	if inner.Bottom != card.Bottom-d.px(10) {
		t.Fatalf("卡片内缘底=%d want %d", inner.Bottom, card.Bottom-d.px(10))
	}
	bodyTop := inner.Top + d.px(60)
	body := d.apiResponseBodyRect(inner, bodyTop)
	if body.Bottom != inner.Bottom {
		t.Fatalf("响应正文底边=%d 未贴齐卡片内缘 %d（仍预留内部状态栏高度）", body.Bottom, inner.Bottom)
	}
	if body.Top != bodyTop || body.Right != inner.Right || body.Left != inner.Left {
		t.Fatalf("响应正文区域异常: %+v", body)
	}
}

// TestAPIUIPolishStatusSummarySeparators 左下角状态摘要不再混用「|」分隔符。
func TestAPIUIPolishStatusSummarySeparators(t *testing.T) {
	d := apiPolishWindow(t, 96)
	text, _ := d.apiStatusSummary()
	for _, r := range text {
		if r == '|' {
			t.Fatalf("状态摘要仍含竖线分隔符: %q", text)
		}
	}
	if text == "" {
		t.Fatal("状态摘要为空")
	}
}
