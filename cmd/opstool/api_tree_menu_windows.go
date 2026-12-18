package main

// api_tree_menu_windows.go · API 集合树右键上下文菜单（集合 / 接口 / 空白区）与联动。
//
// 复用 SQL 对象浏览器同款自绘弹出菜单（explorerMenuEntry）与自绘模态底座：
//   - 集合：新建请求 / 批量运行 / 新建子文件夹 / 分隔线 / 重命名 / 移动 / 分隔线 / 删除集合（红）
//   - 接口：打开请求 / 复制 cURL / 分隔线 / 重命名 / 创建副本 / 移动 / 分隔线 / 删除请求（红）
//   - 空区：新建集合 / 导入 cURL / 刷新（仅「集合」视图生效）
//
// 右键命中节点会先切换选中态并重绘；重命名/删除全部走自绘模态（禁止原生 MessageBoxW）。
// 删除集合/接口时同步关闭其标签页，标签清空后回落默认草稿标签（请求 1）。

import (
	"strings"

	"github.com/twgh/xcgui/wapi"
)

// 测试注入 seam：非 nil 时替代自绘弹窗（避免自动化测试进入消息循环）。
// 生产路径始终使用仓内自绘模态底座（showModalValidated / showConfirmWith），
// 绝不调用原生 MessageBoxW。
var (
	apiTreePromptHook  func(d *nativeWindow, collID, reqID string) bool
	apiTreeConfirmHook func(d *nativeWindow, title, message string, onOK func()) bool
)

// apiTreeMenuTargets 描述一次右键的目标。
type apiTreeMenuTargets struct {
	collID string
	reqID  string
	blank  bool
}

// apiTreeMenuAt 解析坐标处的右键目标：节点优先，其次树空白区（仅集合视图）。
func (d *nativeWindow) apiTreeMenuAt(x, y int32) apiTreeMenuTargets {
	if hit, ok := d.hits.at(x, y); ok {
		switch hit.action.kind {
		case "api-coll":
			// 集合行以 action.n 编码集合下标（a 为空）。
			if ci := hit.action.n; ci >= 0 && ci < len(d.app.api.collections) {
				return apiTreeMenuTargets{collID: d.app.api.collections[ci].id}
			}
			return apiTreeMenuTargets{}
		case "api-coll-toggle", "api-coll-more":
			return apiTreeMenuTargets{collID: hit.action.a}
		case "api-req", "api-req-more":
			return apiTreeMenuTargets{collID: hit.action.a, reqID: hit.action.b}
		}
	}
	// 空白区：仅当处于「集合」侧栏视图且落在侧栏卡片内。
	if d.app.module != moduleAPI || d.app.api.sidebarTab != 0 {
		return apiTreeMenuTargets{}
	}
	if d.hwnd != 0 {
		return apiTreeMenuTargets{blank: true}
	}
	return apiTreeMenuTargets{blank: true}
}

// apiTreeBlankVisible 报告某坐标是否落在 API 侧栏树区域（供空白右键判定）。
func (d *nativeWindow) apiTreeBlankVisible(x, y int32) bool {
	_, side, _, _ := d.apiLayout(d.layout.workArea)
	if side.Right <= side.Left || side.Bottom <= side.Top {
		// 无真实布局（离屏/测试）时退化为「非命中即空白」。
		return true
	}
	return x >= side.Left && x < side.Right && y >= side.Top && y < side.Bottom
}

