package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/wapi/wutil"
	"golang.org/x/sys/windows"

	"opstool/internal/adapters/postgres"
	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
	"opstool/internal/core/sqltext"
)

type explorerMenuItem struct {
	label, command string
	flags          uintptr
}

var (
	createThemeMenu  = user32.NewProc("CreatePopupMenu")
	appendThemeMenu  = user32.NewProc("AppendMenuW")
	trackThemeMenu   = user32.NewProc("TrackPopupMenu")
	destroyThemeMenu = user32.NewProc("DestroyMenu")
)

func (d *nativeWindow) explorerAction(a action) {
	if d.app.currentSession() == nil {
		// 无标签页时，对象树和历史由欢迎页的浏览器会话承载。
		if d.emptyExplorer == nil {
			d.emptyExplorer = &session{id: -1, view: defaultView()}
			d.emptyExplorer.explorer.nodes = map[string]*explorerNode{}
		}
		sess := d.emptyExplorer
		sess.explorerState()
		if d.handleExplorerHistoryAction(sess, a) {
			return
		}
		switch a.kind {
		case "explorer-more", "explorer-retry":
			d.loadExplorerNextSearchPage(sess, a)
			return
		case "explorer-refresh":
			d.refreshExplorerTree(sess)
			d.invalidate()
			return
		case "explorer-tab":
			d.v4SetTab(sess, a.a)
			return
		case "explorer-fav-filter":
			switch a.a {
			case "object":
				sess.explorer.favFilter = 1
			case "snippet":
				sess.explorer.favFilter = 2
			default:
				sess.explorer.favFilter = 0
			}
			d.app.sidebarScroll = 0
			d.invalidate()
			return
		}
		if n := sess.explorer.nodes[a.a]; n != nil {
			switch a.kind {
			case "explorer-toggle", "explorer-expand", "explorer-collapse":
				// 单击箭头：展开/折叠，并同步选中（空态不得改写执行上下文）。
				sess.explorer.selected = n.id
				d.followInspectorNode(sess, n)
				switch a.kind {
				case "explorer-expand":
					if !n.open {
						d.toggleExplorerNode(sess, n)
					}
				case "explorer-collapse":
					if n.open {
						d.toggleExplorerNode(sess, n)
					}
				default:
					d.toggleExplorerNode(sess, n)
				}
			case "explorer-open":
				// 双击容器展开/折叠；数据/代码对象执行默认打开动作。
				sess.explorer.selected = n.id
				d.followInspectorNode(sess, n)
				d.explorerOpenNode(sess, n)
			default:
				// 单击行：仅选中 + 上下文/Inspector，不展开、不发远程请求。
				sess.explorer.selected = n.id
				d.rememberNodeContext(sess, n)
				d.followInspectorNode(sess, n)
			}
		} else if a.kind == "explorer-select-conn" || a.kind == "explorer-toggle-conn" {
			// 空态独立建连：单击连接行只选中；箭头/双击才连接并展开数据库列表。
			ast := d.app.assetFor(a.a)
			db := ""
			if ast != nil {
				db = ast.db
			}
			rootID := explorerRootID(a.a)
			root := sess.explorer.nodes[rootID]
			if root == nil {
				label := a.a
				if ast != nil {
					label = ast.name
				}
				root = &explorerNode{id: rootID, asset: a.a, label: label,
					request: browse.ExplorerRequest{Kind: browse.ExplorerDatabase}}
				sess.explorer.nodes[rootID] = root
			}
			sess.explorer.selected = rootID
			d.explorerSelectedNode = tabContext{ConnID: a.a, Database: db}
			d.followInspectorNode(sess, root)
			if a.kind == "explorer-toggle-conn" {
				if d.live == nil {
					root.open = !root.open
				} else {
					d.toggleExplorerNode(sess, root)
				}
			}
		}
		if a.kind == "explorer-toggle-pane" {
			d.explorerCollapsed = !d.explorerCollapsed
		}
		d.relayout()
		d.invalidate()
		return
	}
	s := d.app.currentSession()
	if a.kind == "explorer-hist-insert" && s != nil {
		// 历史面板的宿主会话可能与当前激活会话不同：解析出宿主会话后插入当前激活编辑器。
		hs := s
		if a.n != s.id {
			matched := false
			for _, cand := range d.app.sessions {
				if cand != nil && cand.id == a.n {
					hs, matched = cand, true
					break
				}
			}
			if !matched && d.emptyExplorer != nil && d.emptyExplorer.id == a.n {
				hs = d.emptyExplorer
			}
		}
		if d.handleExplorerHistoryAction(hs, a) {
			return
		}
	}
	if d.app.module != moduleSQL ||
		d.connPicker.open || d.queryClosePrompt || a.n != s.id {
		return
	}
	// 收藏筛选胶囊与片段插入只依赖本地收藏/树状态，不依赖远端目录服务是否就绪。
	switch a.kind {
	case "explorer-fav-filter":
		switch a.a {
		case "object":
			s.explorer.favFilter = 1
		case "snippet":
			s.explorer.favFilter = 2
		default:
			s.explorer.favFilter = 0
		}
		d.app.sidebarScroll = 0
		d.invalidate()
		return
	case "explorer-fav-insert":
		d.v4InsertFavorite(s, a.a)
		return
	}
	if d.handleExplorerHistoryAction(s, a) || !d.hasSQLExplorer() {
		return
	}
	switch a.kind {
	case "explorer-toggle-pane":
		d.explorerCollapsed = !d.explorerCollapsed
		d.focusAfterPaint = a
		d.relayout()
		return
	case "explorer-options":
		d.showExplorerOptions(s, a)
		return
	case "explorer-refresh":
		d.refreshExplorerTree(s)
		return
	case "explorer-search":
		d.startExplorerSearch(s)
		return
	case "explorer-scope":
		items := []explorerMenuItem{{label: "已打开的连接"}, {label: "当前数据库"}, {label: "当前 Schema"}}
		items[s.explorer.scope].flags = 0x0008 // MF_CHECKED
		if choice := d.trackExplorerMenu(a, items, nil); choice >= 0 && d.app.currentSession() == s {
			s.explorer.scope = choice
			d.clearExplorerSearch(s)
			d.startExplorerSearch(s)
			d.invalidate()
		}
		return
	}
	e := &s.explorer
	switch a.kind {
	case "explorer-tab":
		d.v4SetTab(s, a.a)
		return
	case "explorer-select-conn":
		// 单击连接行文字区：仅选中（不展开、不发目录请求）。
		d.explorerSelectAsset(s, a.a)
		return
	case "explorer-toggle-conn":
		// 单击连接行左侧箭头：展开/折叠。
		d.explorerToggleAsset(s, a.a)
		return
	case "explorer-select":
		d.v4SelectNode(s, a.a)
		return
	case "explorer-star":
		d.v4ToggleFavorite(s, a.a)
		return
	case "explorer-fav":
		if d.explorerOpenThrottled(a.kind + ":" + a.a) {
			return
		}
		d.v4OpenFavorite(s, a.a)
		return
	case "explorer-fav-insert":
		d.v4InsertFavorite(s, a.a)
		return
	case "explorer-fav-filter":
		switch a.a {
		case "object":
			s.explorer.favFilter = 1
		case "snippet":
			s.explorer.favFilter = 2
		default:
			s.explorer.favFilter = 0
		}
		d.app.sidebarScroll = 0
		d.invalidate()
		return
	}
	_ = e
	n := s.explorer.nodes[a.a]
	if n == nil {
		return
	}
	collapsing := a.kind == "explorer-collapse" ||
		(a.kind == "explorer-node" && n.open && (n.request.Kind != "" || len(n.children) > 0))
	if (a.kind == "explorer-node" || a.kind == "explorer-open" || a.kind == "explorer-expand" || a.kind == "explorer-collapse") && !collapsing {
		if n.id != explorerSearchID {
			s.explorer.selected = n.id
			s.browse = n.asset
		}
	}
	switch a.kind {
	case "explorer-node":
		// 单击行文字区：只选中 + 上下文/Inspector，不展开、不发远程目录请求。
		d.explorerSelectNodeRow(s, n)
	case "explorer-toggle":
		// 单击左侧小箭头：展开或折叠（无子节点时退化为选中）。
		if explorerExpandable(n) {
			d.explorerToggleNodeRow(s, n)
		} else {
			d.explorerSelectNodeRow(s, n)
		}
	case "explorer-expand":
		if !n.open && explorerExpandable(n) {
			d.explorerToggleNodeRow(s, n)
		}
	case "explorer-collapse":
		if n.open {
			d.explorerToggleNodeRow(s, n)
		} else if parent := s.explorer.nodes[n.parent]; parent != nil && parent.open {
			s.explorer.selected = parent.id
			d.focusAfterPaint = d.explorerHit(s, "explorer-node", parent.id)
			d.invalidate()
		}
	case "explorer-open":
		d.explorerOpenNode(s, n)
	case "explorer-menu-item":
		d.explorerMenuChoose(int(a.n))
	case "explorer-retry":
		d.loadExplorer(s, n, n.retryOffset, "")
	case "explorer-more":
		if n.more {
			d.loadExplorer(s, n, n.nextOffset, "")
		}
	case "explorer-menu":
		// v5：自定义 GDI+ 浮层菜单，锚点为命中区域左下角。
		var pt wapi.POINT
		for _, h := range d.hits.regions {
			if h.action == a {
				pt = wapi.POINT{X: h.rect.Left, Y: h.rect.Bottom}
				break
			}
		}
		if pt.X == 0 && pt.Y == 0 {
			pt = wapi.POINT{X: d.layout.sidebar.Left + d.px(40), Y: d.px(160)}
		}
		wapi.ClientToScreen(d.hwnd, &pt)
		d.openExplorerMenuPopup(s, n, pt.X, pt.Y)
	}
}

