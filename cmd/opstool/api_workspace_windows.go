package main

// V41 API 工作台布局/标签/分栏辅助。保持与 SQL 工作台一致的派生与交互边界。

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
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
	// 兜底宽度与 SQL / SSH 共用同一真源，切换模块时分割线 0px 跳动。
	fallback := d.px(d.ideSidebarDefaultWidth(body))
	if preferred == 0 {
		return fallback
	}
	content := d.apiBodyRect(body)
	panesMin := d.px(apiRequestMin+apiResponseMin) + 2*d.apiWorkPad() + HairlineWidth
	maxWidth := min(d.px(apiSidebarMax), max(fallback, content.Right-content.Left-panesMin))
	return min(max(d.px(preferred), d.px(sidebarCompact)), maxWidth)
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
	clear(a.openTabs[len(kept):])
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

// apiCloseTab 关闭标签；激活标签关闭后优先右邻，再左邻，最后进入 0 标签空态页。
//
// 标签存在未保存脏改动时先弹自绘三选确认（保存并关闭 / 不保存 / 取消），
// 默认焦点在「取消」，避免误丢编辑。
func (d *nativeWindow) apiCloseTab(index int) {
	a := &d.app.api
	if index < 0 || index >= len(a.openTabs) {
		return
	}
	if index != a.activeTabIndex && a.apiTabDirty(a.openTabs[index]) {
		d.activateAPITab(index)
	}
	if index == a.activeTabIndex && a.apiTabDirty(a.openTabs[index]) {
		tab := a.openTabs[index]
		d.showConfirmThird("关闭标签", "「"+d.apiTabTitle(tab)+"」有未保存的修改，关闭前要保存吗？",
			"保存并关闭", "不保存",
			func() { d.saveAndCloseAPITab(index, tab) },
			func() {
				if current, ok := d.apiActiveTab(); !ok || current != tab || a.activeTabIndex != index {
					return
				}
				if !tab.isDraft() {
					delete(a.draftsByID, tab.reqID)
					delete(a.fileDrafts, tab.reqID)
					delete(a.fileScopes, tab.reqID)
					a.activeReq = -1
					a.resetWorkingFields()
				}
				d.apiCloseTabAt(index)
			}) // 不保存
		return
	}
	d.apiCloseTabAt(index)
}

// apiCloseTabsBatch 关闭一组 API 标签（关闭其他 / 关闭右侧 / 关闭全部）。
// 有脏标签时只弹一次聚合确认，确认后按原索引倒序统一清理并关闭，绝不死循环。
func (d *nativeWindow) apiCloseTabsBatch(title string, indices []int) {
	a := &d.app.api
	if a == nil || len(indices) == 0 {
		return
	}
	seen := make(map[int]bool, len(indices))
	idxs := make([]int, 0, len(indices))
	for _, idx := range indices {
		if idx < 0 || idx >= len(a.openTabs) || seen[idx] {
			continue
		}
		seen[idx] = true
		idxs = append(idxs, idx)
	}
	if len(idxs) == 0 {
		return
	}
	slices.Sort(idxs)
	var names []string
	total := 0
	for _, idx := range idxs {
		if a.apiTabDirty(a.openTabs[idx]) {
			total++
			if len(names) < 4 {
				names = append(names, d.apiTabTitle(a.openTabs[idx]))
			}
		}
	}
	closeNow := func() {
		for i := len(idxs) - 1; i >= 0; i-- {
			idx := idxs[i]
			if idx < 0 || idx >= len(a.openTabs) {
				continue
			}
			tab := a.openTabs[idx]
			if tab.history == nil && !tab.isDraft() {
				delete(a.draftsByID, tab.reqID)
				delete(a.fileDrafts, tab.reqID)
				delete(a.fileScopes, tab.reqID)
			}
			d.apiCloseTabAt(idx)
		}
	}
	if total == 0 {
		closeNow()
		return
	}
	msg := fmt.Sprintf("以下 %d 个标签有未保存的修改：\n%s", total, strings.Join(names, "、"))
	if total > len(names) {
		msg += " 等"
	}
	msg += "\n关闭后将放弃这些修改。"
	d.showConfirmWith(title, msg, "关闭标签", closeNow)
}

