package main

// ct_actions_windows.go · 新建表设计器：入口、页签/表格交互、单元格编辑与预览动作。
//
// 输入事件全部经绘制期登记的 d.hits 动作分派（与对象树/工具栏一致），
// 单元格文本通过一个复用的原生 EDIT 覆盖层编辑（Enter 提交、Esc 取消、失焦提交）。

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

// ctEditOverlay 是设计页里唯一的原生 EDIT 覆盖层。
type ctEditOverlay struct {
	single, multi uintptr
	hwnd          uintptr
	key           string // name/comment/search/row:col
	// row 为草稿字段下标；search/name/comment 时为 -1。
	row int
}

// ctTypeMenu 是类型选择下拉（页内绘制，不建独立窗口）。
type ctTypeMenu struct {
	open   bool
	items  []string
	rect   wapi.RECT
	hover  int
	source int // 触发下拉的字段下标
}

var (
	ctEditOwners     sync.Map // edit hwnd -> *nativeWindow
	ctEditSubclassCB = syscall.NewCallback(ctEditSubclass)
	// ctConfirmYesNo 是删除确认的唯一入口；测试可替换以免弹真实对话框。
	ctConfirmYesNo func(*nativeWindow, string) bool
)

const ctEditSubclassID = 0x4354 // 'CT'

// ctOpenDesigner 从对象树节点打开设计页（数据库节点或"表"分类）。
// 目标在建页时冻结：之后切标签、浏览对象树都不会改变它。
func (d *nativeWindow) ctOpenDesigner(node *explorerNode) {
	if node == nil {
		d.setToast("请选择数据库或「表」分类后再新建表")
		return
	}
	if d.live == nil || d.live.assets == nil {
		d.setToast("连接服务未就绪，稍后再试")
		return
	}
	assetID := firstNonEmptyStr(node.asset, nodeAssetOf(node))
	if assetID == "" {
		d.setToast("无法确定目标连接")
		return
	}
	record, ok := d.live.assets.Get(core.AssetID(assetID))
	if !ok {
		d.setToast("连接不存在或已删除")
		return
	}
	dialect := d.nodeDialect(node)
	if dialect == "" {
		dialect = driverToDialectKey(string(record.Driver))
	}
	schema := firstNonEmptyStr(node.entry.Schema, node.request.Parent.Schema)
	database := firstNonEmptyStr(node.entry.Database, record.Database)
	target := &ctTarget{connection: record.Target(),
		AssetID: assetID, AssetName: record.Name, Database: database, Schema: schema,
		Dialect: ctDialectKey(dialect), Driver: ctCapsFor(dialect).Display,
		ReadOnly: d.executionTargetReadOnly(nil, false) || record.ReadOnly, NodeID: node.id,
	}
	draft := ctNewDraft(target)
	d.ctOpenDraftSession(draft, node)
}

// nodeAssetOf 兼容只有 id 前缀的节点（防御性回退）。
func nodeAssetOf(node *explorerNode) string {
	if node == nil {
		return ""
	}
	return node.asset
}

// driverToDialectKey 把驱动名映射为 sqlident 方言键。
func driverToDialectKey(driver string) string {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "sql server", "sqlserver", "mssql":
		return sqlident.MSSQL
	case "mysql", "mariadb":
		return sqlident.MySQL
	case "oracle":
		return sqlident.Oracle
	default:
		return sqlident.Postgres
	}
}

// ctOpenDraftSession 为草稿建立独立标签（每个设计页持有自己的草稿）。
func (d *nativeWindow) ctOpenDraftSession(draft *ctDraft, node *explorerNode) {
	d.closeModal()
	d.saveSessionView()
	var shared explorerSession
	hasShared := false
	if prev := d.app.currentSession(); prev != nil {
		shared, hasShared = prev.explorer, true
	} else if d.emptyExplorer != nil {
		shared, hasShared = d.emptyExplorer.explorer, true
	}
	name := "新建表"
	if strings.TrimSpace(draft.TableName) != "" {
		name = "新建表 · " + draft.TableName
	}
	s := &session{
		id: d.app.nextID, name: name, assetID: draft.Target.AssetID, browse: draft.Target.AssetID,
		queryDatabase: draft.Target.Database, ctxSchema: draft.Target.Schema,
		view: defaultView(), ct: draft,
	}
	d.app.nextID++
	if hasShared {
		s.explorer = shared
	}
	// 未保存检测：以草稿指纹为基线。
	s.savedHash = sessionTextHash(ctDraftText(draft))
	d.app.sessions = append(d.app.sessions, s)
	d.activateSession(len(d.app.sessions) - 1)
	d.syncEditorHeaderFromTab(s)
	d.setToast("已打开新建表设计器：" + draft.Target.AssetName)
	d.invalidate()
}

