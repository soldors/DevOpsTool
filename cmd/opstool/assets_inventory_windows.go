package main

// assets_inventory_windows.go · 资产模块唯一数据源（DB / API 集合 / SSH 主机真实聚合）。
//
// 聚合规则（全部读取各模块已持久化/已载入的真实状态，不做假计数）：
//   - 数据库：d.app.assets 中 kind==moduleSQL 的连接（live 模式来自 assets.Store）；
//   - API 集合：d.app.api.collections（API 模块已保存集合）；
//   - SSH 主机：d.app.ssh.hosts（SSH 主机文件已载入结果）。
//
// 状态：数据库取对象树连接健康表（connStore.Online），SSH 取活跃会话，
// API 无连接态（改展示「N 个请求」摘要胶囊）。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core"
)

// inventoryEntryKind 是资产分类键（与左侧分类一致）。
const (
	invKindDB  = "db"
	invKindAPI = "api"
	invKindSSH = "ssh"
)

// inventoryEntry 是资产页统一展示条目。
type inventoryEntry struct {
	kind     string // db / api / ssh
	id       string // db: 连接 ID；api: 集合 ID；ssh: 主机 ID
	name     string
	sub      string // host:port 或基础地址
	badge    string // MS / PG / MY / OR / API / SSH / KEY
	status   string // 已连接 / 未连接；API 为空
	note     string // API: "N 个请求"；DB: 驱动名；SSH: 用户名
	driver   string
	host     string
	port     string
	db       string
	user     string
	readOnly bool
	reqs     int
}

// badge 返回条目徽标文案。
func (e inventoryEntry) label() string {
	switch e.kind {
	case invKindAPI:
		return e.name
	case invKindSSH:
		if e.user != "" {
			return e.name + " · " + e.user
		}
	}
	return e.name
}

// inventoryEntries 汇总当前全部真实资产（顺序：数据库 → API 集合 → SSH 主机）。
func (d *nativeWindow) inventoryEntries() []inventoryEntry {
	if d == nil || d.app == nil {
		return nil
	}
	out := make([]inventoryEntry, 0, len(d.app.assets)+len(d.app.api.collections)+len(d.app.ssh.hosts))

	// 1) 数据库连接：状态来自对象树连接健康表（真实在线态）。
	conns := d.connections()
	for i := range d.app.assets {
		a := d.app.assets[i]
		if a.kind != moduleSQL {
			continue
		}
		status := "未连接"
		if rec, ok := conns.Get(a.id); ok && rec.Online {
			status = "已连接"
		}
		out = append(out, inventoryEntry{
			kind: invKindDB, id: a.id, name: a.name,
			sub: a.host + ":" + a.port, badge: driverBadgeText(a.driver),
			status: status, driver: a.driver, host: a.host, port: a.port,
			db: a.db, readOnly: a.readOnly,
		})
	}

	// 2) API 集合：名称 + 请求数真实统计。
	for i := range d.app.api.collections {
		c := d.app.api.collections[i]
		note := fmt.Sprintf("%d 个请求", len(c.reqs))
		out = append(out, inventoryEntry{
			kind: invKindAPI, id: c.id, name: c.name, sub: note,
			badge: "API", note: note, reqs: len(c.reqs),
		})
	}

	// 3) SSH 主机：状态来自是否存在活跃已连接会话。
	for i := range d.app.ssh.hosts {
		h := d.app.ssh.hosts[i]
		status := "未连接"
		if d.sshHostConnected(h.id) {
			status = "已连接"
		}
		badge := "SSH"
		if h.authKind == sshAuthKey {
			badge = "KEY"
		}
		out = append(out, inventoryEntry{
			kind: invKindSSH, id: h.id, name: h.name, sub: h.host + ":" + h.port,
			badge: badge, status: status, host: h.host, port: h.port, user: h.user,
		})
	}
	return out
}

// inventoryEntryFor 按 (kind, id) 或纯 id 查找条目。
func (d *nativeWindow) inventoryEntryFor(id string) (inventoryEntry, bool) {
	for _, e := range d.inventoryEntries() {
		if e.id == id {
			return e, true
		}
	}
	return inventoryEntry{}, false
}