func (d *nativeWindow) showExplorerOptions(s *session, a action) {
	items := []explorerMenuItem{
		{label: "每次加载 50 项"}, {label: "每次加载 100 项"}, {label: "每次加载 200 项"},
		{label: "每次加载 500 项"}, {label: "加载全部"},
	}
	limits := explorerPageChoices
	for i, limit := range limits {
		if (limit == 50 && d.explorerPageLimit == 0) || limit == d.explorerPageLimit {
			items[i].flags = 0x0008 // MF_CHECKED
		}
	}
	if choice := d.trackExplorerMenu(a, items, nil); choice >= 0 && d.app.currentSession() == s {
		before := d.app.settings
		pageLimit := d.explorerPageLimit
		d.explorerPageLimit = limits[choice]
		d.app.settings.ExplorerPage = limits[choice]
		if err := saveSettingsChanges(before, d.app.settings); err != nil {
			d.app.settings.ExplorerPage = before.ExplorerPage
			d.explorerPageLimit = pageLimit
			d.setToast("无法保存对象树分页设置")
			return
		}
		d.refreshExplorerTree(s)
	}
}

func (d *nativeWindow) trackExplorerMenu(a action, items []explorerMenuItem, location *wapi.POINT) int {
	if d.hwnd == 0 {
		return -1
	}
	menu, _, _ := createThemeMenu.Call()
	if menu == 0 {
		return -1
	}
	defer destroyThemeMenu.Call(menu)
	for i, item := range items {
		label, err := windows.UTF16PtrFromString(item.label)
		if err != nil {
			return -1
		}
		if ok, _, _ := appendThemeMenu.Call(menu, item.flags, uintptr(i+1), uintptr(unsafe.Pointer(label))); ok == 0 {
			return -1
		}
	}
	var point wapi.POINT
	if location != nil {
		point = *location
	} else {
		for _, h := range d.hits.regions {
			if h.action == a {
				point = wapi.POINT{X: h.rect.Left, Y: h.rect.Bottom}
				break
			}
		}
	}
	if !wapi.ClientToScreen(d.hwnd, &point) {
		return -1
	}
	const flags = 0x0100 | 0x0080 | 0x0002 // TPM_RETURNCMD | TPM_NONOTIFY | TPM_RIGHTBUTTON
	selected, _, _ := trackThemeMenu.Call(menu, flags, uintptr(point.X), uintptr(point.Y), 0, d.hwnd, 0)
	if selected == 0 || selected > uintptr(len(items)) {
		return -1
	}
	return int(selected) - 1
}

