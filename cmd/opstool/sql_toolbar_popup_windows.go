package main

// sql_toolbar_popup_windows.go · 工具栏「连接 / 数据库 / 超时」悬浮下拉弹窗。
//
// WS_POPUP 独立窗口 + 阴影，悬浮覆盖在 Scintilla 之上，不参与主界面布局；
// 左边缘与触发框严格对齐，按显示器工作区自动翻转。

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

type toolPopupItem struct {
	badge       string
	title       string
	sub         string
	tag         string
	value       string
	checked     bool
	disabled    bool
	separator   bool // 分组分隔线（不可点击、不参与键盘焦点）
	loadSchemas bool
	danger      bool // 危险操作：文字使用错误红色
}

// toolPopupRowHeight 返回菜单项行高：分隔线更矮，普通行使用共用菜单高度。
func toolPopupRowHeight(it toolPopupItem, px func(int32) int32) int32 {
	if it.separator {
		return px(9)
	}
	return px(MenuItemHeight)
}

func (d *nativeWindow) toolMenuSize(items []toolPopupItem, minWidth int32) (int32, int32) {
	return d.toolMenuSizeFor(d.toolPopup.kind, items, minWidth)
}

func (d *nativeWindow) toolMenuSizeFor(kind string, items []toolPopupItem, minWidth int32) (int32, int32) {
	dc, _, _ := procGetDC.Call(d.hwnd)
	defer procReleaseDC.Call(d.hwnd, dc)
	w, h := max(minWidth, d.px(230)), d.px(8)
	for _, it := range items {
		h += toolPopupRowHeight(it, d.px)
		if it.separator {
			continue
		}
		textX := d.px(10)
		if it.badge != "" {
			textX += d.px(BadgeSize) + d.px(8)
		} else if toolMenuIcon(kind, it) != menuIconNone {
			// 与 paintToolPopup 的图标位严格一致：左边距 + 图标宽 + 图标与标题间距。
			textX += d.px(IconGridSize) + d.px(8)
		}
		width := textX + textWidth(dc, d.painter.menu, it.title) + d.px(14)
		if it.sub != "" {
			width += d.px(16) + textWidth(dc, d.painter.status, it.sub)
		}
		if it.tag != "" {
			width += d.px(18) + textWidth(dc, d.painter.status, it.tag) + d.px(8)
		}
		w = max(w, min(d.px(420), width))
	}
	return w, h
}

type toolPopup struct {
	response  *apiResponse
	shadow    uintptr
	hwnd      uintptr
	open      bool
	kind      string
	items     []toolPopupItem
	hover     int
	focus     int
	rect      wapi.RECT
	firstRow  int
	tracking  bool
	itemRects []wapi.RECT
}

var (
	toolClassOnce sync.Once
	toolClassOK   bool
	toolClassName = "OpsToolToolPopupV6"
	toolOwners    sync.Map
	toolClip      = user32.NewProc("IntersectClipRect")
)

func ensureToolPopupClass(instance uintptr) bool {
	toolClassOnce.Do(func() {
		name, err := windows.UTF16PtrFromString(toolClassName)
		if err != nil {
			return
		}
		wc := wapi.WNDCLASSEX{
			CbSize:        uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})),
			Style:         0, // 不启用 CS_DROPSHADOW：去掉右侧/底部系统投影
			HbrBackground: 0, // 禁止系统背景刷在首帧预涂
			LpfnWndProc:   syscall.NewCallback(toolPopupProc),
			HInstance:     instance,
			LpszClassName: uintptr(unsafe.Pointer(name)),
		}
		if atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
			toolClassOK = true
		}
	})
	return toolClassOK
}