// apiTabContextMenuIndexAt 返回坐标命中的 API 标签索引：命中标签/关闭框，
// 或落在标签条空白区时取当前激活标签。
func (d *nativeWindow) apiTabContextMenuIndexAt(x, y int32) (int, bool) {
	a := &d.app.api
	if d.app.module != moduleAPI || a.authModal || len(a.openTabs) == 0 {
		return -1, false
	}
	if hit, ok := d.hits.at(x, y); ok {
		switch hit.action.kind {
		case "api-request-tab", "api-request-tab-close":
			if idx := hit.action.n; idx >= 0 && idx < len(a.openTabs) {
				return idx, true
			}
		}
		return -1, false
	}
	_, _, work, _ := d.apiLayout(d.layout.workArea)
	if work.Right <= work.Left {
		return -1, false
	}
	row1, _, _ := d.apiWorkRows(work)
	if inside(row1, x, y) {
		return a.activeTabIndex, true
	}
	return -1, false
}

func (d *nativeWindow) apiTabIndexByValue(tab apiRequestTab) int {
	for i := range d.app.api.openTabs {
		if d.app.api.openTabs[i] == tab {
			return i
		}
	}
	return -1
}

// showAPITabContextMenu 打开 API 标签栏统一右键菜单。
func (d *nativeWindow) showAPITabContextMenu(x, y int32) bool {
	index, ok := d.apiTabContextMenuIndexAt(x, y)
	if !ok || index < 0 {
		return false
	}
	a := &d.app.api
	target := a.openTabs[index]
	items := []explorerMenuEntry{
		{label: "关闭", kind: "api-tab-close", shortcut: "Ctrl+W"},
		{label: "关闭其他", kind: "api-tab-close-others", disabled: len(a.openTabs) <= 1},
		{label: "关闭右侧", kind: "api-tab-close-right", disabled: index >= len(a.openTabs)-1},
		{label: "关闭全部", kind: "api-tab-close-all"},
	}
	screen := wapi.POINT{X: x, Y: y}
	wapi.ClientToScreen(d.hwnd, &screen)
	d.openContextMenu(items, screen.X, screen.Y, func(kind string) {
		cur := d.apiTabIndexByValue(target)
		switch kind {
		case "api-tab-close":
			if cur >= 0 {
				d.apiCloseTab(cur)
			}
		case "api-tab-close-others":
			var idxs []int
			for i := range a.openTabs {
				if a.openTabs[i] != target {
					idxs = append(idxs, i)
				}
			}
			d.apiCloseTabsBatch("关闭其他标签", idxs)
		case "api-tab-close-right":
			if cur >= 0 {
				var idxs []int
				for i := cur + 1; i < len(a.openTabs); i++ {
					idxs = append(idxs, i)
				}
				d.apiCloseTabsBatch("关闭右侧标签", idxs)
			}
		case "api-tab-close-all":
			idxs := make([]int, 0, len(a.openTabs))
			for i := range a.openTabs {
				idxs = append(idxs, i)
			}
			d.apiCloseTabsBatch("关闭全部标签", idxs)
		}
	})
	return true
}

func (d *nativeWindow) saveAndCloseAPITab(index int, tab apiRequestTab) {
	if current, ok := d.apiActiveTab(); !ok || current != tab || d.app.api.activeTabIndex != index {
		return
	}
	if d.saveAPIRequest() {
		d.apiCloseTabAt(index)
	}
}

