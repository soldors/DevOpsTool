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
	label     string
	meta      string
	detail    string
	comment   string
	qualifier string
	table     string
	schema    string
	kind      sqltext.CompletionKind
	matchAt   int
	matchLn   int
}

type completionPopup struct {
	shadow         uintptr
	hwnd           uintptr
	open           bool
	rows           []compRow
	sel            int
	hover          int
	scroll         int
	dragging       bool
	dragStartY     int32
	dragScrollBase int
	rect           wapi.RECT
	rowRects       []wapi.RECT
}

var (
	compClassOnce sync.Once
	compClassOK   bool
	compClassName = "OpsToolCompletionPopupV12"
	compOwners    sync.Map
	compRegister  = user32.NewProc("RegisterClassExW")
	compDestroy   = user32.NewProc("DestroyWindow")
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
			HbrBackground: 0,      // 禁止系统背景刷在首帧预涂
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
	if item.Kind == sqltext.CompletionSnippet {
		label = "[片段] " + label
	}
	row := compRow{label: label, meta: cleanCompletionMeta(item), kind: item.Kind,
		detail: strings.TrimSpace(item.Detail), comment: strings.TrimSpace(item.Comment),
		qualifier: item.Qualifier, table: item.Table, schema: item.Schema}
	if ranges := computeMatchRanges(label, prefix); len(ranges) > 0 {
		row.matchAt, row.matchLn = ranges[0][0], ranges[0][1]-ranges[0][0]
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
	pad := d.px(3)
	width := d.px(300)
	for _, r := range rows {
		w := d.px(4+8+16+8) + textWidth(dc, d.painter.tableMono, r.label) + d.px(16) +
			textWidth(dc, d.painter.status, r.meta) + d.px(10) + d.px(8)
		width = max(width, min(d.px(480), w))
	}
	height := pad*2 + int32(visibleRows)*rowH
	if detailVisible {
		height += d.px(25)
	}
	releaseDCW.Call(d.hwnd, dc)
	// 卡片左缘贴近词首（徽章在卡片内左侧缩进），避免整体压到行号槽。
	x := wordScreenX - d.px(2)
	if editorLeft != 0 && x < editorLeft+d.px(4) {
		x = editorLeft + d.px(4)
	}
	y := wordScreenY + lineH + d.px(2)
	work := d.workAreaAtPoint(x, y)
	if y+height > work.Bottom-d.px(4) {
		y = wordScreenY - height - d.px(2)
	}
	if x+width > work.Right-d.px(4) {
		x = work.Right - d.px(4) - width
	}
	x = max(work.Left+d.px(4), x)
	y = max(work.Top+d.px(4), y)
	if d.completionPopup.hwnd != 0 && d.completionPopup.open {
		// 已打开：仅移动/更新内容，避免重建闪烁。
		cp := &d.completionPopup
		var old wapi.RECT
		wapi.GetWindowRect(cp.hwnd, &old)
		cp.rows = rows
		if cp.sel >= len(rows) {
			cp.sel = len(rows) - 1
		}
		cp.scroll = max(0, min(max(0, len(rows)-8), cp.scroll))
		compSetWindowPos.Call(cp.hwnd, 0, uintptr(x), uintptr(y), uintptr(width), uintptr(height),
			0x0010|0x0004) // SWP_NOACTIVATE | SWP_NOZORDER
		if old != box(x, y, width, height) {
			cp.rect = box(0, 0, width, height)
			applyPopupRegion(cp.hwnd, width, height, d.px(RadiusMenu))
			if cp.shadow != 0 {
				destroyWindowW.Call(cp.shadow)
			}
			cp.shadow = d.showMenuShadow(cp.hwnd)
		}
		invalidatePopup(cp.hwnd, nil)
		return
	}
	// WS_EX_NOACTIVATE|TOOLWINDOW|TOPMOST
	hwnd := wapi.CreateWindowEx(0x08000000|0x00000080, compClassName, "",
		0x80000000|0x04000000, x, y, width, height, d.hwnd, 0, d.instance, 0)
	if hwnd == 0 {
		return
	}
	d.completionPopup = completionPopup{hwnd: hwnd, open: true, rows: rows, sel: 0, hover: -1,
		rect: box(0, 0, width, height)}
	compOwners.Store(hwnd, d)
	disableWindowTransitions(hwnd)
	applyPopupRegion(hwnd, width, height, d.px(8))
	preRendered := popupRenderOffscreen(hwnd, width, height, func(mem uintptr) { d.paintCompletionPopup(mem) })
	popupShowFirstFrame(hwnd, x, y, width, height, preRendered, false)
	d.completionPopup.shadow = d.showMenuShadow(hwnd)
}

func (d *nativeWindow) closeCompletionPopup() {
	if d.completionPopup.hwnd != 0 {
		hwnd := d.completionPopup.hwnd
		if sh := d.completionPopup.shadow; sh != 0 {
			destroyWindowW.Call(sh)
		}
		d.completionPopup = completionPopup{}
		compOwners.Delete(hwnd)
		showWindowNative.Call(hwnd, 0) // 先隐藏，避免换肤时残留旧主题帧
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
		listRight -= px(10) // 预留细滚动条轨道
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
		contentW := listRight - tx
		metaW := textWidth(dc, p.status, row.meta)
		// 常规长度完整展示；仅当主词+元信息超出内容宽时才按 38% 收缩。
		if textWidth(dc, p.tableMono, row.label)+px(16)+metaW > contentW && metaW > contentW*38/100 {
			metaW = contentW * 38 / 100
		}
		metaLeft := listRight - metaW
		if row.meta != "" {
			p.textRight(dc, box(max(tx, metaLeft), r.Top, listRight-max(tx, metaLeft), rowH), p.status, pal.Text3, truncateStrText(dc, p.status, row.meta, metaW))
		}
		// 主词最大宽度：为元信息留出 16px 安全间隙，禁止叠字。
		maxMainW := metaLeft - tx - px(16)
		if maxMainW < px(24) {
			maxMainW = px(24)
		}
		ink := pal.Text
		x := tx
		// 逐字符绘制以支持命中高亮 + 超长省略。
		truncated := false
		ellipsisW := textWidth(dc, p.tableMono, "…")
		runes := []rune(row.label)
		for ri, ch := range runes {
			font := p.tableMono
			color := ink
			if row.matchLn > 0 && ri >= row.matchAt && ri < row.matchAt+row.matchLn {
				font, color = p.codeBold, pal.Accent
			}
			w := textWidth(dc, font, string(ch))
			if x-tx+w > maxMainW-ellipsisW && ri < len(runes)-1 {
				truncated = true
				break
			}
			p.textLeft(dc, box(x, r.Top, w+px(2), rowH), font, color, string(ch))
			x += w
		}
		if truncated {
			p.textLeft(dc, box(x, r.Top, ellipsisW+px(2), rowH), p.tableMono, ink, "…")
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
	if len(cp.rows) > 0 && cp.sel >= 0 && cp.sel < len(cp.rows) {
		row := cp.rows[cp.sel]
		detail := ""
		switch row.kind {
		case sqltext.CompletionColumn:
			qualified := row.table
			if row.schema != "" && qualified != "" {
				qualified = row.schema + "." + qualified
			}
			if qualified == "" {
				qualified = row.label
			}
			if row.comment != "" {
				detail = qualified + " · " + row.comment
			} else {
				detail = qualified
			}
		case sqltext.CompletionTable:
			path := row.label
			if row.meta != "" && !strings.ContainsAny(row.meta, " ") {
				path = row.meta + "." + row.label
			}
			detail = path
			if row.comment != "" {
				detail += " · " + row.comment
			}
		case sqltext.CompletionFunction, sqltext.CompletionProcedure:
			schema := row.schema
			if schema == "" && row.detail != "" && !strings.ContainsAny(row.detail, " ·") {
				schema = row.detail
			}
			qualified := row.label
			if schema != "" {
				qualified = schema + "." + row.label
			}
			detail = qualified
			if row.comment != "" {
				detail += " · " + row.comment
			}
		}
		if detail != "" {
			bar := box(cp.rect.Left, cp.rect.Bottom-px(25), cp.rect.Right-cp.rect.Left, px(25))
			aaFillRoundRect(dc, p, bar, px(0), pal.Surface2)
			p.hLine(dc, bar.Left, bar.Top, bar.Right-bar.Left, pal.Border)
			p.textLeft(dc, box(bar.Left+px(10), bar.Top, bar.Right-bar.Left-px(150), bar.Bottom-bar.Top), p.status, pal.Text2, detail)
			p.textRight(dc, box(bar.Left, bar.Top, bar.Right-bar.Left-px(10), bar.Bottom-bar.Top), p.status, pal.Text3, "Tab / Enter 补全")
		}
	}
}
func truncateStrText(dc uintptr, font uintptr, text string, maxW int32) string {
	if maxW <= 0 || text == "" {
		return ""
	}
	if textWidth(dc, font, text) <= maxW {
		return text
	}
	ellipsis := "…"
	ellipsisW := textWidth(dc, font, ellipsis)
	var b []rune
	for _, ch := range text {
		next := string(b) + string(ch)
		if textWidth(dc, font, next)+ellipsisW > maxW {
			break
		}
		b = append(b, ch)
	}
	return string(b) + ellipsis
}

var compSetWindowPos = user32.NewProc("SetWindowPos")

func completionBadgeColors(kind sqltext.CompletionKind, pal wsPalette) (bg, fg uint32) {
	switch kind {
	case sqltext.CompletionColumn:
		return blendColor(pal.Surface, themeCompletionColumn, 0.10), themeCompletionColumn
	case sqltext.CompletionTable:
		// 表标签跟随主题强调色（与连接徽标一致），不再使用写死的品牌色。
		return blendColor(pal.Surface, pal.Accent, 0.10), pal.Accent
	case sqltext.CompletionFunction, sqltext.CompletionProcedure:
		return blendColor(pal.Surface, themeWarningMark, 0.10), themeWarningMark
	case sqltext.CompletionKeyword:
		return pal.AccentSoft, pal.Accent
	case sqltext.CompletionSnippet:
		return blendColor(pal.Surface, themeSyntaxCall, 0.12), themeSyntaxCall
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
	case sqltext.CompletionSnippet:
		return "S"
	}
	return "S"
}

// showCompletionPopup 依据当前建议打开/原地更新候选窗（词首对齐）。
func (d *nativeWindow) showCompletionPopup(v *sqlCompletionView) {
	if v == nil || v.pane == nil || len(v.labels) == 0 {
		d.closeCompletionPopup()
		return
	}
	prefix := ""
	if v.ctx.Start >= 0 && v.ctx.End >= v.ctx.Start && v.ctx.End <= len(v.text) {
		prefix = v.text[v.ctx.Start:v.ctx.End]
	}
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

func (d *nativeWindow) completionNavHandler(kind int) bool {
	cp := &d.completionPopup
	if !cp.open {
		return false
	}
	switch kind {
	case 0x26:
		if cp.sel > 0 {
			cp.sel--
			d.ensureCompletionVisible()
		}
		return true
	case 0x28:
		if cp.sel < len(cp.rows)-1 {
			cp.sel++
			d.ensureCompletionVisible()
		}
		return true
	case 0x21:
		cp.sel = max(0, cp.sel-8)
		d.ensureCompletionVisible()
		return true
	case 0x22:
		cp.sel = min(len(cp.rows)-1, cp.sel+8)
		d.ensureCompletionVisible()
		return true
	case 5:
		d.commitCompletionSelection()
		return true
	case 6:
		d.dismissSQLCompletion()
		return true
	}
	return false
}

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

func compPopupProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var d *nativeWindow
	if v, ok := compOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x0021:
		return 3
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
	case 0x0201: // LBUTTONDOWN：命中滚动条则开始拖拽
		if d != nil {
			cp := &d.completionPopup
			x := int32(int16(lParam & 0xFFFF))
			if len(cp.rows) > 8 && x >= cp.rect.Right-d.px(13) {
				cp.dragging = true
				cp.dragStartY = int32(int16((lParam >> 16) & 0xFFFF))
				cp.dragScrollBase = cp.scroll
				setCapture.Call(hwnd)
				return 0
			}
		}
		return 0
	case 0x0200:
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			if d.completionPopup.dragging {
				cp := &d.completionPopup
				maxScroll := max(0, len(cp.rows)-8)
				trackH := cp.rect.Bottom - d.px(12)
				if trackH > 0 && maxScroll > 0 {
					delta := y - cp.dragStartY
					cp.scroll = max(0, min(maxScroll, cp.dragScrollBase+int(delta)*maxScroll/int(trackH)))
					invalidatePopup(hwnd, nil)
				}
				return 0
			}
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
	case 0x0202:
		if d != nil && d.completionPopup.dragging {
			d.completionPopup.dragging = false
			releaseCapture.Call()
			return 0
		}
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
	case 0x0203:
		if d != nil && d.completionPopup.hover >= 0 {
			d.completionPopup.sel = d.completionPopup.scroll + d.completionPopup.hover
			d.commitCompletionSelection()
		}
		return 0
	case 0x020A:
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

// computeMatchRanges 返回 prefix 在 label 中命中的 rune 区间（大小写不敏感，多处命中）。
func computeMatchRanges(label, prefix string) [][2]int {
	if label == "" || prefix == "" {
		return nil
	}
	lowerLabel := strings.ToLower(label)
	lowerPrefix := strings.ToLower(prefix)
	var out [][2]int
	byteStart := 0
	for {
		at := strings.Index(lowerLabel[byteStart:], lowerPrefix)
		if at < 0 {
			break
		}
		start := byteStart + at
		end := start + len(lowerPrefix)
		out = append(out, [2]int{
			len([]rune(label[:start])),
			len([]rune(label[:end])),
		})
		byteStart = end
		if byteStart >= len(lowerLabel) {
			break
		}
	}
	return out
}