// toolPopupItems 构建指定类型的下拉项。
func (d *nativeWindow) toolPopupItems(kind string) []toolPopupItem {
	ctx := d.tabContextOf(d.app.currentSession())
	var items []toolPopupItem
	switch kind {
	case "ssh-more":
		if sess := d.app.ssh.activeSession(); sess != nil {
			shown := d.sshToolsShown
			for _, tool := range d.sshToolbarActions(sess) {
				if shown > 0 && tool.icon != nil {
					shown--
					continue
				}
				items = append(items, tool.toolPopupItem)
			}
		}
		return items
	case "sql-tools":
		return []toolPopupItem{
			{title: "执行过程", value: "proc-debug"},
			{title: "结构比对…", value: "schema-compare"},
			{title: "保存片段", value: "save-snippet"},
			{title: "快捷输入", value: "open-snippets-mgr"},
		}
	case "audit-period", "audit-duration", "audit-export":
		return d.auditOptions(kind)
	case "export-menu":
		n := 0
		if s := d.app.currentSession(); s != nil && s.result != nil {
			n = s.result.active().eivedRows
		}
		items = append(items,
			toolPopupItem{title: fmt.Sprintf("导出当前已展示行 (%d 行)", n), sub: "从内存网格直接导出", tag: "CSV", value: "rows"},
			toolPopupItem{title: "流式导出查询全部结果（突破截断上限）…", sub: "后台流式重查直写磁盘，恒定内存占用", value: "stream"},
		)
		return items
	case "api-body-type":
		cur := normalizeAPIBodyKind(d.app.api.bodyType)
		for _, k := range []apiBodyKind{apiBodyNone, apiBodyJSON, apiBodyXML, apiBodyRaw, apiBodyUrlencoded, apiBodyMultipart} {
			items = append(items, toolPopupItem{title: apiBodyKindLabel(k), value: string(k), checked: k == cur})
		}
		return items
	case "api-soap-template":
		return []toolPopupItem{
			{title: "SOAP 1.1 信封", sub: "text/xml · SOAP 1.1 命名空间", value: "1.1"},
			{title: "SOAP 1.2 信封", sub: "application/soap+xml · SOAP 1.2 命名空间", value: "1.2"},
		}
	case "ssh-sess-ctx":
		return d.sshSessionTabItems()
	case "ssh-broadcast-targets":
		return d.sshBroadcastTargetItems()
	case "api-report", "api-sql-window", "api-ssh-link":
		return d.apiDiagnosticItems(kind)
	case "api-cookies", "api-uploads":
		return d.apiSessionMenu(kind)
	case "api-curl-menu":
		a := &d.app.api
		return []toolPopupItem{
			{title: "批量报告 ›", value: "api-report", disabled: len(a.lastReport.rows) == 0, sub: "最近一次 · 明细与 CSV"},
			{title: "SQL 追踪 ›", value: "api-sql-window", disabled: a.response == nil || !a.response.window.valid(), sub: "按请求时间筛选"},
			{title: "SSH 终端 ›", value: "api-ssh-link", sub: "优先显示隧道和同名主机"},
			{separator: true},
			{title: "提取响应变量…", value: "extract", sub: firstNonEmptyString(a.flow.Extract, "JSON 路径或响应头")},
			{title: "关联 Bearer Token…", value: "token", sub: firstNonEmptyString(a.flow.Bearer, "使用上一步提取的变量")},
			{title: "Cookie 与会话 ›", value: "api-cookies", sub: "管理当前环境和站点的会话"},
			{separator: true},
			{title: "上传文件 ›", value: "api-uploads", sub: "multipart · 已选 " + itoa(len(a.fileDrafts[a.fileDraftKey()])) + " 个"},
			{title: "发送并下载…", value: "download", sub: "发送当前请求，保存完整响应"},
			{separator: true},
			{title: "导入集合…", value: "collection", sub: "Postman / OpenAPI · JSON"},
			{title: "复制 cURL", sub: "不含受保护头与凭据", value: "copy"},
			{title: "复制 Go (net/http)", sub: "标准库 · 可直接运行", value: "copy-go"},
			{title: "复制 Python (requests)", sub: "requests 片段 · 已脱敏", value: "copy-python"},
			{title: "复制 PowerShell", sub: "Invoke-RestMethod · WinPS 5.1+", value: "copy-powershell"},
			{title: "导入 cURL…", sub: "粘贴命令生成草稿，不自动发送", value: "import"},
		}
	case "api-resp-mode":
		a := &d.app.api
		return []toolPopupItem{{title: "原文", value: "api-resp-original", checked: a.respMode == ""}, {title: "格式化", value: "api-resp-format", checked: a.respMode == "格式化"}, {title: "压缩", value: "api-resp-minify", checked: a.respMode == "压缩"}, {title: "树形", value: "api-resp-tree", checked: a.respMode == "树形"}}
	case "api-resp-overflow":
		items = append(items, d.app.api.respHidden...)
		items = append(items, toolPopupItem{title: "查看响应文本…", value: "api-view-response", disabled: !canViewResponse(&d.app.api)})
		items = append(items, toolPopupItem{title: "发送并下载完整响应…", value: "api-download", disabled: d.app.api.pending})
		items = append(items, toolPopupItem{title: "正文对比", value: "api-resp-diff", disabled: !apiCanShowResponseDiff(&d.app.api), sub: "上一份与当前未截断文本响应"})
		return append(items, toolPopupItem{title: "清空响应", value: "api-response-clear", disabled: d.app.api.response == nil || d.app.api.pending})
	case "api-tabs-all":
		for i, tab := range d.app.api.openTabs {
			items = append(items, toolPopupItem{title: d.apiTabTitle(tab), value: itoa(i), checked: i == d.app.api.activeTabIndex})
		}
		return items
	case "api-method":
		for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"} {
			items = append(items, toolPopupItem{title: m, sub: "", value: m, checked: strings.EqualFold(d.app.api.method, m)})
		}
		return items
	case "api-env-menu":
		for i, env := range d.app.api.environments {
			items = append(items, toolPopupItem{title: env.name, sub: "API 环境", value: fmt.Sprintf("%d", i), checked: i == d.app.api.activeEnv})
		}
		return items
	case "api-timeout":
		// API 超时按请求保存（spec.timeoutSec），与 SQL 全局执行超时互不影响。
		cur := apiTimeoutSec(&d.app.api)
		for _, sec := range []int{10, 30, 60, 300} {
			items = append(items, toolPopupItem{title: fmt.Sprintf("%ds", sec), sub: "", value: fmt.Sprintf("%d", sec),
				checked: cur == sec})
		}
		items = append(items, toolPopupItem{title: timeoutUnlimitedLabel, sub: "不设请求截止时间", value: "-1",
			checked: cur < 0})
		return items
	case "conn":
		for _, a := range d.app.assets {
			if a.kind != moduleSQL {
				continue
			}
			sub := a.host
			if a.port != "" {
				sub += ":" + a.port
			}
			if a.db != "" {
				sub = driverLabel(a.driver) + " · " + a.db
			}
			tag := ""
			if a.readOnly {
				tag = "只读"
			}
			items = append(items, toolPopupItem{badge: driverBadgeText(a.driver), title: a.name, sub: sub, tag: tag, value: a.id,
				checked: ctx.ConnID == a.id})
		}
	case "db":
		if tab := d.activeSQLTab(); d.oracleTab(tab) {
			return d.oracleSchemaItems(tab)
		}
		conn := ctx.ConnID
		a := d.app.assetFor(conn)
		seen := map[string]bool{}
		current := ctx.Database
		if current == "" && a != nil {
			current = a.db
		}
		// 默认库置顶（作为回退项），其余库来自缓存，与对象树是否展开无关。
		if a != nil && a.db != "" {
			seen[a.db] = true
			items = append(items, toolPopupItem{title: a.db, sub: "默认数据库", value: a.db, checked: current == a.db})
		}
		for _, name := range d.dbCache[conn] {
			if seen[name] {
				continue
			}
			seen[name] = true
			items = append(items, toolPopupItem{title: name, sub: "数据库", value: name, checked: current == name})
		}
		if len(items) == 0 && a != nil && a.db != "" {
			items = append(items, toolPopupItem{title: a.db, sub: "默认数据库", value: a.db, checked: true})
		}
		if len(d.dbCache[conn]) == 0 {
			d.ensureDBList(conn)
			items = append(items, toolPopupItem{title: "正在加载数据库列表…", disabled: true})
		} else if tab := d.activeSQLTab(); tab != nil {
			if root := tab.explorer.nodes[explorerRootID(conn)]; root != nil && root.load == "" && !root.open {
				d.loadExplorer(tab, root, 0, "")
			}
		}

	case "tabs":
		for i, sess := range d.app.sessions {
			items = append(items, toolPopupItem{title: sess.name, sub: d.tabPopupSubLabel(sess), value: fmt.Sprintf("%d", i),
				checked: i == d.app.active})
		}

	case "copy":
		items = append(items,
			toolPopupItem{title: "复制单元格值", sub: "Ctrl+C", value: "cell"},
			toolPopupItem{title: "复制当前整行", sub: "TSV", value: "row"},
			toolPopupItem{title: "复制当前整行（含表头）", sub: "Ctrl+Shift+C", value: "row-header"},

			toolPopupItem{title: "复制选中列为 SQL IN (...)", sub: "去重", value: "sql-in"},
		)
	case "timeout":
		cur := d.appSettingsTimeoutSec()
		for _, sec := range []int{30, 60, 300} {
			items = append(items, toolPopupItem{title: fmt.Sprintf("%ds", sec), sub: "", value: fmt.Sprintf("%d", sec),
				checked: cur == sec})
		}
		// 「不限」：不设执行截止时间（仍可用「停止」手动取消）。
		items = append(items, toolPopupItem{title: timeoutUnlimitedLabel, sub: "不设执行截止时间", value: "-1",
			checked: cur < 0})
	case "theme":
		items = append(items,
			toolPopupItem{title: "浅色主题", sub: "Light", value: "light", checked: !d.app.theme.dark},
			toolPopupItem{title: "深色主题", sub: "Dark", value: "dark", checked: d.app.theme.dark},
		)
	}
	return items
}