func (d *nativeWindow) showExplorerMenu(s *session, n *explorerNode, a action, point *wapi.POINT) {
	if d == nil || s == nil || n == nil {
		return
	}
	// 右键先选中命中节点（仅高亮，不改标签连接/库，也不刷新状态栏）。
	if n.id != explorerSearchID {
		d.noteExplorerNodeSelected(s, n)
	}
	var x, y int32
	if point != nil {
		x, y = point.X, point.Y
	} else {
		x, y = d.layout.sidebar.Left+d.px(40), d.px(160)
	}
	scr := wapi.POINT{X: x, Y: y}
	wapi.ClientToScreen(d.hwnd, &scr)
	// 统一自绘 GDI+ 菜单（禁止原生 TrackPopupMenu）。
	d.openExplorerMenuPopup(s, n, scr.X, scr.Y)
}

func explorerNodeMenuFor(n *explorerNode, driver core.Driver) []explorerMenuItem {
	var items []explorerMenuItem
	add := func(label, command string) { items = append(items, explorerMenuItem{label: label, command: command}) }
	if n.entry.Kind == "" {
		add("刷新这一层", "refresh")
		return items
	}
	add("复制名称", "copy")
	add("复制限定名", "qualified")
	add("查看详情", "details")
	if n.request.Kind != "" || n.parent != "" {
		add("刷新这一层", "refresh")
	}
	if n.entry.Kind == browse.ExplorerDatabase || n.entry.Kind == browse.ExplorerSchema {
		add("为此数据库新建查询", "new-query")
	}
	if explorerIsRelation(n) {
		if driver == core.DriverMSSQL {
			add("新建只读预览草稿", "open")
		} else {
			add("新建并运行只读预览", "open")
		}
	}
	switch n.entry.Kind {
	case browse.ExplorerTable, browse.ExplorerPartition:
		if driver == core.DriverMSSQL {
			add("查看列结构 SQL", "source")
			add("导出表列结构", "export")
		} else {
			add("查看建表 SQL", "source")
			add("导出表结构", "export")
		}
	case browse.ExplorerView, browse.ExplorerFunction, browse.ExplorerProcedure, browse.ExplorerTrigger, browse.ExplorerSequence, browse.ExplorerSynonym:
		add("查看源码", "source")
	}
	if n.entry.Kind == browse.ExplorerProcedure {
		// 快捷分组首位：直接进入可视化调试/执行。
		items = append(items, explorerMenuItem{label: "调试 / 执行存储过程…", command: "proc-debug-node"})
	}
	if driver == core.DriverMSSQL {
		return items
	}
	switch n.entry.Kind {
	case browse.ExplorerTable, browse.ExplorerView, browse.ExplorerColumn, browse.ExplorerProcedure, browse.ExplorerFunction:
		add("生成重命名 SQL", "rename")
	}
	if n.entry.Kind == browse.ExplorerProcedure {
		add("生成 CALL 模板", "call")
		if n.entry.Signature == "" {
			add("执行无参过程（只读）", "run-call")
		}
	}
	return items
}

func (d *nativeWindow) explorerCommand(s *session, n *explorerNode, command string) {
	e := n.entry
	switch command {
	case "proc-debug-node":
		d.procDebugOpenNode(s, n)
	case "copy", "qualified":
		value := e.Name
		if command == "qualified" {
			value = d.explorerQualifiedFor(n.asset, e)
		}
		if clipboardWriter(d.hwnd, value) {
			d.setToast("已复制")
		} else {
			d.setToast("无法写入剪贴板，请重试")
		}
	case "details":
		// 不再弹模态框：写入右侧详情栏，避免阻塞主线程与焦点。
		// 详情栏只读浏览节点，不修改执行上下文与状态栏。
		d.openExplorerNodeDetails(s, n)
		d.setToast("已打开对象详情")
	case "refresh":
		d.refreshExplorerNode(s, n)
	case "source", "export":
		d.loadExplorer(s, n, 0, command)
	case "new-query":
		d.newExplorerQuerySchema(n.asset, e.Database, e.Schema, e.Name, "")
	case "open":
		if d.explorerDriver(n.asset) == core.DriverMSSQL {
			d.newExplorerQuerySchema(n.asset, e.Database, e.Schema, e.Name, d.explorerSQLTemplateFor(n.asset, e, "open"))
		} else {
			d.inspectExplorerRelation(s, n, true)
		}
	case "run-call":
		if d.hwnd == 0 || e.Kind != browse.ExplorerProcedure || e.Signature != "" ||
			d.explorerDriver(n.asset) == core.DriverMSSQL {
			return
		}
		label := postgres.QuoteQualified(e.Database, e.Schema, e.Name)
		callSQL := "CALL " + postgres.QuoteQualified(e.Schema, e.Name) + "();"
		if driver := d.explorerDriver(n.asset); driver == core.DriverMySQL || driver == core.DriverOracle {
			dialect := string(driver)
			label = sqlident.QuoteQualified(dialect, firstNonEmpty(e.Schema, e.Database), e.Name)
			if driver == core.DriverOracle {
				callSQL = "BEGIN " + label + "; END;"
			} else {
				callSQL = "CALL " + label + "();"
			}
		}
		if d.confirmAction("执行存储过程", "在只读事务中执行 "+label+"()？", "执行") &&
			d.app.currentSession() == s && s.explorer.nodes[n.id] == n && d.app.module == moduleSQL {
			d.newExplorerQuerySchema(n.asset, e.Database, e.Schema, e.Name, callSQL)
			d.runCurrent()
		}
	case "rename", "call":
		if d.explorerDriver(n.asset) == core.DriverMSSQL {
			return
		}
		d.newExplorerQuerySchema(n.asset, e.Database, e.Schema, e.Name, d.explorerSQLTemplateFor(n.asset, e, command))
		d.setToast("已生成 SQL 模板 · 当前连接为只读")
	}
}

func (d *nativeWindow) refreshExplorerNode(s *session, n *explorerNode) {
	if n.request.Kind == "" {
		if explorerIsRelation(n) {
			n.open = true
			for _, key := range n.children {
				if group := s.explorer.nodes[key]; group != nil && (group.open || group.loaded) {
					d.loadExplorer(s, group, 0, "")
				}
			}
			if s.explorer.inspected == n.id {
				d.inspectExplorerRelation(s, n, false)
			}
		}
		n = s.explorer.nodes[n.parent]
	}
	if n != nil && n.request.Kind != "" {
		n.open = true
		d.loadExplorer(s, n, 0, "")
	}
}