// openAPIContextMenuEx 打开集合树右键菜单（含空白区）。返回是否消费本次右键。
func (d *nativeWindow) openAPIContextMenuEx(x, y int32) bool {
	if d.app.module != moduleAPI || d.app.api.authModal {
		return false
	}
	t := d.apiTreeMenuAt(x, y)
	if t.collID == "" && !t.blank {
		return false
	}
	if t.blank && !d.apiTreeBlankVisible(x, y) {
		return false
	}
	// 命中节点：先切换选中态并重绘（与左键选中一致）。
	if t.collID != "" {
		if t.reqID != "" {
			d.selectAPIRequest(t.collID, t.reqID)
		} else if ci := d.app.api.findCollectionIndex(t.collID); ci >= 0 {
			d.browseAPICollection(ci)
		}
		d.invalidate()
	}
	d.apiCtxColl, d.apiCtxReq = t.collID, t.reqID
	d.apiCtxBlank = t.blank
	d.apiCtxAnchor = box(x, y, 1, 1)
	pt := wapi.POINT{X: x, Y: y}
	wapi.ClientToScreen(d.hwnd, &pt)
	if t.blank {
		d.openContextMenu(d.apiBlankContextItems(), pt.X, pt.Y, d.handleAPIBlankContextChoice)
	} else {
		d.openAPIObjectMenu(pt)
	}
	return true
}

func (d *nativeWindow) openAPIObjectMenu(pt wapi.POINT) {
	a := &d.app.api
	ci := a.findCollectionIndex(d.apiCtxColl)
	if ci < 0 {
		return
	}
	c := &a.collections[ci]
	title := c.name
	if d.apiCtxReq != "" {
		ri := a.findRequestIndex(c.id, d.apiCtxReq)
		if ri < 0 {
			return
		}
		title = c.reqs[ri].name
	}
	d.openTitledContextMenu(title, d.apiContextItems(), pt.X, pt.Y, d.handleAPIContextChoice)
}

func (d *nativeWindow) openAPINewMenu() {
	r := d.app.api.newAnchor
	pt := wapi.POINT{X: r.Left, Y: r.Bottom + d.px(4)}
	wapi.ClientToScreen(d.hwnd, &pt)
	d.openContextMenu([]explorerMenuEntry{
		{label: "新建请求", kind: "request", icon: menuIconPlus},
		{label: "新建集合", kind: "collection", icon: menuIconFolder},
	}, pt.X, pt.Y, func(kind string) {
		switch kind {
		case "collection":
			d.addAPICollection()
		case "request":
			d.addAPIRequest()
		}
	})
}

// apiContextItems 返回右键菜单项（集合 / 接口）。
func (d *nativeWindow) apiContextItems() []explorerMenuEntry {
	a := &d.app.api
	if d.apiCtxReq == "" {
		reqCount := 0
		if ci := a.findCollectionIndex(d.apiCtxColl); ci >= 0 {
			reqCount = len(a.collections[ci].reqs)
		}
		deleteTitle := "删除集合"
		if reqCount > 0 {
			deleteTitle = "删除集合（含 " + itoa(reqCount) + " 个请求）"
		}
		return []explorerMenuEntry{
			{label: "新建请求", kind: "new-request", icon: menuIconPlus},
			{label: "批量运行", kind: "batch", icon: menuIconPlay},
			{label: "新建子文件夹", kind: "new-folder", icon: menuIconFolder},
			{sep: true},
			{label: "重命名", shortcut: "F2", kind: "rename", icon: menuIconEdit},
			{label: "移动文件夹…", kind: "move-folder", icon: menuIconFolder},
			{sep: true},
			{label: deleteTitle, danger: true, kind: "delete", icon: menuIconTrash, shortcut: "Del"},
		}
	}
	return []explorerMenuEntry{
		{label: "打开请求", kind: "open", icon: menuIconPreview},
		{label: "复制 cURL", kind: "curl", icon: menuIconCode},
		{sep: true},
		{label: "重命名", shortcut: "F2", kind: "rename", icon: menuIconEdit},
		{label: "创建副本", kind: "duplicate", icon: menuIconCopy},
		{label: "移动到集合/文件夹…", kind: "move", icon: menuIconFolder},
		{sep: true},
		{label: "删除请求", danger: true, kind: "delete", icon: menuIconTrash, shortcut: "Del"},
	}
}

