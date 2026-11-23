package main

// V808/V806 · 连接表单与审计详情的本线处理器补全（GLM）。

import (
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"
)

// auditCopySummary 复制当前审计详情的已脱敏摘要（G632）。
// 仅复制审计明细中的安全字段（时间/模块/操作/目标/结果/耗时/摘要）；
// 凭据、请求头与原始载荷不在 historyEntry 内（结构边界）。
func (d *nativeWindow) auditCopySummary() bool {
	a := &d.app.audit
	if !a.detailOpen {
		d.setToast("请先打开审计详情")
		d.invalidate()
		return false
	}
	elapsed := "0 ms"
	if a.detail.elapsed > 0 {
		elapsed = formatAuditMs(a.detail.elapsed)
	}
	text := "审计 " + auditDefault(a.detail.time) + " · " + auditDefault(a.detail.module) +
		" · " + auditDefault(a.detail.title) + " · " + auditDefault(a.detail.target) +
		" · " + a.detail.status.label() + " · " + elapsed
	if a.detail.detail != "" {
		text += "\n" + a.detail.detail
	}
	if clipboardWriter(d.hwnd, text) {
		d.setToast("已复制审计摘要（脱敏）")
		d.invalidate()
		return true
	}
	d.setToast("复制失败：无法写入系统剪贴板")
	d.invalidate()
	return false
}

func auditDefault(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

func formatAuditMs(d timeDurationLite) string {
	return fmtMs(int64(d))
}

// timeDurationLite 避免重复导入别名（historyEntry.elapsed 即 time.Duration）。
type timeDurationLite = time.Duration

func fmtMs(ms int64) string {
	return itoa64(ms) + " ms"
}

func itoa64(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		return "-" + string(b)
	}
	return string(b)
}

// paintAuditDetail 复制按钮命中登记（审计详情头部，与关闭并排）。
func (d *nativeWindow) paintAuditCopyButton(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	copyR := box(r.Right-px(160), r.Top+px(8), px(70), px(26))
	drawSecondaryButton(dc, p, c, copyR, "复制摘要", true, d.hoverIn(copyR))
	d.hits.addFocus(copyR, act("audit-copy-summary", "", 0), "复制审计摘要")
	_ = p
	_ = c
	_ = px
}
