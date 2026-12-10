package main

// V41 API 工作台布局/标签/分栏辅助。保持与 SQL 工作台一致的派生与交互边界。

import (
	"encoding/json"
	"fmt"
	"strings"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

const (
	apiSplitDefault = 0.52
	apiSplitMin     = 0.28
	apiSplitMax     = 0.74
	apiTabHeight    = 36
	apiHeaderHeight = 44
	apiSideTabsH    = 34
	apiSidebarMax   = 420
	apiRequestMin   = 240
	apiResponseMin  = 220
	apiColumnGap    = 12
)

func (d *nativeWindow) apiBodyRect(r wapi.RECT) wapi.RECT {
	if d.app.api.detailsOpen && !d.app.api.authModal {
		r.Right = d.apiDetailsRect(r).Left
	}
	return r
}

func (d *nativeWindow) apiSidebarWidth(body wapi.RECT, preferred int32) int32 {
	width := d.unpx(body.Right - body.Left)
	// 兜底宽度必须按 DPI 缩放，否则高 DPI 下侧栏相对过窄（底部标签会被裁切）。
	fallback := d.px(uiV4SidebarAPI)
	if width < 900 {
		fallback = d.px(uiV4SidebarAPINarrow)
	}
	if preferred == 0 {
		return fallback
	}
	maxWidth := min(d.px(apiSidebarMax), max(fallback, d.px(width-2*apiColumnGap-apiRequestMin-apiResponseMin)))
	return min(max(preferred, d.px(uiV4SidebarAPINarrow)), maxWidth)
}

func (d *nativeWindow) moveAPISidebarScroll(x, y int32) bool {
	a := &d.app.api
	var pointer, limit int32
	var scroll *int32
	switch a.apiScrollDrag {
	case 1:
		pointer, limit, scroll = y, a.sidebarScrollLimit, &a.sidebarScroll
	case 2:
		pointer, limit, scroll = x, a.sidebarScrollXLimit, &a.sidebarScrollX
	default:
		return false
	}
	if a.apiScrollTravel > 0 {
		delta := int64(pointer-a.apiScrollStart) * int64(limit) / int64(a.apiScrollTravel)
		*scroll = int32(min(max(0, int64(a.apiScrollBase)+delta), int64(limit)))
		d.invalidate()
	}
	return true
}

func (d *nativeWindow) apiSplitRatio() float64 {
	r := d.app.api.apiSplitRatio
	if r <= 0 {
		r = apiSplitDefault
	}
	if r < apiSplitMin {
		r = apiSplitMin
	}
	if r > apiSplitMax {
		r = apiSplitMax
	}
	return r
}

func (d *nativeWindow) apiSetSplitRatio(r float64) {
	if r < apiSplitMin {
		r = apiSplitMin
	}
	if r > apiSplitMax {
		r = apiSplitMax
	}
	d.app.api.apiSplitRatio = r
	d.saveUIConfig()
	d.invalidate()
}

// apiSplitterRect 返回请求/响应之间的可拖拽条；与 apiLayout 使用同一比例。
func (d *nativeWindow) apiSplitterRect(r wapi.RECT) wapi.RECT {
	return d.apiPaneSplitterRect(r)
}

func (d *nativeWindow) apiLayoutWithSplit(r wapi.RECT) (side, req, split, resp wapi.RECT) {
	_, side, _, resp = d.apiLayout(r)
	req, split, _ = d.apiPaneRects(r)
	return
}

// apiPruneTabs 删除已不存在请求的打开标签（集合重载/测试替换后）。
func (d *nativeWindow) apiPruneTabs() {
	a := &d.app.api
	valid := map[string]bool{}
	for _, c := range a.collections {
		for _, r := range c.reqs {
			valid[c.id+"\x00"+r.id] = true
		}
	}
	active := -1
	kept := a.openTabs[:0]
	for i, t := range a.openTabs {
		// 草稿标签（未保存的未命名请求）没有持久身份，始终保留。
		if t.isDraft() || valid[t.collID+"\x00"+t.reqID] {
			if i == a.activeTabIndex {
				active = len(kept)
			}
			kept = append(kept, t)
		}
	}
	a.openTabs = kept
	if active >= 0 {
		a.activeTabIndex = active
	} else if len(a.openTabs) > 0 {
		a.activeTabIndex = min(max(0, a.activeTabIndex), len(a.openTabs)-1)
	} else {
		a.activeTabIndex = -1
	}
}

// apiEnsureOpenTab 保证请求在打开标签中并返回索引。
func (d *nativeWindow) apiEnsureOpenTab(collID, reqID string) int {
	a := &d.app.api
	for i, t := range a.openTabs {
		if t.collID == collID && t.reqID == reqID {
			a.activeTabIndex = i
			return i
		}
	}
	a.openTabs = append(a.openTabs, apiRequestTab{collID: collID, reqID: reqID})
	a.activeTabIndex = len(a.openTabs) - 1
	return a.activeTabIndex
}

// apiCloseTab 关闭标签；激活标签关闭后优先右邻，再左邻，最后进入无请求态。
func (d *nativeWindow) apiCloseTab(index int) {
	a := &d.app.api
	if index < 0 || index >= len(a.openTabs) {
		return
	}
	a.openTabs = append(a.openTabs[:index], a.openTabs[index+1:]...)
	if len(a.openTabs) == 0 {
		// 对齐 SQL：关闭全部标签后保留一个默认「未命名请求」标签卡片，
		// 使顶栏标签与下方编辑区状态一致（清空选择，不复用刚关闭的请求）。
		a.activeColl, a.activeReq = -1, -1
		d.apiEnsureDefaultTab()
		d.invalidate()
		return
	}
	if a.activeTabIndex > index {
		a.activeTabIndex--
	} else if a.activeTabIndex == index {
		a.activeTabIndex = min(index, len(a.openTabs)-1)
	}
	tab := a.openTabs[a.activeTabIndex]
	d.selectAPIRequest(tab.collID, tab.reqID)
}

func (d *nativeWindow) apiActiveTab() (apiRequestTab, bool) {
	a := &d.app.api
	if a.activeTabIndex < 0 || a.activeTabIndex >= len(a.openTabs) {
		return apiRequestTab{}, false
	}
	return a.openTabs[a.activeTabIndex], true
}

// apiTabDirty 判断打开标签是否有未保存编辑；只比较稳定字段。
func (a *apiState) apiTabDirty(tab apiRequestTab) bool {
	if tab.isDraft() {
		return false // 草稿标签没有已保存基线，不显示脏点
	}
	for ci := range a.collections {
		if a.collections[ci].id != tab.collID {
			continue
		}
		for ri := range a.collections[ci].reqs {
			spec := a.collections[ci].reqs[ri]
			if spec.id != tab.reqID {
				continue
			}
			if ci == a.activeColl && ri == a.activeReq {
				return !a.apiWorkingEqualSpec(spec)
			}
			if wd := a.draftsByID[spec.id]; wd != nil {
				return wd.spec.method != spec.method || wd.spec.url != spec.url || wd.spec.body != spec.body ||
					wd.spec.auth != spec.auth || headersDiffer(wd.spec.headers, spec.headers)
			}
			return false
		}
	}
	return false
}

func headersDiffer(a, b []apiHeader) bool {
	if len(a) != len(b) {
		return true
	}
	for i := range a {
		if a[i] != b[i] {
			return true
		}
	}
	return false
}

func (d *nativeWindow) apiTabTitle(tab apiRequestTab) string {
	if tab.isDraft() {
		// 草稿标签使用「请求 N」命名（默认第一个为「请求 1」，与 + 新建请求 的 请求 2/3 连贯）。
		idx := 0
		for i, t := range d.app.api.openTabs {
			if t.isDraft() && t == tab {
				idx = i
			}
		}
		_ = idx
		return d.apiDraftTitle(tab)
	}
	for ci := range d.app.api.collections {
		c := &d.app.api.collections[ci]
		if c.id != tab.collID {
			continue
		}
		for _, r := range c.reqs {
			if r.id == tab.reqID {
				return r.name
			}
		}
	}
	return "请求"
}

// apiStatusSummary 返回底部状态栏的 API 上下文。
func (d *nativeWindow) apiStatusSummary() (text string, busy bool) {
	a := &d.app.api
	env := "默认环境"
	if e := a.activeEnvironment(); e != nil {
		env = e.name
	}
	auth := authStateLabel(a)
	// 分隔符统一为「·」，与 SQL 左下角的简洁间距/圆点风格一致，不再混用「|」。
	if a.pending {
		return fmt.Sprintf("%s · %s · 发送中…", env, auth), true
	}
	if a.response != nil && a.sent && a.response.elapsed > 0 {
		return fmt.Sprintf("%s · %s · 空闲 · %d ms", env, auth, a.response.elapsed.Milliseconds()), false
	}
	return fmt.Sprintf("%s · %s · 空闲", env, auth), false
}

// apiShortcutAction 将 API 快捷键映射为语义动作，便于单测与键盘派发共用。
func apiShortcutAction(vk uintptr, ctrl, shift bool) string {
	if ctrl && !shift && vk == vkReturn {
		return "send"
	}
	if ctrl && !shift && vk == 0x53 {
		return "save"
	}
	if ctrl && !shift && vk == 0x4E { // Ctrl+N
		return "new"
	}
	if !ctrl && !shift && vk == vkEscape {
		return "cancel"
	}
	return ""
}

// apiCursorID 按命中区返回 Win32 光标资源 ID；空区仍为箭头，避免残留 I-beam。
func apiCursorID(kind string) uintptr {
	switch kind {
	case "api-url", "api-sidebar-search", "api-body", "api-hkey", "api-hval", "api-pkey", "api-pval", "api-resp-find":
		return 32513 // IDC_IBEAM
	case "api-splitter", "api-sidebar-resize":
		return 32644 // IDC_SIZEWE
	case "api-method", "api-env", "api-env-menu", "api-auth", "api-send", "api-cancel",
		"api-req-save", "api-coll", "api-req", "api-request-tab", "api-request-tab-close",
		"api-sidebar-tab", "api-coll-new", "api-req-new", "api-side-sb-v", "api-side-sb-h",
		"api-resp-format", "api-resp-copy", "api-resp-export", "api-details", "api-body-format",
		"api-body-lineno", "api-body-wrap", "api-resp-lineno", "api-resp-wrap",
		"api-curl-copy", "api-timeout", "api-history-pick",
		"api-resp-find-open", "api-resp-find-close", "api-resp-find-next", "api-resp-find-prev",
		"api-resp-find-case":
		return 32649 // IDC_HAND
	}
	return 32512 // IDC_ARROW
}

func (d *nativeWindow) applyCursorAtCursor() {
	var pt wapi.POINT
	if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return
	}
	screenToClient.Call(d.hwnd, uintptr(unsafe.Pointer(&pt)))
	kind := ""
	if h, ok := d.hits.at(pt.X, pt.Y); ok {
		kind = h.action.kind
	}
	if d.explorerDragging {
		kind = "api-sidebar-resize"
	}
	if cur, _, _ := loadCursor.Call(0, apiCursorID(kind)); cur != 0 {
		setCursorNative.Call(cur)
	}
}
func (d *nativeWindow) onAPIDoubleClick(x, y int32) bool {
	if d.app.api.authModal || d.app.api.detailsOpen && inside(d.apiDetailsRect(d.layout.client), x, y) {
		return false
	}
	h, ok := d.hits.at(x, y)
	if !ok {
		return false
	}
	switch h.action.kind {
	case "api-coll":
		i := h.action.n
		if i >= 0 && i < len(d.app.api.collections) {
			d.toggleAPICollection(d.app.api.collections[i].id)
			return true
		}
	case "api-req":
		d.selectAPIRequest(h.action.a, h.action.b)
		return true
	case "api-request-tab":
		d.activateAPITab(h.action.n)
		return true
	case "api-history-pick":
		d.openAPIHistoryDraft(h.action.n)
		return true
	}
	return false
}