// inventoryRows 应用左侧分类与搜索过滤（不含「环境」——该分组已彻底移除）。
func (d *nativeWindow) inventoryRows() []inventoryEntry {
	inv := &d.app.inventory
	q := strings.ToLower(strings.TrimSpace(inv.search))
	kind := inv.kind
	if kind == "all" || kind == "sql" {
		// "sql" 是历史分类键，等价于数据库。
	}
	var out []inventoryEntry
	for _, e := range d.inventoryEntries() {
		if kind != "all" {
			want := kind
			if want == "sql" {
				want = invKindDB
			}
			if e.kind != want {
				continue
			}
		}
		if q != "" {
			blob := strings.ToLower(e.name + " " + e.sub + " " + e.driver + " " + e.db + " " + e.user + " " + e.badge)
			if !strings.Contains(blob, q) {
				continue
			}
		}
		out = append(out, e)
	}
	return out
}

// inventoryCounts 返回左侧四类计数（全部 == DB + API + SSH）。
func (d *nativeWindow) inventoryCounts() map[string]int {
	counts := map[string]int{"all": 0, "sql": 0, "api": 0, "ssh": 0}
	for _, e := range d.inventoryEntries() {
		counts["all"]++
		switch e.kind {
		case invKindDB:
			counts["sql"]++
		case invKindAPI:
			counts["api"]++
		case invKindSSH:
			counts["ssh"]++
		}
	}
	return counts
}

// inventoryStatusSummary 返回左下角状态栏摘要（随筛选实时变化）。
func (d *nativeWindow) inventoryStatusSummary() string {
	counts := d.inventoryCounts()
	rows := d.inventoryRows()
	base := fmt.Sprintf("资产总计 %d · 数据库 %d · API 集合 %d · SSH 主机 %d",
		counts["all"], counts["sql"], counts["api"], counts["ssh"])
	if len(rows) != counts["all"] || strings.TrimSpace(d.app.inventory.search) != "" {
		return fmt.Sprintf("%s · 当前筛选 %d 项", base, len(rows))
	}
	return base
}

// inventoryKind 把条目类型映射为左侧分类键。
func inventoryKindKey(k string) string {
	switch k {
	case invKindDB:
		return "sql"
	case invKindAPI:
		return "api"
	case invKindSSH:
		return "ssh"
	}
	return "sql"
}

// ---------- 打开 / 删除 / 新建 ----------

// inventoryOpen 按资产类型打开对应模块（统一走 switchModule，首帧完整渲染）。
func (d *nativeWindow) inventoryOpen(e inventoryEntry) {
	switch e.kind {
	case invKindDB:
		// 关键：必须先建/激活查询标签，再切模块，否则 Scintilla 面板仍绑定旧会话，
		// 表现为「跳过去一片死白、行号槽与结果区都不见」。
		d.openQueryForConnection(e.id, e.name)
		d.switchModule(moduleSQL)
		d.ensureSQLWorkspaceReady()
	case invKindSSH:
		d.switchModule(moduleSSH)
		d.openSSHHostFromAssets(e.id)
	case invKindAPI:
		d.switchModule(moduleAPI)
		d.focusAPICollectionFromAssets(e.id)
	}
	d.invalidate()
}

// openQueryForConnection 用真实连接 ID 新建查询标签，标题使用连接名（绝不暴露内部 UUID）。
func (d *nativeWindow) openQueryForConnection(connID, connName string) {
	for i, s := range d.app.sessions {
		if s.assetID == connID {
			d.activateSession(i)
			return
		}
	}
	id := d.app.nextID
	d.app.nextID++
	name := strings.TrimSpace(connName)
	if name == "" {
		name = "查询"
	}
	// SQL 既有命名规范：<连接名> · 查询 N；不再拿 assetID/连接 ID 当标题。
	s := &session{
		id: id, name: fmt.Sprintf("%s · 查询 %d", name, d.nextQueryIndexFor(name)),
		text: d.initialQueryFor(connID), assetID: connID, browse: connID, view: defaultView(),
	}
	s.savedHash = sessionTextHash(s.text)
	d.app.sessions = append(d.app.sessions, s)
	d.activateSession(len(d.app.sessions) - 1)
}

// nextQueryIndexFor 返回同连接名下的下一个查询序号（从 1 起）。
func (d *nativeWindow) nextQueryIndexFor(connName string) int {
	prefix := connName + " · 查询 "
	n := 0
	for _, s := range d.app.sessions {
		if strings.HasPrefix(s.name, prefix) {
			n++
		}
	}
	return n + 1
}

