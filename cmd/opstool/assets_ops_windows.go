package main

// assets_ops_windows.go · 资产模块：三类资源真实聚合 + 按类型打开/编辑/删除 + 分类感知新建。
//
// 设计：不新建平行数据模型，直接把 API 集合与 SSH 主机聚合进既有 d.app.assets
// （id/name/host/port/kind 语义不变），因此既有卡片布局、命中、筛选与容量逻辑
// 全部沿用，只在此基础上补齐真实计数、状态与按类型动作。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

// assetsSyncFromModules 把 API 集合 / SSH 主机同步进资产列表（幂等）。
//
// 保留既有数据库条目与其它类型条目；API/SSH 以 "api:"/"ssh:" 前缀 id 标记来源，
// 每次同步先移除旧的聚合条目再重建，避免重复与过期。
func (d *nativeWindow) refreshAssetsFromModules() {
	if d == nil || d.app == nil {
		return
	}
	kept := make([]asset, 0, len(d.app.assets))
	for _, a := range d.app.assets {
		if strings.HasPrefix(a.id, "api:") || strings.HasPrefix(a.id, "ssh:") {
			continue
		}
		kept = append(kept, a)
	}
	for _, c := range d.app.api.collections {
		base, methods := assetAPIInfo(c)
		kept = append(kept, asset{
			baseURL: base, methods: methods, id: "api:" + c.id, name: c.name, driver: "API 集合",
			host: fmt.Sprintf("%d 个请求", len(c.reqs)), kind: moduleAPI,
		})
	}
	for _, h := range d.app.ssh.hosts {
		badge := "SSH 主机"
		if h.authKind == sshAuthKey {
			badge = "SSH 私钥"
		} else if h.authKind == sshAuthAgent {
			badge = "SSH 代理"
		}
		jump := h.JumpHostID
		if j := d.sshHostByID(jump); jump != "" && j != nil {
			jump = j.name
		}
		kept = append(kept, asset{
			user: h.user, env: h.env, jump: jump, id: "ssh:" + h.id, name: h.name, driver: badge,
			host: h.host, port: h.port, kind: moduleSSH,
		})
	}
	d.app.assets = kept
}

// assetsKindOf 返回资产在左侧分类中的键。
func assetsKindOf(a asset) string { return kindKey(a.kind) }

// apiTopLevelCollectionNameTaken 报告顶层集合是否已有同名项。
func (d *nativeWindow) apiTopLevelCollectionNameTaken(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || d == nil || d.app == nil {
		return false
	}
	for _, c := range d.app.api.collections {
		if c.parentID == "" && strings.EqualFold(strings.TrimSpace(c.name), name) {
			return true
		}
	}
	return false
}

func (d *nativeWindow) nextAPICollectionDefaultName() string {
	n := len(d.app.api.collections) + 1
	for {
		name := fmt.Sprintf("集合 %d", n)
		if !d.apiTopLevelCollectionNameTaken(name) {
			return name
		}
		n++
	}
}

// openNewAPICollectionModal 在资产页新建入口弹出自绘命名模态框，
// 校验非空与重名后再创建集合（不自动塞入空请求或跳转模块）。
func (d *nativeWindow) openNewAPICollectionModal() {
	if d == nil || d.app == nil {
		return
	}
	a := &d.app.api
	if a.unavailable != "" {
		d.setToast(a.unavailable)
		return
	}
	defaultName := d.nextAPICollectionDefaultName()
	d.showModalValidatedBranded("API", modalInput, "新建 API 集合", "请输入集合名称", defaultName, "", false, "", "", "创建",
		func(text string) string {
			name := strings.TrimSpace(text)
			if name == "" {
				return "集合名称不能为空"
			}
			if d.apiTopLevelCollectionNameTaken(name) {
				return "已存在同名集合"
			}
			return ""
		},
		func(text string, _ bool) {
			d.createAPICollectionFromAssets(strings.TrimSpace(text))
		})
}

func (d *nativeWindow) createAPICollectionFromAssets(name string) {
	a := &d.app.api
	if name == "" || d.apiTopLevelCollectionNameTaken(name) {
		d.setToast("集合名称无效或已存在")
		return
	}
	id := core.NewID("apicoll")
	if d.live != nil && d.live.api != nil && d.live.api.store != nil {
		if err := d.live.api.store.SaveCollection(apicfg.Collection{ID: id, Name: name}); err != nil {
			d.setToast("无法新建 API 集合：" + err.Error())
			d.invalidate()
			return
		}
	}
	a.rememberAPIDraft()
	a.collections = append(a.collections, apiCollection{id: id, name: name})
	a.sidebarCollID = ""
	if a.activeColl < 0 || a.activeColl >= len(a.collections)-1 {
		a.activeColl, a.activeReq = len(a.collections)-1, -1
	}
	d.refreshAssetsFromModules()
	d.app.assetSelection = "api:" + id
	d.setToast("已新建 API 集合「" + name + "」")
	d.invalidate()
}