// openAPIMethodPopup 打开方法下拉；定位统一走 openToolPopup → monitorWorkArea。
func (d *nativeWindow) openAPIMethodPopup() {
	if d.app.api.pending {
		return
	}
	d.openToolPopup("api-method", d.app.api.methodAnchor)
}

// openAPIEnvPopup 打开右上角环境胶囊下拉。
func (d *nativeWindow) openAPIEnvPopup() {
	d.openToolPopup("api-env-menu", d.app.api.envAnchor)
}

func (d *nativeWindow) setAPIMethod(m string) {
	m = strings.ToUpper(strings.TrimSpace(m))
	if m == "" || d.app.api.pending {
		return
	}
	d.app.api.method = m
	d.invalidate()
}

// activateAPITab 切换请求标签；不复制草稿，按稳定 ID 重新载入。
func (d *nativeWindow) activateAPITab(index int) {
	d.apiPruneTabs()
	a := &d.app.api
	if index < 0 || index >= len(a.openTabs) {
		return
	}
	a.activeTabIndex = index
	tab := a.openTabs[index]
	if tab.isDraft() {
		a.activeColl, a.activeReq = -1, -1
		a.viewID++
		a.resetWorkingFields()
		a.method = "GET"
		apiClearResponseSession(a)
		d.invalidate()
		return
	}
	d.selectAPIRequest(tab.collID, tab.reqID)
	d.invalidate()
}