// tabPopupSubLabel 给「全部标签」下拉项生成可辨识的副标题：
// 库名 · 首行 SQL 摘要；无 SQL 正文时退回连接名 / 库名，再退回「空白查询」。
func (d *nativeWindow) tabPopupSubLabel(sess *session) string {
	if sess == nil {
		return "空白查询"
	}
	text := ""
	if strings.TrimSpace(sess.text) != "" {
		text = sess.text
	} else {
		text = d.currentTabText(sess)
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	first := ""
	for _, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			first = summarizeSQL(line)
			break
		}
	}
	db := strings.TrimSpace(sess.queryDatabase)
	if db == "" {
		db = strings.TrimSpace(sess.executedDB)
	}
	if db == "" {
		db = strings.TrimSpace(d.tabContextOf(sess).Database)
	}
	if first != "" {
		if db != "" {
			return db + " · " + first
		}
		return first
	}
	conn := ""
	if a := d.app.assetFor(sess.assetID); a != nil {
		conn = strings.TrimSpace(a.name)
	}
	if conn == "" {
		conn = strings.TrimSpace(d.connectionLabel(sess))
		if conn == "选择连接" {
			conn = ""
		}
	}
	switch {
	case conn != "" && db != "":
		return conn + " / " + db
	case conn != "":
		return conn
	case db != "":
		return db
	default:
		return "空白查询"
	}
}

// openToolbarPopup 以工具栏触发框打开悬浮下拉。
func (d *nativeWindow) openToolbarPopup(kind string, trigger wapi.RECT) {
	d.openToolPopup(kind, trigger)
}

