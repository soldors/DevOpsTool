package main

import (
	"fmt"

	"github.com/twgh/xcgui/wapi"
)

func (d *nativeWindow) auditRowOpen(h historyEntry) {
	a := &d.app.audit
	a.detail, a.detailOpen, a.restoreFocus = h, true, true
	d.invalidate()
}

// Use the records from the frame that registered the hit. A background event
// can prepend a record between that frame and the click.
func (d *nativeWindow) auditRowOpenByIndex(i int) {
	rows := d.app.audit.paintedRows
	if d.app.module == moduleAudit && i >= 0 && i < len(rows) {
		d.auditRowOpen(rows[i])
	}
}

func (d *nativeWindow) auditDetailClose(restore bool) {
	a := &d.app.audit
	a.detailOpen, a.restoreFocus = false, restore
	d.invalidate()
}

func (d *nativeWindow) restoreAuditFocus() {
	a := &d.app.audit
	if !a.restoreFocus {
		return
	}
	a.restoreFocus = false
	search, target := -1, -1
	n := d.hits.focusCount()
	for i := 0; i < n; i++ {
		hit, _ := d.hits.focusRect(i)
		switch hit.action.kind {
		case "audit-search":
			search = i
		case "audit-detail-close":
			if a.detailOpen {
				target = i
			}
		case "histrow":
			index := hit.action.n
			if !a.detailOpen && target == -1 && index >= 0 && index < len(a.paintedRows) && a.paintedRows[index] == a.detail {
				target = i
			}
		}
	}
	if target < 0 {
		target = search
	}
	d.focusIndex = target
	if !a.detailOpen {
		a.detail = historyEntry{}
	}
}

// auditDetailRect 计算详情面板矩形（右侧整高列，窄窗收窄）。
func auditDetailRect(r wapi.RECT, px func(int32) int32) wapi.RECT {
	w := r.Right - r.Left
	dw := px(320)
	if max := w / 3; dw > max {
		dw = max
	}
	if dw < px(200) {
		dw = px(200)
	}
	return box(r.Right-dw, r.Top, dw, r.Bottom-r.Top)
}

// paintAuditDetail 绘制只读详情面板（浅/深主题共用令牌）。
func (d *nativeWindow) paintAuditDetail(dc uintptr, r wapi.RECT, h historyEntry) {
	p, c, px := d.painter, d.painter.col(), d.px
	p.fillRect(dc, r, c.Rail)
	p.vLine(dc, r.Left, r.Top, r.Bottom-r.Top, c.Border)
	p.textLeft(dc, box(r.Left+px(14), r.Top+px(10), r.Right-r.Left-px(174), px(24)), p.panelTitle, c.Text, "审计详情")
	closeR := box(r.Right-px(84), r.Top+px(8), px(70), px(26))
	drawSecondaryButton(dc, p, c, closeR, "关闭", true, d.hoverIn(closeR))
	d.hits.addFocus(closeR, act("audit-detail-close", "", 0), "关闭审计详情")
	d.paintAuditCopyButton(dc, r)
	p.hLine(dc, r.Left, r.Top+px(40), r.Right-r.Left, c.Border)

	row := func(label, value string, mono bool, y int32) int32 {
		p.textLeft(dc, box(r.Left+px(14), y, px(64), px(24)), p.table, c.Muted, label)
		vc := c.Text
		font := p.table
		if mono {
			font = p.tableMono
		}
		if value == "" {
			value = "—"
			vc = c.DisabledText
		}
		p.textLeft(dc, box(r.Left+px(82), y, r.Right-r.Left-px(96), px(24)), font, vc, value)
		return y + px(28)
	}
	y := r.Top + px(52)
	y = row("时间", h.time, true, y)
	y = row("模块", h.module, false, y)
	title := h.title
	if title != "" {
		title = auditDetailPreview(title, 160)
	}
	y = row("操作", title, false, y)
	y = row("目标", h.target, true, y)
	y = row("结果", h.status.label(), false, y)
	y = row("耗时", fmt.Sprintf("%d ms", h.elapsed.Milliseconds()), true, y)
	if h.rows > 0 {
		row("行数", fmt.Sprint(h.rows), true, y)
	}
}
