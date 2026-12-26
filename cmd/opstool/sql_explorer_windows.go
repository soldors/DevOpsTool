package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

const explorerPageSize = 50

// clampExplorerWidth 统一按物理像素约束侧栏宽度：
// 最小 200 逻辑像素，最大 min(420 逻辑像素, 客户区 32%)。
// width 为逻辑像素，client 为物理像素，内部换算避免 DPI 双重缩放。
func (d *nativeWindow) clampExplorerWidth(width, client int32) int32 {
	minLogical := int32(SidebarCompactWidth) // 208：保证底部三页签完整不挤压
	maxLogical := min(int32(420), int32(float64(client)*0.32))
	if maxLogical < minLogical {
		maxLogical = minLogical
	}
	return min(max(width, minLogical), maxLogical)
}

func (d *nativeWindow) resizeExplorer(width int32) {
	next := d.clampExplorerWidth(width, d.layout.width)
	if next != d.explorerWidth {
		d.explorerWidth = next
		d.relayout()
		d.saveUIConfig()
	}
}

func (d *nativeWindow) paintExplorerButton(dc uintptr, r wapi.RECT, a action, glyph, label string) {
	p, c := d.painter, d.painter.col()
	if d.hoverIn(r) {
		p.roundRect(dc, r, d.px(radiusControl), c.Hover)
	}
	p.textCenter(dc, r, p.body, c.Muted, glyph)
	d.hits.addFocus(r, a, label)
}

type explorerNode struct {
	id, asset, parent, label string
	entry                    browse.ExplorerEntry
	request                  browse.ExplorerRequest
	children                 []string
	open, loaded, more       bool
	nextOffset               int
	retryOffset              int
	total                    int64
	load                     core.BrowseID
	message                  string
}

type explorerSession struct {
	nodes       map[string]*explorerNode
	pending     map[core.BrowseID]explorerLoad
	selected    string
	scope       int
	openPreview string
	inspected   string
	refresh     []string
	refreshLoad core.BrowseID

	// v4：三视图、收藏、历史与连接健康状态。
	tab             int
	fav             map[string]bool
	hist            []explorerHistoryEntry
	favFilter       int  // 0=全部 1=对象 2=片段
	histFilter      int  // 0=全部 1=成功 2=失败
	histSameDB      bool // 仅当前库
	histObjectKey   string
	histObjectLabel string
	status          map[string]explorerHealth
	started         map[core.BrowseID]time.Time
	// v4 滚动状态（纵向沿用 app.sidebarScroll；横向独立）。
	scrollX, maxScrollX, maxScrollY int32
	scrollDrag                      int
	dragStart, dragBase             int32
	vTrack, vThumb, hTrack, hThumb  wapi.RECT
}

type explorerLoad struct {
	node    string
	offset  int
	command string
	cancel  context.CancelFunc
	// requestKey 冻结本次请求的分类身份（连接/库/Schema/分类/筛选/排序）。
	// 响应返回时不匹配说明筛选或上下文已切换，迟到结果必须丢弃。
	requestKey  string
	searchEpoch uint64
}

func (s *session) explorerState() *explorerSession {
	e := &s.explorer
	// 各 map 独立初始化：空态会话可能先建了 nodes，不能因此漏建 pending。
	if e.nodes == nil {
		e.nodes = make(map[string]*explorerNode)
	}
	if e.pending == nil {
		e.pending = make(map[core.BrowseID]explorerLoad)
	}
	return e
}

func explorerRootID(assetID string) string {
	return (browse.ExplorerEntry{}).Key(core.AssetID(assetID))
}

const explorerSearchID = "search"

func (d *nativeWindow) hasSQLExplorer() bool {
	return d.live != nil && d.live.assets != nil && d.live.catalog != nil
}

// explorerConnIdentity 返回连接行需要的显示名与默认库；优先 live 存储，
// 无 live 工作台（单测/空态）时退回 app 资产表。
func (d *nativeWindow) explorerConnIdentity(assetID string) (name, database string, ok bool) {
	if d.live != nil && d.live.assets != nil {
		if record, found := d.live.assets.Get(core.AssetID(assetID)); found {
			if record.Driver != core.DriverPostgres && record.Driver != core.DriverMSSQL &&
				record.Driver != core.DriverMySQL && record.Driver != core.DriverOracle {
				return "", "", false
			}
			return record.Name, record.Database, true
		}
	}
	if ast := d.app.assetFor(assetID); ast != nil {
		return ast.name, ast.db, true
	}
	return "", "", false
}

