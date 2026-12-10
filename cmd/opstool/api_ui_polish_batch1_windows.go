package main

// api_ui_polish_batch1_windows.go · API 调试模块 UI 优化第 1 批（对齐 SQL 模块的视觉规范）。
//
// 本批次范围：
//  1) 侧边栏默认宽度对齐 SQL 对象浏览器，底部「集合/历史/环境」按钮绝不截断；
//  2) 侧边栏标题旁的「批量」由灰底药丸改为右组轻量按钮；
//  3) 顶栏默认标签、环境胶囊自适应宽度 + ▾、新建请求文案；
//  4) 请求/响应分割线去亮蓝，改用 SQL 同款浅灰细线 + 柔和胶囊拖柄；
//  5) 请求区次级工具栏（超时/认证）改白底轻描边下拉，cURL 改轻量文案；
//  6) 响应区工具栏去等权灰方块，改轻量按钮 + 竖线分组；
//  7) 响应元数据并入标题行，移除响应区内部底栏，底边对齐。
//
// 不涉及：键值对表格列结构与空行逻辑、方法语义着色、Tab 计数徽标、树方法徽标、URL Placeholder。

import (
	"github.com/twgh/xcgui/wapi"
)

// ---- 侧边栏底部切换按钮度量 -------------------------------------------------

const (
	apiSideTabPadL = 8  // 左侧内边距（逻辑 px）
	apiSideTabIcon = 12 // 图标边长
	apiSideTabGap  = 4  // 图标与文字间距
	apiSideTabPadR = 6  // 右侧内边距
)

// apiSidebarTabNeededWidth 返回「图标 + 文字」完整显示所需的最小像素宽度。
func (d *nativeWindow) apiSidebarTabNeededWidth(dc uintptr, label string) int32 {
	return d.px(apiSideTabPadL) + d.px(apiSideTabIcon) + d.px(apiSideTabGap) +
		textWidth(dc, d.painter.status, label) + d.px(apiSideTabPadR)
}

// apiSidebarTabNeededWidthNoIcon 返回仅文字完整显示所需的最小像素宽度（极窄栏降级用）。
func (d *nativeWindow) apiSidebarTabNeededWidthNoIcon(dc uintptr, label string) int32 {
	return d.px(apiSideTabPadL) + textWidth(dc, d.painter.status, label) + d.px(apiSideTabPadR)
}

// apiSidebarTabFits 报告给定按钮宽度能否完整容纳图标 + 文字（不产生省略号）。
func (d *nativeWindow) apiSidebarTabFits(dc uintptr, label string, btnW int32) bool {
	return btnW >= d.apiSidebarTabNeededWidth(dc, label)
}

// ---- 轻量下拉框（白底轻圆角描边 + 柔和前导图标 + 箭头） ----------------------

// apiLightSelectIcon 是轻量下拉框的前导图标种类。
type apiLightSelectIcon int

const (
	apiLightIconNone apiLightSelectIcon = iota
	apiLightIconClock
	apiLightIconAuth
)

// apiLightSelectWidth 返回轻量下拉框所需宽度（label 已含前缀文案）。
func (d *nativeWindow) apiLightSelectWidth(dc uintptr, label string, icon apiLightSelectIcon) int32 {
	// 与 drawAPILightSelect 的绘制步长严格对应：
	// 左内边距 9 + [图标 12 + 间距 6] + 文字 + 文字与箭头间距 8 + 箭头区 12。
	w := d.px(9) + textWidth(dc, d.painter.body, label) + d.px(10) + d.px(12)
	if icon != apiLightIconNone {
		w += d.px(12) + d.px(6)
	}
	return max(d.px(72), w)
}

// drawAPILightSelect 绘制白底轻描边下拉框：默认中性边框，悬停略深，禁用降级文字色。
// 与 SQL 工具栏「选择连接 ▾ / ⏱ 不限 ▾」同一视觉语言，避免厚重灰方块。
func (d *nativeWindow) drawAPILightSelect(dc uintptr, r wapi.RECT, label string,
	icon apiLightSelectIcon, disabled, hover bool) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	p, px := d.painter, d.px
	pal := d.ws()
	fill := pal.Surface
	border := pal.Border
	ink := pal.Text2
	iconInk := pal.Text3
	switch {
	case disabled:
		fill = pal.Surface2
		ink = pal.Disabled
		iconInk = pal.Disabled
	case hover:
		fill = pal.Surface3
		border = pal.BorderStrong
		ink = pal.Text
	}
	p.roundRect(dc, r, px(6), fill)
	p.roundFrame(dc, r, px(6), border, 1)
	x := r.Left + px(9)
	if icon != apiLightIconNone {
		ir := box(x, r.Top+(r.Bottom-r.Top-px(12))/2, px(12), px(12))
		switch icon {
		case apiLightIconClock:
			v4ClockIcon(dc, ir, iconInk)
		case apiLightIconAuth:
			// 柔和锁形：圆角方框 + 顶部小半圆，作为认证语义的轻量提示。
			aaStrokeRoundRect(dc, p, box(ir.Left, ir.Top+px(4), ir.Right-ir.Left, px(8)), px(2), iconInk, 1)
			aaStrokeRoundRect(dc, p, box(ir.Left+px(3), ir.Top, px(6), px(6)), px(3), iconInk, 1)
		}
		x = ir.Right + px(6)
	}
	textR := box(x, r.Top, max(0, r.Right-px(20)-x), r.Bottom-r.Top)
	p.textLeft(dc, textR, p.body, ink, label)
	drawChevron(dc, p, r.Right-px(10), (r.Top+r.Bottom)/2, px(4), true, iconInk)
}