// ensureSQLWorkspaceReady 在跨模块跳转后强制补一次完整布局与首帧刷新。
func (d *nativeWindow) ensureSQLWorkspaceReady() {
	d.relayout()
	if p, ok := d.panes[d.sessionID()]; ok && p != nil {
		p.Show()
	}
	if d.hwnd != 0 {
	}
	d.invalidate()
}

// openSSHHostFromAssets 打开/激活该主机的终端会话。
func (d *nativeWindow) openSSHHostFromAssets(hostID string) {
	if d.app.ssh.activeSession() != nil && d.app.ssh.activeSession().hostID == hostID &&
		d.app.ssh.activeSession().status == sshConnected {
		d.sshTermFocusViewport(d.app.ssh.activeSession())
		return
	}
	d.sshOpenHostSession(hostID)
}

// focusAPICollectionFromAssets 在 API 侧栏定位并展开该集合。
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

// inventoryDelete 二次确认后删除对应持久化资源并关闭关联标签/会话。
func (d *nativeWindow) inventoryDelete(e inventoryEntry) {
	title := "删除资产"
	msg := "确定删除「" + e.name + "」吗？该操作会同时移除已保存配置，并关闭关联的标签或会话。"
	d.showConfirmWith(title, msg, "删除", func() {
		switch e.kind {
		case invKindDB:
			d.deleteDatabaseConnectionFromAssets(e.id)
		case invKindAPI:
			d.deleteAPICollectionFromAssets(e.id)
		case invKindSSH:
			d.deleteSSHHostFromAssets(e.id)
		}
		d.app.assetSelection = ""
		d.app.inventory.detailsOpen = false
		d.invalidate()
	})
}

// deleteAPICollectionFromAssets 删除集合（含请求）并关闭其标签。
func (d *nativeWindow) deleteAPICollectionFromAssets(collID string) {
	a := &d.app.api
	ci := a.findCollectionIndex(collID)
	if ci < 0 {
		return
	}
	// 先关闭该集合下所有请求标签，避免幽灵标签。
	for _, req := range a.collections[ci].reqs {
		d.apiCloseTabsForRequest(req.id)
	}
	_ = d.deleteAPICollection(collID)
	d.setToast("已删除 API 集合")
}

// deleteSSHHostFromAssets 关闭会话后删除 SSH 主机记录。
func (d *nativeWindow) deleteSSHHostFromAssets(hostID string) {
	for _, sess := range d.app.ssh.sessions {
		if sess.hostID == hostID {
			d.cancelSSHWork(sess)
			if d.sshLive != nil {
				d.sshLive.disconnect(sess.id)
			}
		}
	}
	kept := d.app.ssh.sessions[:0]
	for _, sess := range d.app.ssh.sessions {
		if sess.hostID != hostID {
			kept = append(kept, sess)
		}
	}
	d.app.ssh.sessions = kept
	if d.app.ssh.active >= len(d.app.ssh.sessions) {
		d.app.ssh.active = len(d.app.ssh.sessions) - 1
	}
	d.deleteSSHHost(hostID)
	d.setToast("已删除 SSH 主机")
}

// inventoryNewForKind 按左侧当前分类拉起对应的新建流程。
func (d *nativeWindow) inventoryNewForKind() {
	switch d.app.inventory.kind {
	case "sql":
		d.openConnectionDialog()
	case "ssh":
		d.openSSHHostForm()
	case "api":
		d.addAPICollection()
	default:
		// 全部资产：轻量选择菜单，复用分组菜单底座。
		items := []explorerMenuEntry{
			sshMenuSection("新建"),
			{label: "新建数据库连接", kind: "db", icon: menuIconPlus},
			{label: "新建 API 集合", kind: "api", icon: menuIconPlus},
			{label: "新建 SSH 主机", kind: "ssh", icon: menuIconPlus},
		}
		pt := wapi.POINT{X: d.windowHover.x, Y: d.windowHover.y}
		if d.hwnd != 0 {
			wapi.ClientToScreen(d.hwnd, &pt)
		}
		d.openTitledContextMenu("新建资产", items, pt.X, pt.Y, func(choice string) {
			switch choice {
			case "db":
				d.openConnectionDialog()
			case "api":
				d.addAPICollection()
			case "ssh":
				d.openSSHHostForm()
			}
		})
	}
}

// inventoryNewLabel 返回左下角新建按钮文案（随分类变化）。
func (d *nativeWindow) inventoryNewLabel() string {
	switch d.app.inventory.kind {
	case "sql":
		return "+ 新建数据库"
	case "ssh":
		return "+ 新建主机"
	case "api":
		return "+ 新建集合"
	}
	return "+ 新建资产"
}