// ctDraftText 把草稿转成用于未保存检测的文本快照。
func ctDraftText(draft *ctDraft) string {
	if draft == nil {
		return ""
	}
	fp := ctDraftFingerprint(draft)
	return fmt.Sprintf("%x", fp[:])
}

// ctSession 返回当前活动设计页会话（非设计页返回 nil）。
func (d *nativeWindow) ctSession() *session {
	if d.app.module != moduleSQL {
		return nil
	}
	s := d.app.currentSession()
	if s == nil || s.ct == nil {
		return nil
	}
	return s
}

// ctRefreshTabTitle 同步标签标题为表名。
func (d *nativeWindow) ctRefreshTabTitle(s *session) {
	if s == nil || s.ct == nil {
		return
	}
	name := "新建表"
	if strings.TrimSpace(s.ct.TableName) != "" {
		name = "新建表 · " + s.ct.TableName
	}
	if s.name != name {
		s.name = name
		d.invalidate()
	}
}

// ctMarkDirty 手动标记草稿已修改（指纹未变时不打扰）。
func (d *nativeWindow) ctMarkDirty(s *session) {
	if s == nil || s.ct == nil {
		return
	}
	d.ctRefreshTabTitle(s)
	d.invalidate()
}

// ---- 输入路由 ----

// ctActive 表示当前标签是设计页。
func (d *nativeWindow) ctActive() bool { return d.ctSession() != nil }

// ctHandleMouseDown 处理设计页左键按下（返回 true 表示已消费）。
func (d *nativeWindow) ctHandleMouseDown(x, y int32) bool {
	s := d.ctSession()
	if s == nil {
		return false
	}
	if !insideRect(d.ctPage.content, x, y) {
		return false
	}
	hit := d.ctHitAt(x, y)
	if hit.action.kind == "" {
		d.ctCommitEdit(true)
		return true
	}
	d.ctHandleAction(s, hit)
	return true
}

// ctHitAt 返回设计页在 (x,y) 的命中。
func (d *nativeWindow) ctHitAt(x, y int32) hitRegion {
	if r, ok := d.hits.at(x, y); ok {
		return r
	}
	return hitRegion{}
}

