package main

// explorer_menu_v5_windows.go · 对象浏览器自定义 GDI+ 右键命令面板（窗口内浮层实现）。
//
// 视觉：surface 圆角 8、1px border、4px 内边距、26px 菜单项、13×13 线框图标、
// hover 用 accent-soft + accent；危险项红字红底；分组 1px 分割线。
// 交互：↑/↓ 跳过分隔线与禁用项、Enter 执行、Esc/点击外部/滚轮关闭，屏幕边缘自动翻转。

import (
	"fmt"
	"log"
	"runtime/debug"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

type explorerMenuEntry struct {
	label    string
	shortcut string
	kind     string
	icon     int
	disabled bool
	danger   bool
	sep      bool
	checked  bool
	section  bool
	children []explorerMenuEntry
}

type explorerMenuState struct {
	open         bool
	x, y         int32
	rect         wapi.RECT
	itemRects    []wapi.RECT
	items        []explorerMenuEntry
	hover        int
	focus        int
	nodeID       string
	assetID      string
	session      int
	sessionRef   *session
	resultBound  bool
	result       *resultSnapshot
	resultTab    int
	subHwnd      uintptr
	subItems     []explorerMenuEntry
	subRect      wapi.RECT
	subHover     int
	subFocus     int
	subParent    int
	subScroll    int
	subMaxScroll int
	subTimer     *time.Timer
	closeTimer   *time.Timer
	onChoose     func(kind string)
	header       string
	scroll       int
	maxScroll    int
	// 鼠标离开追踪：避免悬停胶囊在指针移出菜单窗口后粘滞。
	mouseTracking    bool
	subMouseTracking bool
}

// 100% DPI 下的逻辑尺寸；绘制时统一经 d.px 缩放一次。
const (
	menuRowHeight     = 26
	menuHeaderHeight  = 26
	menuSectionHeight = 20
	menuSeparator     = 7
	menuPadding       = 4
	menuIconSize      = 13
)

const (
	menuIconNone = iota
	menuIconFolder
	menuIconTable
	menuIconView
	menuIconFunction
	menuIconProcedure
	menuIconColumn
	menuIconTrigger
	menuIconStar
	menuIconClock
	menuIconRefresh
	menuIconPlus
	menuIconPlay
	menuIconCopy
	menuIconDanger
	menuIconFormat
	menuIconComment
	menuIconUndo
	menuIconRedo
	menuIconCut
	menuIconPaste
	menuIconSelectAll
	menuIconSearch
	menuIconBookmark
	menuIconDisconnect
	menuIconEdit
	menuIconTrash
	menuIconPreview
	menuIconCount
	menuIconCode
	menuIconInfo
	menuIconInsert
	menuIconFilter
	menuIconSortAsc
	menuIconSortDesc
	menuIconExport
	menuIconCollapse
	menuIconExpand
)

func (d *nativeWindow) explorerMenuClose() {
	d.closeExplorerSubmenu()
	if d.explorerMenuHwnd != 0 {
		d.closeMenuPopup()
		return
	}
	if !d.explorerMenu.open {
		return
	}
	d.explorerMenu = explorerMenuState{}
	d.invalidate()
}

// closeContextMenu 是主窗口/原生子窗口输入兜底：只在确有菜单时销毁，
// 避免普通点击触发无意义重绘。
func (d *nativeWindow) closeContextMenu() {
	if d == nil {
		return
	}
	if d.explorerMenuHwnd != 0 || d.explorerMenu.subHwnd != 0 || d.explorerMenu.open {
		d.explorerMenuClose()
	}
}

// openExplorerMenu 在鼠标位置打开节点菜单。
func (d *nativeWindow) openExplorerMenu(s *session, n *explorerNode, x, y int32) {
	if s == nil || n == nil {
		return
	}
	items := d.explorerMenuItems(s, n)
	if len(items) == 0 {
		return
	}
	d.explorerMenu = explorerMenuState{
		open: true, x: x, y: y, items: items, hover: -1, focus: -1,
		nodeID: n.id, assetID: n.asset, session: s.id, sessionRef: s,
	}
	d.invalidate()
}

// menuEntryWidth 统一宽度测量：图标、左右内边距、快捷键和二级箭头都留足
// 至少 20px 间距，避免收紧字号后文字被截断或与 ▸ / F2 碰撞。
// menuEntryWidth 按真实字宽测量菜单项所需宽度（含图标/快捷键/子菜单箭头/安全余量）。
// 安全余量避免"刚好贴边"时 DrawText 的 DT_END_ELLIPSIS 触发尾部截断
// （如「导出架构的可见表结构 (.sql)…」）。
func (d *nativeWindow) menuEntryWidth(dc uintptr, it explorerMenuEntry) int32 {
	if it.sep || it.section {
		return 0
	}
	w := d.px(10) + d.px(menuIconSize) + d.px(8) +
		textWidth(dc, d.painter.menu, it.label) + d.px(10) + d.px(10)
	if it.shortcut != "" {
		w += d.px(20) + textWidth(dc, d.painter.menuSection, it.shortcut)
	}
	if len(it.children) > 0 {
		w += d.px(20) + d.px(8)
	}
	return w
}

// menuInk 防御性校验文字/图标颜色与菜单底色相同或为 0 的情况，保证任何
// 主题下都不会出现“只有悬停胶囊、内容全透明”的行。
func menuInk(color, fallback, surface uint32) uint32 {
	if color&0xFFFFFF == 0 || color&0xFFFFFF == surface&0xFFFFFF {
		return fallback
	}
	return color
}

// explorerMenuItems 按节点类型组装命令（只读安全定位；未实现项以禁用态出现）。
func (d *nativeWindow) explorerMenuItems(s *session, n *explorerNode) []explorerMenuEntry {
	var items []explorerMenuEntry
	add := func(e explorerMenuEntry) { items = append(items, e) }
	sec := func(title string) {
		if len(items) > 0 && !items[len(items)-1].sep {
			items = append(items, explorerMenuEntry{sep: true})
		}
		items = append(items, explorerMenuEntry{section: true, label: title})
	}
	sep := func() {
		if len(items) > 0 && !items[len(items)-1].sep && !items[len(items)-1].section {
			items = append(items, explorerMenuEntry{sep: true})
		}
	}
	kind := n.entry.Kind
	root := n.id == explorerRootID(n.asset)
	favoriteEntry := func() explorerMenuEntry {
		label := "加入收藏"
		if s != nil && d.isObjectFavorited(&s.explorer, n) {
			label = "取消收藏"
		}
		return explorerMenuEntry{label: label, kind: "toggle-fav", icon: menuIconStar}
	}
	columnGroup := kind != browse.ExplorerColumn &&
		(n.label == "列" || strings.Contains(strings.ToLower(string(kind)), "column"))
	switch {
	case root:
		sec("连接")
		online := false
		if s != nil && s.explorer.status != nil {
			_, online = s.explorer.status[n.asset]
		}
		if online {
			add(explorerMenuEntry{label: "断开连接", kind: "disconnect", icon: menuIconDisconnect})
		} else {
			add(explorerMenuEntry{label: "连接", kind: "test-connection", icon: menuIconPlay})
		}
		add(explorerMenuEntry{label: "刷新", kind: "refresh", icon: menuIconRefresh, shortcut: "F5"})
		add(explorerMenuEntry{label: "编辑连接…", kind: "edit-connection", icon: menuIconEdit})
		add(explorerMenuEntry{label: "复制连接地址", kind: "copy-address", icon: menuIconCopy})
		sec("查询与脚本")
		add(explorerMenuEntry{label: "新建查询", kind: "new-query", icon: menuIconPlus, shortcut: "Ctrl+N"})
		add(explorerMenuEntry{label: "运行 SQL 文件…", kind: "run-sql-file", icon: menuIconPlay})
		add(explorerMenuEntry{label: "服务器状态", kind: "server-status", icon: menuIconInfo})
		add(explorerMenuEntry{label: "进程列表", kind: "process-list", icon: menuIconInfo})
		sec("管理")
		add(explorerMenuEntry{label: "新建数据库…", kind: "create-database", icon: menuIconPlus})
		add(explorerMenuEntry{label: "收起全部连接", kind: "collapse-all", icon: menuIconCollapse})
		sec("危险操作")
		add(explorerMenuEntry{label: "删除连接…", kind: "delete-connection", icon: menuIconTrash, danger: true})
	case kind == browse.ExplorerDatabase:
		sec("查询与检索")
		add(explorerMenuEntry{label: "在此库新建查询", kind: "new-query-db", icon: menuIconPlus})
		add(explorerMenuEntry{label: "全局搜索列名 / 源码…", kind: "global-search", icon: menuIconSearch})
		add(explorerMenuEntry{label: "在此库中筛选对象", kind: "filter-db", icon: menuIconFilter})
		add(explorerMenuEntry{label: "展开此库", kind: "open-database-node", icon: menuIconView, disabled: n.open})
		add(explorerMenuEntry{label: "收起此库", kind: "collapse-subtree", icon: menuIconCollapse, disabled: !n.open})
		add(explorerMenuEntry{label: "设为连接默认库", kind: "default-database", icon: menuIconInfo, disabled: d.isExplorerDefaultDatabase(n)})
		sec("新建")
		add(explorerMenuEntry{label: "新建", icon: menuIconPlus, children: newObjectChildren()})
		sec("数据与运维")
		add(explorerMenuEntry{label: "运行 SQL 文件…", kind: "run-sql-file", icon: menuIconPlay})
		add(explorerMenuEntry{label: "导入数据…", kind: "import-data", icon: menuIconInsert})
		add(explorerMenuEntry{label: "表空间与行数排行", kind: "tablespace", icon: menuIconCount})
		add(explorerMenuEntry{label: "导出整个库的可见表结构 (.sql)…", kind: "export-schema", icon: menuIconExport})
		sec("数据库")
		add(explorerMenuEntry{label: "刷新", kind: "refresh", icon: menuIconRefresh, shortcut: "F5"})
		add(explorerMenuEntry{label: "复制库名", kind: "copy-name", icon: menuIconCopy})
		add(explorerMenuEntry{label: "查看数据库详情", kind: "database-detail", icon: menuIconInfo})
	case kind == browse.ExplorerSchema:
		sec("架构")
		add(explorerMenuEntry{label: "在此架构新建查询", kind: "new-query-schema", icon: menuIconPlus})
		add(explorerMenuEntry{label: "在此架构筛选对象", kind: "filter-db", icon: menuIconFilter})
		add(explorerMenuEntry{label: "新建", icon: menuIconPlus, children: newObjectChildren()})
		add(explorerMenuEntry{label: "导出架构的可见表结构 (.sql)…", kind: "export-schema", icon: menuIconExport})
		sec("其他")
		add(explorerMenuEntry{label: "刷新", kind: "refresh", icon: menuIconRefresh, shortcut: "F5"})
		add(explorerMenuEntry{label: "复制架构名", kind: "copy-name", icon: menuIconCopy})
	case columnGroup:
		add(explorerMenuEntry{label: "复制全部列名（逗号分隔）", kind: "copy-columns", icon: menuIconCopy})
		sep()
		add(explorerMenuEntry{label: "刷新", kind: "refresh", icon: menuIconRefresh, shortcut: "F5"})
	case explorerIsCategoryNode(n):
		items = append(items, d.explorerCategoryMenuItems(s, n)...)
	case kind == browse.ExplorerTable:
		sec("数据操作")
		add(explorerMenuEntry{label: "预览前 100 行", kind: "preview100", icon: menuIconPreview})
		add(explorerMenuEntry{label: "编辑数据", kind: "edit-data-node", icon: menuIconEdit})
		add(explorerMenuEntry{label: "统计总行数", kind: "count", icon: menuIconCount, disabled: !d.explorerDialectOK(n)})
		add(explorerMenuEntry{label: "生成 SQL", icon: menuIconCode, children: []explorerMenuEntry{
			{label: "SELECT 全部列", kind: "gen-select", icon: menuIconColumn},
			{label: "INSERT 模板", kind: "gen-insert", icon: menuIconPlus},
			{label: "UPDATE 模板（WHERE 1 = 0）", kind: "gen-update", icon: menuIconColumn},
			{label: "DELETE 模板（WHERE 1 = 0）", kind: "gen-delete", icon: menuIconTrash, danger: true},
		}})
		sec("结构与分析")
		add(explorerMenuEntry{label: "查看表结构 / 详情", kind: "table-details", icon: menuIconInfo})
		add(explorerMenuEntry{label: "查看建表 DDL", kind: "view-ddl", icon: menuIconCode})
		add(explorerMenuEntry{label: "查看依赖关系", kind: "dependencies", icon: menuIconInfo})
		add(explorerMenuEntry{label: "复制 / 备份表…", kind: "clone-table", icon: menuIconCopy})
		add(explorerMenuEntry{label: "查看外键关系", kind: "foreign-keys", icon: menuIconInfo})
		add(explorerMenuEntry{label: "重命名…", kind: "rename-table", icon: menuIconEdit, shortcut: "F2"})
		sec("导入导出")
		add(explorerMenuEntry{label: "导出数据", icon: menuIconExport, children: []explorerMenuEntry{
			{label: "导出为 CSV…", kind: "export-csv", icon: menuIconExport},
			{label: "导出为 Excel (.xlsx)…", kind: "export-xlsx", icon: menuIconExport},
			{label: "导出为 INSERT SQL…", kind: "export-insert", icon: menuIconCode},
		}})
		add(explorerMenuEntry{label: "导入数据…", kind: "import-data", icon: menuIconInsert})
		sec("快捷")
		add(favoriteEntry())
		add(explorerMenuEntry{label: "复制", icon: menuIconCopy, children: []explorerMenuEntry{
			{label: "复制表名", kind: "copy-name", icon: menuIconCopy},
			{label: "复制全部列名", kind: "copy-columns", icon: menuIconCopy},
			{label: "插入表名到编辑器", kind: "insert-name", icon: menuIconInsert, disabled: d.app.currentSession() == nil},
		}})
		add(explorerMenuEntry{label: "复制全限定名", kind: "copy-qualified", icon: menuIconCopy})
		add(explorerMenuEntry{label: "刷新", kind: "refresh-parent", icon: menuIconRefresh, shortcut: "F5"})
		sec("危险操作")
		add(explorerMenuEntry{label: "清空表数据 (TRUNCATE)", kind: "truncate-table", icon: menuIconDisconnect, danger: true})
		add(explorerMenuEntry{label: "删除表 (DROP)", kind: "drop-table", icon: menuIconTrash, danger: true})
	case kind == browse.ExplorerView:
		sec("数据")
		add(explorerMenuEntry{label: "预览前 100 行", kind: "preview100", icon: menuIconPreview})
		add(explorerMenuEntry{label: "生成 SELECT 草稿", kind: "gen-select", icon: menuIconCode})
		add(explorerMenuEntry{label: "统计总行数", kind: "count", icon: menuIconCount})
		add(explorerMenuEntry{label: "导出数据", icon: menuIconExport, children: []explorerMenuEntry{
			{label: "导出为 CSV…", kind: "export-csv", icon: menuIconExport},
			{label: "导出为 Excel (.xlsx)…", kind: "export-xlsx", icon: menuIconExport},
		}})
		sec("视图定义")
		add(explorerMenuEntry{label: "查看定义", kind: "read-definition", icon: menuIconCode})
		add(explorerMenuEntry{label: "在新标签打开定义草稿", kind: "view-ddl", icon: menuIconCode})
		add(explorerMenuEntry{label: "导出定义 (.sql)…", kind: "export-definition", icon: menuIconExport})
		add(explorerMenuEntry{label: "查看依赖关系", kind: "dependencies", icon: menuIconInfo})
		add(explorerMenuEntry{label: "刷新视图目录", kind: "refresh-object", icon: menuIconRefresh})
		sec("快捷")
		add(favoriteEntry())
		add(explorerMenuEntry{label: "复制", icon: menuIconCopy, children: []explorerMenuEntry{
			{label: "复制视图名", kind: "copy-name", icon: menuIconCopy},
			{label: "复制全限定名", kind: "copy-qualified", icon: menuIconCopy},
			{label: "插入到编辑器", kind: "insert-name", icon: menuIconInsert, disabled: d.app.currentSession() == nil},
		}})
		add(explorerMenuEntry{label: "刷新", kind: "refresh-parent", icon: menuIconRefresh, shortcut: "F5"})
		sec("危险操作")
		add(explorerMenuEntry{label: "删除视图 (DROP)", kind: "drop-view", icon: menuIconTrash, danger: true})
	case kind == browse.ExplorerProcedure:
		sec("执行与排查")
		add(explorerMenuEntry{label: "执行存储过程…", kind: "proc-debug-node", icon: menuIconPlay})
		add(explorerMenuEntry{label: "执行历史…", kind: "routine-history", icon: menuIconInfo})
		add(explorerMenuEntry{label: "执行排查…", kind: "proc-diagnostics", icon: menuIconInfo})
		sec("定义")
		add(explorerMenuEntry{label: "查看 / 编辑源码…", kind: "proc-source", icon: menuIconEdit})
		add(explorerMenuEntry{label: "查看 DDL", kind: "read-definition", icon: menuIconCode})
		add(explorerMenuEntry{label: "查看依赖关系图…", kind: "dependencies", icon: menuIconInfo})
		add(explorerMenuEntry{label: "导出结构 (.sql)…", kind: "export-definition", icon: menuIconExport})
		add(explorerMenuEntry{label: "生成 SQL", icon: menuIconCode, children: []explorerMenuEntry{
			{label: "调用模板 (CALL / EXEC)", kind: "proc-gen-call", icon: menuIconPlay},
			{label: "CREATE 模板", kind: "proc-gen-create", icon: menuIconPlus},
			{label: "DROP 语句", kind: "proc-gen-drop", icon: menuIconTrash},
		}})
		sec("对象操作")
		add(explorerMenuEntry{label: "新标签页查看", kind: "view-ddl", icon: menuIconCode, shortcut: "Alt+双击"})
		add(explorerMenuEntry{label: "重命名…", kind: "proc-rename", icon: menuIconEdit, shortcut: "F2"})
		add(explorerMenuEntry{label: "复制存储过程…", kind: "proc-clone", icon: menuIconCopy})
		prefs := d.procedurePreference(n)
		pinLabel := "置顶"
		if prefs.Pinned {
			pinLabel = "取消置顶"
		}
		add(explorerMenuEntry{label: pinLabel, kind: "proc-pin", icon: menuIconSortAsc})
		add(favoriteEntry())
		add(explorerMenuEntry{label: "双击打开方式", icon: menuIconInfo, children: []explorerMenuEntry{
			{label: "源码", kind: "proc-open-source", checked: prefs.Open == "" || prefs.Open == "source"},
			{label: "只读 DDL", kind: "proc-open-ddl", checked: prefs.Open == "ddl"},
			{label: "执行面板", kind: "proc-open-exec", checked: prefs.Open == "exec"},
		}})
		sec("危险操作")
		add(explorerMenuEntry{label: "删除存储过程…", kind: "drop-procedure", icon: menuIconTrash, danger: true, shortcut: "Del"})
		sep()
		add(explorerMenuEntry{label: "复制名称", kind: "copy-name", icon: menuIconCopy, shortcut: "Ctrl+C"})
		add(explorerMenuEntry{label: "新建查询（调用模板）", kind: "call-template", icon: menuIconCode})
		add(explorerMenuEntry{label: "刷新", kind: "refresh-parent", icon: menuIconRefresh, shortcut: "F5"})
	case kind == browse.ExplorerFunction || kind == browse.ExplorerTrigger:
		// 快捷分组首位：直接进入可视化调试/执行（仅过程/函数）。
		if kind == browse.ExplorerProcedure || kind == browse.ExplorerFunction {
			sec("快捷")
			add(explorerMenuEntry{label: "调试 / 执行存储过程…", kind: "proc-debug-node", icon: menuIconPlay})
		}
		sec("定义")
		add(explorerMenuEntry{label: "查看定义", kind: "read-definition", icon: menuIconCode})
		add(explorerMenuEntry{label: "在新标签打开定义草稿", kind: "view-ddl", icon: menuIconCode})
		add(explorerMenuEntry{label: "导出定义 (.sql)…", kind: "export-definition", icon: menuIconExport})
		if kind != browse.ExplorerTrigger {
			add(explorerMenuEntry{label: "生成调用语句", kind: "call-template", icon: menuIconPlay})
			add(explorerMenuEntry{label: "查看此对象的执行历史", kind: "routine-history", icon: menuIconInfo})
		} else {
			sec("触发器状态 · " + firstNonEmpty(n.entry.TriggerStatus, "未知"))
			add(explorerMenuEntry{label: "定位关联表或视图", kind: "trigger-parent", icon: menuIconInfo, disabled: n.entry.Parent == ""})
		}
		// 「查看谁调用了此…」= 反向依赖查询；与依赖关系共用 dependencies 动作，
		// 但使用独立 kind 以保证点击路由到依赖查询而非相邻的收藏项。
		if kind == browse.ExplorerProcedure {
			add(explorerMenuEntry{label: "查看谁调用了此过程", kind: "dependencies", icon: menuIconInfo})
		} else if kind == browse.ExplorerFunction {
			add(explorerMenuEntry{label: "查看谁调用了此函数", kind: "dependencies", icon: menuIconInfo})
		}
		add(explorerMenuEntry{label: "查看依赖关系", kind: "dependencies", icon: menuIconInfo})
		sec("收藏与编辑")
		add(favoriteEntry())
		add(explorerMenuEntry{label: "复制", icon: menuIconCopy, children: []explorerMenuEntry{
			{label: "复制名称", kind: "copy-name", icon: menuIconCopy},
			{label: "复制全限定名", kind: "copy-qualified", icon: menuIconCopy},
			{label: "插入到编辑器", kind: "insert-name", icon: menuIconInsert, disabled: d.app.currentSession() == nil},
		}})
		add(explorerMenuEntry{label: "刷新", kind: "refresh-parent", icon: menuIconRefresh, shortcut: "F5"})
		sec("危险操作")
		dropKind, label := "drop-procedure", "删除存储过程 (DROP)"
		if kind == browse.ExplorerFunction {
			dropKind, label = "drop-function", "删除函数 (DROP)"
		} else if kind == browse.ExplorerTrigger {
			dropKind, label = "drop-trigger", "删除触发器 (DROP)"
		}
		add(explorerMenuEntry{label: label, kind: dropKind, icon: menuIconTrash, danger: true})
	case kind == browse.ExplorerColumn:
		sec("列")
		add(explorerMenuEntry{label: "插入到当前编辑器", kind: "insert-name", icon: menuIconInsert, disabled: d.app.currentSession() == nil})
		add(explorerMenuEntry{label: "复制列名", kind: "copy-name", icon: menuIconCopy})
		add(explorerMenuEntry{label: "复制限定列名", kind: "copy-column-qualified", icon: menuIconCopy})
		sep()
		add(explorerMenuEntry{label: "按此列分组统计", kind: "group-count", icon: menuIconCount})
		add(explorerMenuEntry{label: "查看列详情", kind: "column-detail", icon: menuIconInfo})
	case (n.request.Kind == browse.ExplorerTable && n.entry.Kind == "") || n.label == "表":
		sec("常用")
		add(explorerMenuEntry{label: "新建表…", kind: "create-table", icon: menuIconPlus})
		add(explorerMenuEntry{label: "从 CSV / Excel 导入新表…", kind: "import-table", icon: menuIconInsert})
		add(explorerMenuEntry{label: "刷新", kind: "refresh", icon: menuIconRefresh, shortcut: "F5"})
		sec("浏览与分析")
		add(explorerMenuEntry{label: "筛选本分类…", kind: "filter-table-group", icon: menuIconFilter})
		if n.request.Search != "" {
			add(explorerMenuEntry{label: "清除分类筛选", kind: "clear-table-filter", icon: menuIconFilter})
		}
		add(explorerMenuEntry{label: "折叠本分类", kind: "collapse-subtree", icon: menuIconCollapse, disabled: !n.open})
		add(explorerMenuEntry{label: "排序方式", icon: menuIconSortAsc, children: []explorerMenuEntry{
			{label: "名称升序 (A–Z)", kind: "sort-name", icon: menuIconSortAsc, checked: d.explorerSort == "" || d.explorerSort == "name"},
			{label: "名称降序 (Z–A)", kind: "sort-name-desc", icon: menuIconSortDesc, checked: d.explorerSort == "name-desc"},
			{label: "按估算行数降序", kind: "sort-rows", icon: menuIconSortDesc, checked: d.explorerSort == "rows", disabled: true},
			{label: "按空间占用降序", kind: "sort-space", icon: menuIconSortDesc, checked: d.explorerSort == "space", disabled: true},
		}})
		add(explorerMenuEntry{label: "表空间与行数统计", kind: "tablespace", icon: menuIconCount})
		sec("导出")
		add(explorerMenuEntry{label: "导出本分类全部可见表结构 (.sql)…", kind: "export-schema-bulk", icon: menuIconExport})
		add(explorerMenuEntry{label: "导出数据字典", kind: "data-dictionary", icon: menuIconExport})
	default:
		sec("目录")
		add(explorerMenuEntry{label: "刷新", kind: "refresh", icon: menuIconRefresh, shortcut: "F5"})
	}
	return items
}

// newObjectChildren 数据库/Schema 的“新建对象”二级菜单。
func newObjectChildren() []explorerMenuEntry {
	return []explorerMenuEntry{
		{label: "新建表…", kind: "create-table", icon: menuIconTable},
		{label: "新建视图…", kind: "create-view", icon: menuIconView},
		{label: "新建存储过程…", kind: "create-procedure", icon: menuIconProcedure},
		{label: "新建函数…", kind: "create-function", icon: menuIconFunction},
	}
}
func (d *nativeWindow) explorerDialectOK(n *explorerNode) bool { return n != nil && n.asset != "" }

// paintMenuPopup 绘制独立菜单窗口（局部坐标）。
func (d *nativeWindow) paintMenuPopup(dc uintptr) {
	if d == nil || !d.explorerMenu.open {
		return
	}
	d.paintMenuAt(dc, d.explorerMenu.rect)
}

// paintMenuAt 在给定矩形内绘制菜单与菜单项。
func (d *nativeWindow) paintMenuAt(dc uintptr, rect wapi.RECT) {
	m := &d.explorerMenu
	if !m.open {
		return
	}
	p, pal := d.painter, d.ws()
	px := d.px
	m.rect = rect
	// 先铺满底色，避免圆角 AA 边缘出现黑线（窗口已裁成圆角）。
	p.fillRect(dc, m.rect, pal.Surface)
	// 卡片（不绘制偏移阴影，避免右侧/底部多出一圈灰边）
	aaFillRoundRect(dc, p, m.rect, px(8), pal.Surface)
	aaStrokeRoundRect(dc, p, m.rect, px(8), pal.Border, 1)

	m.itemRects = m.itemRects[:0]
	y := m.rect.Top + px(menuPadding)
	contentTop := y
	if m.header != "" {
		d.v4TextLeft(dc, box(m.rect.Left+px(10), y, m.rect.Right-m.rect.Left-px(20), px(menuHeaderHeight)),
			p.menuHeader, menuInk(pal.Text2, pal.Text, pal.Surface), truncateStr(m.header, 40))
		y += px(menuHeaderHeight)
		p.hLine(dc, m.rect.Left+px(10), y, m.rect.Right-m.rect.Left-px(20), pal.Border)
		contentTop = y
	}
	if m.header != "" {
		if saved, _, _ := gdiSaveDC.Call(dc); saved != 0 {
			gdiIntersectClipRect.Call(dc, uintptr(m.rect.Left), uintptr(contentTop), uintptr(m.rect.Right), uintptr(m.rect.Bottom-px(2)))
			defer gdiRestoreDC.Call(dc, saved)
		}
	}
	y = contentTop + px(menuPadding) - int32(m.scroll)
	for i, it := range m.items {
		if it.section {
			if y+px(menuSectionHeight) >= contentTop {
				d.v4TextLeft(dc, box(m.rect.Left+px(10), y, m.rect.Right-m.rect.Left-px(20), px(menuSectionHeight)),
					p.menuSection, menuInk(pal.Text3, pal.Text2, pal.Surface), it.label)
			}
			y += px(menuSectionHeight)
			m.itemRects = append(m.itemRects, wapi.RECT{})
			continue
		}
		if it.sep {
			p.hLine(dc, m.rect.Left+px(8), y+px(3), m.rect.Right-m.rect.Left-px(16), pal.Border)
			y += px(menuSeparator)
			m.itemRects = append(m.itemRects, wapi.RECT{})
			continue
		}
		r := box(m.rect.Left+px(4), y, m.rect.Right-m.rect.Left-px(8), px(menuRowHeight))
		active := i == m.hover || i == m.focus
		fg, iconColor := pal.Text, pal.Text2
		if it.disabled {
			fg, iconColor = pal.Text3, pal.Text3
		} else if it.danger {
			fg = pal.RedHard
			if active {
				aaFillRoundRect(dc, p, r, px(5), blendColor(pal.Surface, pal.RedHard, 0.10))
			}
		} else if active {
			aaFillRoundRect(dc, p, r, px(5), pal.AccentSoft)
			fg, iconColor = pal.Accent, pal.Accent
		}
		fg = menuInk(fg, pal.Text, pal.Surface)
		iconColor = menuInk(iconColor, pal.Text2, pal.Surface)
		shortcutColor := menuInk(pal.Text3, pal.Text2, pal.Surface)
		iconR := box(r.Left+px(10), r.Top+(r.Bottom-r.Top-px(menuIconSize))/2, px(menuIconSize), px(menuIconSize))
		d.drawMenuIcon(dc, iconR, it, iconColor)
		tx := iconR.Right + px(8)
		textRight := r.Right - px(10)
		if it.shortcut != "" {
			textRight -= d.px(20) + textWidth(dc, p.menuSection, it.shortcut)
		}
		if len(it.children) > 0 {
			textRight -= px(20)
		}
		if textRight > tx {
			d.v4TextLeft(dc, box(tx, r.Top, textRight-tx, r.Bottom-r.Top), p.menu, fg, it.label)
		}
		if len(it.children) > 0 {
			cx, cy := r.Right-px(12), (r.Top+r.Bottom)/2
			aaLine(dc, cx-px(2), cy-px(4), cx+px(2), cy, fg, 1.2)
			aaLine(dc, cx+px(2), cy, cx-px(2), cy+px(4), fg, 1.2)
		} else if it.shortcut != "" {
			p.textRight(dc, box(r.Left, r.Top, r.Right-r.Left-px(10), r.Bottom-r.Top), p.menuSection, shortcutColor, it.shortcut)
		}
		m.itemRects = append(m.itemRects, r)
		if !it.disabled && d.explorerMenuHwnd == 0 {
			d.hits.addFocus(r, act("explorer-menu-item", "", i), it.label)
		}
		y += px(menuRowHeight)
	}
	// 内容超过工作区时画一条细滚动条，提示还有未显示项；仅滚轮/键盘仍可操作。
	if m.maxScroll > 0 {
		trackTop := contentTop + px(6)
		trackBottom := m.rect.Bottom - px(6)
		trackH := trackBottom - trackTop
		if trackH > px(24) {
			total := trackH + int32(m.maxScroll)
			thumbH := max(px(20), trackH*trackH/total)
			offset := int32(0)
			if m.maxScroll > 0 {
				offset = (trackH - thumbH) * int32(m.scroll) / int32(m.maxScroll)
			}
			track := box(m.rect.Right-px(7), trackTop, px(3), trackH)
			thumb := box(track.Left, trackTop+offset, px(3), thumbH)
			p.roundRect(dc, track, px(1), pal.Border)
			p.roundRect(dc, thumb, px(1), pal.Text3)
		}
	}
}

// explorerMenuRevealFocus 让键盘焦点项滚动到可视区（主菜单）。
func (d *nativeWindow) explorerMenuRevealFocus() {
	m := &d.explorerMenu
	if !m.open || m.maxScroll <= 0 || m.focus < 0 || m.focus >= len(m.itemRects) {
		return
	}
	r := m.itemRects[m.focus]
	if r == (wapi.RECT{}) {
		return
	}
	top := m.rect.Top + d.px(menuPadding)
	if m.header != "" {
		top += d.px(menuHeaderHeight)
	}
	bottom := m.rect.Bottom - d.px(menuPadding)
	switch {
	case r.Top < top:
		m.scroll = max(0, m.scroll-int(top-r.Top))
	case r.Bottom > bottom:
		m.scroll = min(m.maxScroll, m.scroll+int(r.Bottom-bottom))
	}
}

func (d *nativeWindow) drawMenuIcon(dc uintptr, r wapi.RECT, it explorerMenuEntry, color uint32) {
	p := d.painter
	px := d.px
	line := func(x1, y1, x2, y2 int32) { aaLine(dc, x1, y1, x2, y2, color, 1.2) }
	switch it.icon {
	case menuIconNone:
		return
	case menuIconTable:
		v4TableIcon(dc, r, color)
	case menuIconView:
		v4ViewIcon(dc, r, color)
	case menuIconFunction:
		v4FunctionIcon(dc, r, color)
	case menuIconProcedure:
		v4ProcedureIcon(dc, r, color)
	case menuIconColumn:
		v4ColumnIcon(dc, r, color)
	case menuIconTrigger:
		v4TriggerIcon(dc, r, color)
	case menuIconStar:
		v4StarIcon(dc, r, color, it.checked)
	case menuIconClock:
		v4ClockIcon(dc, r, color)
	case menuIconRefresh:
		v4RefreshIcon(dc, r, color)
	case menuIconPlus:
		v4PlusIcon(dc, r, color)
	case menuIconFolder:
		v4FolderIcon(dc, r, color)
	case menuIconPlay:
		cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
		aaFillPolygon(dc, []wapi.POINT{{X: cx - px(3), Y: cy - px(4)}, {X: cx - px(3), Y: cy + px(4)}, {X: cx + px(4), Y: cy}}, color)
	case menuIconCopy:
		p.roundFrame(dc, box(r.Left+px(1), r.Top+px(2), px(9), px(11)), px(2), color, 1)
		p.roundFrame(dc, box(r.Left+px(4), r.Top+px(1), px(9), px(11)), px(2), color, 1)
	case menuIconFormat:
		line(r.Left+px(2), r.Top+px(4), r.Right-px(2), r.Top+px(4))
		line(r.Left+px(2), r.Top+px(7), r.Right-px(5), r.Top+px(7))
		line(r.Left+px(2), r.Top+px(10), r.Right-px(3), r.Top+px(10))
	case menuIconComment:
		line(r.Left+px(4), r.Top+px(11), r.Left+px(8), r.Top+px(2))
		line(r.Left+px(8), r.Top+px(11), r.Left+px(12), r.Top+px(2))
	case menuIconUndo, menuIconRedo:
		flip := int32(1)
		if it.icon == menuIconRedo {
			flip = -1
		}
		cx := (r.Left + r.Right) / 2
		aaPolyline(dc, []wapi.POINT{{X: cx - flip*px(4), Y: r.Top + px(4)}, {X: cx + flip*px(3), Y: r.Top + px(4)}, {X: cx + flip*px(3), Y: r.Top + px(10)}, {X: cx - flip*px(2), Y: r.Top + px(10)}}, color, 1.2, false)
		line(cx-flip*px(4), r.Top+px(4), cx-flip*px(2), r.Top+px(2))
		line(cx-flip*px(4), r.Top+px(4), cx-flip*px(2), r.Top+px(6))
	case menuIconCut:
		line(r.Left+px(2), r.Top+px(9), r.Left+px(9), r.Top+px(2))
		line(r.Left+px(5), r.Top+px(2), r.Left+px(12), r.Top+px(9))
		aaCircleStroke(dc, r.Left+px(4), r.Top+px(11), px(2), color, 1.2)
		aaCircleStroke(dc, r.Left+px(10), r.Top+px(11), px(2), color, 1.2)
	case menuIconPaste:
		p.roundFrame(dc, box(r.Left+px(3), r.Top+px(2), px(9), px(11)), px(2), color, 1)
		line(r.Left+px(5), r.Top+px(2), r.Left+px(10), r.Top+px(2))
		line(r.Left+px(3), r.Top+px(6), r.Left+px(12), r.Top+px(6))
	case menuIconSelectAll:
		for _, seg := range [][4]int32{{0, 0, 5, 0}, {9, 0, 14, 0}, {0, 0, 0, 5}, {0, 9, 0, 14}, {14, 0, 14, 5}, {14, 9, 14, 14}, {0, 14, 5, 14}, {9, 14, 14, 14}} {
			line(r.Left+px(seg[0]), r.Top+px(seg[1]), r.Left+px(seg[2]), r.Top+px(seg[3]))
		}
	case menuIconSearch:
		aaCircleStroke(dc, r.Left+px(6), r.Top+px(6), px(4), color, 1.2)
		line(r.Left+px(9), r.Top+px(9), r.Right-px(2), r.Bottom-px(2))
	case menuIconBookmark:
		aaFillPolygon(dc, []wapi.POINT{{X: r.Left + px(3), Y: r.Top + px(2)}, {X: r.Right - px(3), Y: r.Top + px(2)}, {X: r.Right - px(3), Y: r.Bottom - px(2)}, {X: (r.Left + r.Right) / 2, Y: r.Bottom - px(5)}, {X: r.Left + px(3), Y: r.Bottom - px(2)}}, color)
	case menuIconDisconnect:
		line(r.Left+px(2), r.Top+px(2), r.Left+px(6), r.Top+px(6))
		line(r.Left+px(8), r.Top+px(8), r.Left+px(12), r.Top+px(12))
		line(r.Left+px(2), r.Bottom-px(2), r.Left+px(5), r.Bottom-px(5))
		line(r.Left+px(9), r.Top+px(5), r.Left+px(12), r.Top+px(2))
	case menuIconEdit:
		line(r.Left+px(2), r.Bottom-px(2), r.Right-px(3), r.Top+px(3))
		line(r.Left+px(2), r.Bottom-px(2), r.Left+px(6), r.Bottom-px(3))
	case menuIconTrash:
		line(r.Left+px(2), r.Top+px(4), r.Right-px(2), r.Top+px(4))
		line(r.Left+px(5), r.Top+px(2), r.Right-px(5), r.Top+px(2))
		p.roundFrame(dc, box(r.Left+px(4), r.Top+px(5), px(8), px(9)), px(1), color, 1)
		line(r.Left+px(7), r.Top+px(7), r.Left+px(7), r.Top+px(11))
		line(r.Left+px(9), r.Top+px(7), r.Left+px(9), r.Top+px(11))
	case menuIconPreview:
		aaPolyline(dc, []wapi.POINT{{X: r.Left + px(1), Y: r.Top + px(7)}, {X: (r.Left + r.Right) / 2, Y: r.Top + px(3)}, {X: r.Right - px(1), Y: r.Top + px(7)}, {X: (r.Left + r.Right) / 2, Y: r.Bottom - px(3)}}, color, 1.2, true)
		aaCircleFill(dc, (r.Left+r.Right)/2, r.Top+px(7), px(1), color)
	case menuIconCount:
		line(r.Left+px(4), r.Top+px(2), r.Left+px(3), r.Bottom-px(2))
		line(r.Left+px(10), r.Top+px(2), r.Left+px(9), r.Bottom-px(2))
		line(r.Left+px(2), r.Top+px(5), r.Right-px(2), r.Top+px(5))
		line(r.Left+px(2), r.Top+px(10), r.Right-px(2), r.Top+px(10))
	case menuIconCode:
		aaPolyline(dc, []wapi.POINT{{X: r.Left + px(5), Y: r.Top + px(2)}, {X: r.Left + px(1), Y: r.Top + px(7)}, {X: r.Left + px(5), Y: r.Bottom - px(2)}}, color, 1.2, false)
		aaPolyline(dc, []wapi.POINT{{X: r.Right - px(5), Y: r.Top + px(2)}, {X: r.Right - px(1), Y: r.Top + px(7)}, {X: r.Right - px(5), Y: r.Bottom - px(2)}}, color, 1.2, false)
	case menuIconInfo:
		aaCircleStroke(dc, (r.Left+r.Right)/2, (r.Top+r.Bottom)/2, px(6), color, 1.2)
		line((r.Left+r.Right)/2, r.Top+px(5), (r.Left+r.Right)/2, r.Top+px(10))
		aaCircleFill(dc, (r.Left+r.Right)/2, r.Top+px(3), px(1), color)
	case menuIconInsert:
		line(r.Left+px(2), r.Top+px(2), r.Left+px(2), r.Bottom-px(2))
		line(r.Left+px(2), r.Top+px(2), r.Left+px(6), r.Top+px(2))
		line(r.Left+px(2), r.Bottom-px(2), r.Left+px(6), r.Bottom-px(2))
		line(r.Left+px(6), (r.Top+r.Bottom)/2, r.Right-px(1), (r.Top+r.Bottom)/2)
		line(r.Right-px(4), (r.Top+r.Bottom)/2-px(3), r.Right-px(1), (r.Top+r.Bottom)/2)
		line(r.Right-px(4), (r.Top+r.Bottom)/2+px(3), r.Right-px(1), (r.Top+r.Bottom)/2)
	case menuIconFilter:
		aaPolyline(dc, []wapi.POINT{{X: r.Left + px(1), Y: r.Top + px(3)}, {X: r.Right - px(1), Y: r.Top + px(3)}, {X: (r.Left+r.Right)/2 + px(1), Y: r.Top + px(8)}, {X: (r.Left+r.Right)/2 + px(1), Y: r.Bottom - px(2)}, {X: (r.Left+r.Right)/2 - px(2), Y: r.Bottom - px(4)}, {X: (r.Left+r.Right)/2 - px(2), Y: r.Top + px(8)}}, color, 1.2, true)
	case menuIconSortAsc, menuIconSortDesc:
		line(r.Left+px(3), r.Top+px(2), r.Left+px(3), r.Bottom-px(3))
		if it.icon == menuIconSortAsc {
			line(r.Left+px(1), r.Top+px(5), r.Left+px(3), r.Top+px(2))
			line(r.Left+px(5), r.Top+px(5), r.Left+px(3), r.Top+px(2))
		} else {
			line(r.Left+px(1), r.Bottom-px(6), r.Left+px(3), r.Bottom-px(3))
			line(r.Left+px(5), r.Bottom-px(6), r.Left+px(3), r.Bottom-px(3))
		}
		line(r.Left+px(7), r.Top+px(5), r.Right-px(1), r.Top+px(5))
		line(r.Left+px(7), r.Top+px(9), r.Right-px(4), r.Top+px(9))
	case menuIconExport:
		line((r.Left+r.Right)/2, r.Top+px(2), (r.Left+r.Right)/2, r.Top+px(9))
		line((r.Left+r.Right)/2-px(3), r.Top+px(6), (r.Left+r.Right)/2, r.Top+px(9))
		line((r.Left+r.Right)/2+px(3), r.Top+px(6), (r.Left+r.Right)/2, r.Top+px(9))
		line(r.Left+px(2), r.Bottom-px(3), r.Right-px(2), r.Bottom-px(3))
	case menuIconCollapse, menuIconExpand:
		flip := int32(1)
		if it.icon == menuIconExpand {
			flip = -1
		}
		cx := (r.Left + r.Right) / 2
		aaPolyline(dc, []wapi.POINT{{X: cx + flip*px(2), Y: r.Top + px(2)}, {X: cx - flip*px(3), Y: r.Top + px(7)}, {X: cx + flip*px(2), Y: r.Bottom - px(2)}}, color, 1.2, false)
	default:
		return
	}
}
func pxOf(d *nativeWindow) int32 { return d.px(2) }

// clearMenuHover 清除主菜单的悬停/焦点高亮；WM_MOUSELEAVE 与移出菜单时复用。
func (d *nativeWindow) clearMenuHover() {
	m := &d.explorerMenu
	if m.hover == -1 && m.focus == -1 {
		return
	}
	m.hover, m.focus = -1, -1
	d.menuPopupInvalidate()
}

func (d *nativeWindow) clearSubmenuHover() {
	m := &d.explorerMenu
	if m.subHover == -1 && m.subFocus == -1 {
		return
	}
	m.subHover, m.subFocus = -1, -1
	if m.subHwnd != 0 {
		invalidatePopup(m.subHwnd, nil)
	}
}

// explorerMenuMouseMove 更新悬停项。
func (d *nativeWindow) explorerMenuMouseMove(x, y int32) bool {
	m := &d.explorerMenu
	if !m.open {
		return false
	}
	if !inside(m.rect, x, y) {
		d.clearMenuHover()
		return true
	}
	hover := -1
	for i, r := range m.itemRects {
		if r == (wapi.RECT{}) {
			continue
		}
		if inside(r, x, y) && !m.items[i].disabled {
			hover = i
			break
		}
	}
	changed := hover != m.hover
	if changed {
		m.hover = hover
		m.focus = -1
		d.menuPopupInvalidate()
	}
	if m.subTimer != nil {
		m.subTimer.Stop()
		m.subTimer = nil
	}
	if hover >= 0 && len(m.items[hover].children) > 0 {
		if m.subParent != hover {
			parent := hover
			m.subTimer = time.AfterFunc(150*time.Millisecond, func() {
				d.postToUI(func() {
					if d.explorerMenu.open && (d.explorerMenu.hover == parent || d.explorerMenu.focus == parent) {
						d.openExplorerSubmenu(parent)
					}
				})
			})
		}
	} else if hover >= 0 {
		d.closeExplorerSubmenu()
	}
	return true
}

// explorerMenuClick 处理菜单内点击；返回是否已消费。
func (d *nativeWindow) explorerMenuClick(x, y int32) bool {
	m := &d.explorerMenu
	if !m.open {
		return false
	}
	if !inside(m.rect, x, y) {
		d.explorerMenuClose()
		return true
	}
	for i, r := range m.itemRects {
		if r == (wapi.RECT{}) || !inside(r, x, y) {
			continue
		}
		// 分区标题/分隔线不可点击；即使因滚动/坐标漂移命中了空矩形，
		// 也绝不能落到相邻项的 action 上（这是「点依赖关系却触发收藏」的根因）。
		if i >= len(m.items) || m.items[i].section || m.items[i].sep {
			return true
		}
		if m.items[i].disabled {
			return true
		}
		if len(m.items[i].children) > 0 {
			d.openExplorerSubmenu(i)
			return true
		}
		// 用命中项自身的稳定 kind 路由，不依赖易错位的数组下标。
		d.explorerMenuChooseKind(m.items[i].kind)
		return true
	}
	return true
}

// explorerMenuKey 处理键盘；返回是否消费。
func (d *nativeWindow) explorerMenuKey(wParam uintptr) bool {
	m := &d.explorerMenu
	if !m.open {
		return false
	}
	if m.subHwnd != 0 {
		switch wParam {
		case vkEscape, vkLeft:
			d.closeExplorerSubmenu()
			return true
		case vkUp, vkDown:
			step := 1
			if wParam == vkUp {
				step = -1
			}
			for i := 0; i < len(m.subItems); i++ {
				m.subFocus = (m.subFocus + step + len(m.subItems)) % len(m.subItems)
				if !m.subItems[m.subFocus].sep && !m.subItems[m.subFocus].disabled {
					break
				}
			}
			m.subHover = m.subFocus
			d.explorerSubRevealFocus()
			invalidatePopup(m.subHwnd, nil)
			return true
		case vkReturn:
			d.explorerSubChoose(m.subFocus)
			return true
		}
	}
	switch wParam {
	case vkEscape:
		if d.explorerMenu.subHwnd != 0 {
			d.closeExplorerSubmenu()
			break
		}
		d.explorerMenuClose()
	case vkRight:
		if m.hover >= 0 {
			d.openExplorerSubmenu(m.hover)
			m.subFocus = 0
			m.subHover = 0
			if m.subHwnd != 0 {
				invalidatePopup(m.subHwnd, nil)
			}
		}
	case vkLeft:
		d.closeExplorerSubmenu()
	case vkReturn:
		if m.focus >= 0 && m.focus < len(m.items) && !m.items[m.focus].disabled {
			d.explorerMenuDispatch(m.focus)
		} else if m.hover >= 0 && m.hover < len(m.items) {
			d.explorerMenuDispatch(m.hover)
		}
	case vkUp, vkDown:
		step := 1
		if wParam == vkUp {
			step = -1
		}
		for i := 0; i < len(m.items); i++ {
			m.focus = (m.focus + step + len(m.items)) % len(m.items)
			if !m.items[m.focus].sep && !m.items[m.focus].section && !m.items[m.focus].disabled {
				break
			}
		}
		if m.focus >= 0 && !m.items[m.focus].sep {
			m.hover = m.focus
		}
		d.explorerMenuRevealFocus()
		d.menuPopupInvalidate()
	}
	return true
}

// explorerMenuChooseKind 按稳定的 action kind 路由菜单动作（强类型 ID 语义）。
// 相比按下标路由，它是"点位 → 动作"的单一真源：即使菜单项顺序调整或
// 分区/分隔线导致索引漂移，也不会把「查看依赖关系」错派给「收藏对象」。
// 关键：动作一律异步派发——先完整销毁菜单窗口并还原主窗前台，再在下一拍
// 执行动作（打开模态窗），避免在菜单 WM_LBUTTONUP 栈内嵌套建窗导致焦点链错乱、
// 主窗沉底。
func (d *nativeWindow) explorerMenuChooseKind(kind string) {
	m := &d.explorerMenu
	if kind == "" {
		return
	}
	for i := range m.items {
		if m.items[i].kind == kind && !m.items[i].section && !m.items[i].sep {
			d.explorerMenuDispatch(i)
			return
		}
	}
}

// explorerMenuDispatch 关闭菜单后把该项动作投递到主窗消息队列（下一拍执行）。
func (d *nativeWindow) explorerMenuDispatch(index int) {
	m := &d.explorerMenu
	if index < 0 || index >= len(m.items) {
		return
	}
	it := m.items[index]
	if it.sep || it.section || it.disabled {
		return
	}
	if len(it.children) > 0 {
		// 子菜单父项只展开，不派发动作。
		d.openExplorerSubmenu(index)
		return
	}
	pa := pendingMenuAction{
		item: it, nodeID: m.nodeID, assetID: m.assetID,
		session: m.session, sessionRef: m.sessionRef,
		resultBound: m.resultBound, result: m.result, resultTab: m.resultTab,
	}
	if m.onChoose != nil {
		pa.onChoose = m.onChoose
	}
	// 先彻底关闭菜单（销毁菜单/子菜单窗口并把前台交还主窗），再异步执行动作。
	d.explorerMenuClose()
	d.postToUI(func() { d.runPendingMenuAction(pa) })
}

// pendingMenuAction 是"菜单已关闭、动作待执行"的快照。
type pendingMenuAction struct {
	item        explorerMenuEntry
	nodeID      string
	assetID     string
	session     int
	sessionRef  *session
	resultBound bool
	result      *resultSnapshot
	resultTab   int
	onChoose    func(kind string)
}

// runPendingMenuAction 在菜单窗口销毁后的下一拍执行菜单动作。
func (d *nativeWindow) runPendingMenuAction(pa pendingMenuAction) {
	if d == nil || d.closed {
		return
	}
	if pa.onChoose != nil {
		pa.onChoose(pa.item.kind)
		return
	}
	// 用单元素临时菜单复用既有 switch 执行器，避免复制动作逻辑。
	d.explorerMenu = explorerMenuState{
		open: false, items: []explorerMenuEntry{pa.item},
		nodeID: pa.nodeID, assetID: pa.assetID, session: pa.session, sessionRef: pa.sessionRef,
		resultBound: pa.resultBound, result: pa.result, resultTab: pa.resultTab,
		subParent: -1, hover: -1, focus: -1,
	}
	d.explorerMenuChoose(0)
	d.explorerMenu = explorerMenuState{subParent: -1, hover: -1, focus: -1}
}

// explorerMenuChoose 执行菜单项。
// beginObjectFilter 把对象树切回对象页，展开目标库/架构并给搜索框写入范围前缀。
func (d *nativeWindow) beginObjectFilter(s *session, n *explorerNode) {
	if s == nil || n == nil {
		return
	}
	s.explorer.tab = v4TabObjects
	for cur := n; cur != nil; cur = s.explorer.nodes[cur.parent] {
		cur.open = true
	}
	if !n.loaded {
		d.loadExplorer(s, n, 0, "")
	}
	d.selectExplorerNode(s, n)
	prefix := strings.TrimSpace(n.entry.Database)
	if n.entry.Schema != "" {
		prefix = strings.TrimSpace(n.entry.Schema)
	}
	if prefix == "" {
		prefix = strings.TrimSpace(n.entry.Name)
	}
	if prefix != "" {
		prefix += ":"
	}
	d.app.sidebarFilter = prefix
	d.focusAfterPaint = act("explorer-search", "", s.id)
	d.invalidate()
}

func effectiveSidebarFilter(filter string) string {
	f := strings.TrimSpace(filter)
	if i := strings.LastIndex(f, ":"); i >= 0 {
		return strings.TrimSpace(f[i+1:])
	}
	return f
}

func (d *nativeWindow) explorerMenuChoose(index int) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("explorer menu action panic: %v\n%s", r, debug.Stack())
			d.explorerMenuClose()
			d.setToast("操作失败，请重试")
		}
	}()
	m := d.explorerMenu
	if index < 0 || index >= len(m.items) {
		return
	}
	it := m.items[index]
	if m.onChoose != nil {
		callback := m.onChoose
		d.explorerMenuClose()
		callback(it.kind)
		return
	}
	s := d.app.currentSession()
	if s == nil || s.id != m.session {
		// 0 标签空态/菜单打开后切标签：仍以菜单打开时的对象树会话为准。
		s = m.sessionRef
	}
	var n *explorerNode
	if s != nil {
		n = s.explorer.nodes[m.nodeID]
	}
	if it.kind == "refresh-all" && s != nil {
		d.explorerMenuClose()
		d.refreshExplorerTree(s)
		return
	}
	if it.kind == "collapse-all" && s != nil {
		d.explorerMenuClose()
		for _, node := range s.explorer.nodes {
			node.open = false
		}
		d.invalidate()
		return
	}
	if it.kind == "new-connection" {
		d.explorerMenuClose()
		d.showConnDialog(newConnDialog())
		return
	}
	if it.kind == "disconnect" {
		d.explorerMenuClose()
		if s != nil {
			d.clearExplorerSearch(s)
			root := explorerRootID(m.assetID)
			if node := s.explorer.nodes[root]; node != nil {
				node.loaded, node.open, node.load = false, false, ""
				node.children = nil
			}
			if s.explorer.status != nil {
				delete(s.explorer.status, m.assetID)
			}
			// 精确联动：只有断开的是当前标签的执行连接时才刷新状态点。
			d.refreshConnectionStatusFor(m.assetID)
			d.setToast("已断开连接")
			d.invalidate()
		}
		return
	}
	if it.kind == "delete-connection" {
		d.explorerMenuClose()
		d.beginDeleteConnection(m.assetID)
		return
	}
	if s == nil || n == nil {
		d.explorerMenuClose()
		return
	}
	var asset *asset
	if m.assetID != "" {
		asset = d.app.assetFor(m.assetID)
	}
	d.explorerMenuClose()
	switch it.kind {
	case "clone-table":
		d.promptCloneTable(s, n)
		return
	case "rename-table":
		d.promptRenameTable(s, n)
		return
	case "truncate-table":
		d.promptTruncateTable(s, n)
		return
	case "drop-table", "drop-view", "drop-procedure", "drop-function", "drop-trigger":
		d.promptDropObject(s, n, it.kind)
		return
	case "create-database":
		d.promptCreateDatabase(s, n)
		return
	case "create-table":
		d.promptCreateTable(s, n)
		return
	case "create-view":
		d.createObjectTemplate(s, n, "view")
		return
	case "create-procedure":
		d.createObjectTemplate(s, n, "procedure")
		return
	case "create-function":
		d.createObjectTemplate(s, n, "function")
		return
	case "run-sql-file":
		d.openSqlFile(n)
		return
	case "dependencies":
		d.fetchDependencies(n)
		return
	case "server-status", "process-list", "tablespace":
		title := it.label
		switch it.kind {
		case "server-status":
			title = "监控: 服务器状态 - " + n.label
		case "process-list":
			title = "监控: 活跃会话与锁 - " + n.label
		case "tablespace":
			title = "统计: 表空间排行 - " + n.entry.Database
		}
		d.runCatalogSQL(n, it.kind, title)
		return
	case "global-search":
		d.openGlobalSearch(n)
		return
	case "export-schema", "export-schema-bulk":
		d.exportSchemaDDL(n)
		return
	case "data-dictionary":
		d.exportDictionaryCatalog(n)
		return
	case "export-csv", "export-xlsx", "export-insert":
		if explorerIsRelation(n) {
			switch it.kind {
			case "export-csv":
				d.openExportDialog(n, "csv")
			case "export-xlsx":
				d.openExportDialog(n, "xlsx")
			case "export-insert":
				d.openExportDialog(n, "insert")
			}
			return
		}
		switch it.kind {
		case "export-csv":
			d.exportCSV()
		case "export-xlsx":
			d.exportResultXLSX()
		case "export-insert":
			d.exportResultInsert()
		}
		return
	case "import-data", "import-table":
		d.importData(n)
		return
	case "filter-category":
		d.promptCategoryFilter(s, n, "筛选本分类")
		return
	case "find-view-category":
		d.promptCategoryFilter(s, n, "查找视图")
		return
	case "clear-category-filter":
		d.changeCategoryGroup(s, n, "", n.request.Descending)
		return
	case "expand-category":
		if !n.open {
			d.toggleExplorerNode(s, n)
		}
		return
	case "new-query-category":
		d.newCategoryQuery(s, n)
		return
	case "create-view-category":
		d.promptCategoryDraft(s, n, browse.ExplorerView)
		return
	case "create-function-category":
		d.promptCategoryDraft(s, n, browse.ExplorerFunction)
		return
	case "create-procedure-category":
		d.promptCategoryDraft(s, n, browse.ExplorerProcedure)
		return
	case "create-trigger-category":
		d.promptCategoryDraft(s, n, browse.ExplorerTrigger)
		return
	case "create-sequence-category":
		d.promptCategoryDraft(s, n, browse.ExplorerSequence)
		return
	case "create-synonym-category":
		d.promptCategoryDraft(s, n, browse.ExplorerSynonym)
		return
	case "export-category-definitions":
		d.exportCategoryDefinitions(n)
		return
	case "sort-name", "sort-name-desc":
		if explorerIsCategoryNode(n) {
			d.changeCategoryGroup(s, n, n.request.Search, it.kind == "sort-name-desc")
		} else {
			d.changeTableGroup(s, n, n.request.Search, it.kind == "sort-name-desc")
		}
		return
	case "filter-table-group":
		d.promptTableGroupFilter(s, n)
		return
	case "clear-table-filter":
		d.changeTableGroup(s, n, "", n.request.Descending)
		return
	case "open-database-node":
		if !n.open {
			d.toggleExplorerNode(s, n)
		}
		return
	case "default-database":
		d.setExplorerDefaultDatabase(n)
		return
	case "read-definition", "export-definition":
		d.loadExplorer(s, n, 0, it.kind)
		return
	case "refresh-object":
		d.refreshExplorerNode(s, n)
		return
	case "trigger-parent":
		d.locateTriggerParent(s, n)
		return
	case "proc-diagnostics", "proc-source", "proc-rename", "proc-clone", "proc-pin", "proc-open-source", "proc-open-ddl", "proc-open-exec", "proc-gen-call", "proc-gen-create", "proc-gen-drop":
		d.handleProcedureMenu(s, n, it.kind)
		return
	case "routine-history":
		d.showRoutineHistory(s, n)
		return
	case "foreign-keys":
		d.fetchForeignKeyRelations(s, n)
		return
	}
	if s == nil || n == nil || s.id != m.session {
		return
	}
	switch it.kind {
	case "new-query", "new-query-db", "new-query-schema":
		db := s.queryDatabase
		if it.kind == "new-query" {
			if record, ok := d.connections().Get(m.assetID); ok {
				db = record.Database
			}
		}
		if it.kind == "new-query-db" {
			db = n.entry.Name
		} else if it.kind == "new-query-schema" {
			db = n.entry.Database
		}
		d.newExplorerQuery(m.assetID, db, d.nextQueryTabTitle(), "")
	case "preview100":
		sql := explorerDialectSelect(asset, n, 100)
		d.newExplorerQuery(m.assetID, n.entry.Database, "预览 "+n.label, sql)
		d.runCurrent()
	case "filter-db":
		// 独立作用域模态弹窗：绝不修改对象浏览器顶部筛选框。
		d.openScopeFilter(s, n)
	case "database-detail":
		d.openExplorerNodeDetails(s, n)
	case "copy-column-qualified":
		parent := n.entry.Parent
		if parent == "" {
			if pn := s.explorer.nodes[n.parent]; pn != nil {
				parent = pn.entry.Name
			}
		}
		if parent != "" {
			d.copyText(parent + "." + n.entry.Name)
		} else {
			d.copyText(n.entry.Name)
		}
	case "count":
		dialect := sqlident.Normalize("")
		if asset != nil {
			dialect = sqlident.Normalize(asset.driver)
		}
		sql := sqlident.CountSQL(dialect, n.entry.Schema, n.entry.Name)
		d.newExplorerQuery(m.assetID, n.entry.Database, "统计 "+n.label, sql)
		d.runCurrent()
	case "gen-select":
		dialect := sqlident.Normalize("")
		if asset != nil {
			dialect = sqlident.Normalize(asset.driver)
		}
		sql := sqlident.SelectAllColumnsSQL(dialect, n.entry.Schema, n.entry.Name, d_columnNames(n))
		d.newExplorerQuery(m.assetID, n.entry.Database, "查询 "+n.label, sql)
	case "gen-insert":
		dialect := sqlident.Normalize("")
		if asset != nil {
			dialect = sqlident.Normalize(asset.driver)
		}
		d.newExplorerQuery(m.assetID, n.entry.Database, "插入 "+n.label,
			sqlident.InsertTemplateSQL(dialect, n.entry.Schema, n.entry.Name, d_columnNames(n)))
	case "gen-update":
		dialect := sqlident.Normalize("")
		if asset != nil {
			dialect = sqlident.Normalize(asset.driver)
		}
		d.newExplorerQuery(m.assetID, n.entry.Database, "更新 "+n.label,
			sqlident.UpdateTemplateSQL(dialect, n.entry.Schema, n.entry.Name, d_columnNames(n)))
	case "gen-delete":
		dialect := sqlident.Normalize("")
		if asset != nil {
			dialect = sqlident.Normalize(asset.driver)
		}
		d.newExplorerQuery(m.assetID, n.entry.Database, "删除 "+n.label,
			sqlident.DeleteTemplateSQL(dialect, n.entry.Schema, n.entry.Name))
	case "copy-columns":
		cols := d_columnNames(n)
		if len(cols) == 0 {
			d.setToast("暂无可复制的列")
			break
		}
		dialect := sqlident.Normalize("")
		if asset != nil {
			dialect = sqlident.Normalize(asset.driver)
		}
		d.copyText(sqlident.ColumnList(dialect, cols))
		d.setToast(fmt.Sprintf("已复制 %d 个列名", len(cols)))
	case "group-count":
		schema, table := "", ""
		if s != nil {
			if pn := s.explorer.nodes[n.parent]; pn != nil {
				schema, table = pn.entry.Schema, pn.entry.Name
			}
		}
		dialect := sqlident.Normalize("")
		if asset != nil {
			dialect = sqlident.Normalize(asset.driver)
		}
		sql := sqlident.GroupCountSQL(dialect, schema, table, n.entry.Name, 1000)
		d.newExplorerQuery(m.assetID, n.entry.Database, "分组 "+n.label, sql)
		d.runCurrent()
	case "query-draft":
		d.newExplorerQuery(m.assetID, n.entry.Database, "查询 "+n.label, explorerDraftSelect(asset, n))
	case "view-ddl":
		if n.entry.Kind == browse.ExplorerProcedure {
			d.loadExplorer(s, n, 0, "read-definition")
		} else {
			d.explorerCommand(s, n, "source")
		}
	case "table-details":
		d.app.inspector = true
		d.explorerSelectedNode = tabContext{ConnID: n.asset, Database: n.entry.Database, Schema: n.entry.Schema}
		d.relayout()
		d.explorerCommand(s, n, "details")
	case "ddl", "column-detail":
		d.explorerCommand(s, n, "details")
	case "insert-name":
		d.insertIntoEditor(n.label)
	case "copy-name":
		nameLabel := "名称"
		switch n.entry.Kind {
		case browse.ExplorerDatabase:
			nameLabel = "库名"
		case browse.ExplorerSchema:
			nameLabel = "Schema 名"
		case browse.ExplorerTable:
			nameLabel = "表名"
		case browse.ExplorerView:
			nameLabel = "视图名"
		case browse.ExplorerColumn:
			nameLabel = "列名"
		case browse.ExplorerProcedure:
			nameLabel = "存储过程名"
		case browse.ExplorerFunction:
			nameLabel = "函数名"
		}
		name := n.label
		if n.entry.Kind == browse.ExplorerProcedure {
			name = n.entry.Name
		}
		d.copyWithToast(name, "已复制"+nameLabel+" "+name)
	case "copy-qualified":
		qualified := explorerDialectQualified(asset, n.entry)
		d.copyWithToast(qualified, "已复制限定名 "+qualified)
	case "copy-address":
		host := ""
		if asset != nil {
			host = asset.host
			if asset.port != "" {
				host += ":" + asset.port
			}
		}
		d.copyText(host)
	case "where-fragment":
		d.insertIntoEditor("WHERE " + explorerDialectQualified(asset, n.entry) + " = ")
	case "group-fragment":
		d.insertIntoEditor("GROUP BY " + explorerDialectQualified(asset, n.entry))
	case "call-template":
		if n.entry.Kind == browse.ExplorerProcedure {
			if dialect := d.nodeDialect(n); n.entry.OID == 0 || dialect == sqlident.MySQL || dialect == sqlident.Oracle {
				d.procedureCallSQL(n, false)
			} else {
				d.generateCallWithParams(n)
			}
		} else {
			d.generateCallWithParams(n)
		}
	case "proc-debug-node":
		// 锁定该过程所在 (Conn/Database/Schema)，打开可视化调试弹窗。
		d.procDebugOpenNode(s, n)
		return
	case "edit-data-node":
		d.openEditDataTab(n)
		return
	case "toggle-fav":
		d.v4ToggleFavorite(s, n.id)
	case "refresh", "refresh-parent":
		if it.kind == "refresh-parent" && n.parent != "" {
			if parent := s.explorer.nodes[n.parent]; parent != nil {
				d.loadExplorer(s, parent, 0, "")
				break
			}
		}
		d.loadExplorer(s, n, 0, "")
		if n.id == explorerRootID(n.asset) {
			d.loadExplorer(s, n, 0, "")
		}
	case "expand-all":
		d.explorerExpandAll(s, n, true)
	case "collapse-subtree":
		d.explorerMenuClose()
		d.collapseSubtree(s, n)
		return
	case "collapse-all":
		d.explorerExpandAll(s, n, false)
	case "test-connection":
		if root := s.explorer.nodes[explorerRootID(m.assetID)]; root != nil {
			d.loadExplorer(s, root, 0, "")
		}
	case "edit-connection":
		d.openConnEditor(asset)
	case "delete-connection":
		if asset != nil && confirmDanger(d.hwnd, "删除连接", "确定删除连接「"+asset.name+"」？该操作不可撤销。") {
			if d.live != nil && d.live.assets != nil {
				_ = d.live.assets.Delete(core.AssetID(m.assetID))
				d.live.evictConnectionPools(m.assetID)
				d.reloadLiveAssets()
				d.setToast("已删除连接 " + asset.name)
			}
		}
	case "disconnect":
		if n != nil {
			n.open = false
			if s.explorer.status != nil {
				delete(s.explorer.status, m.assetID)
			}
			d.refreshConnectionStatusFor(m.assetID)
			if d.live != nil {
				d.live.evictConnectionPools(m.assetID)
			}
			d.setToast("已断开对象浏览连接")
			d.invalidate()
		}
	case "export-structure":
		d.exportTableStructure(s, n)
	case "filter-branch":
		d.app.sidebarFilter = n.label
		s.explorer.tab = v4TabObjects
		d.explorerSearchChanged()
		d.setToast("已筛选：" + n.label)
	}
}

