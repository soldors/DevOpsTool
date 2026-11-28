package main

// sql_completion_popup_windows.go · SQL 补全候选词自定义 GDI+ 弹窗（不抢焦点）。

import (
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"

	"opstool/internal/core/sqltext"
)

type compRow struct {
	label   string
	meta    string
	detail  string
	comment string
	kind    sqltext.CompletionKind
	matchAt int
	matchLn int
}

type completionPopup struct {
	hwnd     uintptr
	open     bool
	rows     []compRow
	sel      int
	hover    int
	scroll   int
	rect     wapi.RECT
	rowRects []wapi.RECT
}

var (
	compClassOnce sync.Once
	compClassOK   bool
	compClassName = "OpsToolCompletionPopupV12"
	compOwners    sync.Map
	compRegister  = user32.NewProc("RegisterClassExW")
	compDestroy   = user32.NewProc("DestroyWindow")
	compShow      = user32.NewProc("ShowWindow")
)

func ensureCompClass(instance uintptr) bool {
	compClassOnce.Do(func() {
		name, err := windows.UTF16PtrFromString(compClassName)
		if err != nil {
			return
		}
		wc := wapi.WNDCLASSEX{
			CbSize:        uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})),
			Style:         0x0008, // CS_DBLCLKS（双击补全）
			LpfnWndProc:   syscall.NewCallback(compPopupProc),
			HInstance:     instance,
			LpszClassName: uintptr(unsafe.Pointer(name)),
		}
		if atom, _, _ := compRegister.Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
			compClassOK = true
		}
	})
	return compClassOK
}

// cleanCompletionMeta 去重并精简右侧元信息。
func cleanCompletionMeta(item sqltext.CompletionItem) string {
	if item.Kind == sqltext.CompletionKeyword {
		return ""
	}
	raw := item.Detail
	parts := []string{}
	seen := map[string]bool{}
	for _, p := range strings.Split(raw, "·") {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		// 去掉与徽章重复的类型名。
		switch p {
		case "列", "关键字", "表 / 视图", "表", "视图", "函数", "存储过程":
			continue
		}
		seen[p] = true
		parts = append(parts, p)
	}
	return strings.Join(parts, " · ")
}

// completionRowFor 生成一行候选（含匹配位置）。
func (d *nativeWindow) completionRowFor(item sqltext.CompletionItem, prefix string) compRow {
	label := item.Name
	if item.Qualifier != "" {
		label = item.Qualifier + "." + item.Name
	}
	row := compRow{label: label, meta: cleanCompletionMeta(item), kind: item.Kind,
		detail: strings.TrimSpace(item.Detail), comment: strings.TrimSpace(item.Comment)}
	lowerLabel := strings.ToLower(label)
	lowerPrefix := strings.ToLower(prefix)
	if lowerPrefix != "" {
		if at := strings.Index(lowerLabel, lowerPrefix); at >= 0 {
			row.matchAt, row.matchLn = at, len(prefix)
		}
	}
	return row
}