// deleteDatabaseConnectionFromAssets 删除数据库连接（持久化 + 关闭关联查询标签）。
func (d *nativeWindow) deleteDatabaseConnectionFromAssets(id string) {
	if d.live == nil || d.live.assets == nil {
		// 演示态：仅从内存移除。
		kept := d.app.assets[:0]
		for _, a := range d.app.assets {
			if a.id != id {
				kept = append(kept, a)
			}
		}
		d.app.assets = kept
		d.closeSQLTabsForAsset(id)
		d.setToast("已删除数据库连接")
		return
	}
	if err := d.live.assets.Delete(core.AssetID(id)); err != nil {
		d.setToast("无法删除连接：" + err.Error())
		return
	}
	d.closeSQLTabsForAsset(id)
	d.reloadLiveAssets()
	d.setToast("已删除数据库连接")
}

// closeSQLTabsForAsset 关闭绑定该连接的查询标签。
func (d *nativeWindow) closeSQLTabsForAsset(assetID string) {
	kept := make([]*session, 0, len(d.app.sessions))
	active := d.app.active
	removedBefore := 0
	removedActive := false
	for i, s := range d.app.sessions {
		if s.assetID == assetID {
			if i == active {
				removedActive = true
			}
			if i < active {
				removedBefore++
			}
			continue
		}
		kept = append(kept, s)
	}
	d.app.sessions = kept
	switch {
	case len(kept) == 0:
		d.app.active = -1
	case removedActive:
		d.app.active = min(max(0, active-removedBefore), len(kept)-1)
	default:
		d.app.active = min(active-removedBefore, len(kept)-1)
	}
	if d.app.active < 0 && len(kept) > 0 {
		d.app.active = 0
	}
}

// inventoryEntryID 从 "kind:id" 复合键中取出纯 id。
func (d *nativeWindow) inventoryEntryID(key string) string {
	if i := strings.IndexByte(key, ':'); i >= 0 {
		return key[i+1:]
	}
	return key
}

// inventoryEntryForID 按 "kind:id" 或纯 id 查找条目。
func (d *nativeWindow) inventoryEntryForID(key string) (inventoryEntry, bool) {
	id := d.inventoryEntryID(key)
	for _, e := range d.inventoryEntries() {
		if e.id == id {
			return e, true
		}
	}
	return inventoryEntry{}, false
}

// inventoryEdit 打开对应类型的编辑弹窗（真实回填）。
func (d *nativeWindow) inventoryEdit(key string) {
	e, ok := d.inventoryEntryForID(key)
	if !ok {
		return
	}
	switch e.kind {
	case invKindDB:
		if d.live != nil {
			d.editLiveConnection(e.id)
			return
		}
		d.app.assetSelection = e.id
		d.app.inventory.detailsOpen = true
		d.invalidate()
	case invKindSSH:
		d.openSSHHostEditForm(e.id)
	case invKindAPI:
		// 集合无独立编辑弹窗：聚焦到 API 侧栏重命名入口。
		d.focusAPICollectionFromAssets(e.id)
	}
}

// openInventoryMenu 打开卡片 ··· / 右键分组菜单。
func (d *nativeWindow) openInventoryMenu(e inventoryEntry) {
	d.app.inventory.selID = e.id
	items := []explorerMenuEntry{
		sshMenuSection("资产"),
		{label: "打开", kind: "open", icon: menuIconPlay},
		{label: "编辑", kind: "edit", icon: menuIconEdit},
		{label: "复制地址/信息", kind: "copy", icon: menuIconCopy},
		{sep: true},
		{label: "删除...", kind: "delete", danger: true, icon: menuIconTrash},
	}
	kindKey := e.kind + ":" + e.id
	pt := wapi.POINT{X: d.windowHover.x, Y: d.windowHover.y}
	if d.hwnd != 0 {
		wapi.ClientToScreen(d.hwnd, &pt)
	}
	d.openTitledContextMenu(e.name, items, pt.X, pt.Y, func(choice string) {
		switch choice {
		case "open":
			d.dispatch(act2("asset-open", kindKey, ""))
		case "edit":
			d.inventoryEdit(kindKey)
		case "copy":
			addr := e.sub
			if addr != "" {
				clipboardWriter(d.hwnd, addr)
				d.setToast("已复制：" + addr)
			}
		case "delete":
			d.inventoryDelete(e)
		}
	})
	d.invalidate()
}
