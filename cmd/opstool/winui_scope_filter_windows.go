package main

// winui_scope_filter_windows.go · 「在此库 / 此架构筛选对象」WinUI 视图。
// 作用域在触发时冻结；列表只按当前作用域过滤，不触碰 sidebarFilter。
// 多选仅改变列表选中状态（稳定对象键）；定位/预览/DDL 始终只作用于单一当前项。

import (
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
)

const (
	scopeFilterLocateCmd host.CommandID = iota + 1
	scopeFilterPreviewCmd
	scopeFilterDDLCmd
	scopeFilterCloseCmd
	scopeFilterItemCmd
	scopeFilterEnterCmd
)

const scopeFilterKindBase host.CommandID = 20

var scopeFilterModalSeq uint64

type scopeFilterUI struct {
	d      *nativeWindow
	win    *host.Window
	search host.Edit

	rowH    int32
	visible int

	list         gfx.Rect
	searchR      gfx.Rect
	matchR       gfx.Rect
	chipRects    []gfx.Rect
	rowRects     []gfx.Rect
	rowKeys      []string
	rowWidgetIDs map[host.WidgetID]string
	btnLocate    gfx.Rect
	btnPreview   gfx.Rect
	btnDDL       gfx.Rect
	btnClose     gfx.Rect
	footerTop    int32
}

func (ui *scopeFilterUI) refresh() {
	if ui != nil && ui.win != nil {
		ui.win.Invalidate()
	}
}

func (st *scopeFilterState) itemKey(it scopeFilterItem) string {
	db := firstNonEmpty(it.database, st.database)
	return strings.ToLower(strings.TrimSpace(st.connID)) + "\x00" +
		strings.ToLower(strings.TrimSpace(db)) + "\x00" +
		strings.ToLower(strings.TrimSpace(it.schema)) + "\x00" +
		strings.ToLower(strings.TrimSpace(it.name)) + "\x00" +
		string(it.kind)
}

func scopeFilterKeyHash(key string) uint64 {
	h := uint64(14695981039346656037)
	for i := 0; i < len(key); i++ {
		h ^= uint64(key[i])
		h *= 1099511628211
	}
	return h
}

func (st *scopeFilterState) indexOfKey(key string) int {
	if key == "" {
		return -1
	}
	for pos, mi := range st.matched {
		if mi >= 0 && mi < len(st.all) && st.itemKey(st.all[mi]) == key {
			return pos
		}
	}
	return -1
}

func (st *scopeFilterState) currentItem() (scopeFilterItem, bool) {
	if st == nil || st.sel < 0 || st.sel >= len(st.matched) {
		return scopeFilterItem{}, false
	}
	mi := st.matched[st.sel]
	if mi < 0 || mi >= len(st.all) {
		return scopeFilterItem{}, false
	}
	return st.all[mi], true
}

func (st *scopeFilterState) clearSelection() {
	st.sel = -1
	st.activeKey = ""
	st.anchorKey = ""
	if st.selectedKeys != nil {
		clear(st.selectedKeys)
	}
}

func (st *scopeFilterState) selectSingle(idx int) {
	if idx < 0 || idx >= len(st.matched) {
		st.clearSelection()
		return
	}
	mi := st.matched[idx]
	key := st.itemKey(st.all[mi])
	if st.selectedKeys == nil {
		st.selectedKeys = make(map[string]bool)
	} else {
		clear(st.selectedKeys)
	}
	st.selectedKeys[key] = true
	st.sel, st.activeKey, st.anchorKey = idx, key, key
}

