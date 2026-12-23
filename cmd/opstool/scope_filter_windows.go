package main

// scope_filter_windows.go · 「在此库 / 此架构筛选对象」独立作用域模态弹窗。
//
// 与旧行为的关键差异：不再定位或修改对象浏览器顶部筛选框（sidebarFilter），
// 而是打开独立的 ModalDialogFrame（600×460），作用域锁定在触发的库/Schema。

import (
	"context"
	"fmt"
	"strings"
	"syscall"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

// scopeFilterItem 是筛选列表中的一条对象。
type scopeFilterItem struct {
	nodeID   string
	name     string
	schema   string
	database string
	kind     browse.ExplorerKind
	detail   string
}

// 类型胶囊索引。
const (
	scopeKindAll = iota
	scopeKindTable
	scopeKindView
	scopeKindProc
	scopeKindFunc
)

var scopeFilterKindLabels = []string{"全部", "表", "视图", "存储过程", "函数"}

// scopeFilterState 保存一次作用域筛选的全部状态。
type scopeFilterState struct {
	connID   string
	connName string
	database string
	schema   string

	all     []scopeFilterItem
	matched []int
	filter  string
	kindIdx int
	sel     int
	scrollY int32

	loadingCatalog bool

	policy EffectiveReadOnlyPolicy
}

// scopeFilterScopeLabel 生成 Header 作用域胶囊文案（1 · IcsHis6 / dbo）。
func scopeFilterScopeLabel(st *scopeFilterState) string {
	if st == nil {
		return ""
	}
	label := st.connName
	if st.database != "" {
		label += " · " + st.database
	}
	if st.schema != "" {
		label += " / " + st.schema
	}
	return label
}

// filterScopeItems 纯函数：按关键词 + 类型胶囊过滤，并严格要求属于该 Schema。
func filterScopeItems(items []scopeFilterItem, keyword string, kindIdx int, wantSchema string) []int {
	needle := strings.ToLower(strings.TrimSpace(keyword))
	schema := strings.TrimSpace(wantSchema)
	out := make([]int, 0, len(items))
	for i := range items {
		it := items[i]
		if schema != "" && !strings.EqualFold(it.schema, schema) {
			continue
		}
		switch kindIdx {
		case scopeKindTable:
			if it.kind != browse.ExplorerTable && it.kind != browse.ExplorerPartition {
				continue
			}
		case scopeKindView:
			if it.kind != browse.ExplorerView {
				continue
			}
		case scopeKindProc:
			if it.kind != browse.ExplorerProcedure {
				continue
			}
		case scopeKindFunc:
			if it.kind != browse.ExplorerFunction {
				continue
			}
		}
		if needle != "" && !strings.Contains(strings.ToLower(it.name), needle) &&
			!strings.Contains(strings.ToLower(it.schema+"."+it.name), needle) {
			continue
		}
		out = append(out, i)
	}
	return out
}

// collectScopeFilterItems 收集作用域内已加载的对象节点（数据库/Schema 及其子树）。
func (d *nativeWindow) collectScopeFilterItems(s *session, root *explorerNode, db, schema string) []scopeFilterItem {
	if s == nil || root == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []scopeFilterItem
	var walk func(n *explorerNode, depth int)
	walk = func(n *explorerNode, depth int) {
		if n == nil || depth > 6 || seen[n.id] {
			return
		}
		seen[n.id] = true
		switch n.entry.Kind {
		case browse.ExplorerTable, browse.ExplorerPartition, browse.ExplorerView,
			browse.ExplorerProcedure, browse.ExplorerFunction:
			entrySchema := n.entry.Schema
			if entrySchema == "" {
				entrySchema = schema
			}
			entryDB := n.entry.Database
			if entryDB == "" {
				entryDB = db
			}
			if db != "" && entryDB != "" && !strings.EqualFold(entryDB, db) {
				break
			}
			detail := n.entry.Detail
			if detail == "" && n.entry.Comment != "" {
				detail = n.entry.Comment
			}
			out = append(out, scopeFilterItem{
				nodeID: n.id, name: n.entry.Name, schema: entrySchema,
				kind: n.entry.Kind, detail: detail,
			})
		}
		for _, child := range n.children {
			walk(s.explorer.nodes[child], depth+1)
		}
	}
	walk(root, 0)
	return out
}

// openScopeFilter 打开作用域筛选弹窗（不触碰对象浏览器顶部筛选框）。
func (d *nativeWindow) openScopeFilter(s *session, n *explorerNode) {
	if d == nil || s == nil || n == nil || d.hwnd == 0 {
		return
	}
	db, schema := "", ""
	switch n.entry.Kind {
	case browse.ExplorerDatabase:
		db = firstNonEmpty(n.entry.Name, n.entry.Database)
	case browse.ExplorerSchema:
		db = firstNonEmpty(n.entry.Database, s.queryDatabase)
		schema = n.entry.Name
	default:
		// 其他节点按所在库/Schema 处理。
		db = firstNonEmpty(n.entry.Database, s.queryDatabase)
		schema = n.entry.Schema
	}
	connName := d.nodeAssetName(n.asset)
	if connName == "" {
		connName = n.asset
	}
	st := &scopeFilterState{
		connID: n.asset, connName: connName, database: db, schema: schema,
		all: d.collectScopeFilterItems(s, n, db, schema),
		sel: -1,
	}
	if rec, ok := d.connections().Get(n.asset); ok {
		st.policy = d.ResolveEffectiveReadOnly(s, rec)
	} else {
		st.policy = PolicyLockedReadOnly
	}
	d.openScopeFilterModal(st)
	// 已展开的节点往往只包含部分分类（甚至为空）；必须异步补齐该库/架构下
	// 表/视图/过程/函数/触发器的完整清单，否则筛选会永远返回 0 条。
	d.scopeFilterLoadCatalog(st)
}

// scopeFilterLoadCatalog 异步从目录拉取作用域内全部对象并合并到筛选数据源。
func (d *nativeWindow) scopeFilterLoadCatalog(st *scopeFilterState) {
	if st == nil || d.live == nil || d.live.assets == nil || d.live.creds == nil {
		return
	}
	// rec.Driver 可能是显示标签（"PostgreSQL"/"SQL Server"…），必须先归一化，
	// 否则 explorers[...] 命中 nil 会静默跳过目录拉取。
	reader := d.live.explorers[scopeFilterDriver(d, st.connID)]
	if reader == nil {
		return
	}
	rec, ok := d.live.assets.Get(core.AssetID(st.connID))
	if !ok {
		return
	}
	target := rec.Target()
	target.Database = firstNonEmpty(st.database, target.Database)
	target.Schema = st.schema
	target.ReadOnly = true
	secrets, err := d.live.creds.Resolve(context.Background(), target.CredentialRef)
	if err != nil {
		return
	}
	parent := browse.ExplorerEntry{Database: target.Database, Schema: st.schema, Name: st.schema}
	parent.Kind = browse.ExplorerSchema
	if st.schema == "" {
		parent.Kind = browse.ExplorerDatabase
		parent.Name = target.Database
	}
	st.loadingCatalog = true
	go func() {
		var items []scopeFilterItem
		for _, kind := range []browse.ExplorerKind{
			browse.ExplorerTable, browse.ExplorerView, browse.ExplorerProcedure,
			browse.ExplorerFunction, browse.ExplorerTrigger,
		} {
			req := browse.ExplorerRequest{Kind: kind, Parent: parent}
			offset := int64(0)
			for page := 0; page < 40; page++ {
				entries, _, eerr := reader.Explore(context.Background(), target, secrets, req,
					core.Paging{Limit: 1000, Offset: int(offset)})
				if eerr != nil {
					break
				}
				for _, e := range entries {
					if e.Kind != kind {
						continue
					}
					it := scopeFilterItem{name: e.Name, schema: firstNonEmpty(e.Schema, st.schema),
						database: firstNonEmpty(e.Database, target.Database),
						kind:     e.Kind, detail: firstNonEmpty(e.Detail, e.Comment)}
					items = append(items, it)
				}
				if len(entries) < 1000 {
					break
				}
				offset += int64(len(entries))
			}
		}
		d.postToUI(func() {
			if d.modal.kind != modalScopeFilter || d.modal.scopeFilter != st {
				return
			}
			st.loadingCatalog = false
			if len(items) > 0 {
				// 目录结果优先（比"仅已展开节点"完整）；nodeID 从树节点回填保留。
				st.all = mergeScopeFilterItems(st.all, items)
			}
			d.scopeFilterApply()
			invalidatePopup(d.modal.hwnd, nil)
		})
	}()
}

// driverFromLabelForScope 取连接的驱动标签（原始，可能为显示标签）。
func driverFromLabelForScope(d *nativeWindow, connID string) string {
	if rec, ok := d.connections().Get(connID); ok {
		return rec.Driver
	}
	return ""
}

// scopeFilterDriver 把连接的驱动（可能是 "SQL Server"/"PostgreSQL" 等显示标签）
// 归一化为 core.Driver，供 explorers/procReaders 查表与方言选择使用。
func scopeFilterDriver(d *nativeWindow, connID string) core.Driver {
	return driverFromLabel(driverFromLabelForScope(d, connID))
}

// mergeScopeFilterItems 合并"目录返回项"与"已加载树节点项"，按
// (schema, name, kind) 去重；同一对象若树节点已有非空 nodeID，必须保留该
// nodeID——目录项 nodeID 为空，直接覆盖会让后续"定位对象/查看 DDL"失效。
func mergeScopeFilterItems(existing, catalog []scopeFilterItem) []scopeFilterItem {
	key := func(it scopeFilterItem) string {
		return strings.ToLower(strings.TrimSpace(it.schema) + "." +
			strings.TrimSpace(it.name) + "|" + string(it.kind))
	}
	out := make([]scopeFilterItem, 0, len(catalog)+len(existing))
	index := map[string]int{}
	put := func(it scopeFilterItem) {
		k := key(it)
		if pos, ok := index[k]; ok {
			// 已存在：仅补齐缺失字段，绝不丢掉 nodeID。
			if out[pos].nodeID == "" && it.nodeID != "" {
				out[pos].nodeID = it.nodeID
			}
			if out[pos].detail == "" && it.detail != "" {
				out[pos].detail = it.detail
			}
			if out[pos].schema == "" && it.schema != "" {
				out[pos].schema = it.schema
			}
			return
		}
		index[k] = len(out)
		out = append(out, it)
	}
	// 目录结果优先（更完整），但 nodeID 从树节点回填。
	for _, it := range catalog {
		put(it)
	}
	for _, it := range existing {
		put(it)
	}
	return out
}

// openScopeFilterModal 创建 ModalDialogFrame（modalScopeFilter）。
func (d *nativeWindow) openScopeFilterModal(st *scopeFilterState) {
	if d == nil || d.hwnd == 0 || st == nil || !ensureModalClass(d.instance) {
		return
	}
	d.ensureMainWindowVisibleForModal()
	d.closeModal()
	d.clearToast()
	var client wapi.RECT
	wapi.GetClientRect(d.hwnd, &client)
	var origin wapi.POINT
	wapi.ClientToScreen(d.hwnd, &origin)
	cw, ch := client.Right, client.Bottom
	if cw <= 0 || ch <= 0 {
		return
	}
	width := d.px(600)
	height := d.px(460)
	maxH := int32(float64(ch) * 0.85)
	if height > maxH && maxH > 0 {
		height = maxH
	}
	cardLocal := box((cw-width)/2, (ch-height)/2, width, height)
	x, y := origin.X+cardLocal.Left, origin.Y+cardLocal.Top
	x, y = clampRectToMonitorWork(d.hwnd, x, y, width, height)
	cardLocal = box(x-origin.X, y-origin.Y, width, height)
	backdrop := wapi.CreateWindowEx(0x00080000|0x00000080, modalBackdropClass, "", 0x80000000,
		origin.X, origin.Y, cw, ch, d.modalOwnerHWND(), 0, d.instance, 0)
	if backdrop != 0 {
		disableWindowTransitions(backdrop)
		modalOwners.Store(backdrop, d)
		d.paintModalBackdrop(backdrop, cardLocal, cw, ch, false)
	}
	hwnd := wapi.CreateWindowEx(modalWindowExStyle(), modalClass, "", modalWindowStyle(),
		x, y, width, height, d.modalOwnerHWND(), 0, d.instance, 0)
	if hwnd == 0 {
		if backdrop != 0 {
			modalOwners.Delete(backdrop)
			procDestroyWindow.Call(backdrop)
		}
		return
	}
	disableWindowTransitions(hwnd)
	d.modal = modalDialog{
		hwnd: hwnd, backdrop: backdrop, width: width, height: height, open: true,
		kind: modalScopeFilter, title: "筛选对象", pressed: -1, hover: -1, scopeFilter: st,
	}
	// 顶部搜索框：统一字体 + 垂直居中。控件 id=1，父窗据此接收 EN_CHANGE。
	edit := d.createFlatEditID(hwnd, editAutoHScroll, flatEditUI, scopeFilterEditID)
	d.modal.edit = edit
	d.scopeFilterApply()
	l := d.scopeFilterLayoutOf()
	d.scopeFilterLayoutCalc(l)
	if edit != 0 {
		editSubclass.Call(edit, syscall.NewCallback(scopeFilterEditProc), 21, hwnd)
		d.layoutFlatSingleLineEdit(edit, l.search, flatEditUI, 0)
		showWindowNative.Call(edit, 5)
	}
	modalOwners.Store(hwnd, d)
	applyPopupRegion(hwnd, width, height, d.px(10))
	procEnableWindow.Call(d.hwnd, 0)
	d.showModalPairFirstFrame(hwnd, backdrop, x, y, d.modal.width, d.modal.height, true, func(dc uintptr) {
		d.paintModal(dc)
	})
	if edit != 0 {
		wapi.SetFocus(edit)
	}
	wapi.SetForegroundWindow(hwnd)
}

// scopeFilterApply 重新计算命中集合。
func (d *nativeWindow) scopeFilterApply() {
	st := d.modal.scopeFilter
	if st == nil {
		return
	}
	st.matched = filterScopeItems(st.all, st.filter, st.kindIdx, st.schema)
	if st.sel >= len(st.matched) {
		st.sel = len(st.matched) - 1
	}
	if st.sel < -1 {
		st.sel = -1
	}
}

// scopeFilterCurrent 返回当前选中项。
func (d *nativeWindow) scopeFilterCurrent() (scopeFilterItem, bool) {
	st := d.modal.scopeFilter
	if st == nil || st.sel < 0 || st.sel >= len(st.matched) {
		return scopeFilterItem{}, false
	}
	return st.all[st.matched[st.sel]], true
}

// scopeFilterMatchLabel 生成「匹配 24 / 960」。
func scopeFilterMatchLabel(st *scopeFilterState) string {
	if st == nil {
		return ""
	}
	return fmt.Sprintf("匹配 %d / %d", len(st.matched), len(st.all))
}

// closeAndLocateScopeItem 关闭弹窗后在对象浏览器定位该节点。
func (d *nativeWindow) closeAndLocateScopeItem(item scopeFilterItem) {
	s := d.app.currentSession()
	if s == nil {
		d.closeModal()
		return
	}
	// 先按正确顺序关闭弹窗（enable/raise/activate 主窗后再销毁子窗）。
	d.closeModal()
	node := s.explorer.nodes[item.nodeID]
	if node == nil {
		d.setToast("该对象已不在对象树中，请刷新后重试")
		return
	}
	// 逐级展开父链，保证节点可见。
	for id := node.parent; id != ""; {
		parent := s.explorer.nodes[id]
		if parent == nil {
			break
		}
		parent.open = true
		id = parent.parent
	}
	node.open = node.open || len(node.children) > 0
	d.noteExplorerNodeSelected(s, node)
	d.focusExplorerNode(node)
	d.invalidate()
	d.setToast("已定位对象 " + item.name)
}

// scopeFilterEditID 是作用域筛选搜索框的控件 id（用于 WM_COMMAND/EN_CHANGE）。
const scopeFilterEditID = 1

// scopeFilterSyncFromEdit 从原生 EDIT 读取最新文本并重算命中（EN_CHANGE 处理）。
func (d *nativeWindow) scopeFilterSyncFromEdit() bool {
	st := d.modal.scopeFilter
	if st == nil || d.modal.edit == 0 {
		return false
	}
	text := nativeEditText(d.modal.edit)
	if text == st.filter {
		return false
	}
	st.filter = text
	st.sel = -1
	d.scopeFilterApply()
	invalidatePopup(d.modal.hwnd, nil)
	return true
}

// scopeFilterEditProc 让搜索框内的 ↑/↓/Enter/Esc 仍驱动列表导航与定位。
func scopeFilterEditProc(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	var d *nativeWindow
	if v, ok := modalOwners.Load(ref); ok {
		d, _ = v.(*nativeWindow)
	}
	if msg == 0x0100 && d != nil && d.modal.kind == modalScopeFilter {
		switch wParam {
		case 0x28, 0x26, 0x0D, 0x1B: // Down/Up/Enter/Esc
			if d.scopeModalKey(wParam) {
				return 0
			}
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
}