// wsEnvironCapsule 绘制右上角环境切换胶囊（对齐 SQL 连接胶囊）。
func (d *nativeWindow) wsEnvironCapsule(dc uintptr, r wapi.RECT, name string, hover bool) {
	if r.Right <= r.Left {
		return
	}
	p, px := d.painter, d.px
	pal := d.ws()
	bg := pal.Surface3
	if hover {
		bg = pal.Surface4
	}
	p.roundRect(dc, r, px(6), bg)
	p.roundFrame(dc, r, px(6), pal.Border, 1)
	aaCircleFill(dc, r.Left+px(11), (r.Top+r.Bottom)/2, px(3), pal.Green)
	textX := r.Left + px(19)
	textR := box(textX, r.Top, max(0, r.Right-px(18)-textX), r.Bottom-r.Top)
	p.textLeft(dc, textR, p.status, pal.Text, name)
	// 补齐右侧下拉箭头，消除文字偏左、右侧大块留白的错位感。
	drawChevron(dc, p, r.Right-px(9), (r.Top+r.Bottom)/2, px(4), true, pal.Text3)
}

// apiEnvironCapsuleWidth 返回环境胶囊的内容自适应宽度（圆点 + 名称 + 箭头 + 内边距）。
func (d *nativeWindow) apiEnvironCapsuleWidth(dc uintptr, name string) int32 {
	return d.px(19) + textWidth(dc, d.painter.status, name) + d.px(18)
}