// ctHandleAction 执行一个命中动作。
func (d *nativeWindow) ctHandleAction(s *session, hit hitRegion) {
	draft := s.ct
	if draft == nil {
		return
	}
	kind := hit.action.kind
	value := hit.action.a
	// 选择面板优先：面板打开时先处理它的项/确认/取消。
	if strings.HasPrefix(kind, "ct-pick-") && d.ctHandlePickerAction(s, kind, value) {
		return
	}
	switch {
	case strings.HasPrefix(kind, "ct-add-index"), strings.HasPrefix(kind, "ct-add-fk"),
		strings.HasPrefix(kind, "ct-add-trigger"), strings.HasPrefix(kind, "ct-idx-"),
		strings.HasPrefix(kind, "ct-fk-"), strings.HasPrefix(kind, "ct-trigger-"),
		strings.HasPrefix(kind, "ct-del-index"), strings.HasPrefix(kind, "ct-del-fk"),
		strings.HasPrefix(kind, "ct-del-trigger"), kind == "ct-preset-fields", kind == "ct-copy-fields":
		d.ctCommitEdit(true)
		d.ctPickerForTab(s, kind, value)
		d.invalidate()
		return
	case kind == "ct-tab":
		if i, err := atoiCT(value); err == nil && i >= 0 && i < 4 {
			d.ctCommitEdit(true)
			draft.ActiveTab = i
			draft.Selected = -1
			draft.ScrollY = 0
			d.ctTypeMenu = ctTypeMenu{}
			d.invalidate()
		}
	case kind == "ct-focus":
		switch value {
		case "name":
			d.ctBeginEdit(s, "name", -1, draft.TableName, "表名", d.ctPage.nameBox)
		case "comment":
			d.ctBeginEdit(s, "comment", -1, draft.Comment, "表注释", d.ctPage.commentBox)
		case "search":
			d.ctBeginEdit(s, "search", -1, draft.Filter, "搜索字段/注释", d.ctPage.search)
		}
	case kind == "ct-add-field":
		d.ctCommitEdit(true)
		idx := draft.ctAddField(ctDefaultField(draft.Target.Dialect, len(draft.Fields)+1))
		draft.Selected = idx
		draft.ActiveTab = ctTabFields
		d.ctMarkDirty(s)
	case kind == "ct-duplicate-field":
		d.ctCommitEdit(true)
		if idx, err := atoiCT(value); err == nil {
			if out := draft.ctDuplicateField(idx); out >= 0 {
				draft.Selected = out
			}
			d.ctMarkDirty(s)
		}
	case kind == "ct-move-up", kind == "ct-move-down":
		d.ctCommitEdit(true)
		if idx, err := atoiCT(value); err == nil {
			delta := -1
			if kind == "ct-move-down" {
				delta = 1
			}
			draft.Selected = draft.ctMoveField(idx, delta)
			d.ctMarkDirty(s)
		}
	case kind == "ct-delete-field":
		d.ctCommitEdit(true)
		if idx, err := atoiCT(value); err == nil {
			name := ""
			if idx >= 0 && idx < len(draft.Fields) {
				name = draft.Fields[idx].Name
			}
			d.ctConfirmDeleteField(s, idx, name)
		}
	case kind == "ct-select-row":
		if idx, err := atoiCT(value); err == nil {
			d.ctCommitEdit(true)
			draft.Selected = idx
			d.invalidate()
		}
	case kind == "ct-edit-cell":
		parts := strings.SplitN(value, ":", 2)
		if len(parts) == 2 {
			if idx, err := atoiCT(parts[0]); err == nil && idx >= 0 && idx < len(draft.Fields) {
				d.ctBeginCellEdit(s, idx, parts[1])
			}
		}
	case kind == "ct-edit-index-name", kind == "ct-edit-fk-name", kind == "ct-edit-trigger-name":
		d.ctCommitEdit(true)
		if idx, err := atoiCT(value); err == nil {
			switch kind {
			case "ct-edit-index-name":
				if idx >= 0 && idx < len(draft.Indexes) {
					d.ctBeginEdit(s, fmt.Sprintf("idx:%d:name", idx), idx, draft.Indexes[idx].Name,
						"索引名", d.ctRowCellRect(idx, 1))
				}
			case "ct-edit-fk-name":
				if idx >= 0 && idx < len(draft.FKs) {
					d.ctBeginEdit(s, fmt.Sprintf("fk:%d:name", idx), idx, draft.FKs[idx].Name,
						"外键名", d.ctRowCellRect(idx, 1))
				}
			case "ct-edit-trigger-name":
				if idx >= 0 && idx < len(draft.Triggers) {
					d.ctBeginEdit(s, fmt.Sprintf("trg:%d:name", idx), idx, draft.Triggers[idx].Name,
						"触发器名", d.ctRowCellRect(idx, 1))
				}
			}
		}
	case kind == "ct-edit-trigger-body":
		d.ctCommitEdit(true)
		if idx, err := atoiCT(value); err == nil && idx >= 0 && idx < len(draft.Triggers) {
			d.ctBeginBodyEdit(s, idx)
		}
	case kind == "ct-scroll":
		d.ctPageScroll(s, int32(d.ctPage.grid.Bottom-d.ctPage.gridHeader.Bottom)*3/4)
	case kind == "ct-toggle-preview":
		d.ctCommitEdit(true)
		draft.PreviewOpen = !draft.PreviewOpen
		d.invalidate()
	case kind == "ct-copy-sql":
		d.ctCommitEdit(true)
		plan := ctBuildPlan(draft)
		text := plan.ctPlanSQL()
		if strings.TrimSpace(text) == "" {
			d.setToast("暂无可复制的 SQL")
			return
		}
		if clipboardWriter(d.hwnd, text) {
			d.setToast(fmt.Sprintf("已复制 %d 条语句", len(plan.Statements)))
		} else {
			d.setToast("无法写入剪贴板，请重试")
		}
	case kind == "ct-open-sql":
		d.ctCommitEdit(true)
		d.ctOpenPlanInSQLTab(s, false)
	case kind == "ct-apply":
		d.ctCommitEdit(true)
		d.ctApplyPlan(s)
	case kind == "ct-type-pick":
		if d.ctTypeMenu.open {
			idx := d.ctTypeMenu.hover
			if i, err := atoiCT(value); err == nil {
				idx = i
			}
			if idx >= 0 && idx < len(d.ctTypeMenu.items) {
				d.ctSetFieldType(s, d.ctTypeMenu.source, d.ctTypeMenu.items[idx])
			}
			d.ctTypeMenu = ctTypeMenu{}
			d.invalidate()
		}
	case kind == "ct-type-cell":
		d.ctCommitEdit(true)
		if idx, err := atoiCT(value); err == nil && idx >= 0 && idx < len(draft.Fields) {
			draft.Selected = idx
			d.ctOpenTypeMenu(idx)
		}
	case kind == "ct-toggle":
		d.ctCommitEdit(true)
		parts := strings.SplitN(value, ":", 2)
		if len(parts) == 2 {
			if idx, err := atoiCT(parts[0]); err == nil && idx >= 0 && idx < len(draft.Fields) {
				d.ctToggleField(s, idx, parts[1])
			}
		}
	}
}