// explorerSelectAsset 单击连接行：只更新选中态/浏览上下文/Inspector，不展开、不请求目录。
func (d *nativeWindow) explorerSelectAsset(s *session, assetID string) {
	if s == nil || assetID == "" {
		return
	}
	name, database, ok := d.explorerConnIdentity(assetID)
	if !ok {
		return
	}
	e := s.explorerState()
	rootID := explorerRootID(assetID)
	root := e.nodes[rootID]
	if root == nil {
		root = &explorerNode{id: rootID, asset: assetID, label: name,
			request: browse.ExplorerRequest{Kind: browse.ExplorerDatabase}}
		e.nodes[rootID] = root
	}
	s.browse = assetID
	d.explorerSelectedNode = tabContext{ConnID: assetID, Database: database, Schema: ""}
	e.selected = rootID
	d.followInspectorNode(s, root)
	d.invalidate()
}

// explorerToggleAsset 单击连接行箭头 / 双击连接行：选中并展开或折叠。
func (d *nativeWindow) explorerToggleAsset(s *session, assetID string) {
	before := ""
	if e := s.explorerState(); e != nil {
		before = e.selected
	}
	d.explorerSelectAsset(s, assetID)
	// 选中逻辑可能创建根节点；折叠状态以根节点为准。
	root := s.explorerState().nodes[explorerRootID(assetID)]
	if root == nil {
		return
	}
	_ = before
	d.toggleExplorerNode(s, root)
}

func (d *nativeWindow) explorerAsset(s *session, assetID string) {
	record, ok := d.live.assets.Get(core.AssetID(assetID))
	if !ok || (record.Driver != core.DriverPostgres && record.Driver != core.DriverMSSQL &&
		record.Driver != core.DriverMySQL && record.Driver != core.DriverOracle) {
		return
	}
	e := s.explorerState()
	rootID := explorerRootID(assetID)
	root := e.nodes[rootID]
	if root == nil {
		root = &explorerNode{id: rootID, asset: assetID, label: record.Name,
			request: browse.ExplorerRequest{Kind: browse.ExplorerDatabase}}
		e.nodes[rootID] = root
	}
	s.browse = assetID
	// 浏览归浏览：点击对象树连接只更新对象树选中态与「下次新建查询」上下文，
	// 绝不改写当前标签的执行连接/库，也不触发状态栏重绘。
	d.explorerSelectedNode = tabContext{ConnID: assetID, Database: record.Database, Schema: ""}
	e.selected = rootID
	d.followInspectorNode(s, root)
	d.toggleExplorerNode(s, root)
}

func (d *nativeWindow) toggleExplorerNode(s *session, n *explorerNode) {
	n.open = !n.open
	if n.open && !n.loaded && n.load == "" && n.request.Kind != "" {
		d.loadExplorer(s, n, 0, "")
	}
	d.invalidate()
}

// explorerRequestKey 冻结一次目录加载的身份：连接、分类/父对象、筛选和排序。
// 分类目录的筛选/排序切换后，在途旧响应不再匹配，避免覆盖新状态。
func explorerRequestKey(n *explorerNode, command string) string {
	if n == nil {
		return ""
	}
	if command != "" {
		return strings.Join([]string{
			n.asset, "definition", string(n.entry.Kind), n.entry.Database, n.entry.Schema, n.entry.Name,
			strconv.FormatUint(uint64(n.entry.OID), 10), n.entry.Parent,
		}, "|")
	}
	p := n.request.Parent
	return strings.Join([]string{
		n.asset, string(n.request.Kind), string(p.Kind), p.Database, p.Schema, p.Name, p.Parent,
		strconv.FormatUint(uint64(p.OID), 10), n.request.Search, fmt.Sprintf("%t", n.request.Descending),
	}, "|")
}