// openToolPopup 打开悬浮下拉（使用触发框的客户区矩形）。
func (d *nativeWindow) openToolPopup(kind string, trigger wapi.RECT) {
	if trigger.Right <= trigger.Left {
		return
	}
	if d == nil {
		return
	}
	items := d.toolPopupItems(kind)
	if len(items) == 0 {
		d.setToast("暂无可选项")
		return
	}
	d.closeToolPopup()
	d.toolPopup = toolPopup{open: true, kind: kind, items: items, hover: -1, focus: -1}
	if kind == "api-resp-overflow" {
		d.toolPopup.response = d.app.api.response
	}
	width, height := d.toolMenuSizeFor(kind, items, trigger.Right-trigger.Left)
	if kind == "db" {
		height = d.databaseMenuHeight(height)
		for i, it := range items {
			if it.checked {
				d.toolPopup.scrollDB(i - databaseMenuRows/2)
				break
			}
		}
	}
	pt := wapi.POINT{X: trigger.Left, Y: trigger.Bottom}
	wapi.ClientToScreen(d.hwnd, &pt)
	x, y := pt.X, pt.Y+d.px(4)
	work := d.workAreaAtPoint(x, y)
	if x+width > work.Right-d.px(4) {
		x = work.Right - d.px(4) - width
	}
	if y+height > work.Bottom-d.px(4) {
		y = pt.Y - d.px(4) - height
	}
	if y < work.Top+d.px(4) {
		y = work.Top + d.px(4)
	}
	if d.hwnd == 0 || !ensureToolPopupClass(d.instance) {
		return // 无窗口（离屏/测试）时仅保留状态，供逻辑与绘制测试使用
	}
	hwnd := wapi.CreateWindowEx(0x00000080, toolClassName, "",
		0x80000000|0x04000000, x, y, width, height, d.hwnd, 0, d.instance, 0)
	if hwnd == 0 {
		return
	}
	d.toolPopup.hwnd = hwnd
	d.toolPopup.rect = box(0, 0, width, height)
	toolOwners.Store(hwnd, d)
	disableWindowTransitions(hwnd)
	applyPopupRegion(hwnd, width, height, d.px(8))
	preRendered := popupRenderOffscreen(hwnd, width, height, func(mem uintptr) { d.paintToolPopup(mem) })
	popupShowFirstFrame(hwnd, x, y, width, height, preRendered, true)
	d.toolPopup.shadow = d.showMenuShadow(hwnd)
	wapi.SetFocus(hwnd)
}

func (d *nativeWindow) closeToolPopup() {
	if d.toolPopup.hwnd == 0 {
		d.toolPopup = toolPopup{}
		return
	}
	hwnd := d.toolPopup.hwnd
	if sh := d.toolPopup.shadow; sh != 0 {
		procDestroyWindow.Call(sh)
	}
	d.toolPopup = toolPopup{}
	// 先隐藏，避免主题切换释放离屏缓冲后、WM_CLOSE 处理前闪出空帧。
	showWindowNative.Call(hwnd, 0) // SW_HIDE
	// 延后销毁，避免在自身 WndProc 内同步 DestroyWindow 造成重入崩溃。
	wapi.PostMessageW(hwnd, 0x0010, 0, 0) // WM_CLOSE
}

// paintToolPopup 绘制下拉内容（局部坐标）。
func (d *nativeWindow) paintToolPopup(dc uintptr) {
	tp := &d.toolPopup
	if !tp.open {
		return
	}
	p, pal, px := d.painter, d.ws(), d.px
	if tp.kind == "cell-view" {
		p.fillRect(dc, tp.rect, pal.Surface)
		aaFillRoundRect(dc, p, tp.rect, px(8), pal.Surface)
		aaStrokeRoundRect(dc, p, tp.rect, px(8), pal.Border, 1)
		y := px(8)
		for _, line := range d.cellViewLines {
			p.textLeft(dc, box(px(16), y, tp.rect.Right-px(32), px(18)), p.tableMono, pal.Text2, line)
			y += px(18)
		}
		tp.itemRects = append(tp.itemRects[:0], tp.rect)
		return
	}
	// 先铺满整块底色，避免 AA 边缘出现黑线；窗口区域已裁成圆角。
	p.fillRect(dc, tp.rect, pal.Surface)
	aaFillRoundRect(dc, p, tp.rect, px(8), pal.Surface)
	aaStrokeRoundRect(dc, p, tp.rect, px(8), pal.Border, 1)
	tp.itemRects = tp.itemRects[:0]
	y := px(4)
	for i, it := range tp.items {
		if tp.kind == "db" && (i < tp.firstRow || i >= tp.firstRow+databaseMenuRows) {
			tp.itemRects = append(tp.itemRects, wapi.RECT{})
			continue
		}
		rowH := toolPopupRowHeight(it, px)
		r := box(px(4), y, tp.rect.Right-px(8), rowH)
		if it.separator {
			// 分组分隔线：1px 中性细线，保留命中矩形以维持索引对齐（不可点击）。
			p.hLine(dc, r.Left+px(8), y+rowH/2, (r.Right-px(8))-(r.Left+px(8)), pal.Border)
			tp.itemRects = append(tp.itemRects, r)
			y += rowH
			continue
		}
		active := !it.disabled && (i == tp.hover || i == tp.focus)
		ink, iconInk := pal.Text, pal.Text2
		if tp.kind == "api-method" {
			ink = apiMethodMenuColor(pal, it.title)
		}
		if it.checked || active {
			bg := pal.AccentSoft
			if it.danger {
				bg = d.activeTheme().DangerBg
			}
			aaFillRoundRect(dc, p, r, px(RadiusControl), bg)
			iconInk = pal.Accent
		}
		if it.danger {
			ink, iconInk = pal.RedHard, pal.RedHard
		}
		if it.disabled {
			ink, iconInk = pal.Disabled, pal.Disabled
		}
		if it.checked {
			aaFillRoundRect(dc, p, box(r.Left, r.Top+px(6), px(2), rowH-px(12)), px(1), pal.Accent)
		}
		textX, right := r.Left+px(10), r.Right-px(10)
		if it.badge != "" {
			badge := box(textX, r.Top+(rowH-px(BadgeSize))/2, px(BadgeSize), px(BadgeSize))
			v4DriverBadge(d, dc, badge, it.badge)
			textX = badge.Right + px(8)
		} else if icon := toolMenuIcon(tp.kind, it); icon != menuIconNone {
			ir := box(textX, r.Top+(rowH-px(IconGridSize))/2, px(IconGridSize), px(IconGridSize))
			d.drawMenuIcon(dc, ir, explorerMenuEntry{icon: icon}, iconInk)
			textX = ir.Right + px(8)
		}
		if it.tag != "" {
			w := textWidth(dc, p.status, it.tag) + px(10)
			pill := box(right-w, r.Top+(rowH-px(18))/2, w, px(18))
			aaFillRoundRect(dc, p, pill, px(4), blendColor(pal.Surface, pal.Green, 0.12))
			p.textCenter(dc, pill, p.status, pal.Green, it.tag)
			right = pill.Left - px(8)
		}
		if it.sub != "" {
			w := min(textWidth(dc, p.status, it.sub), (right-textX)*2/5)
			if w > 0 {
				p.textRight(dc, box(right-w, r.Top, w, rowH), p.status, pal.Text2, it.sub)
				right -= w + px(12)
			}
		}
		d.v4TextLeft(dc, box(textX, r.Top, max(0, right-textX), rowH), p.menu, ink, it.title)
		tp.itemRects = append(tp.itemRects, r)
		y += rowH
	}
}