// paintAPIRequestTabs 绘制请求标签栏、脏点、关闭与右侧新建入口。
func (d *nativeWindow) paintAPIRequestTabs(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	pal := d.ws()
	a := &d.app.api
	p.fillRect(dc, r, pal.Surface2)
	p.hLine(dc, r.Left, r.Bottom-1, r.Right-r.Left, pal.Border)
	pad := d.apiWorkPad()
	newLabel := apiNewRequestLabel
	newW := textWidth(dc, p.bodyStrong, newLabel) + px(24)
	newR := box(r.Right-pad-newW, r.Top+px(7), newW, r.Bottom-r.Top-px(14))
	envName := "默认"
	if e := a.activeEnvironment(); e != nil {
		envName = e.name
	}
	envW := d.apiEnvironCapsuleWidth(dc, envName)
	envR := box(newR.Left-px(8)-envW, r.Top+px(6), envW, r.Bottom-r.Top-px(12))
	d.wsEnvironCapsule(dc, envR, envName, d.hoverIn(envR))
	a.envAnchor = envR
	d.hits.addFocus(envR, act("api-env-menu", "", 0), "切换环境")
	tabsRight := envR.Left - px(8)
	// 标签溢出检测：先按每标签固定宽度测量，判断是否需要右侧 < > ▾ 溢出控件。
	tabW := func(i int) int32 {
		return min(px(170), max(px(78), textWidth(dc, p.body, d.apiTabTitle(a.openTabs[i]))+px(42)))
	}
	totalW := int32(0)
	for i := range a.openTabs {
		totalW += tabW(i) + px(2)
	}
	availTabsW := tabsRight - (r.Left + pad)
	needOverflow := totalW > availTabsW
	ovW := int32(0)
	if needOverflow {
		ovW = px(30)*2 + px(22) // < + > + ▾
	}
	tabRegionRight := tabsRight
	if needOverflow {
		tabRegionRight = tabsRight - ovW - px(6)
	}
	// 依据 apiTabScroll 做窗口化，保证活动标签尽量可见且右缘不越过 tabRegionRight。
	if a.apiTabScroll < 0 {
		a.apiTabScroll = 0
	}
	if a.activeTabIndex >= 0 && a.activeTabIndex < a.apiTabScroll {
		a.apiTabScroll = a.activeTabIndex
	}
	if needOverflow {
		// 从 apiTabScroll 起累计宽度，装不下则回退，保证活动标签可见。
		for a.apiTabScroll < len(a.openTabs)-1 {
			w := int32(0)
			for i := a.apiTabScroll; i < len(a.openTabs); i++ {
				w += tabW(i) + px(2)
				if a.activeTabIndex == i {
					break
				}
			}
			if w <= tabRegionRight-(r.Left+pad) {
				break
			}
			a.apiTabScroll++
		}
	}
	x := r.Left + pad
	for i := a.apiTabScroll; i < len(a.openTabs); i++ {
		tab := a.openTabs[i]
		title := d.apiTabTitle(tab)
		dirty := a.apiTabDirty(tab)
		tw := tabW(i)
		if x+tw > tabRegionRight {
			break
		}
		tr := box(x, r.Top+px(5), tw, r.Bottom-r.Top-px(10))
		active := i == a.activeTabIndex
		if active {
			p.roundRect(dc, tr, px(6), pal.Surface)
			p.hLine(dc, tr.Left+px(8), tr.Bottom-px(1), tr.Right-tr.Left-px(16), pal.Accent)
		} else if d.hoverIn(tr) {
			p.roundRect(dc, tr, px(6), pal.Surface3)
		}
		ink := pal.Text2
		if active {
			ink = pal.Text
		}
		textLeft := tr.Left + px(9)
		if dirty {
			// 未保存圆点 •：置于标签标题左侧，与「有未保存修改」的保存按钮高亮联动。
			dotX := tr.Left + px(8)
			aaCircleFill(dc, dotX, (tr.Top+tr.Bottom)/2, px(2), c.Warning)
			textLeft = dotX + px(6)
		}
		d.v4TextLeft(dc, box(textLeft, tr.Top, max(0, tr.Right-textLeft-px(22)), tr.Bottom-tr.Top), p.body, ink, title)
		d.hits.addFocus(tr, act("api-request-tab", "", i), title)
		closeR := box(tr.Right-px(22), tr.Top+px(4), px(20), px(20))
		if active || d.hoverIn(tr) {
			p.textCenter(dc, closeR, p.status, pal.Text3, "×")
			d.hits.addFocus(closeR, act("api-request-tab-close", "", i), "关闭 "+title)
		}
		x += tw + px(2)
	}
	// 溢出滚动控件 < > ▾：翻页与全部标签下拉。
	if needOverflow {
		ovY := r.Top + px(6)
		ovH := r.Bottom - r.Top - px(12)
		leftR := box(tabRegionRight+px(4), ovY, px(26), ovH)
		rightR := box(leftR.Right+px(2), ovY, px(26), ovH)
		allR := box(rightR.Right+px(2), ovY, px(22), ovH)
		drawOk := a.apiTabScroll > 0
		d.drawAPIGhostButton(dc, leftR, "<", apiGhostButtonStyle{hover: d.hoverIn(leftR), disabled: !drawOk})
		if drawOk {
			d.hits.addFocus(leftR, act("api-tabs-scroll-left", "", 0), "向左滚动标签")
		}
		d.drawAPIGhostButton(dc, rightR, ">", apiGhostButtonStyle{hover: d.hoverIn(rightR)})
		d.hits.addFocus(rightR, act("api-tabs-scroll-right", "", 0), "向右滚动标签")
		d.drawAPIGhostButton(dc, allR, "▾", apiGhostButtonStyle{hover: d.hoverIn(allR)})
		d.hits.addFocus(allR, act("api-tabs-all", "", 0), "全部标签")
		a.apiTabsAllAnchor = allR
	}
	if len(a.openTabs) == 0 {
		p.textLeft(dc, box(r.Left+pad, r.Top, max(0, tabsRight-r.Left-pad), r.Bottom-r.Top), p.body, pal.Text3, "未打开请求")
	}
	drawSecondaryButton(dc, p, c, newR, newLabel, true, d.hoverIn(newR))
	d.hits.addFocus(newR, act("api-request-tab-new", "", 0), newLabel)
}