func (d *nativeWindow) loadExplorer(s *session, n *explorerNode, offset int, command string) {
	e := s.explorerState()
	if command == "" && n.load != "" {
		return
	}
	if command == "" {
		n.retryOffset = offset
		if n.loaded && offset == 0 && n.request.Kind != browse.ExplorerSearch {
			d.forgetSQLCompletionAsset(n.asset)
		}
	}
	for _, flight := range e.pending {
		if command != "" && flight.node == n.id && flight.command != "" {
			return
		}
	}
	if d.live == nil || d.live.assets == nil || d.live.catalog == nil {
		n.message = "连接服务未就绪"
		d.setToast(n.message)
		d.invalidate()
		return
	}
	record, ok := d.live.assets.Get(core.AssetID(n.asset))
	if !ok {
		n.message = "连接已移除"
		d.invalidate()
		return
	}
	query := n.request
	if command != "" {
		query = browse.ExplorerRequest{Kind: browse.ExplorerDefinition, Parent: n.entry}
	}
	target := record.Target()
	target.ReadOnly = true
	ctx, cancel := context.WithTimeout(d.live.ctx, 25*time.Second)
	limit := explorerPageSize
	if d.explorerPageLimit > 0 {
		limit = d.explorerPageLimit
	} else if d.explorerPageLimit < 0 {
		limit = 500
	}
	if n.request.Kind == browse.ExplorerSearch && command == "" {
		limit = explorerPageSize
	} else if command == "" && offset == 0 {
		limit = max(limit, min(1000, n.nextOffset))
	}
	id, err := d.live.catalog.Start(ctx, target, core.SessionID(strconv.Itoa(s.id)), 0,
		browse.BrowseRequest{Kind: browse.KindExplorer, Explorer: &query, Page: core.Paging{Limit: limit, Offset: offset}})
	if err != nil {
		cancel()
		n.message = err.Error()
		d.setToast(n.message)
		d.invalidate()
		return
	}
	e.pending[id] = explorerLoad{node: n.id, offset: offset, command: command, cancel: cancel,
		requestKey: explorerRequestKey(n, command), searchEpoch: d.searchNav.epoch}
	if e.started == nil {
		e.started = map[core.BrowseID]time.Time{}
	}
	e.started[id] = time.Now()
	n.message = ""
	if command == "" {
		n.load = id
	} else {
		d.setLoadingToast("正在读取对象定义…")
	}
	d.invalidate()
}