// clickIndex applies plain, Ctrl toggle and Shift range semantics to list
// selection only. Selection keys ignore nodeID so catalog merge cannot lose it.
func (st *scopeFilterState) clickIndex(idx int, ctrl, shift bool) {
	if idx < 0 || idx >= len(st.matched) {
		return
	}
	key := st.itemKey(st.all[st.matched[idx]])
	if shift {
		anchor := st.anchorKey
		if anchor == "" {
			if st.sel >= 0 && st.sel < len(st.matched) {
				anchor = st.itemKey(st.all[st.matched[st.sel]])
			}
		}
		anchorIdx := st.indexOfKey(anchor)
		if anchorIdx < 0 {
			st.selectSingle(idx)
			return
		}
		if st.selectedKeys == nil || !ctrl {
			st.selectedKeys = make(map[string]bool)
		}
		lo, hi := min(anchorIdx, idx), max(anchorIdx, idx)
		for j := lo; j <= hi; j++ {
			st.selectedKeys[st.itemKey(st.all[st.matched[j]])] = true
		}
		st.sel, st.activeKey = idx, key
		st.anchorKey = anchor
		return
	}
	if ctrl {
		if st.selectedKeys == nil {
			st.selectedKeys = make(map[string]bool)
		}
		if st.selectedKeys[key] {
			delete(st.selectedKeys, key)
			if st.activeKey == key || st.sel == idx {
				st.sel, st.activeKey = -1, ""
			}
		} else {
			st.selectedKeys[key] = true
			st.sel, st.activeKey = idx, key
		}
		st.anchorKey = key
		return
	}
	st.selectSingle(idx)
}

func (st *scopeFilterState) moveIndex(next int, ctrl, shift bool) {
	if len(st.matched) == 0 {
		return
	}
	if next < 0 {
		next += len(st.matched)
		if next < 0 {
			next = len(st.matched) - 1
		}
	}
	next %= len(st.matched)
	key := st.itemKey(st.all[st.matched[next]])
	if shift {
		anchorIdx := st.indexOfKey(st.anchorKey)
		if anchorIdx < 0 {
			if st.sel >= 0 && st.sel < len(st.matched) {
				anchorIdx = st.sel
				st.anchorKey = st.itemKey(st.all[st.matched[st.sel]])
			} else {
				anchorIdx = next
				st.anchorKey = key
			}
		}
		if st.selectedKeys == nil || !ctrl {
			st.selectedKeys = make(map[string]bool)
		}
		lo, hi := min(anchorIdx, next), max(anchorIdx, next)
		for j := lo; j <= hi; j++ {
			st.selectedKeys[st.itemKey(st.all[st.matched[j]])] = true
		}
		st.sel, st.activeKey = next, key
		return
	}
	if ctrl {
		st.sel, st.activeKey = next, key
		return
	}
	st.selectSingle(next)
}

func (st *scopeFilterState) applyScopeFilter() {
	st.matched = filterScopeItems(st.all, st.filter, st.kindIdx, st.schema)
	if st.activeKey != "" {
		if idx := st.indexOfKey(st.activeKey); idx >= 0 {
			st.sel = idx
		} else {
			st.sel, st.activeKey = -1, ""
		}
	} else if st.sel >= len(st.matched) {
		st.sel = len(st.matched) - 1
	}
	if st.sel < -1 {
		st.sel = -1
	}
	if st.selectedKeys != nil {
		valid := make(map[string]bool, len(st.matched))
		for _, mi := range st.matched {
			if mi >= 0 && mi < len(st.all) {
				valid[st.itemKey(st.all[mi])] = true
			}
		}
		for k := range st.selectedKeys {
			if !valid[k] {
				delete(st.selectedKeys, k)
			}
		}
		if st.anchorKey != "" && !valid[st.anchorKey] {
			st.anchorKey = ""
		}
	}
	if ui := st.ui; ui != nil && ui.visible > 0 {
		if maxScroll := max(0, len(st.matched)-ui.visible); st.scroll.scroll > maxScroll {
			st.scroll.scroll = maxScroll
		}
	}
}

func (st *scopeFilterState) setFilter(text string) bool {
	if st.filter == text {
		return false
	}
	st.filter = text
	if ui := st.ui; ui != nil {
		ui.search.Value = text
	}
	st.resetFilteredList()
	return true
}

func (st *scopeFilterState) setKind(idx int) {
	if idx < 0 || idx >= len(scopeFilterKindLabels) {
		return
	}
	st.kindIdx = idx
	st.resetFilteredList()
}