// atoiCT 解析十进制整数（失败返回错误）。
func atoiCT(s string) (int, error) {
	n := 0
	neg := false
	for i, r := range s {
		if i == 0 && r == '-' {
			neg = true
			continue
		}
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("bad int")
		}
		n = n*10 + int(r-'0')
	}
	if neg {
		n = -n
	}
	return n, nil
}

// ctConfirmDeleteField 删除字段前明确处理依赖（索引/外键/主键）。
func (d *nativeWindow) ctConfirmDeleteField(s *session, idx int, name string) {
	draft := s.ct
	if draft == nil || idx < 0 || idx >= len(draft.Fields) {
		return
	}
	var deps []string
	for _, idx2 := range draft.Indexes {
		for _, c := range idx2.Columns {
			if strings.EqualFold(c, name) {
				deps = append(deps, "索引 "+idx2.Name)
			}
		}
	}
	for _, fk := range draft.FKs {
		for _, c := range fk.Columns {
			if strings.EqualFold(c, name) {
				deps = append(deps, "外键 "+fk.Name)
			}
		}
	}
	if draft.Fields[idx].PKOrder > 0 {
		deps = append(deps, "主键")
	}
	msg := fmt.Sprintf("确定删除字段「%s」？", name)
	if len(deps) > 0 {
		msg = fmt.Sprintf("字段「%s」被以下对象引用：\n%s\n\n删除后这些引用会被同步清理（索引删除或去掉该列、外键整体移除、主键重新编号）。是否继续？",
			name, strings.Join(deps, "、"))
	}
	confirm := ctConfirmYesNo
	if confirm == nil {
		confirm = func(d *nativeWindow, msg string) bool { return d.confirmAction("删除字段", msg, "删除") }
	}
	if !confirm(d, msg) {
		return
	}
	draft.ctDeleteField(idx)
	d.ctMarkDirty(s)
	d.setToast("已删除字段 " + name)
}

// ctSetFieldType 设置字段类型，并按需清理长度/小数位。
func (d *nativeWindow) ctSetFieldType(s *session, idx int, typ string) {
	draft := s.ct
	if draft == nil || idx < 0 || idx >= len(draft.Fields) {
		return
	}
	f := &draft.Fields[idx]
	f.Type = typ
	if !ctTypeUsesLength(draft.Target.Dialect, typ) {
		f.Length, f.Scale = "", ""
	} else if f.Length == "" {
		f.Length = ctDefaultLengthForType(typ)
	}
	if !ctTypeUsesScale(draft.Target.Dialect, typ) {
		f.Scale = ""
	}
	d.ctMarkDirty(s)
}

// ctDefaultLengthForType 给常见类型一个合理默认长度。
func ctDefaultLengthForType(typ string) string {
	switch strings.ToUpper(strings.TrimSpace(typ)) {
	case "DECIMAL", "NUMERIC", "NUMBER":
		return "18"
	case "TIME", "DATETIME2", "DATETIMEOFFSET":
		return "7"
	default:
		return "200"
	}
}

// ctToggleField 切换布尔属性：nullable / pk / identity。
func (d *nativeWindow) ctToggleField(s *session, idx int, col string) {
	draft := s.ct
	if draft == nil || idx < 0 || idx >= len(draft.Fields) {
		return
	}
	f := &draft.Fields[idx]
	caps := ctCapsFor(draft.Target.Dialect)
	switch col {
	case "nullable":
		if f.PKOrder > 0 {
			d.setToast("主键列必须为 NOT NULL，请先取消主键")
			return
		}
		f.Nullable = !f.Nullable
	case "pk":
		if f.PKOrder > 0 {
			f.PKOrder = 0
			draft.ctRenumberPK()
		} else {
			order := len(draft.ctPrimaryKeyFields()) + 1
			f.PKOrder = order
			f.Nullable = false
		}
	case "identity":
		if !caps.Identity {
			d.setToast(ctCapsFor(draft.Target.Dialect).Display + " 暂不支持标识列")
			return
		}
		f.Identity = !f.Identity
	default:
		return
	}
	d.ctMarkDirty(s)
}