// apiCountPill 绘制集合请求数徽标，样式对齐 SQL 对象树数量胶囊。
func apiCountPill(d *nativeWindow, dc uintptr, row wapi.RECT, count int64, c colorToken) {
	if count < 0 {
		return
	}
	p, px := d.painter, d.px
	text := formatCount(count)
	w := textWidth(dc, p.status, text) + px(10)
	pill := box(row.Right-px(8)-w, row.Top+(row.Bottom-row.Top-px(17))/2, w, px(17))
	aaFillRoundRect(dc, p, pill, px(8), c.Raised)
	p.textCenter(dc, pill, p.status, c.Text3, text)
}

// apiIconButton 绘制与 SQL 对象浏览器一致的 24×24 图标按钮。
func apiIconButton(d *nativeWindow, dc uintptr, c colorToken, r wapi.RECT, draw func(wapi.RECT)) {
	if r.Right <= r.Left {
		return
	}
	p, px := d.painter, d.px
	if d.hoverIn(r) {
		p.roundRect(dc, r, px(6), c.Hover)
		p.roundFrame(dc, r, px(6), c.Border, 1)
	}
	draw(box(r.Left+px(5), r.Top+px(5), r.Right-r.Left-px(10), r.Bottom-r.Top-px(10)))
}

// paintAPISidebarSearch 复用 SQL 搜索框的圆角、边框、高度与左右内边距。
func paintAPISidebarSearch(d *nativeWindow, dc uintptr, r wapi.RECT, pal v4Palette) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	p, px := d.painter, d.px
	// 聚焦时使用主题强调色描边（与原生 EDIT 焦点一致）。
	focused := d.sidebarFilter.apiHwnd != 0 && !d.keyboardFocus
	if h := d.sidebarFilter.apiHwnd; h != 0 {
		if f, _, _ := uiaNativeFocus.Call(); f == h {
			focused = true
		}
	}
	border := pal.BorderStrong
	if focused {
		border = pal.Accent
	}
	aaFillRoundRect(dc, p, r, px(7), pal.Surface3)
	aaStrokeRoundRect(dc, p, r, px(7), border, condI32(focused, 2, 1))
	iconR := box(r.Left+px(9), r.Top+(r.Bottom-r.Top-px(13))/2, px(13), px(13))
	v4SearchIcon(dc, iconR, pal.Text3)
	text := d.app.api.sidebarSearch
	clear := box(r.Right-px(26), r.Top+(r.Bottom-r.Top-px(18))/2, px(18), px(18))
	if d.sidebarFilterEditActive(sidebarFilterAPI) {
		// 文字与占位词由原生 EDIT（含 cue banner）负责，避免与自绘文字重影。
		if text != "" {
			if d.hoverIn(clear) {
				aaFillRoundRect(dc, p, clear, px(4), pal.Surface4)
			}
			aaLine(dc, clear.Left+px(5), clear.Top+px(5), clear.Right-px(5), clear.Bottom-px(5), pal.Text3, 1.3)
			aaLine(dc, clear.Left+px(5), clear.Bottom-px(5), clear.Right-px(5), clear.Top+px(5), pal.Text3, 1.3)
			d.hits.addFocus(clear, act("api-sidebar-search-clear", "", 0), "清空筛选")
		}
		return
	}
	// 无原生控件（离屏/测试）时退化为自绘文字与占位词。
	textR := box(iconR.Right+px(6), r.Top, r.Right-iconR.Right-px(14), r.Bottom-r.Top)
	if text == "" {
		p.textLeft(dc, textR, p.status, pal.Text3, d.sidebarFilterCue(sidebarFilterAPI))
	} else {
		p.textLeft(dc, textR, p.status, pal.Text, objectSearchVisibleTail(dc, p.status, text, textR.Right-textR.Left))
	}
}