func toolMenuIcon(kind string, it toolPopupItem) int {
	if it.danger {
		return menuIconTrash
	}
	switch kind {
	case "timeout", "api-timeout":
		return menuIconClock
	case "export-menu":
		return menuIconExport
	case "gridmenu", "copy":
		if it.value == "view-cell" {
			return menuIconPreview
		}
		return menuIconCopy
	case "api-curl-menu":
		if it.value == "import" {
			return menuIconPaste
		}
		return menuIconCopy
	case "db", "api-env-menu":
		return menuIconFolder
	case "tabs", "api-tabs-all", "api-body-type", "api-soap-template":
		return menuIconCode
	case "sql-tools":
		switch it.value {
		case "proc-debug":
			return menuIconProcedure
		case "schema-compare":
			return menuIconCompare
		case "save-snippet":
			return menuIconStar
		case "open-snippets-mgr":
			return menuIconBolt
		}
	}
	return menuIconNone
}

// toolPopupChoose 应用选中项。
func (d *nativeWindow) toolPopupChoose(index int) {
	tp := d.toolPopup
	if index < 0 || index >= len(tp.items) {
		return
	}
	item := tp.items[index]
	if item.separator || item.disabled {
		return // 分隔线不可点击
	}
	kind := tp.kind
	if kind == "audit-period" || kind == "audit-duration" || kind == "audit-export" {
		d.closeToolPopup()
		d.auditChoose(kind, item.value)
		return
	}
	// 广播目标多选：逐项切换并保持浮层打开，便于连续勾选多个目标。
	if kind == "ssh-broadcast-targets" {
		if id, err := strconv.Atoi(item.value); err == nil {
			d.sshBroadcastToggleTarget(id)
		}
		d.toolPopup.items = d.toolPopupItems(kind)
		if d.toolPopup.hwnd != 0 {
			invalidatePopup(d.toolPopup.hwnd, nil)
		}
		d.invalidate()
		return
	}
	if kind == "db" && item.loadSchemas {
		if s := d.activeSQLTab(); d.oracleTab(s) {
			if root := s.explorer.nodes[explorerRootID(s.assetID)]; root != nil && root.load == "" {
				offset := 0
				if root.more {
					offset = root.nextOffset
				}
				d.loadExplorer(s, root, offset, "")
				d.refreshDatabasePopup()
			}
		}
		return
	}
	d.closeToolPopup()
	if kind == "sql-tools" || kind == "ssh-more" {
		d.dispatch(act(item.value, "", 0))
		return
	}
	if kind == "theme" {
		d.setNativeTheme(item.value == "dark")
		return
	}
	if kind == "api-body-type" {
		d.app.api.bodyType = apiBodyKind(item.value)
		d.setToast("请求体类型：" + apiBodyKindLabel(apiBodyKind(item.value)))
		d.invalidate()
		return
	}
	if kind == "api-soap-template" {
		d.app.api.bodyType = apiBodyXML
		a := &d.app.api
		a.replaceBody(0, len(a.body), apiSOAPTemplate(item.value))
		d.setToast("已插入 SOAP " + item.value + " 信封模板（XML）")
		d.invalidate()
		return
	}
	if kind == "api-tabs-all" {
		d.activateAPITab(atoiSafe(item.value))
		return
	}
	if kind == "api-report" || kind == "api-sql-window" || kind == "api-ssh-link" {
		d.apiDiagnosticAction(kind, item.value)
		return
	}
	if kind == "api-uploads" || kind == "api-cookies" {
		d.apiFlowAction(item.value)
		return
	}
	if kind == "api-curl-menu" {
		switch item.value {
		case "import":
			d.dispatch(act("api-curl-import", "", 0))
		case "copy":
			d.dispatch(act("api-curl-copy", "", 0))
		case "copy-go":
			d.copyAPICode("go")
		case "copy-python":
			d.copyAPICode("python")
		case "copy-powershell":
			d.copyAPICode("powershell")
		default:
			d.apiFlowAction(item.value)
		}
		return
	}
	if kind == "api-resp-overflow" && item.value == "api-view-response" && tp.response != d.app.api.response {
		return
	}
	if kind == "api-resp-overflow" && item.value == "api-download" {
		d.apiFlowAction("download")
		return
	}
	if kind == "api-resp-overflow" || kind == "api-resp-mode" {
		d.dispatch(act(item.value, "", 0))
		return
	}
	if kind == "api-method" {
		d.setAPIMethod(item.value)
		return
	}
	if kind == "api-env-menu" {
		if idx, err := strconv.Atoi(item.value); err == nil && idx >= 0 && idx < len(d.app.api.environments) {
			d.app.api.activeEnv = idx
			d.setToast("环境切换：" + d.app.api.environments[idx].name)
			d.invalidate()
		}
		return
	}
	if kind == "api-timeout" {
		sec := 30
		if v, err := strconv.Atoi(item.value); err == nil {
			sec = v
		}
		if sec < 0 {
			sec = -1 // 规范化为「不限」哨兵
		}
		d.setAPIRequestTimeout(sec)
		return
	}
	// 会话标签右键菜单：关闭当前/其他/全部，或复制会话。
	if kind == "ssh-sess-ctx" {
		switch item.value {
		case "duplicate":
			d.sshDuplicateSession(d.sshTabCtx)
		case "rename":
			d.sshPromptRenameTab(d.sshTabCtx)
		case "split-right":
			d.sshSplitFromSession(d.sshTabCtx, sshSplitRight)
		case "split-down":
			d.sshSplitFromSession(d.sshTabCtx, sshSplitDown)
		case "unsplit":
			d.sshUnsplit()
		case "close":
			d.closeSSHSession(d.sshTabCtx)
		case "close-others":
			d.closeSSHOtherSessions(d.sshTabCtx)
		case "close-right":
			d.closeSSHSessionsAfter(d.sshTabCtx)
		case "close-all":
			d.closeSSHAllSessions()
		}
		return
	}
	s := d.app.currentSession()
	if s == nil {
		return
	}
	switch kind {
	case "conn":
		if a := d.app.assetFor(item.value); a != nil {
			d.applyToolbarConnection(s, a.id, a.db)
		}
	case "db":
		if d.oracleTab(s) {
			d.dismissSQLCompletion()
			s.ctxSchema = item.value
			d.syncEditorHeaderFromTab(s)
			return
		}
		d.selectQueryDatabase(s, item.value)
	case "export-menu":
		switch item.value {
		case "rows":
			d.exportCSV()
		case "stream":
			d.streamExportStart(s)
		}

	case "cell-view":
		d.copyClipboardNotice(d.cellViewText, "已复制完整内容")
	case "gridmenu":
		if sess := d.app.currentSession(); sess != nil {
			switch item.value {
			case "cell":
				sess.view.selMode = selCell
				d.copySelection(sess)
			case "row":
				sess.view.selMode = selRow
				d.copySelection(sess)
			case "row-header":
				d.copyRowWithHeader(sess)
			case "sql-in":
				d.copyAsSQLIn(sess)
			case "view-cell":
				d.openCellValue(d.selectedCellText())
			}
			d.invalidate()
		}
	case "copy":
		if sess := d.app.currentSession(); sess != nil {
			switch item.value {
			case "cell":
				sess.view.selMode = selCell
				d.copySelection(sess)
			case "row":
				sess.view.selMode = selRow
				d.copySelection(sess)
			case "row-header":
				d.copyRowWithHeader(sess)
			case "sql-in":
				d.copyAsSQLIn(sess)
			case "view-cell":
				d.openCellValue(d.selectedCellText())
			}
			d.invalidate()
		}
	case "tabs":
		if idx, err := strconv.Atoi(item.value); err == nil && idx >= 0 && idx < len(d.app.sessions) {
			d.activateSession(idx)
		}

	case "timeout":
		before := d.app.settings
		sec := 30
		if v, err := strconv.Atoi(item.value); err == nil {
			sec = v
		}
		if sec < 0 {
			sec = -1 // 规范化为「不限」哨兵
		}
		d.app.sqlTimeoutSec = sec
		d.app.settings.TimeoutSec = sec
		if err := saveSettingsChanges(before, d.app.settings); err != nil {
			d.app.settings.TimeoutSec = before.TimeoutSec
			d.app.sqlTimeoutSec = before.TimeoutSec
			d.setToast("无法保存执行超时设置")
			return
		}
		if sec < 0 {
			d.setToast("执行超时已设为不限（可随时点「停止」终止）")
		} else {
			d.setToast(fmt.Sprintf("执行超时已设为 %ds", sec))
		}
		d.invalidate()
	}
}