// ctPageScroll 滚动字段列表（delta>0 向下）。
func (d *nativeWindow) ctPageScroll(s *session, delta int32) {
	if s == nil || s.ct == nil {
		return
	}
	maxScroll := d.ctPage.maxScroll
	next := s.ct.ScrollY + delta
	if next < 0 {
		next = 0
	}
	if next > maxScroll {
		next = maxScroll
	}
	if next != s.ct.ScrollY {
		s.ct.ScrollY = next
		d.invalidate()
	}
}

// ---- 单元格编辑（原生 EDIT 覆盖层） ----

// ctBeginCellEdit 开始编辑某个字段的某一列。
func (d *nativeWindow) ctBeginCellEdit(s *session, idx int, col string) {
	draft := s.ct
	if draft == nil || idx < 0 || idx >= len(draft.Fields) {
		return
	}
	f := draft.Fields[idx]
	draft.Selected = idx
	draft.ActiveCellColumn = col
	switch col {
	case "name":
		d.ctBeginEdit(s, fmt.Sprintf("row:%d:name", idx), idx, f.Name, "字段名", d.ctCellRect(idx, "name"))
	case "length":
		d.ctBeginEdit(s, fmt.Sprintf("row:%d:length", idx), idx, f.Length, "长度", d.ctCellRect(idx, "length"))
	case "scale":
		d.ctBeginEdit(s, fmt.Sprintf("row:%d:scale", idx), idx, f.Scale, "小数位", d.ctCellRect(idx, "scale"))
	case "default":
		d.ctBeginEdit(s, fmt.Sprintf("row:%d:default", idx), idx, f.Default, "默认值", d.ctCellRect(idx, "default"))
	case "comment":
		d.ctBeginEdit(s, fmt.Sprintf("row:%d:comment", idx), idx, f.Comment, "列注释", d.ctCellRect(idx, "comment"))
	case "type":
		d.ctOpenTypeMenu(idx)
	case "nullable", "pk", "identity":
		d.ctToggleField(s, idx, col)
	}
}

// ctCellRect 返回某字段某列在屏幕客户区的矩形（用于摆放 EDIT）。
func (d *nativeWindow) ctCellRect(idx int, col string) wapi.RECT {
	L := d.ctPage
	if len(L.colRects) == 0 {
		return wapi.RECT{}
	}
	// 行位置：按可见顺序查找
	rowTop := int32(-1)
	for i, v := range L.visible {
		if v == idx && i < len(L.rows) {
			rowTop = L.rows[i].Top
			break
		}
	}
	if rowTop < 0 {
		return wapi.RECT{}
	}
	for i, c := range L.columns {
		if c.Key == col {
			r := L.colRects[i]
			return box(r.Left+pxCT(d, 4), rowTop+pxCT(d, 3), r.Right-r.Left-pxCT(d, 8),
				L.rows[0].Bottom-L.rows[0].Top-pxCT(d, 6))
		}
	}
	return wapi.RECT{}
}

func pxCT(d *nativeWindow, v int32) int32 { return d.px(v) }

// ctBeginEdit 在给定矩形上打开原生 EDIT 编辑指定键。
func (d *nativeWindow) ctBeginEdit(s *session, key string, row int, value, hint string, rect wapi.RECT) {
	if rect.Right <= rect.Left || rect.Bottom <= rect.Top {
		return
	}
	d.ctCommitEdit(true)
	d.ctEdit.hwnd = d.ctEdit.single
	if d.ctEdit.hwnd == 0 {
		parent := d.hwnd
		edit := d.createFlatEdit(parent, xcc.WS_(0x0040), flatEditUI) // ES_AUTOHSCROLL
		if edit == 0 {
			return
		}
		editSubclass.Call(edit, ctEditSubclassCB, ctEditSubclassID, uintptr(unsafe.Pointer(d)))
		ctEditOwners.Store(edit, d)
		d.ctEdit.single = edit
		d.ctEdit.hwnd = edit
	}
	edit := d.ctEdit.hwnd
	d.ctEdit.key, d.ctEdit.row = key, row
	d.ctActiveCell = strings.TrimPrefix(key, "row:")
	ctSetText(edit, value) // WM_SETTEXT
	d.applyFlatEditFont(edit, flatEditUI)
	wapi.MoveWindow(edit, rect.Left, rect.Top, rect.Right-rect.Left, rect.Bottom-rect.Top, true)
	showWindowNative.Call(edit, 5)
	d.invalidate()
	wapi.SetFocus(edit)
	// 全选便于直接覆盖输入
	wapi.SendMessageW(edit, 0x00B1, 0, ^uintptr(0)) // EM_SETSEL(0,-1)
	if strings.TrimSpace(value) == "" && hint != "" {
		setEditCue(edit, hint)
	}
}