// User changes start at the first result. Catalog refreshes only clamp the existing position.
func (st *scopeFilterState) resetFilteredList() {
	st.scroll.move(0)
	st.scroll.remainder = 0
	st.clearSelection()
	st.applyScopeFilter()
}

func (st *scopeFilterState) revealIndex(idx int) {
	ui := st.ui
	if ui == nil || idx < 0 || idx >= len(st.matched) {
		return
	}
	visible := ui.visible
	if visible <= 0 {
		visible = max(1, int((ui.list.Bottom-ui.list.Top)/max(int32(1), ui.rowH)))
	}
	if idx < st.scroll.scroll {
		st.scroll.move(idx)
	} else if idx >= st.scroll.scroll+visible {
		st.scroll.move(idx - visible + 1)
	}
}

func (st *scopeFilterState) Wheel(p gfx.Point, delta int) {
	st.scroll.Wheel(p, delta)
}

func (st *scopeFilterState) Drag(_ host.WidgetID, cmd host.CommandID, p gfx.Point, start bool) bool {
	if cmd != dialogScrollCommand {
		return false
	}
	if !st.scroll.Drag(0, cmd, p, start) {
		return false
	}
	if ui := st.ui; ui != nil && ui.win != nil {
		ui.win.Invalidate()
	}
	return true
}

func (st *scopeFilterState) Key(w *host.Window, ev host.KeyEvent) bool {
	switch ev.Key {
	case vkDown, vkUp:
		if len(st.matched) == 0 {
			return true
		}
		delta := 1
		if ev.Key == vkUp {
			delta = -1
		}
		next := st.sel + delta
		if st.sel < 0 {
			if delta > 0 {
				next = 0
			} else {
				next = len(st.matched) - 1
			}
		}
		st.moveIndex(next, ev.Ctrl, ev.Shift)
		st.revealIndex(st.sel)
		return true
	case vkReturn:
		if it, ok := st.currentItem(); ok && st.d != nil && st.d.modal.scopeFilter == st {
			st.d.closeAndLocateScopeItem(it)
		}
		return true
	case vkEscape:
		return false
	}
	return false
}

func scopeFilterKindBadge(kind browse.ExplorerKind) string {
	switch kind {
	case browse.ExplorerTable, browse.ExplorerPartition:
		return "表"
	case browse.ExplorerView:
		return "视"
	case browse.ExplorerProcedure:
		return "过"
	case browse.ExplorerFunction:
		return "函"
	case browse.ExplorerTrigger:
		return "触"
	}
	return "对"
}