// openCompletionPopup 在词首屏幕坐标附近打开候选弹窗。
func (d *nativeWindow) openCompletionPopup(rows []compRow, wordScreenX, wordScreenY, lineH, editorLeft int32, detailVisible bool) {
	if d == nil || d.hwnd == 0 || len(rows) == 0 || !ensureCompClass(d.instance) {
		return
	}
	d.closeCompletionPopup()
	const maxRows = 8
	visibleRows := min(maxRows, len(rows))
	dc, _, _ := getDCW.Call(d.hwnd)
	if dc == 0 {
		return
	}
	rowH := d.px(28)
	pad := d.px(4)
	width := d.px(260)
	for _, r := range rows {
		w := d.px(8+16+8) + textWidth(dc, d.painter.tableMono, r.label) + d.px(16) + textWidth(dc, d.painter.status, r.meta) + d.px(8)
		width = max(width, min(d.px(480), w))
	}
	height := pad*2 + int32(visibleRows)*rowH
	if detailVisible {
		height += d.px(25)
	}
	releaseDCW.Call(d.hwnd, dc)
	x := wordScreenX - d.px(4+8+16+8)
	if editorLeft != 0 && x < editorLeft+d.px(4) {
		x = editorLeft + d.px(4)
	}
	y := wordScreenY + lineH + d.px(3)
	pt := wapi.POINT{X: x, Y: y}
	mon, _, _ := monitorFromPoint.Call(uintptr(unsafe.Pointer(&pt)), 2)
	work := wapi.RECT{Right: 1920, Bottom: 1080}
	if mon != 0 {
		mi := monitorInfoW{CbSize: uint32(unsafe.Sizeof(monitorInfoW{}))}
		if ok, _, _ := getMonitorInfo.Call(mon, uintptr(unsafe.Pointer(&mi))); ok != 0 {
			work = mi.RcWork
		}
	}
	if y+height > work.Bottom-d.px(4) {
		y = wordScreenY - height - d.px(3)
	}
	if x+width > work.Right-d.px(4) {
		x = work.Right - d.px(4) - width
	}
	x = max(work.Left+d.px(4), x)
	y = max(work.Top+d.px(4), y)
	if d.completionPopup.hwnd != 0 && d.completionPopup.open {
		// 已打开：仅移动/更新内容，避免重建闪烁。
		cp := &d.completionPopup
		cp.rows = rows
		if cp.sel >= len(rows) {
			cp.sel = len(rows) - 1
		}
		cp.scroll = max(0, min(max(0, len(rows)-8), cp.scroll))
		compSetWindowPos.Call(cp.hwnd, 0, uintptr(x), uintptr(y), uintptr(width), uintptr(height),
			0x0010|0x0004) // SWP_NOACTIVATE | SWP_NOZORDER
		invalidatePopup(cp.hwnd, nil)
		return
	}
	// WS_EX_NOACTIVATE|TOOLWINDOW|TOPMOST
	hwnd := wapi.CreateWindowEx(0x08000000|0x00000080|0x00000008, compClassName, "",
		0x80000000|0x04000000, x, y, width, height, d.hwnd, 0, d.instance, 0)
	if hwnd == 0 {
		return
	}
	d.completionPopup = completionPopup{hwnd: hwnd, open: true, rows: rows, sel: 0, hover: -1,
		rect: box(0, 0, width, height)}
	compOwners.Store(hwnd, d)
	applyPopupRegion(hwnd, width, height, d.px(8))
	compShow.Call(hwnd, 4 /*SW_SHOWNOACTIVATE*/)
	invalidate(hwnd)
}

func (d *nativeWindow) closeCompletionPopup() {
	if d.completionPopup.hwnd != 0 {
		hwnd := d.completionPopup.hwnd
		d.completionPopup = completionPopup{}
		compOwners.Delete(hwnd)
		compPostMessage.Call(hwnd, 0x0010, 0, 0)
	}
}

var (
	compPostMessage = user32.NewProc("PostMessageW")
	compBeginPaint  = user32.NewProc("BeginPaint")
	compEndPaint    = user32.NewProc("EndPaint")
)