// apiBlankContextItems 返回树空白区菜单项。
func (d *nativeWindow) apiBlankContextItems() []explorerMenuEntry {
	return []explorerMenuEntry{
		{label: "新建集合", kind: "new-collection", icon: menuIconFolder},
		{label: "导入集合…", kind: "import-collection", icon: menuIconFolder},
		{label: "导入 cURL…", kind: "import-curl", icon: menuIconPaste},
		{sep: true},
		{label: "刷新", kind: "refresh", icon: menuIconRefresh},
	}
}

// handleAPIContextChoice 处理右键菜单选择。
func (d *nativeWindow) handleAPIContextChoice(value string) {
	a := &d.app.api
	collID, reqID := d.apiCtxColl, d.apiCtxReq
	switch value {
	case "open":
		d.apiOpenRequest(collID, reqID)
	case "curl":
		d.apiCopyRequestCurl(collID, reqID)
	case "duplicate":
		d.apiDuplicateRequestNode(collID, reqID)
	case "rename":
		d.apiRenameNode(collID, reqID)
	case "new-request":
		if ci := a.findCollectionIndex(collID); ci >= 0 {
			// 自动展开目标集合，保证新请求在树中可见。
			if a.expandedCollections == nil {
				a.expandedCollections = map[string]bool{}
			}
			a.expandedCollections[collID] = true
			d.selectEmptyAPICollection(ci)
			d.addAPIRequest()
		}
	case "batch":
		d.startAPIBatch(collID)
	case "new-folder":
		d.addAPIFolder(collID)
	case "move-folder", "move":
		pt := wapi.POINT{X: d.apiCtxAnchor.Left, Y: d.apiCtxAnchor.Top}
		wapi.ClientToScreen(d.hwnd, &pt)
		var targets []explorerMenuEntry
		if value == "move-folder" {
			targets = d.apiFolderMoveTargetItems()
		} else {
			targets = d.apiMoveTargetItems()
		}
		d.openTitledContextMenu("移动到", targets, pt.X, pt.Y, func(kind string) {
			// 顶层对应空 ID，菜单派发需要非空动作名。
			id, ok := strings.CutPrefix(kind, "target:")
			if !ok {
				return
			}
			if value == "move-folder" {
				d.moveAPIFolder(collID, id)
			} else {
				d.moveAPIRequest(collID, reqID, id)
			}
		})
	case "delete":
		if reqID == "" {
			if subs, _ := a.folderImpactUI(collID); subs > 0 || a.isFolderLike(collID) {
				d.confirmDeleteAPIFolder(collID)
			} else {
				d.confirmDeleteAPICollectionNode(collID)
			}
		} else {
			d.confirmDeleteAPIRequestNode(collID, reqID)
		}
	}
}

// handleAPIBlankContextChoice 处理树空白区菜单选择。
func (d *nativeWindow) handleAPIBlankContextChoice(value string) {
	switch value {
	case "new-collection":
		d.addAPICollection()
	case "import-collection":
		d.importAPICollection()
	case "import-curl":
		d.dispatch(act("api-curl-import", "", 0))
	case "refresh":
		d.apiPruneTabs()
		d.setToast("集合树已刷新")
		d.invalidate()
	}
}

// ---------- 节点操作 ----------

// apiOpenRequest 打开（或切换到）指定请求的标签页。
func (d *nativeWindow) apiOpenRequest(collID, reqID string) {
	if collID == "" || reqID == "" {
		return
	}
	if d.app.api.findRequestIndex(collID, reqID) < 0 {
		d.setToast("请求不存在")
		return
	}
	d.selectAPIRequest(collID, reqID)
	d.invalidate()
}