// explorerExpandAll 递归展开/折叠子树（受已加载节点限制）。
func (d *nativeWindow) explorerExpandAll(s *session, n *explorerNode, open bool) {
	walk := func(node *explorerNode) {}
	_ = walk
	var visit func(node *explorerNode)
	visit = func(node *explorerNode) {
		if node == nil {
			return
		}
		if node.request.Kind != "" || len(node.children) > 0 {
			if node.open != open {
				if open && !node.loaded && node.request.Kind != "" {
					d.loadExplorer(s, node, 0, "")
				} else {
					node.open = open
				}
			}
			for _, id := range node.children {
				visit(s.explorer.nodes[id])
			}
		}
	}
	visit(n)
	d.invalidate()
}

func (d *nativeWindow) insertIntoEditor(text string) {
	s := d.app.currentSession()
	if s == nil {
		return
	}
	pane, ok := d.panes[s.id]
	if !ok || pane == nil {
		d.setToast("请先打开查询标签")
		return
	}
	start, end := pane.Selection()
	pane.UndoGroup(func() { pane.ReplaceRange(start, end, text) })
	d.setToast("已插入到编辑器")
}

func (d *nativeWindow) copyText(text string) {
	if clipboardWriter(d.hwnd, text) {
		d.setToast("已复制：" + text)
	} else {
		d.setToast("无法写入剪贴板")
	}
}

