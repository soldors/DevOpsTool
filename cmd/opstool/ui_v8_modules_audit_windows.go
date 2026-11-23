package main

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/twgh/xcgui/wapi"
)

func (d *nativeWindow) auditCopySummary() bool {
	a := &d.app.audit
	if d.app.module != moduleAudit || !a.detailOpen {
		return false
	}
	h := a.detail
	// Copy exactly the visible metadata. Old audit data can contain
	// unstructured detail from the original event.
	title := h.title
	if title != "" {
		title = auditDetailPreview(title, 160)
	}
	text := fmt.Sprintf("审计 %s · %s · %s · %s · %s · %d ms",
		auditCopyField(h.time), auditCopyField(h.module), auditCopyField(title),
		auditCopyField(h.target), h.status.label(), h.elapsed.Milliseconds(),
	)
	if clipboardWriter(d.hwnd, text) {
		d.setToast("已复制审计摘要")
		d.invalidate()
		return true
	}
	d.setToast("复制失败：无法写入系统剪贴板")
	d.invalidate()
	return false
}

func auditCopyField(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp) {
			return ' '
		}
		return r
	}, s)
	return orDefault(strings.TrimSpace(s), "—")
}

func (d *nativeWindow) paintAuditCopyButton(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	button := box(r.Right-px(160), r.Top+px(8), px(70), px(26))
	drawSecondaryButton(dc, p, c, button, "复制摘要", true, d.hoverIn(button))
	d.hits.addFocus(button, act("audit-copy-summary", "", 0), "复制审计摘要")
}