// apiCopyRequestCurl 复制指定请求（按其已保存内容）的 cURL 到剪贴板。
func (d *nativeWindow) apiCopyRequestCurl(collID, reqID string) {
	a := &d.app.api
	ci := a.findCollectionIndex(collID)
	ri := a.findRequestIndex(collID, reqID)
	if ci < 0 || ri < 0 {
		d.setToast("请求不存在")
		return
	}
	spec := a.collections[ci].reqs[ri]
	// 用临时快照生成命令，避免复用当前编辑态（可能属于其它请求）。
	tmp := apiState{
		method: spec.method, url: spec.url, body: spec.body,
		headers: append([]apiHeader(nil), spec.headers...), authStyle: spec.auth, flow: spec.flow, sshRoute: spec.sshRoute,
	}
	cmd := apiCurlCommand(&tmp)
	if strings.TrimSpace(cmd) == "" {
		d.setToast("该请求无法生成 cURL")
		return
	}
	if clipboardWriter(d.hwnd, cmd) {
		d.setToast("已复制 cURL：" + spec.name)
		d.invalidate()
		return
	}
	d.setToast("无法写入剪贴板")
}

// apiDuplicateRequestNode 深拷贝请求（方法/URL/参数/请求头/请求体/认证/断言）到同集合。
func (d *nativeWindow) apiDuplicateRequestNode(collID, reqID string) {
	a := &d.app.api
	ci := a.findCollectionIndex(collID)
	ri := a.findRequestIndex(collID, reqID)
	if ci < 0 || ri < 0 {
		d.setToast("请求不存在")
		return
	}
	coll := &a.collections[ci]
	src := coll.reqs[ri]
	dup := apiRequestSpec{
		id:       apiNextRequestID(a),
		name:     apiUniqueRequestName(coll, src.name),
		method:   src.method,
		url:      src.url,
		body:     src.body,
		bodyType: src.bodyType,
		auth:     src.auth,
		credRef:  src.credRef,
		flow:     src.flow, sshRoute: src.sshRoute, timeoutSec: src.timeoutSec,
		headers: append([]apiHeader(nil), src.headers...),
		asserts: append([]apiAssert(nil), src.asserts...),
	}
	coll.reqs = append(coll.reqs, dup)
	if d.live != nil && a.liveMode {
		if err := d.live.api.store.SaveRequest(apiConfigFromSpec(coll.id, dup)); err != nil {
			coll.reqs = coll.reqs[:len(coll.reqs)-1]
			d.setToast("创建副本失败：" + err.Error())
			d.invalidate()
			return
		}
	}
	d.selectAPIRequest(coll.id, dup.id)
	d.setToast("已创建副本：" + dup.name)
	d.invalidate()
}

// apiRenameNode 打开重命名输入弹窗（集合或请求），空名在弹窗内红字提示且不关闭。
func (d *nativeWindow) apiRenameNode(collID, reqID string) {
	if apiTreePromptHook != nil && apiTreePromptHook(d, collID, reqID) {
		return
	}
	a := &d.app.api
	if reqID == "" {
		ci := a.findCollectionIndex(collID)
		if ci < 0 {
			d.setToast("集合不存在")
			return
		}
		current := a.collections[ci].name
		d.showModalValidated(modalInput, "重命名集合", "集合名称", current, "", false,
			"名称不能为空；确认后立即保存并刷新左侧集合树。", "", "保存",
			func(text string) string {
				if strings.TrimSpace(text) == "" {
					return "集合名称不能为空"
				}
				return ""
			},
			func(text string, _ bool) {
				d.renameAPICollection(collID, text)
			})
		return
	}
	ri := a.findRequestIndex(collID, reqID)
	if ri < 0 {
		d.setToast("请求不存在")
		return
	}
	ci := a.findCollectionIndex(collID)
	current := a.collections[ci].reqs[ri].name
	d.showModalValidated(modalInput, "重命名请求", "请求名称", current, "", false,
		"名称不能为空；确认后同步刷新已打开的标签标题。", "", "保存",
		func(text string) string {
			if strings.TrimSpace(text) == "" {
				return "请求名称不能为空"
			}
			return ""
		},
		func(text string, _ bool) {
			d.renameAPIRequest(collID, reqID, text)
		})
}