func (st *scopeFilterState) Draw(f *host.Frame) {
	ui := st.ui
	if ui == nil {
		return
	}
	if ui.search.Value != st.filter {
		st.setFilter(ui.search.Value)
	}
	b, px, c := f.Bounds, f.Px, f.Theme
	f.Fill(b, c.CardSurface)
	left, right := b.Left+px(24), b.Right-px(24)
	if right < left {
		right = left
	}
	headerH := px(40)
	if label := scopeFilterScopeLabel(st); label != "" {
		font := f.Fonts.Font(gfx.FontSub)
		tw, _ := font.MeasureText(f.DC, label)
		pillW := min(right-left, max(px(60), tw+px(20)))
		pill := gfx.Rect{Left: left, Top: b.Top + px(6), Right: left + pillW, Bottom: b.Top + px(30)}
		widget.Panel(f, pill, px(10), c.Border, c.AccentSoft)
		f.Text(gfx.Rect{Left: pill.Left + px(10), Top: pill.Top, Right: pill.Right - px(6), Bottom: pill.Bottom},
			gfx.FontSub, c.AccentText, label, gfx.AlignLeft)
	}
	f.Fill(gfx.Rect{Left: left, Top: b.Top + headerH, Right: right, Bottom: b.Top + headerH + 1}, c.Border)
	y := b.Top + headerH + px(10)
	room := right - left
	matchW := min(px(124), room/2)
	searchW := max(px(80), room-matchW)
	ui.searchR = gfx.Rect{Left: left, Top: y, Right: left + searchW, Bottom: y + px(32)}
	ui.matchR = gfx.Rect{Left: ui.searchR.Right + px(8), Top: y, Right: right, Bottom: y + px(32)}
	if ui.searchR.Right > ui.searchR.Left {
		_, _ = widget.TextField(f, host.HashID(f.ID(30), 1), &ui.search, ui.searchR)
	}
	f.Text(gfx.Rect{Left: ui.matchR.Left, Top: y, Right: ui.matchR.Right, Bottom: ui.matchR.Bottom},
		gfx.FontSub, c.Muted, scopeFilterMatchLabel(st), gfx.AlignRight)
	y += px(42)

	chipGap := px(6)
	n := int32(len(scopeFilterKindLabels))
	chipW := (room - chipGap*(n-1)) / n
	if chipW < px(30) {
		chipW = px(30)
	}
	ui.chipRects = ui.chipRects[:0]
	for i, label := range scopeFilterKindLabels {
		r := gfx.Rect{Left: left + int32(i)*(chipW+chipGap), Top: y, Right: left + int32(i)*(chipW+chipGap) + chipW, Bottom: y + px(28)}
		style := widget.Style(0)
		if st.kindIdx == i {
			style = widget.Selected
		}
		widget.Button(f, host.HashID(f.ID(30), uint64(40+i)), scopeFilterKindBase+host.CommandID(i), r, label, style)
		ui.chipRects = append(ui.chipRects, r)
	}
	y += px(28) + px(10)

	footerTop := b.Bottom - px(52)
	list := gfx.Rect{Left: left, Top: y, Right: right, Bottom: footerTop - px(8)}
	if list.Bottom < list.Top {
		list.Bottom = list.Top
	}
	widget.Panel(f, list, px(8), c.Border, c.Panel)
	ui.list = list
	ui.footerTop = footerTop
	rowH := px(30)
	ui.rowH = rowH
	inner := gfx.Rect{Left: list.Left + px(4), Top: list.Top + px(4), Right: list.Right - px(14), Bottom: list.Bottom - px(4)}
	if inner.Right < inner.Left {
		inner.Right = inner.Left
	}
	if inner.Bottom < inner.Top {
		inner.Bottom = inner.Top
	}
	st.scroll.layout(f, inner, len(st.matched), rowH)
	ui.visible = st.scroll.visible
	ui.rowRects = ui.rowRects[:0]
	ui.rowKeys = ui.rowKeys[:0]
	if ui.rowWidgetIDs == nil {
		ui.rowWidgetIDs = make(map[host.WidgetID]string)
	} else {
		clear(ui.rowWidgetIDs)
	}
	if len(st.matched) == 0 {
		f.Text(gfx.Rect{Left: list.Left + px(12), Top: list.Top + px(14), Right: list.Right - px(12), Bottom: list.Bottom - px(8)},
			gfx.FontBody, c.Muted, "当前作用域内没有匹配的对象", gfx.AlignLeft)
	} else if inner.Right > inner.Left && inner.Bottom > inner.Top {
		f.WithClip(gfx.Rect{Left: list.Left + 1, Top: list.Top + 1, Right: list.Right - 1, Bottom: list.Bottom - 1}, func() {
			rowScope := host.HashID(f.ID(31), 1)
			for j := 0; j < ui.visible; j++ {
				mi := st.scroll.scroll + j
				if mi < 0 || mi >= len(st.matched) {
					break
				}
				item := st.all[st.matched[mi]]
				key := st.itemKey(item)
				wid := host.HashID(rowScope, scopeFilterKeyHash(key))
				if _, dup := ui.rowWidgetIDs[wid]; dup {
					wid = host.HashID(wid, uint64(mi+1))
				}
				row := gfx.Rect{Left: inner.Left, Top: inner.Top + int32(j)*rowH, Right: inner.Right, Bottom: inner.Top + int32(j+1)*rowH}
				hs := f.Hit(wid, scopeFilterItemCmd, row)
				ui.rowWidgetIDs[wid] = key
				ui.rowRects = append(ui.rowRects, row)
				ui.rowKeys = append(ui.rowKeys, key)
				selected := st.selectedKeys[key]
				active := mi == st.sel
				if selected || active {
					f.Fill(row, c.Selected)
				} else if hs.Pressed {
					f.Fill(row, c.Pressed)
				} else if hs.Hovered {
					f.Fill(row, c.Hover)
				}
				if active {
					f.Fill(gfx.Rect{Left: row.Left, Top: row.Top, Right: row.Left + px(2), Bottom: row.Bottom}, c.Accent)
				}
				icon := gfx.Rect{Left: row.Left + px(8), Top: row.Top + (rowH-px(18))/2, Right: row.Left + px(26), Bottom: row.Top + (rowH+px(18))/2}
				widget.Panel(f, icon, px(4), c.Border, c.AccentSoft)
				f.Text(icon, gfx.FontSub, c.AccentText, scopeFilterKindBadge(item.kind), gfx.AlignCenter)
				avail := row.Right - (icon.Right + px(8)) - px(8)
				nameW := max(px(50), avail*45/100)
				schemaW := max(px(36), min(px(120), avail*22/100))
				nameX := icon.Right + px(8)
				f.Text(gfx.Rect{Left: nameX, Top: row.Top, Right: nameX + nameW, Bottom: row.Bottom},
					gfx.FontBody, c.Text, item.name, gfx.AlignLeft)
				schemaLeft := nameX + nameW + px(6)
				schemaRight := schemaLeft + schemaW
				if item.schema != "" {
					f.Text(gfx.Rect{Left: schemaLeft, Top: row.Top, Right: schemaRight, Bottom: row.Bottom},
						gfx.FontSub, c.Muted, item.schema, gfx.AlignLeft)
				}
				detailRight := row.Right - px(8)
				if selected {
					check := gfx.Rect{Left: row.Right - px(18), Top: row.Top, Right: row.Right - px(4), Bottom: row.Bottom}
					f.Text(check, gfx.FontBody, c.AccentText, "✓", gfx.AlignCenter)
					detailRight = check.Left - px(4)
				}
				detailLeft := max(schemaRight+px(8), detailRight-px(180))
				if item.detail != "" && detailRight-detailLeft >= px(24) {
					f.Text(gfx.Rect{Left: detailLeft, Top: row.Top, Right: detailRight, Bottom: row.Bottom},
						gfx.FontSub, c.Muted, item.detail, gfx.AlignRight)
				}
			}
		})
	}
	f.Fill(gfx.Rect{Left: b.Left, Top: footerTop, Right: b.Right, Bottom: b.Bottom}, c.CardSurface)
	f.Fill(gfx.Rect{Left: left, Top: footerTop, Right: right, Bottom: footerTop + 1}, c.Border)
	btnY := footerTop + (px(52)-px(32))/2
	btnH := px(32)
	gap := px(8)
	desired := []int32{px(96), px(120), px(96), px(84)}
	totalW := desired[0] + desired[1] + desired[2] + desired[3] + 3*gap
	if totalW > room {
		avail := max(int32(0), room-3*gap)
		w := make([]int32, 4)
		for i := range desired {
			w[i] = max(px(32), avail*desired[i]/max(int32(1), desired[0]+desired[1]+desired[2]+desired[3]))
		}
		for i := range desired {
			sum := w[0] + w[1] + w[2] + w[3]
			if sum <= avail {
				w[i] += min(avail-sum, desired[i]-w[i])
			}
		}
		desired = w
	}
	ui.btnLocate = gfx.Rect{Left: left, Top: btnY, Right: left + desired[0], Bottom: btnY + btnH}
	ui.btnPreview = gfx.Rect{Left: ui.btnLocate.Right + gap, Top: btnY, Right: ui.btnLocate.Right + gap + desired[1], Bottom: btnY + btnH}
	ui.btnDDL = gfx.Rect{Left: ui.btnPreview.Right + gap, Top: btnY, Right: ui.btnPreview.Right + gap + desired[2], Bottom: btnY + btnH}
	ui.btnClose = gfx.Rect{Left: right - desired[3], Top: btnY, Right: right, Bottom: btnY + btnH}
	_, hasCur := st.currentItem()
	disabled := widget.Style(0)
	if !hasCur {
		disabled = widget.Disabled
	}
	dialogButton(f, scopeFilterLocateCmd, ui.btnLocate, "定位对象", disabled)
	dialogButton(f, scopeFilterPreviewCmd, ui.btnPreview, "预览前 100 行", disabled)
	dialogButton(f, scopeFilterDDLCmd, ui.btnDDL, "查看 DDL", disabled)
	dialogButton(f, scopeFilterCloseCmd, ui.btnClose, "关闭", 0)
}