func (d *nativeWindow) assetsNewMenuAnchor() wapi.RECT {
	btn := d.app.inventory.addBtnRect
	if btn.Right <= btn.Left || btn.Bottom <= btn.Top {
		return wapi.RECT{}
	}
	if d.hwnd == 0 {
		return btn
	}
	var origin wapi.POINT
	if !wapi.ClientToScreen(d.hwnd, &origin) {
		return btn
	}
	return box(btn.Left+origin.X, btn.Top+origin.Y, btn.Right-btn.Left, btn.Bottom-btn.Top)
}

// assetsNewForKind 按当前分类拉起对应的新建流程。
func (d *nativeWindow) assetsNewForKind() {
	switch d.app.inventory.kind {
	case "sql":
		d.openConnectionDialog()
	case "ssh":
		d.openSSHHostForm()
	case "api":
		d.openNewAPICollectionModal()
	default:
		items := []explorerMenuEntry{
			sshMenuSection("新建"),
			{label: "新建数据库连接", kind: "db", icon: menuIconPlus},
			{label: "新建 API 集合", kind: "api", icon: menuIconPlus},
			{label: "新建 SSH 主机", kind: "ssh", icon: menuIconPlus},
		}
		onChoose := func(choice string) {
			switch choice {
			case "db":
				d.openConnectionDialog()
			case "api":
				d.openNewAPICollectionModal()
			case "ssh":
				d.openSSHHostForm()
			}
		}
		if anchor := d.assetsNewMenuAnchor(); anchor.Right > anchor.Left && anchor.Bottom > anchor.Top {
			d.openTitledContextMenuAt("新建资产", items, anchor.Left, anchor.Top, onChoose, &anchor,
				menuPlacement{upward: true, alignLeft: true})
			return
		}
		pt := wapi.POINT{X: d.windowHover.x, Y: d.windowHover.y}
		if d.hwnd != 0 {
			wapi.ClientToScreen(d.hwnd, &pt)
		}
		d.openTitledContextMenu("新建资产", items, pt.X, pt.Y, onChoose)
	}
}

// assetsNewLabel 返回左下角新建按钮文案（随分类变化）。
func (d *nativeWindow) assetsNewLabel() string {
	switch d.app.inventory.kind {
	case "sql":
		return "新建数据库"
	case "ssh":
		return "新建主机"
	case "api":
		return "新建集合"
	}
	return "新建资产"
}

// assetsOpen 按资产类型打开对应模块（跨模块首帧完整渲染）。
func (d *nativeWindow) assetsOpen(id string) {
	a := d.app.assetFor(id)
	if a == nil {
		return
	}
	switch a.kind {
	case moduleSQL:
		// 关键顺序：先建/激活查询标签，再切模块；否则 Scintilla 面板仍绑定旧会话，
		// 表现为跳过去一片白、行号槽与结果区都不见。
		d.openQueryForAsset(a)
		d.switchModule(moduleSQL)
		d.relayout()
		if p, ok := d.panes[d.sessionID()]; ok && p != nil {
			p.Show()
		}
	case moduleSSH:
		d.switchModule(moduleSSH)
		d.openSSHHostFromAssets(strings.TrimPrefix(a.id, "ssh:"))
	case moduleAPI:
		d.switchModule(moduleAPI)
		d.focusAPICollectionFromAssets(strings.TrimPrefix(a.id, "api:"))
	}
	d.invalidate()
}

// openQueryForAsset 用真实连接 ID 开查询标签，标题用连接名（绝不暴露内部 id）。
func (d *nativeWindow) openQueryForAsset(a *asset) {
	d.sharedHealth()
	source := d.app.currentSession()
	if source == nil {
		source = d.emptyExplorer
	}
	for _, candidate := range append([]*session{d.emptyExplorer}, d.app.sessions...) {
		if candidate == nil {
			continue
		}
		if n := candidate.explorer.nodes[explorerRootID(a.id)]; n != nil && n.open {
			source = candidate
			break
		}
	}
	for i, s := range d.app.sessions {
		if s.assetID == a.id {
			if source != nil && source != s && len(s.explorer.pending) == 0 {
				s.explorer = source.explorer
			}
			d.activateSession(i)
			return
		}
	}
	id := d.app.nextID
	d.app.nextID++
	name := strings.TrimSpace(a.name)
	if name == "" {
		name = "查询"
	}
	seq := 1
	prefix := name + " · 查询 "
	for _, s := range d.app.sessions {
		if strings.HasPrefix(s.name, prefix) {
			seq++
		}
	}
	s := &session{
		id: id, name: fmt.Sprintf("%s%d", prefix, seq),
		text: d.initialQueryFor(a.id), assetID: a.id, browse: a.id, view: defaultView(),
	}
	if source != nil {
		s.explorer = source.explorer
	}
	s.explorer.status = d.sharedHealth()
	s.queryDatabase = a.db
	s.savedHash = sessionTextHash(s.text)
	d.app.sessions = append(d.app.sessions, s)
	d.activateSession(len(d.app.sessions) - 1)
}