// confirmDeleteAPICollectionNode 删除集合的二次确认（默认聚焦「取消」，文案含名称与请求数）。
func (d *nativeWindow) confirmDeleteAPICollectionNode(collID string) {
	a := &d.app.api
	ci := a.findCollectionIndex(collID)
	if ci < 0 {
		return
	}
	name := a.collections[ci].name
	count := len(a.collections[ci].reqs)
	msg := "确定删除集合「" + name + "」吗？"
	if count > 0 {
		msg += "该集合含 " + itoa(count) + " 个请求，将一并删除。"
	}
	if a.apiFolderHasChildren(collID) {
		msg += "子文件夹将保留并移至顶层。"
	}
	onOK := func() { d.deleteAPICollectionNode(collID) }
	if apiTreeConfirmHook != nil && apiTreeConfirmHook(d, "删除集合", msg, onOK) {
		return
	}
	d.showConfirmWith("删除集合", msg, "删除", onOK)
}

// confirmDeleteAPIRequestNode 删除请求的二次确认（默认聚焦「取消」）。
func (d *nativeWindow) confirmDeleteAPIRequestNode(collID, reqID string) {
	a := &d.app.api
	ci := a.findCollectionIndex(collID)
	ri := a.findRequestIndex(collID, reqID)
	if ci < 0 || ri < 0 {
		return
	}
	name := a.collections[ci].reqs[ri].name
	msg := "确定删除请求「" + name + "」吗？此操作不可撤销。"
	onOK := func() { d.deleteAPIRequestNode(collID, reqID) }
	if apiTreeConfirmHook != nil && apiTreeConfirmHook(d, "删除请求", msg, onOK) {
		return
	}
	d.showConfirmWith("删除请求", msg, "删除", onOK)
}

// deleteAPICollectionNode 删除集合（含其中请求）并清理归属标签。
func (d *nativeWindow) deleteAPICollectionNode(collID string) bool {
	a := &d.app.api
	ci := a.findCollectionIndex(collID)
	if ci < 0 {
		d.setToast("集合不存在")
		return false
	}
	// 先删集合内请求（store 要求集合为空才能删）。
	if d.live != nil && a.liveMode {
		for _, r := range append([]apiRequestSpec(nil), a.collections[ci].reqs...) {
			if err := d.live.api.store.DeleteRequest(r.id); err != nil {
				d.setToast("删除请求失败：" + err.Error())
				return false
			}
		}
		if err := d.live.api.store.DeleteCollection(collID); err != nil {
			d.setToast(err.Error())
			return false
		}
	}
	a.collections = append(a.collections[:ci], a.collections[ci+1:]...)
	a.restoreAPIRoots()
	if a.activeColl == ci {
		a.activeColl, a.activeReq = -1, -1
		a.resetWorkingFields()
	} else if a.activeColl > ci {
		a.activeColl--
	}
	d.closeAPITabsForCollection(collID)
	d.setToast("已删除集合")
	d.invalidate()
	return true
}

// deleteAPIRequestNode 删除请求并关闭其标签页。
func (d *nativeWindow) deleteAPIRequestNode(collID, reqID string) bool {
	if !d.deleteAPIRequest(collID, reqID) {
		return false
	}
	d.closeAPITabForRequest(collID, reqID)
	d.invalidate()
	return true
}

// ---------- 标签页联动 ----------

// closeAPITabsForCollection 关闭归属该集合的标签页并修正活动标签。
func (d *nativeWindow) closeAPITabsForCollection(collID string) {
	a := &d.app.api
	kept := a.openTabs[:0]
	for _, tab := range a.openTabs {
		if tab.collID == collID && !tab.isDraft() {
			continue
		}
		kept = append(kept, tab)
	}
	a.openTabs = kept
	d.apiNormalizeActiveTab()
}