func (d *nativeWindow) paintAPISidebarTabs(dc uintptr, side wapi.RECT) {
	p, px := d.painter, d.px
	pal := d.v4Panel()
	tabbar := box(side.Left, side.Bottom-px(v4TabbarPadV*2+v4TabBtnH), side.Right-side.Left, px(v4TabbarPadV*2+v4TabBtnH))
	p.fillRect(dc, tabbar, pal.Surface2)
	p.hLine(dc, tabbar.Left, tabbar.Top, tabbar.Right-tabbar.Left, pal.Border)
	labels := apiSidebarTabLabels()
	for i, label := range labels {
		r := d.v4TabRect(side, i)
		active := d.app.api.sidebarTab == i
		fill, border, fg := pal.Surface, pal.BorderStrong, pal.Text2
		if active {
			fill, border, fg = pal.AccentSoft, blendColor(pal.AccentSoft, pal.Accent, 0.35), pal.Accent
		}
		aaFillRoundRect(dc, p, r, px(7), fill)
		aaStrokeRoundRect(dc, p, r, px(7), border, 1)
		// 底部三个切换按钮必须完整显示图标与文字，绝不出现「集… / 历… / 环…」裁切。
		// 宽度足够时图标 + 文字；极窄时优先保文字（丢弃图标），始终不让省略号出现。
		iconW := px(apiSideTabIcon)
		showIcon := r.Right-r.Left >= d.apiSidebarTabNeededWidth(dc, label)
		textL := r.Left + px(apiSideTabPadL)
		if showIcon {
			iconR := box(textL, r.Top+(r.Bottom-r.Top-iconW)/2, iconW, iconW)
			switch i {
			case 0:
				v4DatabaseIcon(dc, iconR, fg)
			case 1:
				v4ClockIcon(dc, iconR, fg)
			default:
				v4TableIcon(dc, iconR, fg)
			}
			textL = iconR.Right + px(apiSideTabGap)
		}
		textR := box(textL, r.Top, max(0, r.Right-px(apiSideTabPadR)-textL), r.Bottom-r.Top)
		d.v4TextLeft(dc, textR, p.status, fg, label)
		d.hits.addFocus(r, act("api-sidebar-tab", "", i), label)
	}
}
func apiJSONPretty(src string) (string, bool) {
	trimmed := strings.TrimSpace(src)
	if trimmed == "" {
		return src, false
	}
	var v any
	if err := json.Unmarshal([]byte(trimmed), &v); err != nil {
		return src, false
	}
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return src, false
	}
	return string(out), true
}