func explorerIsRelation(n *explorerNode) bool {
	return n.entry.Kind == browse.ExplorerTable || n.entry.Kind == browse.ExplorerView || n.entry.Kind == browse.ExplorerPartition
}

func (d *nativeWindow) inspectExplorerRelation(s *session, n *explorerNode, execute bool) {
	if !inspectorHasRelation(s, n) {
		s.catalog.columns, s.catalog.columnDetails, s.catalog.columnTotal = nil, nil, 0
	}
	d.inspectorExtra = nil
	e := n.entry
	s.browse, s.objectAsset, s.object, s.objectKind = n.asset, n.asset, e.Name, e.RelationKind
	s.explorer.selected, s.explorer.inspected, s.explorer.openPreview = n.id, n.id, ""
	if execute {
		s.explorer.openPreview = n.id
	}
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindRelations, Database: e.Database, Schema: e.Schema, Relation: e.Name}
	d.requestLiveCatalog(s, browse.BrowseRequest{Kind: browse.KindColumns, Database: e.Database, Schema: e.Schema, Relation: e.Name}, false)
	if s.catalog.columnID == "" {
		s.explorer.openPreview = ""
	}
	d.relayout()
}

func (d *nativeWindow) finishExplorerPreview(s *session) {
	key := s.explorer.openPreview
	s.explorer.openPreview = ""
	n := s.explorer.nodes[key]
	if n == nil || s.explorer.inspected != key || d.app.currentSession() != s || d.app.module != moduleSQL ||
		d.connPicker.open || d.queryClosePrompt {
		return
	}
	if text := d.v34PreviewSQLFor(v34ObjectMetaFor(d)); text != "" {
		d.newExplorerQuerySchema(n.asset, n.entry.Database, n.entry.Schema, n.entry.Name, text)
		d.runCurrent()
	} else {
		d.setToast("无法生成只读预览，请确认字段权限或重新加载")
	}
}

func (d *nativeWindow) newExplorerQuery(asset, database, name, text string) *session {
	return d.newExplorerQuerySchema(asset, database, "", name, text)
}

func (d *nativeWindow) newExplorerQuerySchema(asset, database, schema, name, text string) *session {
	d.closeModal()
	d.saveSessionView()
	// 新标签共享当前对象浏览器的节点/展开/健康状态，避免切换标签时树被重置。
	var shared explorerSession
	hasShared := false
	if prev := d.app.currentSession(); prev != nil {
		shared, hasShared = prev.explorer, true
	} else if d.emptyExplorer != nil {
		// 空态 -> 首个标签：复用空态常驻对象树，禁止重置展开/在线/延迟/选中。
		shared, hasShared = d.emptyExplorer.explorer, true
	}
	s := &session{
		id: d.app.nextID, name: name + ".sql", text: text, assetID: asset, browse: asset,
		queryDatabase: database, ctxSchema: schema, view: defaultView(),
	}
	s.savedHash = sessionTextHash(text)
	s.savedEmpty = strings.TrimSpace(text) == ""
	d.app.nextID++
	if hasShared {
		s.explorer = shared
	}
	d.app.sessions = append(d.app.sessions, s)
	d.activateSession(len(d.app.sessions) - 1)
	d.syncEditorHeaderFromTab(d.app.currentSession())
	return s
}

func explorerQualified(e browse.ExplorerEntry) string {
	switch e.Kind {
	case browse.ExplorerDatabase:
		return postgres.QuoteIdentifier(e.Database)
	case browse.ExplorerSchema:
		return postgres.QuoteIdentifier(e.Schema)
	case browse.ExplorerColumn, browse.ExplorerTrigger, browse.ExplorerConstraint:
		return postgres.QuoteQualified(e.Schema, e.Parent, e.Name)
	default:
		return postgres.QuoteQualified(e.Schema, e.Name)
	}
}

func explorerSQLTemplate(e browse.ExplorerEntry, command string) string {
	qualified := postgres.QuoteQualified(e.Schema, e.Name)
	if command == "call" {
		return "-- 按过程签名填写参数，并在允许执行的环境使用。\nCALL " + qualified + "(/* " +
			strings.ReplaceAll(strings.ReplaceAll(e.Detail, "/*", "/ *"), "*/", "* /") + " */);\n"
	}
	target := qualified
	kind := "TABLE"
	switch e.Kind {
	case browse.ExplorerView:
		kind = "VIEW"
		if e.RelationKind == browse.ObjectMaterializedView {
			kind = "MATERIALIZED VIEW"
		}
	case browse.ExplorerColumn:
		target = postgres.QuoteQualified(e.Schema, e.Parent) + " RENAME COLUMN " + postgres.QuoteIdentifier(e.Name)
	case browse.ExplorerFunction:
		kind = "FUNCTION"
		target += "(" + e.Signature + ")"
	case browse.ExplorerProcedure:
		kind = "PROCEDURE"
		target += "(" + e.Signature + ")"
	}
	if e.RelationKind == browse.ObjectForeignTable {
		kind = "FOREIGN TABLE"
	}
	rename := " RENAME TO "
	if e.Kind == browse.ExplorerColumn {
		rename = " TO "
	}
	return "-- 替换新名称后，在允许修改目录的环境执行。\nALTER " + kind + " " + target + rename + postgres.QuoteIdentifier("新名称") + ";\n"
}