func (d *nativeWindow) onExplorerBrowse(s *session, ev core.Event) bool {
	e := &s.explorer
	id := core.BrowseID(ev.ID)
	defer func() {
		// 任何终态（成功/失败/取消）都立刻清理"正在读取…"加载提示，
		// 绝不把加载 Toast 死挂在底部。
		if ev.Err != nil {
			d.finishLoadingToast("读取失败：" + ev.Err.Error())
		} else {
			d.finishLoadingToast("")
		}
		if e.refreshLoad == id {
			e.refreshLoad = ""
			d.continueExplorerRefresh(s)
		}
	}()
	load, ok := e.pending[id]
	if !ok {
		return false
	}
	delete(e.pending, id)
	load.cancel()
	started, hadStart := e.started[id]
	delete(e.started, id)
	n := e.nodes[load.node]
	if n == nil {
		return true
	}
	// 筛选/排序或分类上下文已切换：丢弃旧请求的迟到响应，不覆盖当前状态。
	if load.requestKey != "" && load.requestKey != explorerRequestKey(n, load.command) {
		return true
	}
	if load.command == "" {
		n.load = ""
	}
	if ev.Target != nil &&
		((ev.Target.AssetID != "" && string(ev.Target.AssetID) != n.asset) ||
			targetIdentity(*ev.Target) != d.connectionIdentity(n.asset)) {
		if d.searchNav.active && d.searchNav.asset == n.asset {
			d.failSearchNavigation("连接已变化，请重新定位")
		}
		if n.request.Kind == browse.ExplorerSearch && load.command == "" {
			n.message = "连接已变化，请重新搜索"
		}
		if load.command != "" && d.visibleExplorerSession() == s {
			d.setToast("连接已变化，请重新读取定义")
		}
		d.invalidate()
		return true
	}
	// v4：记录连接健康（成功/失败 + 往返延迟）。
	// 取消/替代保留已确认状态；迟到事件按冻结目标身份核验，不得跨身份生效。
	d.applyExplorerHealth(s, n.asset, ev, started, hadStart)
	if n.request.Kind == browse.ExplorerDatabase {
		defer d.refreshOracleSchemas(s, n)
	}
	result, ok := ev.Payload.(*browse.BrowseResult)
	if ev.Err != nil || !ok {
		message := "读取未完成"
		if ev.Err != nil {
			message = ev.Err.Message
		}
		if load.command != "" {
			if d.pendingFindNode == n.id {
				d.pendingFind, d.pendingFindNode = "", ""
			}
			d.setToast(message)
		} else {
			n.message = message
			if d.searchNav.active {
				d.failSearchNavigation("对象树加载失败")
			}
		}
		d.invalidate()
		return true
	}
	if load.command != "" {
		valid := len(result.Entries) == 1 && result.Entries[0].Key(core.AssetID(n.asset)) == n.entry.Key(core.AssetID(n.asset))
		if valid && load.command == "object-source-reload" {
			if state := s.objectSource; state != nil && state.node.id == n.id {
				state.original = result.Entries[0].Detail
			}
		} else if valid && d.visibleExplorerSession() == s && d.app.module == moduleSQL &&
			!d.connPicker.open && !d.queryClosePrompt {
			d.consumeExplorerDefinition(n, result.Entries[0].Detail, load.command)
		}
		return true
	}

	children := make([]string, 0, len(result.Entries))
	seen := make(map[string]bool, len(result.Entries)+len(n.children))
	if load.offset != 0 {
		children = append(children, n.children...)
		for _, child := range children {
			seen[child] = true
		}
	}
	for _, entry := range result.Entries {
		childID := n.id + "/" + entry.Key(core.AssetID(n.asset))
		if seen[childID] {
			continue
		}
		seen[childID] = true
		if entry.Kind == browse.ExplorerDatabase {
			d.rememberDatabase(n.asset, entry.Name)
		}
		child := e.nodes[childID]
		if child == nil {
			child = &explorerNode{id: childID, asset: n.asset, parent: n.id}
			e.nodes[childID] = child
		}
		child.entry, child.label = entry, explorerEntryLabel(entry, n.request.Kind == browse.ExplorerSearch)
		switch entry.Kind {
		case browse.ExplorerDatabase:
			if d.explorerDriver(n.asset) == core.DriverMySQL {
				// MySQL 的数据库即默认作用域，扁平树不再插入冗余 Schema 层。
				e.addGroups(child, false)
			} else {
				child.request = browse.ExplorerRequest{Kind: browse.ExplorerSchema, Parent: entry}
			}
		case browse.ExplorerSchema, browse.ExplorerTable, browse.ExplorerView, browse.ExplorerPartition:
			e.addGroups(child, d.explorerDriver(n.asset) == core.DriverMSSQL)
		}
		children = append(children, childID)
	}
	if load.offset == 0 {
		for _, previous := range n.children {
			if !seen[previous] {
				d.removeExplorerBranch(s, previous)
			}
		}
	}
	n.children, n.loaded = children, true
	n.total = result.Page.Total
	n.nextOffset = result.Page.Offset + len(result.Entries)
	n.more = int64(n.nextOffset) < result.Page.Total ||
		(result.Page.Total < 0 && len(result.Entries) >= result.Page.Limit)
	if n.request.Kind != browse.ExplorerSearch && d.explorerPageLimit < 0 && n.more && n.open && n.nextOffset > load.offset {
		d.loadExplorer(s, n, n.nextOffset, "")
		if e.refreshLoad == id && n.load != "" {
			e.refreshLoad = n.load
		}
	}
	d.invalidate()
	if d.searchNav.active && load.searchEpoch == d.searchNav.epoch {
		d.advanceSearchLocate(s)
	}
	return true
}

