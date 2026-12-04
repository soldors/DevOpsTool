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
)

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
	_, side, req, _ := d.apiLayout(r)
	_ = side
	splitW := d.px(10)
	return box(req.Right, req.Top, splitW, req.Bottom-req.Top)
}

func (d *nativeWindow) apiLayoutWithSplit(r wapi.RECT) (side, req, split, resp wapi.RECT) {
	_, side, req, resp = d.apiLayout(r)
	split = box(req.Right, req.Top, resp.Left-req.Right, req.Bottom-req.Top)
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
		if valid[t.collID+"\x00"+t.reqID] {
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
		a.activeTabIndex = -1
		a.activeColl, a.activeReq = -1, -1
		a.viewID++
		apiClearResponseSession(a)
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
				return a.method != spec.method || a.url != spec.url || a.body != spec.body ||
					a.authStyle != spec.auth || headersDiffer(a.headers, spec.headers)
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
	if a.pending {
		return fmt.Sprintf("%s · %s | 发送中…", env, auth), true
	}
	if a.response != nil && a.sent && a.response.elapsed > 0 {
		return fmt.Sprintf("%s · %s | 空闲 · %d ms", env, auth, a.response.elapsed.Milliseconds()), false
	}
	return fmt.Sprintf("%s · %s | 空闲", env, auth), false
}

// apiShortcutAction 将 API 快捷键映射为语义动作，便于单测与键盘派发共用。
func apiShortcutAction(vk uintptr, ctrl, shift bool) string {
	if ctrl && !shift && vk == vkReturn {
		return "send"
	}
	if ctrl && !shift && vk == 0x53 {
		return "save"
	}
	if !ctrl && !shift && vk == vkEscape {
		return "cancel"
	}
	return ""
}

// apiCursorID 按命中区返回 Win32 光标资源 ID；空区仍为箭头，避免残留 I-beam。
func apiCursorID(kind string) uintptr {
	switch kind {
	case "api-url", "api-sidebar-search", "api-body", "api-hkey", "api-hval", "api-pkey", "api-pval":
		return 32513 // IDC_IBEAM
	case "api-splitter":
		return 32644 // IDC_SIZEWE
	case "api-method", "api-env", "api-env-menu", "api-auth", "api-send", "api-cancel",
		"api-req-save", "api-coll", "api-req", "api-request-tab", "api-request-tab-close",
		"api-sidebar-tab", "api-coll-new", "api-req-new", "api-side-sb-v", "api-side-sb-h",
		"api-resp-format", "api-resp-copy", "api-resp-export", "api-details", "api-body-format",
		"api-body-lineno", "api-body-wrap", "api-resp-lineno", "api-resp-wrap":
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
	d.selectAPIRequest(tab.collID, tab.reqID)
	d.invalidate()
}

// wsEnvironCapsule 绘制右上角环境切换胶囊（对齐 SQL 连接胶囊）。
func (d *nativeWindow) wsEnvironCapsule(dc uintptr, r wapi.RECT, name string, hover bool) {
	if r.Right <= r.Left {
		return
	}
	p, c, px := d.painter, d.painter.col(), d.px
	bg := c.Raised
	if hover {
		bg = c.Hover
	}
	p.roundRect(dc, r, px(6), bg)
	p.roundFrame(dc, r, px(6), c.Border, 1)
	p.dot(dc, r.Left+px(12), (r.Top+r.Bottom)/2, px(3), c.Success)
	p.textLeft(dc, box(r.Left+px(20), r.Top, r.Right-r.Left-px(24), r.Bottom-r.Top), p.status, c.Text, name)
}

// paintAPIRequestTabs 绘制请求标签栏、脏点、关闭与右侧新建入口。
func (d *nativeWindow) paintAPIRequestTabs(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	a := &d.app.api
	p.fillRect(dc, r, c.Raised)
	p.hLine(dc, r.Left, r.Bottom-1, r.Right-r.Left, c.Border)
	newLabel := "+ 新建请求"
	newW := textWidth(dc, p.bodyStrong, newLabel) + px(24)
	newR := box(r.Right-px(10)-newW, r.Top+px(6), newW, r.Bottom-r.Top-px(12))
	envName := "默认"
	if e := a.activeEnvironment(); e != nil {
		envName = e.name
	}
	envLabel := "● " + envName
	envW := max(px(74), textWidth(dc, p.status, envLabel)+px(20))
	envR := box(newR.Left-px(8)-envW, r.Top+px(6), envW, r.Bottom-r.Top-px(12))
	d.wsEnvironCapsule(dc, envR, envName, d.hoverIn(envR))
	a.envAnchor = envR
	d.hits.addFocus(envR, act("api-env-menu", "", 0), "切换环境")
	tabsRight := envR.Left - px(8)
	x := r.Left + px(8)
	for i, tab := range a.openTabs {
		title := d.apiTabTitle(tab)
		dirty := a.apiTabDirty(tab)
		tw := min(px(170), max(px(78), textWidth(dc, p.body, title)+px(42)))
		if x+tw > tabsRight {
			break
		}
		tr := box(x, r.Top+px(5), tw, r.Bottom-r.Top-px(10))
		active := i == a.activeTabIndex
		if active {
			p.roundRect(dc, tr, px(6), c.Panel)
			p.hLine(dc, tr.Left+px(8), tr.Bottom-px(1), tr.Right-tr.Left-px(16), c.Accent)
		} else if d.hoverIn(tr) {
			p.roundRect(dc, tr, px(6), c.Hover)
		}
		ink := c.Muted
		if active {
			ink = c.Text
		}
		p.textLeft(dc, box(tr.Left+px(9), tr.Top, tr.Right-tr.Left-px(26), tr.Bottom-tr.Top), p.body, ink, title)
		if dirty {
			p.dot(dc, tr.Right-px(18), (tr.Top+tr.Bottom)/2, px(2), c.Warning)
		}
		d.hits.addFocus(tr, act("api-request-tab", "", i), title)
		closeR := box(tr.Right-px(22), tr.Top+px(4), px(20), px(20))
		if active || d.hoverIn(tr) {
			p.textCenter(dc, closeR, p.status, c.Muted, "×")
			d.hits.addFocus(closeR, act("api-request-tab-close", "", i), "关闭 "+title)
		}
		x += tw + px(2)
	}
	if len(a.openTabs) == 0 {
		p.textLeft(dc, box(r.Left+px(14), r.Top, tabsRight-r.Left-px(14), r.Bottom-r.Top), p.body, c.Muted, "未打开请求")
	}
	drawSecondaryButton(dc, p, c, newR, "新建请求", true, d.hoverIn(newR))
	d.hits.addFocus(newR, act("api-request-tab-new", "", 0), "新建请求")
}

// paintAPISidebarTabs 绘制侧栏底部 集合/历史/环境 页签。
func (d *nativeWindow) paintAPISidebarTabs(dc uintptr, side wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	labels := []string{"集合", "历史", "环境"}
	for i, label := range labels {
		tr := apiSidebarTabRect(side, i, px)
		active := d.app.api.sidebarTab == i
		if active {
			p.hLine(dc, tr.Left+px(10), tr.Top+px(2), tr.Right-tr.Left-px(20), c.Accent)
		}
		ink := c.Muted
		if active {
			ink = c.Text
		}
		p.textCenter(dc, tr, p.body, ink, label)
		d.hits.addFocus(tr, act("api-sidebar-tab", "", i), label)
	}
	p.hLine(dc, side.Left, side.Bottom-px(apiSideTabsH), side.Right-side.Left, c.Border)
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

// apiSidebarTreeRect 返回页签上方的树视口（为底部页签预留高度）。
func apiSidebarTreeRect(side wapi.RECT, px func(int32) int32) wapi.RECT {
	return box(side.Left, side.Top+px(apiHeaderHeight+30), side.Right-side.Left,
		side.Bottom-side.Top-px(apiHeaderHeight+30+apiSideTabsH+8))
}

// apiSidebarTabRect 返回底部页签矩形。
func apiSidebarTabRect(side wapi.RECT, index int, px func(int32) int32) wapi.RECT {
	y := side.Bottom - px(apiSideTabsH)
	w := (side.Right - side.Left) / 3
	return box(side.Left+int32(index)*w, y, w, px(apiSideTabsH))
}

// apiSplitterDragTo 根据鼠标 x 更新比例（用于拖动与测试）。
func (d *nativeWindow) apiSplitterDragTo(x int32, r wapi.RECT) {
	_, req, _, resp := d.apiLayoutWithSplit(r)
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