// paintCompletionPopup 绘制候选列表（最多 8 行 + 6px 自绘滚动条）。
func (d *nativeWindow) paintCompletionPopup(dc uintptr) {
	cp := &d.completionPopup
	if !cp.open {
		return
	}
	p, pal, px := d.painter, d.ws(), d.px
	p.fillRect(dc, cp.rect, pal.Surface)
	aaFillRoundRect(dc, p, cp.rect, px(8), pal.Surface)
	aaStrokeRoundRect(dc, p, cp.rect, px(8), pal.Border, 1)
	rowH := px(28)
	cp.rowRects = cp.rowRects[:0]
	overflow := len(cp.rows) > 8
	listRight := cp.rect.Right - px(8)
	if overflow {
		listRight -= px(8)
	}
	visible := min(8, len(cp.rows)-cp.scroll)
	y := px(4)
	for i := 0; i < visible; i++ {
		idx := cp.scroll + i
		row := cp.rows[idx]
		r := box(px(4), y, listRight-px(4), rowH)
		active := idx == cp.sel
		if active {
			aaFillRoundRect(dc, p, r, px(6), pal.AccentSoft)
			aaFillRoundRect(dc, p, box(r.Left, r.Top+px(7), px(3), px(14)), px(2), pal.Accent)
		} else if idx == cp.hover {
			aaFillRoundRect(dc, p, r, px(6), pal.Surface2)
		}
		badge := box(r.Left+px(8), r.Top+(rowH-px(16))/2, px(16), px(16))
		bg, fg := completionBadgeColors(row.kind, pal)
		aaFillRoundRect(dc, p, badge, px(4), bg)
		p.textCenter(dc, badge, p.badge, fg, completionBadgeLetter(row.kind))
		tx := badge.Right + px(8)
		metaW := textWidth(dc, p.status, row.meta)
		nameW := textWidth(dc, p.tableMono, row.label)
		avail := listRight - metaW - px(16) - tx
		if avail < nameW {
			nameW = avail
		}
		before, match, after := row.label, "", ""
		if row.matchLn > 0 && row.matchAt >= 0 && row.matchAt < len(row.label) {
			end := min(len(row.label), row.matchAt+row.matchLn)
			before, match, after = row.label[:row.matchAt], row.label[row.matchAt:end], row.label[end:]
		}
		ink := pal.Text
		x := tx
		draw := func(text string, font uintptr, color uint32) {
			if text == "" {
				return
			}
			w := textWidth(dc, font, text)
			p.textLeft(dc, box(x, r.Top, w+px(2), rowH), font, color, text)
			x += w
		}
		draw(before, p.tableMono, ink)
		draw(match, p.code, pal.Accent)
		draw(after, p.tableMono, ink)
		if row.meta != "" {
			p.textRight(dc, box(tx, r.Top, listRight-tx-px(8), rowH), p.status, pal.Text3, row.meta)
		}
		cp.rowRects = append(cp.rowRects, r)
		y += rowH
	}
	// 自绘滚动条（内容超过 8 行时）。
	if overflow {
		track := box(cp.rect.Right-px(8), px(6), px(6), cp.rect.Bottom-px(12))
		aaFillRoundRect(dc, p, track, px(3), pal.Surface3)
		visibleH := track.Bottom - track.Top
		thumbH := max(px(20), visibleH*8/int32(len(cp.rows)))
		maxScroll := len(cp.rows) - 8
		off := int32(0)
		if maxScroll > 0 {
			off = (visibleH - thumbH) * int32(cp.scroll) / int32(maxScroll)
		}
		thumb := box(track.Left, track.Top+off, px(6), thumbH)
		aaFillRoundRect(dc, p, thumb, px(3), pal.BorderStrong)
	}
	if len(cp.rows) > 0 && cp.sel >= 0 && cp.sel < len(cp.rows) && cp.rows[cp.sel].kind != sqltext.CompletionKeyword {
		bar := box(cp.rect.Left, cp.rect.Bottom-px(25), cp.rect.Right-cp.rect.Left, px(25))
		aaFillRoundRect(dc, p, bar, px(0), pal.Surface2)
		p.hLine(dc, bar.Left, bar.Top, bar.Right-bar.Left, pal.Border)
		row := cp.rows[cp.sel]
		detail := row.comment
		if detail != "" && row.meta != "" {
			detail += " — " + row.meta
		}
		if detail == "" {
			if row.detail != "" {
				detail = row.detail
			} else {
				detail = row.label
			}
		}
		p.textLeft(dc, box(bar.Left+px(10), bar.Top, bar.Right-bar.Left-px(150), bar.Bottom-bar.Top), p.status, pal.Text2, detail)
		p.textRight(dc, box(bar.Left, bar.Top, bar.Right-bar.Left-px(10), bar.Bottom-bar.Top), p.status, pal.Text3, "Tab / Enter 补全")
	}
}
func completionBadgeColors(kind sqltext.CompletionKind, pal wsPalette) (bg, fg uint32) {
	switch kind {
	case sqltext.CompletionColumn:
		return blendColor(pal.Surface, rgb(0x0D, 0x94, 0x88), 0.10), rgb(0x0D, 0x94, 0x88)
	case sqltext.CompletionTable:
		return blendColor(pal.Surface, rgb(0x25, 0x63, 0xEB), 0.10), rgb(0x25, 0x63, 0xEB)
	case sqltext.CompletionFunction, sqltext.CompletionProcedure:
		return blendColor(pal.Surface, rgb(0xD9, 0x77, 0x06), 0.10), rgb(0xD9, 0x77, 0x06)
	case sqltext.CompletionKeyword:
		return pal.AccentSoft, pal.Accent
	}
	return pal.Surface3, pal.Text2
}