func (d *nativeWindow) removeExplorerBranch(s *session, key string) {
	e := &s.explorer
	n := e.nodes[key]
	if n == nil {
		return
	}
	for _, child := range n.children {
		d.removeExplorerBranch(s, child)
	}
	for id, load := range e.pending {
		if load.node == key {
			d.live.catalog.Cancel(id)
			load.cancel()
			delete(e.pending, id)
			delete(e.started, id)
		}
	}
	if e.selected == key {
		e.selected = n.parent
	}
	if e.openPreview == key {
		e.openPreview = ""
	}
	if s.objectAsset == n.asset && s.catalog.req.Database == n.entry.Database &&
		s.catalog.req.Schema == n.entry.Schema && s.catalog.req.Relation == n.entry.Name && s.object != "" &&
		n.id == e.inspected {
		if s.catalog.columnID != "" {
			d.live.catalog.Cancel(s.catalog.columnID)
		}
		s.object, s.objectAsset, s.objectKind = "", "", ""
		s.catalog = liveCatalogState{}
		e.inspected = ""
	}
	delete(e.nodes, key)
}

var explorerSchemaGroups = []browse.ExplorerKind{
	browse.ExplorerTable, browse.ExplorerView, browse.ExplorerFunction,
	browse.ExplorerProcedure, browse.ExplorerTrigger, browse.ExplorerSequence,
}

func (e *explorerSession) addGroups(n *explorerNode, sqlServer bool) {
	var groups []browse.ExplorerKind
	switch {
	case n.entry.Kind == browse.ExplorerSchema:
		groups = explorerSchemaGroups
		if sqlServer {
			groups = append(append([]browse.ExplorerKind(nil), groups...), browse.ExplorerSynonym)
		}
	case n.entry.RelationKind == browse.ObjectView:
		groups = []browse.ExplorerKind{browse.ExplorerColumn, browse.ExplorerTrigger}
	case n.entry.RelationKind == browse.ObjectMaterializedView:
		groups = []browse.ExplorerKind{browse.ExplorerColumn, browse.ExplorerIndex}
	case n.entry.RelationKind == browse.ObjectPartitionedTable:
		groups = []browse.ExplorerKind{browse.ExplorerColumn, browse.ExplorerIndex, browse.ExplorerConstraint, browse.ExplorerPartition, browse.ExplorerTrigger}
	case n.entry.RelationKind == browse.ObjectForeignTable:
		groups = []browse.ExplorerKind{browse.ExplorerColumn, browse.ExplorerConstraint, browse.ExplorerTrigger}
	default:
		groups = []browse.ExplorerKind{browse.ExplorerColumn, browse.ExplorerIndex, browse.ExplorerConstraint, browse.ExplorerTrigger}
	}
	n.children = n.children[:0]
	for _, kind := range groups {
		id := n.id + "/group:" + string(kind)
		if e.nodes[id] == nil {
			e.nodes[id] = &explorerNode{id: id, asset: n.asset, parent: n.id, label: explorerKindLabel(kind),
				request: browse.ExplorerRequest{Kind: kind, Parent: n.entry}}
		}
		n.children = append(n.children, id)
	}
	n.loaded = true
}

func explorerKindLabel(kind browse.ExplorerKind) string {
	switch kind {
	case browse.ExplorerDatabase:
		return "数据库"
	case browse.ExplorerSchema:
		return "Schema"
	case browse.ExplorerTable:
		return "表"
	case browse.ExplorerView:
		return "视图"
	case browse.ExplorerFunction:
		return "函数"
	case browse.ExplorerProcedure:
		return "存储过程"
	case browse.ExplorerTrigger:
		return "触发器"
	case browse.ExplorerSequence:
		return "序列"
	case browse.ExplorerSynonym:
		return "同义词"
	case browse.ExplorerColumn:
		return "列"
	case browse.ExplorerIndex:
		return "索引"
	case browse.ExplorerConstraint:
		return "约束"
	case browse.ExplorerPartition:
		return "分区"
	}
	return string(kind)
}

func explorerEntryLabel(e browse.ExplorerEntry, search bool) string {
	name := e.Name
	if e.Kind == browse.ExplorerFunction || e.Kind == browse.ExplorerProcedure {
		name += "(" + e.Signature + ")"
	}
	if e.Kind == browse.ExplorerTrigger && e.Parent != "" {
		name += " · " + e.Parent
	}
	if e.RelationKind == browse.ObjectMaterializedView {
		name += " · 物化"
	}
	if search {
		return name + " · " + e.Database + " / " + e.Schema + " · " + explorerKindLabel(e.Kind)
	}
	return name
}

