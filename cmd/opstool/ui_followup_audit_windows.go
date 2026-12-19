package main

import (
	"github.com/twgh/xcgui/wapi"
)

func (d *nativeWindow) auditRowOpen(h historyEntry) {
	a := &d.app.audit
	a.detailScroll, a.detailTab = 0, 0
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
			if !a.detailOpen && target == -1 && index >= 0 && index < len(a.paintedRows) && sameAudit(a.paintedRows[index], a.detail) {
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

// historySideDetailRect 计算详情面板矩形（右侧整高列，窄窗收窄）。
func historySideDetailRect(r wapi.RECT, px func(int32) int32) wapi.RECT {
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