func (d *nativeWindow) consumeExplorerDefinition(n *explorerNode, text, command string) {
	if strings.TrimSpace(text) == "" {
		if d.pendingFindNode == n.id {
			d.pendingFind, d.pendingFindNode = "", ""
		}
		d.setToast("当前对象没有可读取的定义")
		return
	}
	switch command {
	case "object-source":
		d.openObjectSource(n, text)
		return
	case "object-clone-function", "object-function-migration":
		d.promptFunctionCopy(n, text, command == "object-function-migration")
		return
	case "object-copy-definition":
		ddl, err := objectExportSQL(n.entry, d.nodeDialect(n), text)
		if err != nil {
			d.setToast("生成定义失败：" + err.Error())
			return
		}
		d.copyWithToast(ddl, "已复制对象定义")
		return
	}
	if command == "export-definition" && hasObjectMenu(n) && n.entry.Kind != browse.ExplorerTable {
		ddl, err := objectExportSQL(n.entry, d.nodeDialect(n), text)
		if err != nil {
			d.setToast("无法生成可重放的定义：" + err.Error())
			return
		}
		text = ddl
	}
	if command == "proc-clone" || command == "proc-move-draft" {
		d.promptProcedureCopy(n, text, command == "proc-move-draft")
		return
	}
	if command == "read-definition" {
		s := d.newExplorerQuerySchema(n.asset, n.entry.Database, n.entry.Schema, "定义 "+n.entry.Name, text)
		s.definitionReadOnly = true
		if pane := d.panes[s.id]; pane != nil {
			pane.SetReadOnly(true)
		}
		d.setToast("已打开只读定义")
		return
	}
	if command == "source" || command == "proc-source-original" {
		dialect := d.nodeDialect(n)
		if n.entry.Kind == browse.ExplorerProcedure && dialect == sqlident.MSSQL {
			if definition, err := sqltext.RewriteSQLServerProcedureDefinition(text, n.entry.Schema, n.entry.Name); err == nil {
				text = definition
			}
		}
		if command == "source" {
			text = sqlident.NormalizeCreateAlter(dialect, text)
		}
		s := d.newExplorerQuerySchema(n.asset, n.entry.Database, n.entry.Schema, n.entry.Name, text)
		if n.entry.Kind == browse.ExplorerProcedure && (dialect == sqlident.MSSQL || dialect == sqlident.Postgres) {
			if target, ok := d.nodeReadTarget(n); ok {
				s.procedureSource = &procedureSourceState{node: *n, target: target}
				d.setToast("修改后按 F5 确认应用过程定义")
			}
		}
		d.revealPendingFind(n.id)
		return
	}
	name := strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, n.entry.Name)
	path := wutil.SaveFileEx(wutil.OpenFileOption{
		HwndOwner: d.hwnd, Title: "导出对象定义", DefFileName: "DDL-" + name + ".sql", DefExt: "sql",
		Filters: []string{"SQL 文件 (*.sql)", "*.sql"},
		Flags:   wapi.OFN_OVERWRITEPROMPT | wapi.OFN_PATHMUTEXIST | wapi.OFN_NOCHANGEDIR,
	})
	if path == "" {
		return
	}
	if err := writeExplorerDefinition(path, text); err != nil {
		d.setToast("导出定义失败，请检查文件是否被占用或目录是否可写")
	} else {
		d.setToast("已导出对象定义")
	}
}

func writeExplorerDefinition(path, text string) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".opstool-ddl-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.WriteString(text)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	from, err := windows.UTF16PtrFromString(file.Name())
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

type explorerNodeHitKind int

const (
	explorerNodeHitOutside explorerNodeHitKind = iota
	explorerNodeHitEmpty
	explorerNodeHitNode
)

// hitTestNode 严格校验对象树数据区，越界返回 Outside，绝不钳位到尾节点。
func (d *nativeWindow) hitTestNode(content wapi.RECT, clientX, clientY int32) (string, explorerNodeHitKind) {
	contentW := content.Right - content.Left - d.px(10) // 扣除右侧 SlimScroll 轨道
	contentH := content.Bottom - content.Top
	localX, localY := clientX-content.Left, clientY-content.Top
	if localX < 0 || localX >= contentW || localY < 0 || localY >= contentH {
		return "", explorerNodeHitOutside
	}
	hit, ok := d.hits.at(clientX, clientY)
	if !ok {
		return "", explorerNodeHitEmpty
	}
	switch hit.action.kind {
	case "explorer-node", "explorer-menu", "explorer-select-conn", "explorer-fav", "explorer-hist",
		"explorer-fav-insert", "explorer-hist-insert":
		return hit.action.a, explorerNodeHitNode
	case "explorer-scroll-v", "explorer-scroll-h", "explorer-scroll-v-page", "explorer-scroll-h-page",
		"explorer-resize", "explorer-tab":
		return "", explorerNodeHitOutside
	}
	return "", explorerNodeHitEmpty
}

func (d *nativeWindow) onExplorerMouse(lParam uintptr, right bool) bool {
	if !d.hasSQLExplorer() || d.app.module != moduleSQL || d.connPicker.open || d.queryClosePrompt {
		return false
	}
	s := d.app.currentSession()
	if s == nil {
		// 空态（无查询标签的欢迎页）：左键双击与右键菜单都要可用，
		// 否则双击表节点只会高亮、无法新建预览标签。
		if d.emptyExplorer == nil {
			d.emptyExplorer = &session{id: -1, view: defaultView()}
			if d.emptyExplorer.explorer.nodes == nil {
				d.emptyExplorer.explorer.nodes = map[string]*explorerNode{}
			}
		}
		s = d.emptyExplorer
	}
	point := wapi.POINT{X: msgX(lParam), Y: msgY(lParam)}
	if right {
		if bar := d.v4FilterBarRect(d.layout.sidebar, s); bar != (wapi.RECT{}) && inside(bar, point.X, point.Y) {
			return true
		}
		content := d.v4VisibleContent(d.layout.sidebar, s)
		_, kind := d.hitTestNode(content, point.X, point.Y)
		if kind == explorerNodeHitOutside {
			return false
		}
		if kind == explorerNodeHitEmpty {
			screen := point
			wapi.ClientToScreen(d.hwnd, &screen)
			d.openBlankExplorerMenu(s, screen.X, screen.Y)
			return true
		}
	}
	h, ok := d.hits.at(point.X, point.Y)
	if !ok {
		if right && inside(d.layout.sidebar, point.X, point.Y) {
			screen := wapi.POINT{X: point.X, Y: point.Y}
			wapi.ClientToScreen(d.hwnd, &screen)
			d.openBlankExplorerMenu(s, screen.X, screen.Y)
			return true
		}
		return false
	}
	if right {
		switch h.action.kind {
		case "explorer-fav", "explorer-fav-insert":
			screen := point
			wapi.ClientToScreen(d.hwnd, &screen)
			d.openFavoriteContextMenu(s, h.action.a, screen.X, screen.Y)
			return true
		case "explorer-hist", "explorer-hist-insert":
			idx, err := strconv.Atoi(h.action.a)
			if err != nil {
				return false
			}
			screen := point
			wapi.ClientToScreen(d.hwnd, &screen)
			d.openHistoryContextMenu(s, idx, screen.X, screen.Y)
			return true
		case "explorer-node", "explorer-menu", "explorer-select-conn":
		default:
			return false
		}
		n := s.explorer.nodes[h.action.a]
		if n == nil && h.action.a != "" {
			rootID := explorerRootID(h.action.a)
			n = s.explorer.nodes[rootID]
			if n == nil && h.action.kind != "explorer-node" {
				label := h.action.a
				if ast := d.app.assetFor(h.action.a); ast != nil {
					label = ast.name
				}
				n = &explorerNode{id: rootID, asset: h.action.a, label: label,
					request: browse.ExplorerRequest{Kind: browse.ExplorerDatabase}}
				s.explorerState().nodes[rootID] = n
			}
		}
		if n != nil {
			d.showExplorerMenu(s, n, h.action, &point)
			return true
		}
		return false
	}
	return d.explorerDoubleClickHit(h, s)
}