// Search shares the tree's node map across query tabs. Request IDs still belong to the
// submitting session, and removing the branch cancels its outstanding catalog requests.
func (d *nativeWindow) explorerSearchSession() *session {
	if s := d.app.currentSession(); s != nil {
		return s
	}
	return d.emptyExplorer
}

func (d *nativeWindow) explorerSearchChanged() {
	if s := d.explorerSearchSession(); s != nil {
		if root := s.explorer.nodes[explorerSearchID]; root != nil &&
			root.request.Search != strings.TrimSpace(d.app.sidebarFilter) {
			d.clearExplorerSearch(s)
		}
	}
}

func (d *nativeWindow) clearExplorerSearch(s *session) {
	d.removeExplorerBranch(s, explorerSearchID)
}

func (d *nativeWindow) submitExplorerSearch() bool {
	s := d.explorerSearchSession()
	if !d.hasSQLExplorer() || s == nil || s.explorer.tab != v4TabObjects || d.app.module != moduleSQL ||
		d.connPicker.open || d.queryClosePrompt || d.ime.active {
		return false
	}
	d.startExplorerSearch(s)
	return true
}

func (d *nativeWindow) activeExplorerSearch(s *session) *explorerNode {
	root := s.explorer.nodes[explorerSearchID]
	if root != nil && root.request.Search == strings.TrimSpace(d.app.sidebarFilter) {
		return root
	}
	return nil
}

func (d *nativeWindow) startExplorerSearch(s *session) {
	query := strings.TrimSpace(d.app.sidebarFilter)
	if query == "" {
		d.clearExplorerSearch(s)
		d.setToast("请输入要搜索的对象名称")
		d.invalidate()
		return
	}
	e := s.explorerState()
	d.app.sidebarScroll = 0
	if e.scope == 0 {
		d.startOpenConnectionSearch(s, query)
		return
	}

	// Keep the existing explicit database and schema scopes.
	assetID := firstNonEmpty(s.browse, s.assetID)
	var scope browse.ExplorerEntry
	if selection := e.nodes[e.selected]; selection != nil && selection.asset == assetID {
		selected := selection.entry
		if selected.Kind == "" {
			selected = selection.request.Parent
		}
		scope.Database = selected.Database
		if e.scope == 2 {
			scope.Schema = selected.Schema
		}
	}
	if scope.Database == "" || (e.scope == 2 && scope.Schema == "") {
		d.setToast("请先在树中选择对应的数据库或架构")
		return
	}
	d.clearExplorerSearch(s)
	label := scope.Database
	if a := d.app.assetFor(assetID); a != nil {
		label = a.name + " / " + label
	}
	if scope.Schema != "" {
		label += " / " + scope.Schema
	}
	n := &explorerNode{id: explorerSearchID, asset: assetID, label: label, open: true,
		request: browse.ExplorerRequest{Kind: browse.ExplorerSearch, Parent: scope, Search: query}}
	e.nodes[n.id] = n
	d.loadExplorer(s, n, 0, "")
}

func (d *nativeWindow) startOpenConnectionSearch(s *session, query string) {
	e := &s.explorer
	d.clearExplorerSearch(s)
	root := &explorerNode{id: explorerSearchID, label: "搜索已打开的连接", open: true,
		request: browse.ExplorerRequest{Search: query}}
	e.nodes[root.id] = root
	for _, a := range d.app.assets {
		connection := e.nodes[explorerRootID(a.id)]
		if a.kind != moduleSQL || connection == nil {
			continue
		}
		// Collapsing an already healthy tree only hides it. Disconnect clears its health.
		health := e.status[a.id]
		if !connection.open && !(health.ok && health.identity == d.connectionIdentity(a.id)) {
			continue
		}
		group := &explorerNode{id: root.id + "/" + explorerRootID(a.id), parent: root.id, asset: a.id, label: a.name, open: true,
			request: browse.ExplorerRequest{Kind: browse.ExplorerSearch, Search: query}}
		if a.id == s.assetID && s.ctxSchema != "" && d.oracleTab(s) {
			group.request.Parent.Schema = s.ctxSchema
		}
		root.children = append(root.children, group.id)
		e.nodes[group.id] = group
		d.loadExplorer(s, group, 0, "")
	}
	if len(root.children) == 0 {
		root.message = "请先打开至少一个数据库连接"
	}
	d.invalidate()
}