func ctSetText(edit uintptr, s string) {
	p := mustUTF16(s)
	wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(p)))
	runtime.KeepAlive(p)
}

// ctCommitEdit 提交当前编辑（commit=false 表示取消）。
func (d *nativeWindow) ctCommitEdit(commit bool) {
	if d.ctEdit.hwnd == 0 {
		return
	}
	s := d.ctSession()
	edit := d.ctEdit.hwnd
	text := ""
	if commit {
		text = nativeEditText(edit)
	}
	key, row := d.ctEdit.key, d.ctEdit.row
	d.ctEdit.key, d.ctEdit.row = "", -1
	d.ctActiveCell = ""
	d.ctEditBody = false
	d.ctEdit.hwnd = 0
	showWindowNative.Call(edit, 0)
	if s == nil || s.ct == nil || !commit {
		d.invalidate()
		return
	}
	draft := s.ct
	switch {
	case key == "name":
		draft.TableName = strings.TrimSpace(text)
	case key == "comment":
		draft.Comment = strings.TrimSpace(text)
	case key == "search":
		draft.Filter = strings.TrimSpace(text)
		draft.ScrollY = 0
	case strings.HasPrefix(key, "idx:"), strings.HasPrefix(key, "fk:"), strings.HasPrefix(key, "trg:"):
		fields := strings.SplitN(key, ":", 3)
		if len(fields) == 3 {
			i, _ := atoiCT(fields[1])
			switch fields[0] {
			case "idx":
				if i >= 0 && i < len(draft.Indexes) && fields[2] == "name" {
					if v := strings.TrimSpace(text); v != "" {
						draft.Indexes[i].Name = v
					}
				}
			case "fk":
				if i >= 0 && i < len(draft.FKs) && fields[2] == "name" {
					if v := strings.TrimSpace(text); v != "" {
						draft.FKs[i].Name = v
					}
				}
			case "trg":
				if i >= 0 && i < len(draft.Triggers) {
					switch fields[2] {
					case "name":
						if v := strings.TrimSpace(text); v != "" {
							draft.Triggers[i].Name = v
						}
					case "body":
						draft.Triggers[i].Body = text
					}
				}
			}
		}
	case strings.HasPrefix(key, "row:"):
		parts := strings.SplitN(key, ":", 3)
		if len(parts) == 3 && row >= 0 && row < len(draft.Fields) {
			f := &draft.Fields[row]
			val := strings.TrimSpace(text)
			switch parts[2] {
			case "name":
				if strings.TrimSpace(val) != "" && !strings.EqualFold(val, f.Name) {
					// 改名必须同步索引列与外键本地列，避免悬空引用。
					draft.ctRenameField(row, val)
				}
			case "length":
				f.Length = val
			case "scale":
				f.Scale = val
			case "default":
				f.Default = val
			case "comment":
				f.Comment = val
			}
			draft.ActiveCellColumn = parts[2]
		}
	}
	d.ctMarkDirty(s)
}

// ctEditSubclass 处理覆盖层 EDIT 的键盘：Enter 提交、Esc 取消、Tab 提交。
func ctEditSubclass(hwnd, msg, wParam, lParam, id, _ uintptr) uintptr {
	var d *nativeWindow
	if v, ok := ctEditOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x0082: // WM_NCDESTROY
		ctEditOwners.Delete(hwnd)
	case 0x0100: // WM_KEYDOWN
		if d != nil {
			switch wParam {
			case 0x0D: // Enter
				if d.ctEditBody && !ctrlDown() {
					break // 多行触发器体：普通回车换行
				}
				d.ctCommitEdit(true)
				return 0
			case 0x1B: // Esc
				d.ctCommitEdit(false)
				return 0
			case 0x09: // Tab
				d.ctCommitEdit(true)
				return 0
			}
		}
	case 0x0008: // WM_KILLFOCUS
		if d != nil && d.ctEdit.hwnd == hwnd {
			d.ctCommitEdit(true)
		}
	}
	result, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return result
}