// explorerDoubleClickHit 处理对象浏览器行的双击（已解析出命中与所属会话）。
// 与 onExplorerMouse 解耦，便于在无 live 工作台的单测里直接验证。
func (d *nativeWindow) explorerDoubleClickHit(h hitRegion, s *session) bool {
	switch h.action.kind {
	case "explorer-hist":
		if s == nil || s.id != h.action.n || s.explorer.tab != v4TabHistory {
			return false
		}
		d.explorerDoubleClick = true
		d.explorerAction(h.action)
		return true
	case "explorer-node", "explorer-menu", "explorer-select-conn":
	case "explorer-toggle", "explorer-toggle-conn":
		// 双击落在小箭头上：单击已经切换过一次，这里只消费事件，
		// 避免同一次双击把节点又切回去（净效果仍是一次展开/折叠）。
		d.explorerDoubleClick = true
		return true
	default:
		return false
	}
	// 关键：命中的 action 携带的是"绘制该行时"的会话 id。空态（id=-1）与
	// 已打开标签之间切换、或刚新建标签尚未重绘时，h.action.n 可能与当前会话
	// 不一致；旧代码直接 return false，导致双击整行毫无反应。这里按
	// action.n 解析出真正拥有该行的会话，找不到才回退当前会话。
	target := d.explorerSessionForHit(s, h.action.n)
	if target == nil {
		return false
	}
	// 左键双击：容器行展开/折叠，数据/代码对象执行默认打开，并让随后的
	// WM_LBUTTONUP 只吞掉第二次抬起，避免重复触发。
	d.explorerDoubleClick = true
	if h.action.kind == "explorer-select-conn" {
		// 连接行：选中并展开/折叠（空态与有标签一致）。
		d.explorerToggleAsset(target, h.action.a)
		return true
	}
	node := target.explorer.nodes[h.action.a]
	if node == nil {
		return false
	}
	// 容器展开/折叠；表/视图预览；过程/函数查看源码。空态与有标签统一走这里。
	if node.entry.Kind == browse.ExplorerProcedure {
		d.openProcedureOnDoubleClick(target, node, keyDownAsync(0x12))
	} else if hasObjectMenu(node) {
		d.openPreferredTreeObject(target, node, keyDownAsync(0x12))
	} else {
		d.explorerOpenNode(target, node)
	}
	return true
}

// explorerSessionForHit 返回命中行所属的对象树会话：
// 优先按 action 记录的 session id 匹配，找不到再退回当前会话。
func (d *nativeWindow) explorerSessionForHit(current *session, hitSessionID int) *session {
	if current != nil && (hitSessionID == current.id || hitSessionID == 0) {
		return current
	}
	if hitSessionID == -1 && d.emptyExplorer != nil {
		return d.emptyExplorer
	}
	for _, sess := range d.app.sessions {
		if sess != nil && sess.id == hitSessionID {
			return sess
		}
	}
	if d.emptyExplorer != nil && d.emptyExplorer.id == hitSessionID {
		return d.emptyExplorer
	}
	return current
}

func (d *nativeWindow) explorerKey(key uintptr) bool {
	if h, ok := d.hits.focusRect(d.focusIndex); ok && key == vkReturn && h.action.kind == "sql-obj-search" && !ctrlDown() {
		return d.submitExplorerSearch()
	}
	s := d.visibleExplorerSession()
	if !d.hasSQLExplorer() || s == nil || d.app.module != moduleSQL || d.connPicker.open || d.queryClosePrompt {
		return false
	}
	h, ok := d.hits.focusRect(d.focusIndex)
	if !ok {
		return false
	}
	a := h.action
	showMenu := key == 0x5D || (key == 0x79 && shiftDown()) // Apps key / Shift+F10
	if a.kind == "explorer-resize" && (key == vkLeft || key == vkRight) {
		delta := int32(12)
		if key == vkLeft {
			delta = -delta
		}
		d.resizeExplorer(d.unpx(d.layout.sidebar.Right-d.layout.sidebar.Left) + delta)
		return true
	}
	if a.kind == "browse" && showMenu {
		n := s.explorer.nodes[explorerRootID(a.a)]
		if n == nil {
			d.explorerAsset(s, a.a)
			n = s.explorer.nodes[explorerRootID(a.a)]
		}
		if n != nil {
			d.showExplorerMenu(s, n, a, nil)
		}
		return true
	}
	if a.n != s.id && a.kind != "explorer-select-conn" {
		return false
	}
	return d.explorerTreeKey(s, a, key, showMenu)
}