// toolPopupProc 下拉窗口过程。
func toolPopupProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var d *nativeWindow
	if v, ok := toolOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x000F:
		var ps struct {
			Hdc       uintptr
			Erase     int32
			RcPaint   wapi.RECT
			Restore   int32
			IncUpdate int32
			Reserved  [32]byte
		}
		dc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if dc != 0 && d != nil {
			w, h := int32(d.toolPopup.rect.Right), int32(d.toolPopup.rect.Bottom)
			popupPaintBuffered(hwnd, dc, w, h, func(mem uintptr) { d.paintToolPopup(mem) })
		}
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0200:
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			hover := -1
			for i, r := range d.toolPopup.itemRects {
				if inside(r, x, y) {
					if !d.toolPopup.items[i].separator && !d.toolPopup.items[i].disabled {
						hover = i
					}
					break
				}
			}
			if !d.toolPopup.tracking {
				d.toolPopup.tracking = true
				trackPopupLeave(hwnd)
			}
			if hover == d.toolPopup.hover {
				return 0 // 同一热区内移动：不触发任何重绘
			}
			d.toolPopup.hover = hover
			invalidatePopup(hwnd, nil)
		}
		return 0
	case 0x02A3: // WM_MOUSELEAVE
		if d != nil {
			d.toolPopup.tracking = false
			if d.toolPopup.hover != -1 {
				d.toolPopup.hover = -1
				invalidatePopup(hwnd, nil)
			}
		}
		return 0
	case 0x0010: // WM_CLOSE（延后销毁）
		procDestroyWindow.Call(hwnd)
		return 0
	case 0x0002: // WM_DESTROY
		releasePopupBuffer(hwnd)
		if d != nil && d.toolPopup.hwnd == hwnd {
			d.toolPopup = toolPopup{}
		}
		if v, ok := toolOwners.Load(hwnd); ok {
			if owner, _ := v.(*nativeWindow); owner != nil && owner.toolPopup.hwnd == 0 {
				toolOwners.Delete(hwnd)
			}
		}
		return 0
	case 0x0202: // WM_LBUTTONUP
		if d != nil {
			y := int32(int16((lParam >> 16) & 0xFFFF))
			idx := int32(-1)
			for i, r := range d.toolPopup.itemRects {
				if y >= r.Top && y < r.Bottom {
					if !d.toolPopup.items[i].separator && !d.toolPopup.items[i].disabled {
						idx = int32(i)
					}
					break
				}
			}
			d.toolPopupChoose(int(idx))
		}
		return 0
	case 0x0100: // WM_KEYDOWN
		if d != nil {
			tp := &d.toolPopup
			switch wParam {
			case vkEscape:
				d.closeToolPopup()
			case vkReturn:
				if tp.focus >= 0 {
					d.toolPopupChoose(tp.focus)
				}
			case vkUp, vkDown:
				step := 1
				if wParam == vkUp {
					step = -1
				}
				if len(tp.items) > 0 {
					// 跳过分隔线：最多绕行一圈寻找可选项。
					idx := tp.focus
					if idx < 0 && step < 0 {
						idx = 0
					}
					for k := 0; k < len(tp.items); k++ {
						idx = (idx + step + len(tp.items)) % len(tp.items)
						if !tp.items[idx].separator && !tp.items[idx].disabled {
							break
						}
					}
					if !tp.items[idx].separator && !tp.items[idx].disabled {
						if tp.kind == "db" {
							if idx < tp.firstRow {
								tp.scrollDB(idx)
							} else if idx >= tp.firstRow+databaseMenuRows {
								tp.scrollDB(idx - databaseMenuRows + 1)
							}
						}
						tp.focus = idx
						tp.hover = idx
						invalidate(hwnd)
					}
				}
			}
		}
		return 0
	case 0x0008: // WM_KILLFOCUS
		if d != nil {
			d.closeToolPopup()
		}
		return 0
	case 0x020A:
		if d != nil && d.toolPopup.kind == "db" && len(d.toolPopup.items) > databaseMenuRows {
			tp := &d.toolPopup
			step := 3
			if int16(wParam>>16) > 0 {
				step = -step
			}
			tp.scrollDB(tp.firstRow + step)
			tp.focus = -1
			invalidate(hwnd)
			return 0
		}
		if d != nil {
			d.closeToolPopup()
		}
		return 0
	case 0x0014:
		return 1
	}
	ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