// ctOpenTypeMenu 打开类型下拉。
func (d *nativeWindow) ctOpenTypeMenu(idx int) {
	s := d.ctSession()
	if s == nil || s.ct == nil {
		return
	}
	items := ctFieldTypeCatalog(s.ct.Target.Dialect)
	anchor := d.ctCellRect(idx, "type")
	if anchor.Right <= anchor.Left {
		return
	}
	h := int32(len(items))*d.px(24) + d.px(8)
	y := anchor.Bottom + d.px(2)
	if y+h > d.ctPage.content.Bottom {
		y = anchor.Top - h - d.px(2)
	}
	menu := box(anchor.Left, y, max32(anchor.Right-anchor.Left, d.px(180)), h)
	d.ctTypeMenu = ctTypeMenu{open: true, items: items, rect: menu, hover: -1, source: idx}
	d.invalidate()
}

// ctTypeMenuHitAt 返回类型下拉的命中项下标（-1 表示未命中）。
func (d *nativeWindow) ctTypeMenuHitAt(x, y int32) int {
	if !d.ctTypeMenu.open || !insideRect(d.ctTypeMenu.rect, x, y) {
		return -1
	}
	rowH := d.px(24)
	idx := int((y - d.ctTypeMenu.rect.Top - d.px(4)) / rowH)
	if idx < 0 || idx >= len(d.ctTypeMenu.items) {
		return -1
	}
	return idx
}

// ctHandleWheel 处理滚轮滚动字段表格。
func (d *nativeWindow) ctHandleWheel(delta int32) bool {
	s := d.ctSession()
	if s == nil {
		return false
	}
	if d.ctTypeMenu.open {
		return true
	}
	if d.ctPage.maxScroll <= 0 {
		return true
	}
	d.ctPageScroll(s, -delta*d.px(48)/120)
	return true
}

// ctHandleKey 处理设计页键盘：Delete 删除选中字段，F5/ Ctrl+Enter 预览刷新。
func (d *nativeWindow) ctHandleKey(key uintptr) bool {
	s := d.ctSession()
	if s == nil {
		return false
	}
	if d.ctEdit.hwnd != 0 {
		return false // 交给覆盖层 EDIT
	}
	switch key {
	case 0x0D: // Ctrl+Enter
		if ctrlDown() {
			s.ct.PreviewOpen = true
			d.invalidate()
		}
		return true
	case 0x74: // F5
		s.ct.PreviewOpen = true
		d.invalidate()
		return true
	case 0x2E: // Delete
		if s.ct.ActiveTab != 0 {
			return true
		}
		if s.ct.Selected >= 0 && s.ct.Selected < len(s.ct.Fields) {
			d.ctConfirmDeleteField(s, s.ct.Selected, s.ct.Fields[s.ct.Selected].Name)
		}
		return true
	case 0x1B: // Esc
		if d.ctTypeMenu.open {
			d.ctTypeMenu = ctTypeMenu{}
			d.invalidate()
		}
		return true
	case 0x25, 0x26: // Left / Up
		if len(s.ct.Fields) > 0 {
			if s.ct.Selected > 0 {
				s.ct.Selected--
			}
			d.invalidate()
		}
		return true
	case 0x27, 0x28: // Right / Down
		if len(s.ct.Fields) > 0 {
			if s.ct.Selected < len(s.ct.Fields)-1 {
				s.ct.Selected++
			}
			d.invalidate()
		}
		return true
	}
	// 其余按键在设计页内不触发 SQL 编辑器快捷键。
	return key != 0
}

// ctOpenPlanInSQLTab 把计划打开到 SQL 标签审阅（blocked 时附带说明）。
func (d *nativeWindow) ctOpenPlanInSQLTab(s *session, noteIssue bool) {
	draft := s.ct
	if draft == nil {
		return
	}
	plan := ctBuildPlan(draft)
	if len(plan.Issues) > 0 {
		lines := make([]string, 0, len(plan.Issues))
		for _, is := range plan.Issues {
			lines = append(lines, "-- "+is.String())
		}
		d.setToast("请先修正 " + fmt.Sprintf("%d", len(plan.Issues)) + " 个问题")
		_ = lines
		return
	}
	text := plan.ctPlanSQL()
	if strings.TrimSpace(text) == "" {
		d.setToast("暂无可打开的 SQL")
		return
	}
	header := "-- 由「新建表设计器」生成：" + plan.Table + "\n" +
		"-- 目标：" + draft.Target.AssetName + " / " + draft.Target.Database + " / " + draft.Target.Schema + "\n"
	if plan.ApplyBlocked != "" {
		header += "-- " + plan.ApplyBlocked + "\n"
	}
	if plan.HasConflict {
		header += "-- ⚠ 目标库已存在同名表「" + draft.TableName + "」：请改名或先删除旧表；直接执行会失败。\n"
	}
	name := draft.TableName
	if strings.TrimSpace(name) == "" {
		name = "create_table"
	}
	out := d.newExplorerQuerySchema(draft.Target.AssetID, draft.Target.Database, draft.Target.Schema,
		name+"_create", header+text+"\n")
	if out != nil {
		d.setToast("已打开到 SQL 标签（只读审阅后再执行）")
	}
}