func completionBadgeLetter(kind sqltext.CompletionKind) string {
	switch kind {
	case sqltext.CompletionColumn:
		return "C"
	case sqltext.CompletionTable:
		return "T"
	case sqltext.CompletionFunction:
		return "f"
	case sqltext.CompletionKeyword:
		return "K"
	}
	return "S"
}

// compPopupProc 候选窗过程：不抢焦点、NOACTIVATE。
func compPopupProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var d *nativeWindow
	if v, ok := compOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x0021: // WM_MOUSEACTIVATE
		return 3 // MA_NOACTIVATE
	case 0x000F:
		var ps struct {
			Hdc       uintptr
			Erase     int32
			RcPaint   wapi.RECT
			Restore   int32
			IncUpdate int32
			Reserved  [32]byte
		}
		dc, _, _ := compBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if dc != 0 && d != nil {
			w, h := int32(d.completionPopup.rect.Right), int32(d.completionPopup.rect.Bottom)
			popupPaintBuffered(hwnd, dc, w, h, func(mem uintptr) { d.paintCompletionPopup(mem) })
		}
		compEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0200:
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			hover := -1
			for i, r := range d.completionPopup.rowRects {
				if inside(r, x, y) {
					hover = i
					break
				}
			}
			if hover != d.completionPopup.hover {
				d.completionPopup.hover = hover
				invalidatePopup(hwnd, nil)
			}
		}
		return 0
	case 0x0202: // LBUTTONUP：先选中，再次点击已选中项才补全
		if d != nil && d.completionPopup.hover >= 0 {
			cp := &d.completionPopup
			target := cp.scroll + cp.hover
			if target != cp.sel {
				cp.sel = target
				invalidatePopup(hwnd, nil)
			} else {
				d.commitCompletionSelection()
			}
		}
		return 0
	case 0x0203: // LBUTTONDBLCLK：双击直接补全
		if d != nil && d.completionPopup.hover >= 0 {
			d.completionPopup.sel = d.completionPopup.scroll + d.completionPopup.hover
			d.commitCompletionSelection()
		}
		return 0
	case 0x020A: // WHEEL：滚动候选
		if d != nil {
			cp := &d.completionPopup
			delta := int32(int16(uint16(wParam >> 16)))
			maxScroll := max(0, len(cp.rows)-8)
			step := int(delta / 120)
			cp.scroll = max(0, min(maxScroll, cp.scroll-step))
			invalidatePopup(hwnd, nil)
		}
		return 0
	case 0x0002:
		releasePopupBuffer(hwnd)
		return 0
	}
	ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

