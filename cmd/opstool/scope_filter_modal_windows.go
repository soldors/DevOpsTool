package main

// scope_filter_modal_windows.go · 作用域筛选弹窗的布局、绘制与交互。

import (
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

// scopeFilterLayout 记录绘制命中区。
type scopeFilterLayout struct {
	headerH, footerH int32
	bodyRect         wapi.RECT
	search           wapi.RECT
	match            wapi.RECT
	chips            []wapi.RECT
	list             wapi.RECT
	items            []wapi.RECT
	itemIdx          []int
	btnLocate        wapi.RECT
	btnPreview       wapi.RECT
	btnDDL           wapi.RECT
	btnClose         wapi.RECT
	scrollY          int32
}

func (d *nativeWindow) scopeFilterLayoutOf() *scopeFilterLayout {
	if d.modal.scopeLayout == nil {
		d.modal.scopeLayout = &scopeFilterLayout{}
	}
	return d.modal.scopeLayout
}

// scopeFilterLayout 计算三段结构与各控件矩形。
func (d *nativeWindow) scopeFilterLayoutCalc(l *scopeFilterLayout) {
	m := &d.modal
	ph := d.px
	header, footer := ph(64), ph(64)
	l.headerH, l.footerH = header, footer
	l.bodyRect = box(0, header, m.width, m.height-header-footer)
	l.scrollY = m.scopeFilter.scrollY

	curY := header + ph(12) - l.scrollY
	l.search = box(ph(24), curY, m.width-ph(24)-ph(24)-ph(120), ph(32))
	l.match = box(m.width-ph(24)-ph(120), curY+ph(6), ph(112), ph(20))
	curY = l.search.Bottom + ph(10)

	// 类型胶囊。
	n := int32(len(scopeFilterKindLabels))
	gap := ph(6)
	chipW := (m.width - ph(48) - gap*(n-1)) / n
	l.chips = l.chips[:0]
	for i := int32(0); i < n; i++ {
		l.chips = append(l.chips, box(ph(24)+i*(chipW+gap), curY, chipW, ph(28)))
	}
	curY += ph(28) + ph(10)

	// 列表视口。
	l.list = box(ph(24), curY, m.width-ph(48), l.bodyRect.Bottom-ph(8)-curY)
	if l.list.Bottom < l.list.Top {
		l.list = wapi.RECT{Left: l.list.Left, Top: l.list.Top, Right: l.list.Right, Bottom: l.list.Top}
	}
}

// paintScopeFilter 绘制作用域筛选弹窗。
func (d *nativeWindow) paintScopeFilter(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	m := &d.modal
	st := m.scopeFilter
	if st == nil {
		return
	}
	l := d.scopeFilterLayoutOf()
	d.scopeFilterLayoutCalc(l)
	d.layoutFlatSingleLineEdit(m.edit, l.search, flatEditUI, 0)

	// Header：标题 + 作用域胶囊。
	titleRect := box(px(24), px(16), px(120), px(30))
	p.textLeft(dc, titleRect, p.panelTitle, pal.Text, "筛选对象")
	titleRight := titleRect.Left + textWidth(dc, p.panelTitle, "筛选对象")
	label := scopeFilterScopeLabel(st)
	if label != "" {
		w := min(textWidth(dc, p.status, label)+px(20), r.Right-px(80)-px(10)-titleRight)
		if w > px(60) {
			d.paintProcPill(dc, box(titleRight+px(10), px(20), w, px(24)), label, pal.Text2, pal)
		}
	}
	drawCrispHLine(p, dc, px(20), l.headerH, r.Right-px(20), pal.Border)

	saved := clipToRect(dc, l.bodyRect)
	// 搜索框外壳。
	d.paintModalFieldShell(dc, l.search, true, px)
	p.textRight(dc, l.match, p.status, pal.Text3, scopeFilterMatchLabel(st))

	// 类型胶囊。
	for i, chip := range l.chips {
		active := st.kindIdx == i
		if active {
			aaFillRoundRect(dc, p, chip, px(7), pal.AccentSoft)
			aaStrokeRoundRect(dc, p, chip, px(7), blendColor(pal.AccentSoft, pal.Accent, 0.5), 1)
			p.textCenter(dc, chip, p.status, pal.AccentText, scopeFilterKindLabels[i])
		} else {
			if d.hoverIn(chip) {
				aaFillRoundRect(dc, p, chip, px(7), pal.Surface3)
			}
			aaStrokeRoundRect(dc, p, chip, px(7), pal.Border, 1)
			p.textCenter(dc, chip, p.status, pal.Text2, scopeFilterKindLabels[i])
		}
	}

	// 列表（虚拟滚动：只绘制视口内可见行）。
	aaFillRoundRect(dc, p, l.list, px(8), pal.Surface2)
	aaStrokeRoundRect(dc, p, l.list, px(8), pal.Border, 1)
	rowH := px(30)
	l.items = l.items[:0]
	l.itemIdx = l.itemIdx[:0]
	if len(st.matched) == 0 {
		p.textLeft(dc, inset(l.list, px(12), px(14)), p.body, pal.Text3, "当前作用域内没有匹配的对象")
	} else {
		visible := int((l.list.Bottom - l.list.Top - px(8)) / rowH)
		top := st.sel - visible/2
		if top < 0 {
			top = 0
		}
		if top+visible > len(st.matched) {
			top = max(0, len(st.matched)-visible)
		}
		for i := 0; i < visible && top+i < len(st.matched); i++ {
			idx := top + i
			it := st.all[st.matched[idx]]
			row := box(l.list.Left+px(4), l.list.Top+px(4)+int32(i)*rowH, l.list.Right-l.list.Left-px(8), rowH)
			if idx == st.sel {
				aaFillRoundRect(dc, p, row, px(5), pal.AccentSoft)
			} else if d.hoverIn(row) {
				aaFillRoundRect(dc, p, row, px(5), pal.Surface3)
			}
			icon := box(row.Left+px(8), row.Top+(rowH-px(14))/2, px(14), px(14))
			d.paintScopeKindIcon(dc, icon, it.kind, pal)
			nameX := icon.Right + px(8)
			p.textLeft(dc, box(nameX, row.Top, px(240), rowH), p.body, pal.Text, it.name)
			if it.schema != "" {
				p.textLeft(dc, box(nameX+px(248), row.Top, px(120), rowH), p.status, pal.Text3, it.schema)
			}
			if it.detail != "" {
				p.textRight(dc, box(row.Right-px(8)-px(200), row.Top, px(200), rowH), p.status, pal.Text3, it.detail)
			}
			l.items = append(l.items, row)
			l.itemIdx = append(l.itemIdx, idx)
		}
	}
	restoreClip(dc, saved)

	// Footer：左「定位对象 / 预览前 100 行 / 查看 DDL」，右「关闭」。
	footerTop := m.height - l.footerH
	drawCrispHLine(p, dc, 0, footerTop, r.Right, pal.Border)
	btnY := footerTop + (l.footerH-px(32))/2
	cur, hasCur := d.scopeFilterCurrent()
	_ = cur
	l.btnClose = box(r.Right-px(24)-px(84), btnY, px(84), px(32))
	l.btnDDL = box(l.btnClose.Left-px(8)-px(96), btnY, px(96), px(32))
	l.btnPreview = box(l.btnDDL.Left-px(8)-px(120), btnY, px(120), px(32))
	l.btnLocate = box(px(24), btnY, px(96), px(32))
	d.paintProcOutline(dc, l.btnLocate, "定位对象", pal)
	d.paintProcOutline(dc, l.btnPreview, "预览前 100 行", pal)
	d.paintProcOutline(dc, l.btnDDL, "查看 DDL", pal)
	d.paintProcOutline(dc, l.btnClose, "关闭", pal)
	// 不可用状态用更淡的字色覆盖一次（保持按钮位置稳定）。
	if !hasCur {
		p.textCenter(dc, l.btnLocate, p.bodyStrong, pal.Disabled, "定位对象")
		p.textCenter(dc, l.btnPreview, p.bodyStrong, pal.Disabled, "预览前 100 行")
		p.textCenter(dc, l.btnDDL, p.bodyStrong, pal.Disabled, "查看 DDL")
	}
}

// paintScopeKindIcon 用简单的几何图标区分对象类型。
func (d *nativeWindow) paintScopeKindIcon(dc uintptr, r wapi.RECT, kind browse.ExplorerKind, pal wsPalette) {
	p := d.painter
	ink := pal.Text3
	switch kind {
	case browse.ExplorerTable, browse.ExplorerPartition:
		ink = pal.Accent
		p.roundFrame(dc, r, d.px(2), ink, 1)
		p.hLine(dc, r.Left, r.Top+d.px(4), r.Right-r.Left, ink)
	case browse.ExplorerView:
		ink = pal.Cyan
		p.roundFrame(dc, r, d.px(2), ink, 1)
		p.hLine(dc, r.Left+d.px(3), r.Top+d.px(5), r.Right-r.Left-d.px(6), ink)
	case browse.ExplorerProcedure, browse.ExplorerFunction:
		ink = pal.Green
		aaCircleStroke(dc, (r.Left+r.Right)/2, (r.Top+r.Bottom)/2, d.px(6), ink, 1.2)
	default:
		p.roundFrame(dc, r, d.px(2), ink, 1)
	}
}

// scopeModalClick 处理作用域筛选弹窗点击。
func (d *nativeWindow) scopeModalClick(x, y int32) bool {
	l := d.scopeFilterLayoutOf()
	st := d.modal.scopeFilter
	if st == nil {
		return false
	}
	for i, r := range l.chips {
		if inside(r, x, y) {
			st.kindIdx = i
			st.sel = -1
			d.scopeFilterApply()
			invalidatePopup(d.modal.hwnd, nil)
			return true
		}
	}
	for i, r := range l.items {
		if inside(r, x, y) && i < len(l.itemIdx) {
			st.sel = l.itemIdx[i]
			invalidatePopup(d.modal.hwnd, nil)
			return true
		}
	}
	switch {
	case inside(l.btnLocate, x, y):
		if it, ok := d.scopeFilterCurrent(); ok {
			d.closeAndLocateScopeItem(it)
		}
		return true
	case inside(l.btnPreview, x, y):
		d.scopeFilterPreview()
		return true
	case inside(l.btnDDL, x, y):
		d.scopeFilterDDL()
		return true
	case inside(l.btnClose, x, y):
		d.closeModal()
		return true
	}
	return false
}

// scopeModalKey 处理键盘：↑/↓ 选择、Enter 定位、Esc 关闭、字符输入到搜索框。
func (d *nativeWindow) scopeModalKey(wParam uintptr) bool {
	st := d.modal.scopeFilter
	if st == nil {
		return false
	}
	switch wParam {
	case vkEscape:
		d.closeModal()
		return true
	case 0x28: // Down
		if len(st.matched) > 0 {
			st.sel = (st.sel + 1) % len(st.matched)
			invalidatePopup(d.modal.hwnd, nil)
		}
		return true
	case 0x26: // Up
		if len(st.matched) > 0 {
			st.sel = (st.sel - 1 + len(st.matched)) % len(st.matched)
			invalidatePopup(d.modal.hwnd, nil)
		}
		return true
	case vkReturn:
		if it, ok := d.scopeFilterCurrent(); ok {
			d.closeAndLocateScopeItem(it)
		}
		return true
	}
	return false
}

// scopeModalChar 把字符输入进搜索框。
func (d *nativeWindow) scopeModalChar(wParam uintptr) bool {
	st := d.modal.scopeFilter
	if st == nil {
		return false
	}
	switch {
	case wParam == 0x08:
		if st.filter != "" {
			r := []rune(st.filter)
			st.filter = string(r[:len(r)-1])
		}
	case wParam >= 0x20:
		st.filter += string(rune(wParam))
	default:
		return false
	}
	if d.modal.edit != 0 {
		wapi.SendMessageW(d.modal.edit, 0x000C, 0, uintptr(uintptr(unsafe.Pointer(mustUTF16(st.filter)))))
	}
	st.sel = -1
	d.scopeFilterApply()
	invalidatePopup(d.modal.hwnd, nil)
	return true
}

// scopeFilterPreviewSQL 生成"预览前 100 行"的方言化 SQL。
// 统一走 explorerDialectSelect → sqlident.PreviewSQL，禁止此处再硬编码
// LIMIT / TOP / OFFSET-FETCH 等旁路分支（Oracle 11g 只认 ROWNUM）。
func (d *nativeWindow) scopeFilterPreviewSQL(assetID string, it scopeFilterItem, schema, db string) string {
	s := d.app.currentSession()
	var node *explorerNode
	if s != nil && it.nodeID != "" {
		node = s.explorer.nodes[it.nodeID]
	}
	if node == nil {
		node = &explorerNode{asset: assetID, id: it.nodeID, label: it.name,
			entry: browse.ExplorerEntry{Kind: it.kind, Name: it.name, Schema: schema, Database: db}}
	}
	return explorerDialectSelect(d.app.assetFor(assetID), node, 100)
}

// scopeFilterPreview 打开「预览前 100 行」草稿（按方言生成：MSSQL→TOP、Oracle→ROWNUM(11g 兼容)、PG/MySQL→LIMIT）。
func (d *nativeWindow) scopeFilterPreview() {
	it, ok := d.scopeFilterCurrent()
	if !ok {
		return
	}
	if it.kind != browse.ExplorerTable && it.kind != browse.ExplorerView && it.kind != browse.ExplorerPartition {
		d.setToast("仅表/视图支持预览")
		return
	}
	st := d.modal.scopeFilter
	asset, db, schema, name := st.connID, st.database, it.schema, it.name
	sqlText := d.scopeFilterPreviewSQL(asset, it, schema, db)
	d.closeModal()
	d.newExplorerQuery(asset, db, "预览 "+name, sqlText)
	d.runCurrent()
}

// scopeFilterDDL 查看所选对象的 DDL/源码。
func (d *nativeWindow) scopeFilterDDL() {
	it, ok := d.scopeFilterCurrent()
	if !ok {
		return
	}
	s := d.app.currentSession()
	if s == nil {
		return
	}
	node := s.explorer.nodes[it.nodeID]
	if node == nil {
		// 目录刚拉回、树里还没展开的对象：按 (conn, db, schema, name, kind)
		// 构造临时节点直接读源码，而不是报"对象已不在树中"。
		node = d.scopeFallbackNode(it)
		if node == nil {
			d.setToast("对象已不在树中")
			return
		}
		d.closeModal()
		d.loadExplorer(s, node, 0, "source")
		return
	}
	d.closeModal()
	d.loadExplorer(s, node, 0, "source")
}

// scopeFallbackNode 为"树中尚未展开"的目录命中项构造临时节点。
func (d *nativeWindow) scopeFallbackNode(it scopeFilterItem) *explorerNode {
	st := d.modal.scopeFilter
	if st == nil {
		return nil
	}
	db := firstNonEmpty(it.database, st.database)
	id := "scope:" + st.connID + ":" + db + ":" + it.schema + ":" + it.name + ":" + string(it.kind)
	return &explorerNode{
		id: id, asset: st.connID, label: it.name, loaded: true,
		entry: browse.ExplorerEntry{
			Kind: it.kind, Name: it.name, Schema: it.schema, Database: db, Detail: it.detail,
		},
		request: browse.ExplorerRequest{
			Kind:   it.kind,
			Parent: browse.ExplorerEntry{Database: db, Schema: it.schema, Kind: browse.ExplorerSchema, Name: it.schema},
		},
	}
}

// focusExplorerNode 把对象树滚动到目标节点（选中态已在调用方设置）。
func (d *nativeWindow) focusExplorerNode(n *explorerNode) {
	if d == nil || n == nil {
		return
	}
	d.focusAfterPaint = act("explorer-select", n.id, 0)
	d.invalidate()
}

// qualifiedForDialect 生成方言安全的限定名（预览草稿用）。
func qualifiedForDialect(d *nativeWindow, assetID, schema, name string) string {
	// 用归一化后的驱动做方言选择：显示标签（"SQL Server"）不能直接当 dialect 用。
	dialect := string(driverFromLabel(driverFromLabelForScope(d, assetID)))
	if dialect == "" {
		dialect = string(core.DriverPostgres)
	}
	return sqlident.QuoteQualified(dialect, schema, name)
}