// explorerTreeKey 是对象树键盘语义的单一实现（→ 展开 / ← 折叠 / Enter 打开或折叠）。
func (d *nativeWindow) explorerTreeKey(s *session, a action, key uintptr, showMenu bool) bool {
	if s == nil {
		return false
	}
	if a.kind == "explorer-select-conn" {
		// 连接行：→ 展开、← 折叠、Enter 展开/折叠、Apps 菜单。
		root := s.explorer.nodes[explorerRootID(a.a)]
		if root == nil {
			return false
		}
		switch key {
		case vkRight:
			if !root.open {
				d.explorerToggleAsset(s, a.a)
			}
		case vkLeft:
			if root.open {
				d.explorerToggleAsset(s, a.a)
			}
		case vkReturn:
			d.explorerToggleAsset(s, a.a)
		case 0x5D:
			d.showExplorerMenu(s, root, a, nil)
		default:
			return false
		}
		return true
	}
	if a.kind != "explorer-node" {
		return false
	}
	n := s.explorer.nodes[a.a]
	if n == nil {
		return false
	}
	switch {
	case n.entry.Kind == browse.ExplorerProcedure && key == 0x71:
		d.promptProcedureRename(s, n)
	case n.entry.Kind == browse.ExplorerProcedure && key == 0x2E:
		d.promptDropObject(s, n, "drop-procedure")
	case hasObjectMenu(n) && key == 0x71 && (n.entry.Kind != browse.ExplorerTrigger || d.nodeDialect(n) != sqlident.MySQL):
		d.promptObjectRename(n)
	case hasObjectMenu(n) && key == 0x2E:
		d.promptObjectOperation(n, "drop", "删除"+explorerKindLabel(n.entry.Kind))
	case (hasObjectMenu(n) || n.entry.Kind == browse.ExplorerProcedure) && key == 0x74:
		d.refreshNodeParent(n)
	case (hasObjectMenu(n) || n.entry.Kind == browse.ExplorerProcedure) && key == 'C' && ctrlDown():
		d.copyWithToast(n.entry.Name, "已复制名称")
	case showMenu:
		d.showExplorerMenu(s, n, a, nil)
	case key == vkLeft:
		if n.open {
			d.explorerToggleNodeRow(s, n)
		}
	case key == vkRight:
		if !n.open && explorerExpandable(n) {
			d.explorerToggleNodeRow(s, n)
		}
	case key == vkReturn:
		// Enter：容器展开/折叠，数据与代码对象执行默认打开。
		if explorerExpandable(n) && !explorerIsRelation(n) && !explorerIsRoutine(n) {
			d.explorerToggleNodeRow(s, n)
		} else {
			d.explorerOpenNode(s, n)
		}
	default:
		return false
	}
	return true
}

// explorerDriver 返回对象所属连接的驱动；未知资产按 PostgreSQL 处理（与既有行为一致）。
func (d *nativeWindow) explorerDriver(assetID string) core.Driver {
	if d.live != nil && d.live.assets != nil {
		if rec, ok := d.live.assets.Get(core.AssetID(assetID)); ok {
			return rec.Driver
		}
	}
	if d != nil && d.app != nil {
		if a := d.app.assetFor(assetID); a != nil {
			switch strings.ToLower(strings.TrimSpace(a.driver)) {
			case "mysql", "mariadb":
				return core.DriverMySQL
			case "oracle":
				return core.DriverOracle
			case "mssql", "sql server":
				return core.DriverMSSQL
			}
		}
	}
	return core.DriverPostgres
}

// explorerQualifiedFor 按驱动产出安全转义后的完整标识符（SQL Server 用 []）。
func (d *nativeWindow) explorerQualifiedFor(assetID string, e browse.ExplorerEntry) string {
	driver := d.explorerDriver(assetID)
	if driver == core.DriverMSSQL {
		switch e.Kind {
		case browse.ExplorerDatabase:
			return mssqlQuote(e.Database)
		case browse.ExplorerSchema:
			return mssqlQualified(e.Database, e.Schema)
		case browse.ExplorerColumn, browse.ExplorerIndex, browse.ExplorerConstraint:
			return mssqlQualified(e.Database, e.Schema, e.Parent, e.Name)
		default:
			return mssqlQualified(e.Database, e.Schema, e.Name)
		}
	}
	if driver == core.DriverMySQL || driver == core.DriverOracle {
		dialect := string(driver)
		switch e.Kind {
		case browse.ExplorerDatabase:
			return sqlident.QuoteIdent(dialect, e.Database)
		case browse.ExplorerSchema:
			return sqlident.QuoteIdent(dialect, firstNonEmpty(e.Schema, e.Database))
		case browse.ExplorerColumn, browse.ExplorerIndex, browse.ExplorerConstraint:
			return sqlident.QuoteQualified(dialect, firstNonEmpty(e.Schema, e.Database), e.Parent) + "." + sqlident.QuoteIdent(dialect, e.Name)
		default:
			return sqlident.QuoteQualified(dialect, firstNonEmpty(e.Schema, e.Database), e.Name)
		}
	}
	return explorerQualified(e)
}

// explorerSQLTemplateFor 按驱动生成只读预览/模板；SQL Server 只生成 SELECT TOP。
func (d *nativeWindow) explorerSQLTemplateFor(assetID string, e browse.ExplorerEntry, command string) string {
	driver := d.explorerDriver(assetID)
	if driver == core.DriverMySQL || driver == core.DriverOracle {
		dialect := string(driver)
		qualified := sqlident.QuoteQualified(dialect, firstNonEmpty(e.Schema, e.Database), e.Name)
		if command == "rename" {
			kind := "TABLE"
			if e.Kind == browse.ExplorerView {
				kind = "VIEW"
			}
			return "-- 替换新名称后，在允许修改目录的环境执行。\nALTER " + kind + " " + qualified + " RENAME TO " +
				sqlident.QuoteIdent(dialect, "新名称") + ";\n"
		}
		switch e.Kind {
		case browse.ExplorerProcedure, browse.ExplorerFunction, browse.ExplorerTrigger:
			return "-- 只读模式：不生成执行语句。使用“查看定义”读取 " + qualified + " 的源码。\n"
		case browse.ExplorerColumn:
			table := sqlident.QuoteQualified(dialect, firstNonEmpty(e.Schema, e.Database), e.Parent)
			return "SELECT " + sqlident.QuoteIdent(dialect, e.Name) + " FROM " + table + ";\n"
		}
		if command == "call" {
			if driver == core.DriverOracle {
				return "BEGIN " + qualified + "; END;\n"
			}
			return "CALL " + qualified + "();\n"
		}
		return sqlident.PreviewSQL(dialect, firstNonEmpty(e.Schema, e.Database), e.Name, 100)
	}
	if driver != core.DriverMSSQL {
		return explorerSQLTemplate(e, command)
	}
	qualified := mssqlQualified(e.Database, e.Schema, e.Name)
	switch e.Kind {
	case browse.ExplorerProcedure, browse.ExplorerFunction, browse.ExplorerTrigger:
		return "-- 只读模式：不生成执行语句。使用“查看定义”读取 " + qualified + " 的源码。\n"
	case browse.ExplorerColumn:
		return "SELECT TOP 100 " + mssqlQuote(e.Name) + " FROM " + mssqlQualified(e.Database, e.Schema, e.Parent) + ";\n"
	}
	if command == "call" {
		return ""
	}
	return "SELECT TOP 100 * FROM " + qualified + ";\n"
}