// showCompletionPopup 依据当前建议打开候选窗（词首对齐）。
func (d *nativeWindow) showCompletionPopup(v *sqlCompletionView) {
	if v == nil || v.pane == nil || len(v.labels) == 0 {
		d.closeCompletionPopup()
		return
	}
	prefix := ""
	if v.ctx.Start >= 0 && v.ctx.End >= v.ctx.Start && v.ctx.End <= len(v.text) {
		prefix = v.text[v.ctx.Start:v.ctx.End]
	}
	// 精确匹配唯一候选时自动收起，避免无意义遮挡。
	if len(v.labels) == 1 {
		exact := v.labels[0]
		if item, ok := v.items[exact]; ok {
			exact = item.Name
		}
		if strings.EqualFold(strings.TrimSpace(exact), prefix) {
			v.pane.EndCustomCompletion()
			d.closeCompletionPopup()
			return
		}
	}
	rows := make([]compRow, 0, len(v.labels))
	for _, label := range v.labels {
		item, ok := v.items[label]
		if !ok {
			continue
		}
		rows = append(rows, d.completionRowFor(item, prefix))
	}
	if len(rows) == 0 {
		d.closeCompletionPopup()
		return
	}
	sx, sy := v.pane.ScreenPointFromPosition(v.ctx.Start)
	lineH := v.pane.LineHeightAtPosition(v.ctx.Start)
	if lineH <= 0 {
		lineH = d.px(21)
	}
	detailVisible := rows[0].kind != sqltext.CompletionKeyword
	editorRect := v.pane.ScreenRect()
	d.openCompletionPopup(rows, sx, sy, lineH, editorRect.Left, detailVisible)
	v.pane.BeginCustomCompletion(d.completionNavHandler)
}

// completionNavHandler 处理候选窗键盘：方向键翻页、Tab/Enter 补全、Esc 关闭。
func (d *nativeWindow) completionNavHandler(kind int) bool {
	cp := &d.completionPopup
	if !cp.open {
		return false
	}
	switch kind {
	case 0x26: // Up
		if cp.sel > 0 {
			cp.sel--
			d.ensureCompletionVisible()
		}
		return true
	case 0x28: // Down
		if cp.sel < len(cp.rows)-1 {
			cp.sel++
			d.ensureCompletionVisible()
		}
		return true
	case 0x21: // PageUp
		cp.sel = max(0, cp.sel-8)
		d.ensureCompletionVisible()
		return true
	case 0x22: // PageDown
		cp.sel = min(len(cp.rows)-1, cp.sel+8)
		d.ensureCompletionVisible()
		return true
	case 5: // Tab / Enter
		d.commitCompletionSelection()
		return true
	case 6: // Esc
		d.dismissSQLCompletion()
		return true
	}
	return false
}

// commitCompletionSelection 用当前选中候选项替换正在输入的单词。
func (d *nativeWindow) commitCompletionSelection() {
	v := d.sqlCompletion.view
	cp := d.completionPopup
	if v == nil || v.pane == nil || !cp.open || cp.sel < 0 || cp.sel >= len(cp.rows) {
		d.dismissSQLCompletion()
		return
	}
	label := cp.rows[cp.sel].label
	item, ok := v.items[label]
	if !ok {
		// 带限定名的候选回退到原标签匹配。
		for _, it := range v.items {
			if it.Qualifier+"."+it.Name == label || it.Name == label {
				item, ok = it, true
				break
			}
		}
	}
	if !ok {
		d.dismissSQLCompletion()
		return
	}
	edit, cursor, follow := sqlCompletionEdit(v.ctx, item, v.text)
	v.pane.ReplaceRange(v.ctx.Start, v.ctx.End, edit)
	v.pane.SetSelection(cursor, cursor)
	d.dismissSQLCompletion()
	if follow {
		d.updateSQLCompletion(v.session, v.pane, false)
	}
}

// ensureCompletionVisible 让选中项保持在 8 行视口内并重绘。
func (d *nativeWindow) ensureCompletionVisible() {
	cp := &d.completionPopup
	if !cp.open {
		return
	}
	if cp.sel < cp.scroll {
		cp.scroll = cp.sel
	}
	if cp.sel >= cp.scroll+8 {
		cp.scroll = cp.sel - 7
	}
	maxScroll := max(0, len(cp.rows)-8)
	cp.scroll = max(0, min(maxScroll, cp.scroll))
	invalidatePopup(cp.hwnd, nil)
}

var compSetWindowPos = user32.NewProc("SetWindowPos")