// driverBadgeText 驱动缩写。
func driverBadgeText(driver string) string {
	lower := strings.ToLower(strings.TrimSpace(driver))
	switch {
	case strings.Contains(lower, "mysql"), strings.Contains(lower, "mariadb"):
		return "MY"
	case strings.Contains(lower, "oracle"):
		return "OR"
	case strings.Contains(lower, "sql server"), strings.Contains(lower, "mssql"):
		return "MS"
	case strings.Contains(lower, "postgres"):
		return "PG"
	case strings.Contains(lower, "redis"):
		return "RD"
	}
	return "DB"
}

func driverLabel(driver string) string {
	lower := strings.ToLower(strings.TrimSpace(driver))
	switch {
	case strings.Contains(lower, "mysql"), strings.Contains(lower, "mariadb"):
		return "MySQL"
	case strings.Contains(lower, "oracle"):
		return "Oracle"
	case strings.Contains(lower, "sql server"), strings.Contains(lower, "mssql"):
		return "SQL Server"
	case strings.Contains(lower, "postgres"):
		return "PostgreSQL"
	}
	return driver
}

// selectQueryDatabase 切换当前查询库上下文（不发送 USE；PG 等按库建连由查询目标携带）。
func (d *nativeWindow) selectQueryDatabase(s *session, db string) {
	if s == nil || db == "" {
		return
	}
	s.queryDatabase = db
	d.syncEditorHeaderFromTab(s)
	if root := s.explorer.nodes[explorerRootID(s.assetID)]; root != nil && root.open && d.hasSQLExplorer() {
		d.loadExplorer(s, root, 0, "")
	}
	d.setToast("已切换到数据库 " + db)
	d.invalidate()
}