func (d *nativeWindow) paintExplorerNode(dc uintptr, r wapi.RECT, y int32, s *session, n *explorerNode, level int) int32 {
	indent := 12 + min(level, 6)*13
	p, c, px := d.painter, d.painter.col(), d.px
	row := func(label string, action action, isNode bool) {
		br := box(r.Left+px(int32(indent)), y, r.Right-r.Left-px(int32(indent+8)), px(25))
		if br.Top >= r.Top && br.Bottom <= r.Bottom {
			textR := br
			if isNode {
				if s.explorer.selected == n.id {
					p.roundRect(dc, br, px(radiusControl), c.Selected)
				} else if d.hoverIn(br) {
					p.roundRect(dc, br, px(radiusControl), c.Hover)
				}
				textR.Right -= px(24)
			}
			textR.Left += px(4)
			p.textLeft(dc, textR, p.table, c.Text, label)
			if action.kind != "" {
				d.hits.addFocus(br, action, label)
			}
			if isNode {
				menu := box(br.Right-px(22), br.Top, px(22), px(25))
				p.textCenter(dc, menu, p.table, c.Muted, "⋯")
				// Keep the independent menu target out of the main row rectangle.
				d.hits.regions[len(d.hits.regions)-1].rect.Right = menu.Left
				d.hits.addFocus(menu, d.explorerHit(s, "explorer-menu", n.id), label+" 菜单")
			}
		}
		y = br.Bottom
	}

	label := n.label
	if n.request.Kind != "" || len(n.children) > 0 {
		label = condStr(n.open, "▾ ", "▸ ") + label
	}
	if n.loaded && n.request.Kind != "" && n.total >= 0 {
		label += fmt.Sprintf(" (%d)", n.total)
	}
	if level != 0 {
		row(label, d.explorerHit(s, "explorer-node", n.id), true)
	}
	if !n.open {
		return y
	}
	indent += 13
	for _, key := range n.children {
		if child := s.explorer.nodes[key]; child != nil {
			y = d.paintExplorerNode(dc, r, y, s, child, level+1)
		}
	}
	switch {
	case n.load != "":
		row("正在读取…", action{}, false)
	case n.message != "":
		row(n.message+" · 重试", d.explorerHit(s, "explorer-retry", n.id), false)
	case n.loaded && len(n.children) == 0:
		row("没有可显示的对象", action{}, false)
	}
	if n.more && n.load == "" {
		row("加载更多…", d.explorerHit(s, "explorer-more", n.id), false)
	}
	return y
}

func (d *nativeWindow) cancelExplorer(s *session) {
	if !d.hasSQLExplorer() {
		return
	}
	d.clearExplorerSearch(s)
	for id, load := range s.explorer.pending {
		d.live.catalog.Cancel(id)
		load.cancel()
	}
	s.explorer = explorerSession{}
}

func (d *nativeWindow) refreshExplorerTree(s *session) {
	e := &s.explorer
	if e.refreshLoad != "" {
		return
	}
	var collect func(*explorerNode)
	collect = func(n *explorerNode) {
		if n == nil || !n.open {
			return
		}
		if n.request.Kind != "" {
			e.refresh = append(e.refresh, n.id)
		}
		for _, key := range n.children {
			collect(e.nodes[key])
		}
	}
	for _, asset := range d.app.assets {
		collect(e.nodes[explorerRootID(asset.id)])
	}
	collect(d.activeExplorerSearch(s))
	if len(e.refresh) == 0 {
		d.setToast("请先展开要刷新的连接")
		return
	}
	d.continueExplorerRefresh(s)
}

func (d *nativeWindow) continueExplorerRefresh(s *session) {
	e := &s.explorer
	for len(e.refresh) > 0 {
		key := e.refresh[0]
		e.refresh = e.refresh[1:]
		if n := e.nodes[key]; n != nil && n.open {
			d.loadExplorer(s, n, 0, "")
			if n.load != "" {
				e.refreshLoad = n.load
				return
			}
		}
	}
	e.refresh = nil
	d.invalidate()
}

func (d *nativeWindow) explorerHit(s *session, kind, key string) action {
	return act(kind, key, s.id)
}
