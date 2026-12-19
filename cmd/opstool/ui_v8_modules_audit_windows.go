package main

import (
	"fmt"
	"strings"
	"unicode"
)

func (d *nativeWindow) auditCopySummary() bool {
	a := &d.app.audit
	if d.app.module != moduleAudit || !a.detailOpen {
		return false
	}
	return d.copyAuditSummary(a.detail)
}
func (d *nativeWindow) copyAuditSummary(h historyEntry) bool {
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