// ---- 轻量无底框按钮（仅悬停/激活时显示浅底） --------------------------------

// apiGhostButtonStyle 描述轻量按钮的绘制状态。
type apiGhostButtonStyle struct {
	hover    bool
	active   bool
	disabled bool
	danger   bool
}

// drawAPIGhostButton 绘制无底框轻量文字按钮：默认纯文字，悬停浅底，激活主题浅底 + 强调色文字。
func (d *nativeWindow) drawAPIGhostButton(dc uintptr, r wapi.RECT, label string, st apiGhostButtonStyle) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	p, px := d.painter, d.px
	pal := d.ws()
	ink := pal.Text2
	switch {
	case st.disabled:
		ink = pal.Disabled
	case st.danger:
		ink = pal.RedHard
	case st.active:
		ink = pal.Accent
	case st.hover:
		ink = pal.Text
	}
	// 统一走纯函数决定底色：禁用/常态不画底，仅激活/悬停显示浅底（无灰方块）。
	if mode, fill := apiGhostButtonBackground(st); fill {
		switch mode {
		case 1:
			p.roundRect(dc, r, px(6), pal.AccentSoft)
		case 2:
			p.roundRect(dc, r, px(6), pal.Surface3)
		}
	}
	p.textCenter(dc, r, p.status, ink, label)
}

// drawAPIToolbarSeparator 绘制工具栏分组竖线（轻量，弱于分隔条）。
func (d *nativeWindow) drawAPIToolbarSeparator(dc uintptr, x, top, bottom int32) {
	if bottom <= top {
		return
	}
	p, px := d.painter, d.px
	pal := d.ws()
	p.vLine(dc, x, top+px(7), bottom-top-px(14), pal.Border)
}

// ---- 分割线颜色（默认中性，悬停/拖拽才用主题蓝） ----------------------------

// apiSplitterLineColor 返回请求/响应分割竖线颜色：非悬停/非拖拽为中性边框色。
func apiSplitterLineColor(pal wsPalette, active bool) uint32 {
	if active {
		return pal.Accent
	}
	return pal.Border
}

// ---- 默认标签（未命名请求） ------------------------------------------------

// apiDefaultTabTitle 是默认草稿标签的标题。
const apiDefaultTabTitle = "未命名请求"

// apiNewRequestLabel 是顶栏新建请求按钮文案（对齐 SQL「+ 新建查询」）。
const apiNewRequestLabel = "+ 新建请求"

// apiSidebarTabLabels 返回侧边栏底部三个切换按钮文案（绘制与测试共用）。
func apiSidebarTabLabels() []string { return []string{"集合", "历史", "环境"} }

// apiResponseBodyRect 返回响应正文区域：底边直接贴到卡片内缘（不再为内部状态栏预留高度）。
// 绘制与单测共用同一换算，保证「无双底栏」可被结构性验证。
func (d *nativeWindow) apiResponseBodyRect(inner wapi.RECT, bodyTop int32) wapi.RECT {
	return box(inner.Left, bodyTop, inner.Right-inner.Left, max(0, inner.Bottom-bodyTop))
}

// isDraft 报告该标签是否为未保存的草稿标签（无持久请求身份）。
func (t apiRequestTab) isDraft() bool { return t.collID == "" && t.reqID == "" }

// apiEnsureDefaultTab 保证至少存在一个活动标签：无标签时创建草稿标签并把编辑区清空，
// 避免「顶栏显示未打开请求、下方却有完整编辑表单」的状态矛盾（对齐 SQL 默认查询标签）。
func (d *nativeWindow) apiEnsureDefaultTab() bool {
	a := &d.app.api
	if len(a.openTabs) > 0 {
		if a.activeTabIndex < 0 || a.activeTabIndex >= len(a.openTabs) {
			a.activeTabIndex = 0
		}
		return false
	}
	// 已选中有效请求时沿用为真实标签，绝不清空其编辑状态。
	if spec := a.activeRequestSpec(); spec != nil {
		a.openTabs = []apiRequestTab{{collID: a.activeCollectionID(), reqID: spec.id}}
		a.activeTabIndex = 0
		return true
	}
	a.openTabs = []apiRequestTab{{}}
	a.activeTabIndex = 0
	a.activeColl, a.activeReq = -1, -1
	a.viewID++
	a.resetWorkingFields()
	a.method = "GET"
	apiClearResponseSession(a)
	return true
}

// apiGhostButtonBackground 返回轻量按钮的背景（ok=false 表示不绘制底色）。
// 禁用态绝不绘制不透明灰方块，仅靠文字/图标降级表达不可用。
func apiGhostButtonBackground(st apiGhostButtonStyle) (uint32, bool) {
	switch {
	case st.disabled:
		return 0, false
	case st.active:
		return 1, true // 由调用方填充 pal.AccentSoft
	case st.hover:
		return 2, true // pal.Surface3
	}
	return 0, false
}