func explorerDialectQualified(a *asset, e browse.ExplorerEntry) string {
	dialect := sqlident.Postgres
	if a != nil {
		dialect = sqlident.Normalize(a.driver)
	}
	schema := e.Schema
	if schema == "" && e.Database != "" && dialect == sqlident.MySQL {
		schema = e.Database
	}
	return sqlident.QuoteQualified(dialect, schema, e.Name)
}

func explorerDialectSelect(a *asset, n *explorerNode, limit int) string {
	dialect := sqlident.Postgres
	if a != nil {
		dialect = sqlident.Normalize(a.driver)
	}
	return sqlident.PreviewSQL(dialect, n.entry.Schema, n.entry.Name, limit)
}
func explorerDraftSelect(a *asset, n *explorerNode) string {
	cols := d_columnNames(n)
	if len(cols) == 0 {
		cols = []string{"*"}
	}
	return fmt.Sprintf("SELECT\n  %s\nFROM %s;\n", strings.Join(cols, ",\n  "), explorerDialectQualified(a, n.entry))
}

func d_columnNames(n *explorerNode) []string {
	var cols []string
	for _, id := range n.children {
		_ = id
	}
	return cols
}

func explorerCallTemplate(a *asset, n *explorerNode) string {
	q := explorerDialectQualified(a, n.entry)
	if n.entry.Kind == browse.ExplorerFunction {
		return "SELECT " + q + "();\n"
	}
	if a != nil && a.driver == string(core.DriverMSSQL) {
		return "EXEC " + q + ";\n"
	}
	if a != nil && a.driver == "oracle" {
		return "BEGIN " + q + "; END;\n"
	}
	return "CALL " + q + "();\n"
}