func (st *scopeFilterState) Activate(w *host.Window, id host.WidgetID, cmd host.CommandID) {
	d := st.d
	if d == nil || d.modal.scopeFilter != st {
		return
	}
	ui := st.ui
	switch {
	case cmd == scopeFilterCloseCmd:
		d.closeModal()
	case cmd == scopeFilterLocateCmd || cmd == scopeFilterEnterCmd:
		if it, ok := st.currentItem(); ok {
			d.closeAndLocateScopeItem(it)
		}
	case cmd == scopeFilterPreviewCmd:
		d.scopeFilterPreview()
	case cmd == scopeFilterDDLCmd:
		d.scopeFilterDDL()
	case cmd >= scopeFilterKindBase && int(cmd-scopeFilterKindBase) < len(scopeFilterKindLabels):
		st.setKind(int(cmd - scopeFilterKindBase))
		if ui != nil {
			ui.search.RequestFocus()
		}
		w.Invalidate()
	case cmd == scopeFilterItemCmd:
		if ui == nil {
			return
		}
		key, ok := ui.rowWidgetIDs[id]
		if !ok {
			return
		}
		idx := st.indexOfKey(key)
		if idx < 0 {
			return
		}
		a := w.Activation()
		st.clickIndex(idx, a.Ctrl, a.Shift)
		st.revealIndex(st.sel)
		// Return focus to the native search edit so typing and IME composition
		// continue immediately after mouse selection.
		ui.search.RequestFocus()
		w.Invalidate()
	}
}

