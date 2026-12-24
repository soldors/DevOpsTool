package main

import (
	"fmt"
	"slices"

	"github.com/twgh/xcgui/wapi"
)

func (d *nativeWindow) auditFrame(r wapi.RECT) (side, main wapi.RECT) {
	side, main = r, r
	side.Right = r.Left
	if !d.explorerCollapsed {
		side.Right += min(d.ideBrowserWidth(r, d.app.audit.sideW), max(d.px(sidebarCompact), r.Right-r.Left-d.px(460)))
	}
	main.Left = side.Right
	return
}

func (d *nativeWindow) auditHeight(r wapi.RECT, h int32) int32 {
	if h == 0 {
		h = 216
	}
	return min(d.px(max(150, h)), (r.Bottom-r.Top)*3/5, max(0, r.Bottom-r.Top-d.px(196)))
}

func (d *nativeWindow) resizeAuditDetail(y int32) {
	r := d.layout.workArea
	d.app.audit.detailH = d.unpx(d.auditHeight(r, max(1, d.unpx(r.Bottom-y))))
	d.invalidate()
}

func (d *nativeWindow) paintAudit(dc uintptr, r wapi.RECT) {
	a, p, px := &d.app.audit, d.painter, d.px
	c := p.col()
	side, main := d.auditFrame(r)
	a.sideRect = side
	p.fillRect(dc, main, c.WorkspaceSurface)
	if !blockedRect(side) {
		d.paintAuditSide(dc, side)
	}
	fk := historyFilterKey(a.view, a.moduleFilter, a.statusFilter, a.period, a.minDuration.String(), a.targetFilter, a.search, a.corrFilter, a.sortBy, fmt.Sprint(a.ascending))
	if fk != a.filterKey {
		a.page, a.filterKey = 0, fk
	}
	bounds := main
	bounds.Top += px(80)
	bounds.Bottom -= px(6) + px(34)
	if a.detailOpen {
		bounds.Bottom = main.Bottom - d.auditHeight(main, a.detailH) - px(6) - px(34)
	}
	d.requestAuditWindow(historyVisibleCap(bounds, px(30), d.preferenceRowHeight(tableRowHeight)))
	rows := d.auditRows()
	offset := 0
	if a.disk != nil && a.disk.hits != nil {
		offset = a.disk.offset
	}
	if a.detailOpen && (a.disk == nil || a.disk.hits != nil) {
		i := slices.IndexFunc(rows, func(h historyEntry) bool { return sameAudit(h, a.detail) })
		if i < 0 {
			a.detailOpen, a.restoreFocus = false, true
		} else {
			a.detail = rows[i]
		}
	}
	inner := main
	inner.Left += px(12)
	inner.Right -= px(12)
	d.paintAuditBar(dc, inner, rows)
	inner.Top += px(80)
	inner.Bottom -= px(6)
	a.detailRect = wapi.RECT{}
	if a.detailOpen {
		detail := main
		detail.Top = detail.Bottom - d.auditHeight(main, a.detailH)
		a.detailRect = detail
		inner.Bottom = detail.Top - px(6)
	}
	rh := d.preferenceRowHeight(tableRowHeight)
	_, _, _, _, cap := historyPage(inner, px, rows, a.page, rh)
	if a.restoreFocus {
		for i, h := range rows {
			if sameAudit(h, a.detail) {
				a.page = (offset + i) / cap
				break
			}
		}
	}
	table, visible, page, pages, capacity := historyPage(inner, px, rows, a.page, rh)
	total := a.matchedCount(rows)
	if a.disk != nil {
		if a.disk.hits == nil {
			page = a.page
		} else {
			table = inner
			capacity = historyVisibleCap(table, px(30), rh)
			if total > capacity {
				table.Bottom -= px(34)
				capacity = historyVisibleCap(table, px(30), rh)
			}
			pages = max(1, (total+capacity-1)/capacity)
			page = min(max(0, a.page), pages-1)
			start := page*capacity - offset
			if start < 0 || start > len(rows) {
				visible = nil
			} else {
				visible = rows[start:min(len(rows), start+capacity)]
			}
		}
	}
	a.page, a.lastCap, a.paintedRows = page, capacity, slices.Clone(visible)
	d.paintAuditRows(dc, table, visible)
	if pages > 1 {
		y := inner.Bottom - px(30)
		p.textLeft(dc, box(inner.Left, y, inner.Right-inner.Left-px(150), px(26)), p.status, c.Muted, fmt.Sprintf("共 %d 条 · 第 %d / %d 页", total, page+1, pages))
		for i, name := range []string{"上一页", "下一页"} {
			b := box(inner.Right-px(138-72*int32(i)), y, px(66), px(26))
			ok := i == 0 && page > 0 || i == 1 && page+1 < pages
			d.toolbarAction(dc, b, name, ok, d.hoverIn(b))
			if ok {
				d.hits.addFocus(b, act([]string{"audit-page-prev", "audit-page-next"}[i], "", 0), name)
			}
		}
	}
	if a.detailOpen {
		d.paintAuditDetail(dc, a.detailRect, a.detail)
		y := a.detailRect.Top
		hit := d.ideDividerHitRect(y, main.Left, main.Right, false)
		d.paintIDEDivider(dc, y, main.Left, main.Right, false, d.explorerResizeKind == "audit-split" || d.hoverIn(hit))
		d.hits.add(hit, act("audit-split", "", 0), "拖动调整详情高度")
	}
	if !blockedRect(side) {
		hit := d.ideDividerHitRect(side.Right, side.Top, side.Bottom, true)
		d.paintIDEDivider(dc, side.Right, side.Top, side.Bottom, true, d.explorerResizeKind == "audit-side-resize" || d.hoverIn(hit))
		d.hits.add(hit, act("audit-side-resize", "", 0), "拖动调整审计侧栏")
	}
	d.syncSidebarFilterEdits()
	d.restoreAuditFocus()
}