// apiCloseTabAt 执行实际关闭（不询问），供确认回调与未修改标签复用。
func (d *nativeWindow) apiCloseTabAt(index int) {
	a := &d.app.api
	if index < 0 || index >= len(a.openTabs) {
		return
	}
	closing := a.openTabs[index]
	if closing.history != nil {
		if closing.history == a.activeHistory {
			a.resetWorkingFields()
		}
		a.forgetHistoryDraft(closing.history)
	}
	a.openTabs = slices.Delete(a.openTabs, index, index+1)
	if len(a.openTabs) == 0 {
		// 关闭最后一个标签：进入 0 标签空态欢迎页（隐藏标签条、不回弹旧标签）。
		a.activeTabIndex = -1
		a.activeColl, a.activeReq = -1, -1
		a.viewID++
		a.resetWorkingFields()
		a.method = "GET"
		d.dropAPIResponse(a, true, true)
		d.invalidate()
		return
	}
	if a.activeTabIndex > index {
		a.activeTabIndex--
	} else if a.activeTabIndex == index {
		a.activeTabIndex = min(index, len(a.openTabs)-1)
	}
	d.activateAPITab(a.activeTabIndex)
	// Even a background tab without a response can release a draft.
	d.memoryDropped(0, true)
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
	if base := tab.history; base != nil {
		if base == a.activeHistory {
			return !a.apiWorkingEqualSpec(*base) || len(a.fileDrafts[base.id]) > 0
		}
		if draft := a.draftsByID[base.id]; draft != nil {
			return draft.historyDirty
		}
		return false
	}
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
	if tab.history != nil {
		return tab.history.name
	}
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
	case "api-param-paste", "api-body-check", "api-env-edit", "api-env-pick", "api-tree-fold", "api-tree-copy", "api-ptoggle", "api-htoggle", "api-batch-start", "api-batch-cancel", "api-assert-add", "api-assert-del", "api-method", "api-env", "api-env-menu", "api-auth", "api-send", "api-cancel",
		"api-req-save", "api-coll", "api-coll-toggle", "api-coll-more", "api-req-more", "api-req", "api-request-tab", "api-request-tab-close",
		"api-sidebar-tab", "api-coll-new", "api-req-new", "api-side-sb-v", "api-side-sb-h",
		"api-resp-mode", "api-resp-overflow", "api-resptab", "api-resp-copy", "api-resp-export", "api-details", "api-diag-link", "api-curl-menu", "api-body-format",
		"api-body-lineno", "api-body-wrap", "api-resp-lineno", "api-resp-wrap",
		"api-curl-copy", "api-ssh-route", "api-timeout", "api-network", "api-history-pick", "api-body-minify", "api-soap-template",
		"api-resp-find-open", "api-resp-find-close", "api-resp-find-next", "api-resp-find-prev",
		"api-resp-find-case", "status-reclaim-memory":
		return 32649 // IDC_HAND
	}
	return 32512 // IDC_ARROW
}

func (d *nativeWindow) applyCursorAtCursor() {
	var pt wapi.POINT
	if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return
	}
	procScreenToClient.Call(d.hwnd, uintptr(unsafe.Pointer(&pt)))
	kind := ""
	if h, ok := d.hits.at(pt.X, pt.Y); ok {
		kind = h.action.kind
	}
	if d.explorerDragging {
		kind = "api-sidebar-resize"
	}
	if cur, _, _ := procLoadCursorW.Call(0, apiCursorID(kind)); cur != 0 {
		procSetCursor.Call(cur)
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
		// 双击复用首次点击打开的标签。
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
	d.activateCurrentAPITab(index)
}