func scopeFilterHeightDip(d *nativeWindow) int32 {
	const nominal = int32(460)
	if d == nil || d.hwnd == 0 || d.dpi <= 0 {
		return nominal
	}
	var client wapi.RECT
	if !wapi.GetClientRect(d.hwnd, &client) || client.Bottom <= 0 {
		return nominal
	}
	maxH := int32(float64(client.Bottom) * 0.85)
	dip := int32(float64(maxH) * 96 / float64(d.dpi))
	if dip < nominal {
		return max(int32(96), dip)
	}
	return nominal
}

func (d *nativeWindow) invalidateScopeFilter(st *scopeFilterState) {
	if st != nil && st.ui != nil {
		st.ui.refresh()
		return
	}
	if d != nil && d.modal.kind == modalScopeFilter && d.modal.winuiWin != nil && d.modal.scopeFilter == st {
		d.modal.winuiWin.Invalidate()
	}
}

func (d *nativeWindow) openScopeFilterModal(st *scopeFilterState) {
	if d == nil || d.hwnd == 0 || st == nil {
		return
	}
	scopeFilterModalSeq++
	st.modalSeq = scopeFilterModalSeq
	if st.ownerSession == nil {
		st.ownerSession = d.app.currentSession()
	}
	st.loadingCatalog = false
	if st.d == nil {
		st.d = d
	}
	ui := &scopeFilterUI{d: d, rowWidgetIDs: make(map[host.WidgetID]string)}
	st.ui = ui
	ui.search = host.Edit{Value: st.filter, Placeholder: "搜索对象名或 Schema.对象名", Navigate: true, Submit: scopeFilterEnterCmd}
	ui.search.RequestFocus()
	st.applyScopeFilter()
	if !d.openWinUIModal(modalScopeFilter, "筛选对象", 600, scopeFilterHeightDip(d), st, func() {
		if st.ui != nil {
			st.ui.win = nil
			clear(st.ui.rowWidgetIDs)
		}
	}) {
		st.ui = nil
		return
	}
	d.modal.scopeFilter = st
	ui.win = d.modal.winuiWin
}