func (d *nativeWindow) auditButton(dc uintptr, r wapi.RECT, label, kind, value string) {
	d.toolbarAction(dc, r, label, true, d.hoverIn(r))
	d.hits.addFocus(r, act(kind, value, 0), label)
}

// statusPillPrefixWidth returns the non-text horizontal chrome of a status
// pill: left pad + dot + dot gap + right pad + anti-alias/text spacing.
func statusPillPrefixWidth(px func(int32) int32) (leftPad, dotD, dotGap, rightPad, chromeW int32) {
	leftPad, dotD, dotGap, rightPad = px(8), max(4, px(5)), px(5), px(8)
	chromeW = leftPad + dotD + dotGap + rightPad + px(2)
	return
}

// statusPillWidth returns the preferred width of a dotted status pill so
// callers can reserve enough outer container width for the label.
func statusPillWidth(dc uintptr, p nativePainter, label string, px func(int32) int32) int32 {
	if px == nil {
		px = func(v int32) int32 { return v }
	}
	_, _, _, _, chromeW := statusPillPrefixWidth(px)
	return max(px(40), chromeW+textWidth(dc, p.status, label))
}

// drawStatusPill draws a 20px full-round status capsule with a left semantic
// dot and returns the label text rect. The text rect is guaranteed to be at
// least as wide as the measured label whenever the container can fit it.
func drawStatusPill(dc uintptr, p nativePainter, r wapi.RECT, label string, bg, fg uint32, alignRight bool, px func(int32) int32) wapi.RECT {
	if px == nil {
		px = func(v int32) int32 { return v }
	}
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return wapi.RECT{}
	}
	h := min(r.Bottom-r.Top, px(20))
	w := min(r.Right-r.Left, statusPillWidth(dc, p, label, px))
	if h <= 0 || w <= 0 {
		return wapi.RECT{}
	}
	left := (r.Left + r.Right - w) / 2
	if alignRight {
		left = r.Right - w
	}
	badge := box(left, r.Top+(r.Bottom-r.Top-h)/2, w, h)
	aaFillRoundRect(dc, p, badge, h/2, bg)
	leftPad, dotD, dotGap, rightPad, _ := statusPillPrefixWidth(px)
	dotX := badge.Left + leftPad + dotD/2
	aaCircleFill(dc, dotX, (badge.Top+badge.Bottom)/2, max(2, dotD/2)-1, fg)
	textLeft := badge.Left + leftPad + dotD + dotGap
	textW := max(0, badge.Right-rightPad-textLeft)
	textRect := box(textLeft, badge.Top, textW, h)
	if textW > 0 {
		p.textLeft(dc, textRect, p.status, fg, label)
	}
	return textRect
}