// ctBindDraftToTarget 重新校验冻结目标是否仍然有效（应用前复核用）。
func (d *nativeWindow) ctTargetStillValid(draft *ctDraft) error {
	if draft == nil {
		return fmt.Errorf("草稿不存在")
	}
	if d.live == nil || d.live.assets == nil {
		return fmt.Errorf("连接服务未就绪")
	}
	rec, ok := d.live.assets.Get(core.AssetID(draft.Target.AssetID))
	if !ok {
		return fmt.Errorf("目标连接已不存在")
	}
	if draft.Target.connection != rec.Target() {
		return fmt.Errorf("连接配置已变化，请重新打开设计器")
	}
	if got := driverToDialectKey(string(rec.Driver)); got != draft.Target.Dialect {
		return fmt.Errorf("目标连接方言已变化（%s）", got)
	}
	return nil
}

var _ = browse.ExplorerTable

// ctRowCellRect 返回 M2 页签里第 row 行、第 col 列可编辑单元格的矩形。
// 与 ctSimpleTable 的列权重保持同一顺序；找不到时返回空矩形。
func (d *nativeWindow) ctRowCellRect(row, col int) wapi.RECT {
	L := d.ctPage
	if row < 0 || col < 0 {
		return wapi.RECT{}
	}
	px := d.px
	rowH := px(ctRowH)
	top := L.grid.Top + px(ctHeaderRowH) + int32(row)*rowH
	if top+rowH > L.grid.Bottom {
		return wapi.RECT{}
	}
	// 列宽比例与各页签一致：用一条并集权重（索引/外键/触发器各自的第二列都在 ~20%）。
	total := int32(100)
	x := L.grid.Left
	weights := []int32{5, 28, 10, 47, 10}
	switch L.activeTab {
	case ctTabFKs:
		weights = []int32{4, 20, 16, 16, 14, 12, 12, 6}
		total = 100
	case ctTabTriggers:
		weights = []int32{5, 24, 12, 18, 35, 8}
		total = 102
	}
	for i, w := range weights {
		width := int32(float64(L.grid.Right-L.grid.Left) * float64(w) / float64(max32(1, total)))
		if i == len(weights)-1 {
			width = L.grid.Right - x
		}
		if i == col {
			return box(x+px(4), top+px(3), width-px(8), rowH-px(6))
		}
		x += width
	}
	return wapi.RECT{}
}

// ctBeginBodyEdit 用多行 EDIT 编辑触发器体（Ctrl+Enter 提交、Esc 取消）。
func (d *nativeWindow) ctBeginBodyEdit(s *session, idx int) {
	if s == nil || s.ct == nil || idx < 0 || idx >= len(s.ct.Triggers) {
		return
	}
	d.ctCommitEdit(true)
	d.ctEdit.hwnd = d.ctEdit.multi
	if d.ctEdit.hwnd == 0 {
		edit := d.createFlatMultilineEdit(d.hwnd, xcc.WS_VSCROLL, flatEditCode)
		if edit == 0 {
			return
		}
		editSubclass.Call(edit, ctEditSubclassCB, ctEditSubclassID, uintptr(unsafe.Pointer(d)))
		ctEditOwners.Store(edit, d)
		d.ctEdit.multi = edit
		d.ctEdit.hwnd = edit
	}
	edit := d.ctEdit.hwnd
	d.ctEdit.key, d.ctEdit.row = fmt.Sprintf("trg:%d:body", idx), idx
	d.ctEditBody = true
	d.ctActiveCell = "body"
	ctSetText(edit, s.ct.Triggers[idx].Body)
	d.applyFlatEditFont(edit, flatEditCode)
	area := box(d.ctPage.grid.Left+d.px(40), d.ctPage.grid.Top+d.px(40),
		d.ctPage.grid.Right-d.ctPage.grid.Left-d.px(80), d.px(220))
	wapi.MoveWindow(edit, area.Left, area.Top, area.Right-area.Left, area.Bottom-area.Top, true)
	showWindowNative.Call(edit, 5)
	d.invalidate()
	wapi.SetFocus(edit)
}