// openToolPopupAt 以屏幕坐标打开下拉/气泡（cell-view 使用自定义尺寸）。
func (d *nativeWindow) openToolPopupAt(kind string, screenTrigger wapi.RECT) {
	if d == nil || d.hwnd == 0 || !ensureToolPopupClass(d.instance) {
		return
	}
	d.closeToolPopup()
	var items []toolPopupItem
	width := max(d.px(230), min(d.px(320), screenTrigger.Right-screenTrigger.Left))
	height := int32(0)
	switch kind {
	case "cell-view":
		items = []toolPopupItem{{title: d.cellViewText}}
		width = d.px(420)
		height = d.px(8) + int32(len(d.cellViewLines))*d.px(18) + d.px(8)
	case "gridmenu":
		items = []toolPopupItem{
			{title: "复制单元格值", sub: "Ctrl+C", value: "cell"},
			{title: "复制当前整行", sub: "TSV", value: "row"},
			{title: "复制当前整行（含表头）", sub: "", value: "row-header"},
			{title: "复制选中列为 SQL IN (...)", sub: "", value: "sql-in"},
			{title: "查看单元格完整内容", sub: "", value: "view-cell"},
		}
	default:
		items = d.toolPopupItems(kind)
	}
	if height == 0 {
		width, height = d.toolMenuSizeFor(kind, items, width)
	}
	x, y := screenTrigger.Left, screenTrigger.Top
	work := d.workAreaAtPoint(x, y)
	if x+width > work.Right-d.px(4) {
		x = work.Right - d.px(4) - width
	}
	if y+height > work.Bottom-d.px(4) {
		y = screenTrigger.Top - height
	}
	if y < work.Top+d.px(4) {
		y = work.Top + d.px(4)
	}
	hwnd := wapi.CreateWindowEx(0x00000080, toolClassName, "",
		0x80000000|0x04000000, x, y, width, height, d.hwnd, 0, d.instance, 0)
	if hwnd == 0 {
		return
	}
	d.toolPopup = toolPopup{hwnd: hwnd, open: true, kind: kind, items: items, hover: -1, focus: -1,
		rect: box(0, 0, width, height)}
	toolOwners.Store(hwnd, d)
	disableWindowTransitions(hwnd)
	applyPopupRegion(hwnd, width, height, d.px(8))
	preRendered := popupRenderOffscreen(hwnd, width, height, func(mem uintptr) { d.paintToolPopup(mem) })
	popupShowFirstFrame(hwnd, x, y, width, height, preRendered, true)
	d.toolPopup.shadow = d.showMenuShadow(hwnd)
	wapi.SetFocus(hwnd)
}

// applyToolbarConnection 工具栏切换连接：仅更新当前标签上下文，不重载/折叠左侧对象树。
func (d *nativeWindow) applyToolbarConnection(s *session, assetID, defaultDB string) {
	if s == nil || assetID == "" {
		return
	}
	sameConn := s.assetID == assetID
	if !sameConn {
		s.ctxSchema = ""
	}
	s.assetID = assetID
	s.browse = assetID
	if !sameConn || s.queryDatabase == "" {
		s.queryDatabase = defaultDB
	}
	d.ensureDBList(assetID)
	d.syncEditorHeaderFromTab(s)
}

// timeoutUnlimitedLabel 是「执行超时：不限」在 UI 上的统一文案。
const timeoutUnlimitedLabel = "不限"

// appSettingsTimeoutSec 返回当前生效的超时秒数：「不限」为负值。
// sqlTimeoutSec 是运行时投影，可能尚未同步；以设置为准、两者取其一。
func (d *nativeWindow) appSettingsTimeoutSec() int {
	if d == nil || d.app == nil {
		return 30
	}
	if d.app.settings.TimeoutSec != 0 {
		return d.app.settings.TimeoutSec
	}
	return d.app.sqlTimeoutSec
}

// timeoutLabelForSec 把超时秒数格式化为工具栏/提示文案。
func timeoutLabelForSec(sec int) string {
	if sec < 0 {
		return timeoutUnlimitedLabel
	}
	if sec <= 0 {
		sec = 30
	}
	return fmt.Sprintf("%ds", sec)
}