// drawPlainPill draws a centered, dot-free capsule for counts, module names
// and environment tags. It returns the inner text area for width checks.
func drawPlainPill(dc uintptr, p nativePainter, r wapi.RECT, label string, bg, fg uint32, px func(int32) int32) wapi.RECT {
	if px == nil {
		px = func(v int32) int32 { return v }
	}
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return wapi.RECT{}
	}
	h := min(r.Bottom-r.Top, px(20))
	w := min(r.Right-r.Left, max(px(30), textWidth(dc, p.status, label)+px(16)))
	if h <= 0 || w <= 0 {
		return wapi.RECT{}
	}
	badge := box((r.Left+r.Right-w)/2, r.Top+(r.Bottom-r.Top-h)/2, w, h)
	aaFillRoundRect(dc, p, badge, h/2, bg)
	p.textCenter(dc, badge, p.status, fg, label)
	return box(badge.Left+px(8), badge.Top, max(0, w-px(16)), h)
}

func (d *nativeWindow) auditStatusBadge(dc uintptr, r wapi.RECT, label string, bg, fg uint32) {
	drawStatusPill(dc, d.painter, r, label, bg, fg, false, d.px)
}

func (d *nativeWindow) auditPlainBadge(dc uintptr, r wapi.RECT, label string, bg, fg uint32) {
	drawPlainPill(dc, d.painter, r, label, bg, fg, d.px)
}

func auditTotals(rows []historyEntry) map[string]int {
	m := map[string]int{}
	for _, h := range rows {
		countAudit(m, h)
	}
	return m
}

// auditSideSelected 判断审计侧栏某一行是否点亮。各行只按自己的筛选字段判定；
// 「全部记录」仅在未叠加模块、状态和链路筛选时独占高亮。
func auditSideSelected(a *auditState, kind, value string) bool {
	switch kind {
	case "view":
		if value == "all" {
			return a.view == "" && (a.moduleFilter == "" || a.moduleFilter == "全部") && a.statusFilter == "" && a.corrFilter == ""
		}
		return a.view == value
	case "module":
		return a.moduleFilter == value
	case "status":
		return a.statusFilter == value
	}
	return false
}