// closeAPITabForRequest 关闭指定请求的标签页（若已打开）。
func (d *nativeWindow) closeAPITabForRequest(collID, reqID string) {
	a := &d.app.api
	kept := a.openTabs[:0]
	for _, tab := range a.openTabs {
		if tab.collID == collID && tab.reqID == reqID {
			continue
		}
		kept = append(kept, tab)
	}
	a.openTabs = kept
	d.apiNormalizeActiveTab()
}

// apiNormalizeActiveTab 修正活动标签索引；无标签时回落默认草稿标签（请求 1）。
func (d *nativeWindow) apiNormalizeActiveTab() {
	a := &d.app.api
	if len(a.openTabs) == 0 {
		a.activeTabIndex = -1
		a.activeColl, a.activeReq = -1, -1
		d.apiEnsureDefaultTab()
		d.invalidate()
		return
	}
	if a.activeTabIndex < 0 || a.activeTabIndex >= len(a.openTabs) {
		a.activeTabIndex = 0
	}
	tab := a.openTabs[a.activeTabIndex]
	if tab.isDraft() {
		return
	}
	if d.app.api.findRequestIndex(tab.collID, tab.reqID) >= 0 {
		d.selectAPIRequest(tab.collID, tab.reqID)
	}
	d.invalidate()
}

// ---------- 键盘快捷操作（焦点在集合树） ----------

// apiTreeKeyAction 把 F2 / Delete 映射为菜单动作（便于单测与键盘派发共用）。
func apiTreeKeyAction(vk uintptr) string {
	switch vk {
	case 0x71: // F2
		return "rename"
	case 0x2E: // Delete
		return "delete"
	}
	return ""
}

// apiHandleTreeKey 在集合树获得焦点时处理 F2 / Delete。返回是否消费。
func (d *nativeWindow) apiHandleTreeKey(vk uintptr) bool {
	if d.app.module != moduleAPI || d.app.api.authModal || d.app.api.sidebarTab != 0 {
		return false
	}
	if d.modal.open || d.toolPopup.open || d.explorerMenu.open {
		return false
	}
	// 焦点在文本编辑（URL/请求体/请求头/参数/断言）时不拦截 F2/Delete，
	// 避免 Delete 键在输入框内变成「删除请求」。
	if d.app.api.editField != "" || d.app.api.authModal {
		return false
	}
	action := apiTreeKeyAction(vk)
	if action == "" {
		return false
	}
	a := &d.app.api
	collID := a.activeCollectionID()
	reqID := a.activeRequestID()
	if collID == "" {
		d.setToast("请先在集合树中选择集合或请求")
		return true
	}
	d.apiCtxColl, d.apiCtxReq = collID, reqID
	d.handleAPIContextChoice(action)
	return true
}

// openAPITreeMoreMenu 由集合或请求行的 ··· 按钮触发：选中对应节点并弹出同一分组菜单。
func (d *nativeWindow) openAPITreeMoreMenu(collID, reqID string) {
	if d.app.module != moduleAPI || d.app.api.authModal {
		return
	}
	if reqID == "" {
		ci := d.app.api.findCollectionIndex(collID)
		if ci < 0 {
			return
		}
		d.browseAPICollection(ci)
		d.invalidate()
	} else {
		d.selectAPIRequestOnly(collID, reqID)
	}

	d.apiCtxColl, d.apiCtxReq, d.apiCtxBlank = collID, reqID, false
	pt := wapi.POINT{X: d.windowHover.x, Y: d.windowHover.y}
	if d.hwnd != 0 {
		wapi.ClientToScreen(d.hwnd, &pt)
	}
	if pt.X == 0 && pt.Y == 0 {
		pt = wapi.POINT{X: d.px(200), Y: d.px(200)}
	}
	d.openAPIObjectMenu(pt)
}