// mssqlQuote 用方括号转义标识符（] 双写）。
func mssqlQuote(name string) string {
	return "[" + strings.ReplaceAll(name, "]", "]]") + "]"
}

func mssqlQualified(parts ...string) string {
	var names []string
	for _, part := range parts {
		if part != "" {
			names = append(names, mssqlQuote(part))
		}
	}
	return strings.Join(names, ".")
}

// explorerOpenNode 处理双击：目录只展开/折叠；表/视图进入只读预览；其余显示详情。
func (d *nativeWindow) explorerOpenNode(s *session, n *explorerNode) {
	if n == nil {
		return
	}
	switch {
	case explorerIsRelation(n):
		// 数据/代码对象（表/视图/分区）：双击执行默认打开动作，
		// 不顺带展开或折叠其子节点（列/索引/外键）。
		if s == nil || s.id < 0 || s == d.emptyExplorer {
			// 空态欢迎页没有可执行会话：直接生成预览草稿并新建标签。
			d.openRelationPreviewFromNode(s, n, true)
		} else {
			d.explorerCommand(s, n, "open")
		}
	case explorerIsRoutine(n):
		// 过程/函数/触发器：查看源码/DDL（加载定义），同样不展开子节点。
		d.explorerCommand(s, n, "source")
	case n.request.Kind != "" || n.entry.Kind == browse.ExplorerDatabase || n.entry.Kind == browse.ExplorerSchema:
		// 连接 / 库 / Schema / 分类文件夹：双击只展开或折叠，不弹详情。
		d.toggleExplorerNode(s, n)
	case n.entry.Kind != "":
		d.explorerCommand(s, n, "details")
	default:
		// 列/索引/约束等：双击只选中，不再弹出「对象详情」模态框；
		// 需要详情时走右键菜单或工具栏。
		d.invalidate()
	}
}

// explorerIsRoutine 判断是否为存储过程/函数等代码对象。
func explorerIsRoutine(n *explorerNode) bool {
	if n == nil {
		return false
	}
	switch n.entry.Kind {
	case browse.ExplorerProcedure, browse.ExplorerFunction, browse.ExplorerTrigger:
		return true
	}
	return false
}

// explorerExpandable 判断节点是否有可展开内容（远程分类或已加载子节点）。
func explorerExpandable(n *explorerNode) bool {
	return n != nil && (n.request.Kind != "" || len(n.children) > 0 ||
		n.entry.Kind == browse.ExplorerDatabase || n.entry.Kind == browse.ExplorerSchema)
}

// explorerSelectNodeRow 单击行文字区：仅选中并联动上下文/Inspector。
// 不展开、不折叠、不触发远程目录请求（树控件通用交互）。
func (d *nativeWindow) explorerSelectNodeRow(s *session, n *explorerNode) {
	if s == nil || n == nil {
		return
	}
	if n.id == explorerSearchID {
		return
	}
	s.explorer.selected = n.id
	if n.asset != "" {
		s.browse = n.asset
	}
	d.rememberNodeContext(s, n)
	d.followInspectorNode(s, n)
	if explorerIsRelation(n) && !d.app.inspector {
		d.inspectExplorerRelation(s, n, false)
	}
	d.invalidate()
}

// explorerToggleNodeRow 单击左侧箭头（或双击容器行）：同步选中并展开/折叠。
func (d *nativeWindow) explorerToggleNodeRow(s *session, n *explorerNode) {
	if s == nil || n == nil {
		return
	}
	d.explorerSelectNodeRow(s, n)
	d.toggleExplorerNode(s, n)
}

// openRelationPreviewFromNode 为表/视图/分区生成"预览前 100 行"草稿标签。
// 与右键「预览前 100 行」同源（sqlident.PreviewSQL），空态与有标签两种场景通用。
func (d *nativeWindow) openRelationPreviewFromNode(s *session, n *explorerNode, autoRun bool) {
	if n == nil {
		return
	}
	asset := n.asset
	if asset == "" && s != nil {
		asset = s.assetID
	}
	// 与右键「预览前 100 行」同一生成器：MSSQL→TOP、Oracle→ROWNUM、PG/MySQL→LIMIT。
	text := explorerDialectSelect(d.app.assetFor(asset), n, 100)
	if strings.TrimSpace(text) == "" {
		text = sqlident.PreviewSQL(string(d.explorerDriver(asset)),
			firstNonEmpty(n.entry.Schema, n.entry.Database), n.entry.Name, 100)
	}
	d.newExplorerQuerySchema(asset, n.entry.Database, n.entry.Schema, n.entry.Name, text)
	if autoRun {
		d.runCurrent()
	}
}

// sqlManualTxnAction handles toolbar Commit/Rollback clicks honestly according to
// the session's read-only policy and auto-commit setting.
func (d *nativeWindow) sqlManualTxnAction(kind string) {
	s := d.app.currentSession()
	if s == nil {
		d.setToast("请先打开查询标签后再操作事务")
		return
	}
	readOnly := d.readOnlyPolicyForSession(s) != PolicyWritable
	if a := d.app.assetFor(s.assetID); a != nil && a.readOnly {
		readOnly = true
	}
	if readOnly {
		d.setToast("当前连接为只读模式，无法提交或回滚事务")
		d.invalidate()
		return
	}
	if s.autoCommit {
		d.setToast("当前为自动提交模式，每条语句已自动提交；关闭自动提交开关后可手动控制事务")
		d.invalidate()
		return
	}
	verb := "COMMIT"
	if kind == "txn-rollback" {
		verb = "ROLLBACK"
	}
	// 每条查询通过连接池独立执行，自动提交关闭时跨语句无持久事务会话；
	// 若底层连接支持专用会话事务可在此下发 COMMIT/ROLLBACK，当前诚实提示语义。
	d.setToast("当前会话采用连接池逐句执行，无跨语句挂起事务可" + condStr(verb == "COMMIT", "提交", "回滚"))
	d.invalidate()
}