// v4IsFavorite 报告节点是否已收藏。
func (d *nativeWindow) v4IsFavorite(s *session, id string) bool {
	if s == nil || id == "" || s.explorer.fav == nil {
		return false
	}
	return s.explorer.fav[id]
}

// quoteIdent 通用双引号标识符（PG/MySQL/Oracle 兼容；MSSQL 走方括号分支）。
func quoteIdent(v string) string {
	return `"` + strings.ReplaceAll(v, `"`, `""`) + `"`
}

// collapseSubtree 仅折叠当前节点及其下级，绝不影响祖先/连接与健康状态。
func (d *nativeWindow) collapseSubtree(s *session, n *explorerNode) {
	if s == nil || n == nil {
		return
	}
	var walk func(id string)
	walk = func(id string) {
		node := s.explorer.nodes[id]
		if node == nil {
			return
		}
		if id != n.id {
			node.open = false
		}
		for _, child := range node.children {
			walk(child)
		}
	}
	n.open = false
	for _, child := range n.children {
		walk(child)
	}
	d.invalidate()
}

// copyWithToast 统一剪贴板写入与诚实反馈。
func (d *nativeWindow) copyWithToast(text, message string) {
	if text == "" {
		d.setToast("没有可复制的内容")
		return
	}
	if clipboardWriter(d.hwnd, text) {
		d.setToast(message)
		return
	}
	d.setToast("复制失败：剪贴板被占用")
}

// menuMaxRowWidth 返回单行菜单项允许的最大宽度（放宽到 scale(420)，
// 保证「导出架构的可见表结构 (.sql)…」这类长项完整显示；实际宽度仍按
// GdipMeasureString/DrawText 真实测量值决定，绝不写死截断）。
func menuMaxRowWidth(d *nativeWindow) int32 { return d.px(420) }