// apiJSONMinify 压缩合法 JSON；非法输入原样返回。
func apiJSONMinify(src string) (string, bool) {
	trimmed := strings.TrimSpace(src)
	if trimmed == "" {
		return src, false
	}
	var v any
	if err := json.Unmarshal([]byte(trimmed), &v); err != nil {
		return src, false
	}
	out, err := json.Marshal(v)
	if err != nil {
		return src, false
	}
	return string(out), true
}

// apiJSONLooksJSON 做轻量判断，避免对纯文本强行高亮。
func apiJSONLooksJSON(src string) bool {
	t := strings.TrimSpace(src)
	return strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")
}

// apiRowArrowRect 以实际绘制箭头中心反推 20x20 命中区。
func apiRowArrowRect(row wapi.RECT, arrowCenterX int32, px func(int32) int32) wapi.RECT {
	size := px(20)
	return box(arrowCenterX-size/2, row.Top+(row.Bottom-row.Top-size)/2, size, size)
}

// apiSidebarTreeRect 返回与 SQL 相同的标题/搜索留白后的树视口。
func apiSidebarTreeRect(side wapi.RECT, px func(int32) int32) wapi.RECT {
	top := side.Top + px(v4HeaderH+v4SearchPadV*2+v4SearchH+v4ContentPadTop)
	bottom := side.Bottom - px(v4TabbarPadV*2+v4TabBtnH+v4ContentPadBottom)
	return box(side.Left+px(v4ContentPadH), top, side.Right-side.Left-px(2*v4ContentPadH), bottom-top)
}

// apiSidebarTabRect 返回底部第 i 个胶囊页签（与 SQL v4TabRect 同源布局）。
func apiSidebarTabRect(side wapi.RECT, index int, px func(int32) int32) wapi.RECT {
	padX, padY := px(v4TabbarPadH), px(v4TabbarPadV)
	gap := px(v4TabGap)
	innerW := side.Right - side.Left - 2*padX
	btnW := (innerW - 2*gap) / 3
	top := side.Bottom - padY - px(v4TabBtnH)
	return box(side.Left+padX+int32(index)*(btnW+gap), top, btnW, px(v4TabBtnH))
}

// apiSplitterDragTo 根据鼠标 x 更新比例（用于拖动与测试）。
func (d *nativeWindow) apiSplitterDragTo(x int32, r wapi.RECT) {
	req, _, resp := d.apiPaneRects(r)
	total := resp.Right - req.Left
	if total <= 0 {
		return
	}
	d.app.api.apiSplitRatio = float64(x-req.Left) / float64(total)
	if d.app.api.apiSplitRatio < apiSplitMin {
		d.app.api.apiSplitRatio = apiSplitMin
	}
	if d.app.api.apiSplitRatio > apiSplitMax {
		d.app.api.apiSplitRatio = apiSplitMax
	}
	d.invalidate()
}