func (d *nativeWindow) paintAuditSide(dc uintptr, r wapi.RECT) {
	a, p, px := &d.app.audit, d.painter, d.px
	c := p.col()
	w := r.Right - r.Left
	x := r.Left + px(12)
	p.fillRect(dc, r, c.SidebarSurface)
	aaFillRoundRect(dc, p, box(x, r.Top+px(14), px(3), px(11)), px(2), c.Accent)
	p.textLeft(dc, box(x+px(10), r.Top, w-px(66), px(40)), p.panelTitle, c.Text, "审计筛选")
	ref := box(r.Right-px(38), r.Top+px(7), px(26), px(26))
	if d.hoverIn(ref) {
		aaFillRoundRect(dc, p, ref, px(5), c.Hover)
	}
	d.drawTracerGlyph(dc, box(ref.Left+px(7), ref.Top+px(7), px(12), px(12)), tracerGlyphRefresh, c.Muted)
	d.hits.addFocus(ref, act("audit-refresh", "", 0), "刷新审计记录")
	p.hLine(dc, r.Left, r.Top+px(40), w, c.SoftBorder)
	d.paintTracerSearch(dc, box(x, r.Top+px(50), w-px(24), px(30)), auditTargetEdit)
	bottom := r.Bottom - px(46)
	p.hLine(dc, r.Left, bottom, w, c.SoftBorder)
	a.anchors[3] = box(x, bottom+px(8), w-px(24), px(30))
	export := a.anchors[3]
	bg, edge := c.Panel, c.BorderStrong
	if d.hoverIn(export) {
		bg, edge = c.Hover, c.Accent
	}
	aaFillRoundRect(dc, p, export, px(RadiusControl), bg)
	p.roundFrame(dc, export, px(RadiusControl), edge, 1)
	caption := "导出脱敏证据…"
	left := export.Left + max(px(4), (export.Right-export.Left-textWidth(dc, p.body, caption)-px(22))/2)
	iconExport(dc, p, box(left, export.Top+px(7), px(16), px(16)), c.Muted)
	p.textLeft(dc, box(left+px(22), export.Top, max(0, export.Right-left-px(24)), px(30)), p.body, c.Text, caption)
	d.hits.addFocus(a.anchors[3], act("audit-export", "", 3), "导出脱敏证据…")
	totals := auditTotals(d.app.history)
	if w := d.app.audit.disk; w != nil && w.all != nil {
		totals = w.all
	}
	top := r.Top + px(86)
	rh, pad, gap := px(buttonHeight), px(SidebarRowPad), px(space4)
	headerH := px(24)
	a.sideMax = max(0, top+9*rh+3*headerH+11*gap-bottom)
	a.sideScroll = min(a.sideMax, max(0, a.sideScroll))
	y := top - a.sideScroll
	for _, item := range []struct{ k, v, label string }{
		{"", "", "视图"}, {"view", "all", "全部记录"}, {"view", "errors", "失败与异常"},
		{"", "", "模块"}, {"module", "SQL", "SQL 查询"}, {"module", "API", "API 请求"}, {"module", "SSH", "SSH 会话"}, {"module", "SFTP", "SFTP 传输"},
		{"", "", "状态"}, {"status", "success", "成功"}, {"status", "failed", "失败"}, {"status", "cancel", "取消 / 超时"}} {
		height := rh
		if item.k == "" {
			height = headerH
		}
		b := box(r.Left+pad, y, w-2*pad, height)
		y += height + gap
		if b.Top < top || b.Bottom > bottom {
			continue
		}
		if item.k == "" {
			p.textLeft(dc, box(x, b.Top, w-px(24), headerH), p.status, c.Muted, item.label)
			continue
		}
		v := item.v
		if auditSideSelected(a, item.k, v) {
			aaFillRoundRect(dc, p, b, px(5), c.Selected)
			aaFillRoundRect(dc, p, box(b.Left, b.Top+px(6), px(3), rh-px(12)), px(1), c.Accent)
		} else if d.hoverIn(b) {
			aaFillRoundRect(dc, p, b, px(5), c.Hover)
		}
		tx := b.Left + px(PaneContentPad)
		if item.k == "status" {
			dot := c.Muted
			if v == "success" {
				dot = c.Success
			} else if v == "failed" {
				dot = c.Danger
			}
			aaCircleFill(dc, tx+px(3), b.Top+rh/2, px(3), dot)
			tx += px(14)
		}
		p.textLeft(dc, box(tx, b.Top, b.Right-tx-px(58), rh), p.body, c.Text, item.label)
		bg, fg := c.Raised, c.Muted
		if (v == "failed" || v == "errors") && totals[v] > 0 {
			bg, fg = c.DangerBg, c.Danger
		}
		d.auditPlainBadge(dc, box(b.Right-px(58), b.Top, px(58), rh), fmt.Sprint(totals[v]), bg, fg)
		d.hits.addFocus(b, act("audit-"+item.k, v, 0), item.label)
	}
}