// openSSHHostFromAssets 打开/激活该主机的终端会话。
func (d *nativeWindow) openSSHHostFromAssets(hostID string) {
	if sess := d.app.ssh.activeSession(); sess != nil && sess.hostID == hostID && sess.status == sshConnected {
		d.sshTermFocusViewport(sess)
		return
	}
	d.sshOpenHostSession(hostID)
}

// focusAPICollectionFromAssets 在 API 侧栏定位并展开集合。
func (d *nativeWindow) focusAPICollectionFromAssets(collID string) {
	a := &d.app.api
	ci := a.findCollectionIndex(collID)
	if ci < 0 {
		return
	}
	a.sidebarTab = 0
	a.activeColl, a.activeReq = ci, -1
	d.selectEmptyAPICollection(ci)
	d.invalidate()
}

// assetsEdit 打开对应类型的编辑弹窗（真实回填）。
func (d *nativeWindow) assetsEdit(id string) {
	a := d.app.assetFor(id)
	if a == nil {
		return
	}
	// 演示态（无 live）：统一打开详情面板，保证「编辑/详情」入口可用。
	if d.live == nil {
		d.showAssetDetails(id)
		return
	}
	switch a.kind {
	case moduleSQL:
		if d.live.assets != nil {
			d.editLiveConnection(id)
		}
	case moduleSSH:
		d.openSSHHostEditForm(strings.TrimPrefix(id, "ssh:"))
	case moduleAPI:
		d.apiRenameNode(strings.TrimPrefix(id, "api:"), "")
	}
}

func (d *nativeWindow) showAssetDetails(id string) {
	if d.app.assetFor(id) == nil {
		return
	}
	d.app.assetSelection = id
	d.app.inventory.detailsOpen = true
	d.invalidate()
}

func (d *nativeWindow) assetsMenu(id string) {
	a := d.app.assetFor(id)
	if a == nil {
		return
	}
	var anchor wapi.RECT
	for _, hit := range d.hits.regions {
		if hit.action.kind == "asset-more" && hit.action.a == id {
			anchor = hit.rect
			break
		}
	}
	if !assetRectValid(anchor) {
		return
	}
	var origin wapi.POINT
	if d.hwnd != 0 {
		wapi.ClientToScreen(d.hwnd, &origin)
	}
	anchor = box(anchor.Left+origin.X, anchor.Top+origin.Y, assetRectWidth(anchor), assetRectH(anchor))
	var items []explorerMenuEntry
	if a.kind != moduleAPI {
		items = append(items, explorerMenuEntry{label: "测试连接", kind: "test", disabled: d.assetTesting(id)})
	}
	items = append(items, []explorerMenuEntry{
		{label: "资产详情", kind: "details", icon: menuIconInfo},
		{label: "复制地址/信息", kind: "copy", icon: menuIconCopy},
		{label: "克隆资产", kind: "clone", icon: menuIconPlus},
		{sep: true}, {label: "删除…", kind: "delete", danger: true, icon: menuIconTrash},
	}...)
	d.app.inventory.menuAsset = id
	d.openTitledContextMenuAt("", items, anchor.Right, anchor.Bottom, func(choice string) {
		switch choice {
		case "test":
			d.testAsset(id)
		case "details":
			d.showAssetDetails(id)
		case "copy":
			d.copyAssetAddress(id)
		case "clone":
			d.cloneAsset(id)
		case "delete":
			d.assetsDeleteByID(id)
		}
	}, &anchor)
	d.invalidate()
}

// assetsDeleteByID 二次确认后删除资产并关闭关联标签/会话。
func (d *nativeWindow) assetsDeleteByID(id string) {
	a := d.app.assetFor(id)
	if a == nil {
		return
	}
	d.showConfirmWith("删除资产", "确定删除「"+a.name+"」吗？该操作会移除已保存配置并关闭关联标签。", "删除", func() {
		switch a.kind {
		case moduleSQL:
			d.deleteDatabaseAsset(a.id)
		case moduleSSH:
			for _, sess := range d.app.ssh.sessions {
				if sess.hostID == strings.TrimPrefix(a.id, "ssh:") {
					d.cancelSSHWork(sess)
				}
			}
			d.deleteSSHHost(strings.TrimPrefix(a.id, "ssh:"))
			d.refreshAssetsFromModules()
		case moduleAPI:
			collID := strings.TrimPrefix(a.id, "api:")
			_ = d.deleteAPICollection(collID)
			d.refreshAssetsFromModules()
		}
		d.app.assetSelection = ""
		d.app.inventory.detailsOpen = false
		d.invalidate()
	})
}