func (d *nativeWindow) activateCurrentAPITab(index int) {
	a := &d.app.api
	if index < 0 || index >= len(a.openTabs) {
		return
	}
	a.activeTabIndex = index
	tab := a.openTabs[index]
	if tab.isDraft() {
		if tab.history != nil && tab.history == a.activeHistory {
			d.invalidate()
			return
		}
		a.stashWorkingDraft()
		a.sidebarCollID = ""
		a.activeColl, a.activeReq = -1, -1
		a.viewID++
		a.resetWorkingFields()
		a.method = "GET"
		if base := tab.history; base != nil {
			a.activeHistory = base
			a.method, a.url = base.method, base.url
			a.loadWorkingDraft(base.id)
		}
		d.dropAPIResponse(a, true)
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
	p.fillRect(dc, r, c.TabStripBg)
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
		return min(px(170), max(px(78), textWidth(dc, p.bodyStrong, d.apiTabTitle(a.openTabs[i]))+px(42)))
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
	maxStart := 0
	if needOverflow {
		// 末段标签刚好全部装入视口时的首个可见索引，即为右滚最大索引。
		tailW := int32(0)
		maxStart = max(0, len(a.openTabs)-1)
		for i := len(a.openTabs) - 1; i >= 0; i-- {
			tailW += tabW(i) + px(2)
			if tailW <= tabRegionRight-(r.Left+pad) {
				maxStart = i
			} else {
				break
			}
		}
	}
	a.apiMaxTabScroll = maxStart

	x := r.Left + pad
	lastDrawn := a.apiTabScroll - 1
	for i := a.apiTabScroll; i < len(a.openTabs); i++ {
		tab := a.openTabs[i]
		title := d.apiTabTitle(tab)
		dirty := a.apiTabDirty(tab)
		tw := tabW(i)
		if x+tw > tabRegionRight {
			break
		}
		lastDrawn = i
		tr := d.workspaceTabRect(r, x, tw)
		active := i == a.activeTabIndex
		font, ink := d.paintWorkspaceTab(dc, tr, active)
		textLeft := tr.Left + px(9)
		if dirty {
			// 未保存圆点 •：置于标签标题左侧，与「有未保存修改」的保存按钮高亮联动。
			dotX := tr.Left + px(8)
			aaCircleFill(dc, dotX, (tr.Top+tr.Bottom)/2, px(2), c.Warning)
			textLeft = dotX + px(6)
		}
		d.v4TextLeft(dc, box(textLeft, tr.Top, max(0, tr.Right-textLeft-px(22)), tr.Bottom-tr.Top), font, ink, title)
		d.hits.addFocus(tr, act("api-request-tab", "", i), title)
		closeR := box(tr.Right-px(22), tr.Top+(tr.Bottom-tr.Top-px(20))/2, px(20), px(20))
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
		canScrollRight := needOverflow && lastDrawn < len(a.openTabs)-1
		d.drawAPIGhostButton(dc, rightR, ">", apiGhostButtonStyle{hover: canScrollRight && d.hoverIn(rightR), disabled: !canScrollRight})
		if canScrollRight {
			d.hits.addFocus(rightR, act("api-tabs-scroll-right", "", 0), "向右滚动标签")
		}
		d.drawAPIGhostButton(dc, allR, "⋯", apiGhostButtonStyle{hover: d.hoverIn(allR)})
		d.hits.addFocus(allR, act("api-tabs-all", "", 0), "全部标签")
		a.apiTabsAllAnchor = allR
	}
	if len(a.openTabs) == 0 {
		label := "未保存草稿"
		if spec := a.activeRequestSpec(); spec != nil {
			label = "预览 · " + spec.name
		}
		p.textLeft(dc, box(r.Left+pad, r.Top, max(0, tabsRight-r.Left-pad), r.Bottom-r.Top), p.body, pal.Text3, label)
	}
	d.toolbarAction(dc, newR, newLabel, true, d.hoverIn(newR))
	d.hits.addFocus(newR, act("api-request-tab-new", "", 0), newLabel)
}

// paintAPISidebarSearch 复用 SQL 搜索框的圆角、边框、高度与左右内边距。
func paintAPISidebarSearch(d *nativeWindow, dc uintptr, r wapi.RECT, pal v4Palette) {
	d.paintExplorerSearch(dc, r, pal, sidebarFilterAPI, "api-sidebar-search-clear")
}

func (d *nativeWindow) paintAPISidebarTabs(dc uintptr, side wapi.RECT) {
	_, _, _, footer := d.v4Geometry(side)
	labels := apiSidebarTabLabels()
	d.paintSidebarSegments(dc, side, footer, d.ideSidePanel(), d.app.api.sidebarTab, [3]sidebarSegment{
		{labels[0], v4DatabaseIcon, act("api-sidebar-tab", "", 0)},
		{labels[1], v4ClockIcon, act("api-sidebar-tab", "", 1)},
		{labels[2], v4TableIcon, act("api-sidebar-tab", "", 2)},
	})
}
func apiJSONPretty(src string) (string, bool) {
	trimmed := strings.TrimSpace(src)
	if trimmed == "" {
		return src, false
	}
	var out bytes.Buffer
	if err := json.Indent(&out, []byte(trimmed), "", "  "); err != nil {
		return src, false
	}
	return out.String(), true
}

// apiJSONMinify 压缩合法 JSON；非法输入原样返回。
func apiJSONMinify(src string) (string, bool) {
	trimmed := strings.TrimSpace(src)
	if trimmed == "" {
		return src, false
	}
	var out bytes.Buffer
	if err := json.Compact(&out, []byte(trimmed)); err != nil {
		return src, false
	}
	return out.String(), true
}

// apiJSONLooksJSON 做轻量判断，避免对纯文本强行高亮。
func apiJSONLooksJSON(src string) bool {
	t := strings.TrimSpace(src)
	return strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")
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