func (d *nativeWindow) paintAuditBar(dc uintptr, r wapi.RECT, rows []historyEntry) {
	a, p, px := &d.app.audit, d.painter, d.px
	c := p.col()
	w := r.Right - r.Left
	y := r.Top + px(5)
	right := r.Right
	take := func(n int32) wapi.RECT { right -= px(n); b := box(right, y, px(n), px(30)); right -= px(6); return b }
	if w >= px(580) {
		d.auditButton(dc, take(94), "导出 JSONL", "audit-export", "jsonl")
		d.auditButton(dc, take(82), "导出 CSV", "audit-export", "csv")
	} else {
		a.anchors[2] = take(48)
		d.toolbarAction(dc, a.anchors[2], "导出", true, d.hoverIn(a.anchors[2]))
		d.hits.addFocus(a.anchors[2], act("audit-export", "", 2), "导出")
	}
	for i := 1; i >= 0; i-- {
		kind := []string{"audit-period", "audit-duration"}[i]
		b := take(min(100, max(74, (d.unpx(w)-246)/2)))
		a.anchors[i] = b
		for _, opt := range d.auditOptions(kind) {
			if opt.checked {
				drawSelect(dc, p, c, b, opt.title, false, d.hoverIn(b))
				d.hits.addFocus(b, act(kind, "", i), opt.title)
				break
			}
		}
	}
	d.paintTracerSearch(dc, box(r.Left, y, max(1, right-r.Left), px(30)), auditSearchEdit)
	y = r.Top + px(44)
	m := auditTotals(rows)
	if w := d.app.audit.disk; w != nil && w.hits != nil {
		m = w.hits
	}
	aaFillRoundRect(dc, p, box(r.Left, y, w, px(28)), px(5), c.Raised)
	x := r.Left + px(8)
	for i, s := range []string{fmt.Sprintf("共 %d 条 · 成功 %d", m["all"], m["success"]), fmt.Sprintf("失败 %d", m["failed"]), fmt.Sprintf("取消/超时 %d", m["cancel"])} {
		n := textWidth(dc, p.status, s) + px(16)
		if i == 1 {
			// Dotted status capsules need dot/padding chrome beyond the text width.
			n = statusPillWidth(dc, p, s, px) + px(2)
		}
		if x+n > r.Right-px(146) {
			break
		}
		b := box(x, y, n, px(28))
		if i == 1 {
			d.auditStatusBadge(dc, b, s, c.DangerBg, c.Danger)
			d.hits.addFocus(b, act("audit-status", "failed", 0), "仅看失败")
		} else {
			p.textCenter(dc, b, p.status, c.Muted, s)
		}
		x += n
	}
	label := "仅看失败"
	toggle := box(r.Right-px(146), y, px(94), px(28))
	pill := inset(toggle, px(2), px(2))
	bg, fg, edge := c.Panel, c.Text, c.BorderStrong
	if d.hoverIn(toggle) {
		bg, edge = c.Hover, c.Danger
	}
	if a.statusFilter == "failed" {
		label = "取消仅看失败"
		bg, fg, edge = c.DangerBg, c.Danger, c.Danger
		if d.hoverIn(toggle) {
			bg = blendColor(bg, fg, 0.08)
		}
	}
	aaFillRoundRect(dc, p, pill, px(12), bg)
	p.roundFrame(dc, pill, px(12), edge, 1)
	p.textCenter(dc, pill, p.status, fg, label)
	d.hits.addFocus(toggle, act("audit-status", "failed", 0), label)
	if a.search != "" || a.targetFilter != "" || a.view != "" || a.moduleFilter != "" && a.moduleFilter != "全部" || a.statusFilter != "" || a.period != "" || a.minDuration != 0 || a.corrFilter != "" {
		d.auditButton(dc, box(r.Right-px(52), y, px(52), px(28)), "重置", "audit-reset", "")
	}
}