// deleteDatabaseAsset 删除数据库连接并关闭其查询标签。
func (d *nativeWindow) deleteDatabaseAsset(id string) {
	if d.live != nil && d.live.assets != nil {
		if err := d.live.assets.Delete(core.AssetID(id)); err != nil {
			d.setToast("无法删除连接")
			return
		}
		d.closeSQLTabsForAsset(id)
		d.reloadLiveAssets()
		d.refreshAssetsFromModules()
		d.setToast("已删除数据库连接")
		return
	}
	kept := d.app.assets[:0]
	for _, a := range d.app.assets {
		if a.id != id {
			kept = append(kept, a)
		}
	}
	d.app.assets = kept
	d.closeSQLTabsForAsset(id)
	d.setToast("已删除数据库连接")
}

// closeSQLTabsForAsset 关闭绑定该连接的查询标签，并复用 removeQuerySession
// 的全部资源回收路径（中止查询、取消浏览、销毁 Scintilla 面板与结果集、上报回收）。
func (d *nativeWindow) closeSQLTabsForAsset(assetID string) {
	for i := len(d.app.sessions) - 1; i >= 0; i-- {
		s := d.app.sessions[i]
		if s != nil && s.assetID == assetID {
			d.removeQuerySession(i)
		}
	}
}

// assetConnected 返回资产是否处于真实在线态（数据库=连接健康表；SSH=活跃会话）。
func (d *nativeWindow) assetConnected(a asset) bool {
	switch a.kind {
	case moduleSQL:
		health := d.connectionHealth
		if health == nil {
			health = d.sharedHealth()
		}
		h := health[a.id]
		return h.ok && !h.bad && (h.identity == "" || h.identity == d.connectionIdentity(a.id))
	case moduleSSH:
		id := strings.TrimPrefix(a.id, "ssh:")
		if d.sshHostConnected(id) {
			return true
		}
		saved, ok := d.app.inventory.sshOK[a.id]
		host := d.sshHostByID(id)
		return ok && host != nil && *host == saved
	}
	return false
}

// assetsAPISummary 返回 API 集合卡片的摘要胶囊文案。
func assetsAPISummary(a asset) string {
	if strings.HasSuffix(a.host, "个请求") {
		return a.host
	}
	return "API 集合"
}

// assetsSidebarMax 是资产侧栏最大逻辑宽度（与其它模块统一 420）。
const assetsSidebarMax = 420

// assetsSidebarWidth 返回资产侧栏物理宽度。
//
// 默认宽度与 SQL / API / SSH 共用同一真源（ideSidebarDefaultWidth），
// 因此四模块切换时主分割线 0px 跳动；拖拽后按 [208, 420] 钳制。
func (d *nativeWindow) assetsSidebarWidth(body wapi.RECT) int32 {
	if d.explorerCollapsed {
		return 0
	}
	full := body
	if d.layout.inspectorOn && body == d.layout.workArea {
		full.Right = d.layout.inspector.Right
	}
	w := d.app.inventory.width
	if w <= 0 {
		w = int(d.ideSidebarDefaultWidth(full))
	}
	// 打开详情抽屉后，尽量给网格保留一张完整卡片的空间。
	limit := min(d.px(assetsSidebarMax), max(d.px(sidebarCompact), body.Right-body.Left-d.px(assetTileWidth+32)))
	return min(max(d.px(int32(w)), d.px(sidebarCompact)), limit)
}

// assetsResizeSidebar 按光标位置更新侧栏宽度（拖拽分割线调用）。
func (d *nativeWindow) assetsResizeSidebar(x int32) {
	width := int(min(int32(assetsSidebarMax), max(int32(sidebarCompact), d.unpx(x))))
	if width == d.app.inventory.width {
		return
	}
	d.app.inventory.width = width
	d.invalidate()
}

// assetsFrame 返回资产页侧栏与主区矩形（绘制与拖拽共用同一几何）。
func (d *nativeWindow) assetsFrame(r wapi.RECT) (side, main wapi.RECT) {
	side = box(r.Left, r.Top, d.assetsSidebarWidth(r), r.Bottom-r.Top)
	main = d.assetCardsRect(r)
	return side, main
}
