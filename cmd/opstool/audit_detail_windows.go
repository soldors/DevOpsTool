package main

import (
	"fmt"
	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core"
	"time"
)

// SQL connections default to testing even when the user never selected an environment.
func auditDetailEnv(h historyEntry) (environment, bool) {
	switch h.env {
	case core.EnvProduction:
		return envProd, true
	case core.EnvTesting:
		return envTest, h.module != "SQL"
	case core.EnvDevelopment:
		return envDev, true
	case core.EnvCustom:
		return envCustom, true
	default:
		return envTest, false
	}
}

func auditStamp(t time.Time, fallback string) string {
	if t.IsZero() {
		return orDefault(fallback, "—")
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

func (d *nativeWindow) paintAuditDetail(dc uintptr, r wapi.RECT, h historyEntry) {
	a, p, px := &d.app.audit, d.painter, d.px
	c := p.col()
	w := r.Right - r.Left
	p.fillRect(dc, r, c.WorkspaceSurface)
	a.chainRows = d.auditChain(h)
	x := r.Left + px(12)
	y := r.Top
	for i, label := range []string{"概览", "内容与消息", fmt.Sprintf("关联链路 (%d)", len(a.chainRows))} {
		n := px([]int32{54, 94, 112}[i])
		if w < px(490) {
			n = px([]int32{44, 78, 92}[i])
		}
		b := box(x, y, n, px(36))
		color, font := c.Muted, p.body
		if i == a.detailTab {
			color, font = c.AccentText, p.bodyStrong
			p.fillRect(dc, box(x+px(4), b.Bottom-px(2), n-px(8), px(2)), c.Accent)
		} else if d.hoverIn(b) {
			p.fillRect(dc, b, c.Hover)
		}
		p.textCenter(dc, b, font, color, label)
		d.hits.addFocus(b, act("audit-tab", "", i), label)
		x += n
	}
	x = r.Right - px(8)
	for i, label := range []string{"×", "复制 JSON", "复制摘要"} {
		n := px([]int32{28, 82, 76}[i])
		if w < px(450) && i > 0 {
			n = px(50)
			label = []string{"", "JSON", "摘要"}[i]
		}
		x -= n
		d.auditButton(dc, box(x, y+px(5), n, px(26)), label, []string{"audit-detail-close", "audit-json", "audit-copy-summary"}[i], "")
	}
	y += px(36)
	p.hLine(dc, r.Left, y, w, c.SoftBorder)
	y += px(6)
	x = r.Left + px(12)
	w -= px(24)
	rh := px(22)
	end := r.Bottom - px(4)
	a.detailMax = 0
	switch a.detailTab {
	case 0:
		counts := h.countsSummary
		if counts == "" && h.rows > 0 {
			counts = fmt.Sprintf("rows=%d", h.rows)
		}
		left := []string{"开始  " + auditStamp(h.startedAt, h.time) + " · " + formatAuditDuration(h.elapsed), "结束  " + auditStamp(h.finishedAt, h.time), "目标  " + auditCopyField(h.target), "计数  " + orDefault(counts, "—")}
		right := []string{"追踪 ID  " + orDefault(h.refID, "—"), "关联 ID  " + orDefault(h.corrID, "—"), h.module + " · " + h.title, "来源  " + orDefault(h.source, "—") + " · " + h.status.label()}
		rh = min(rh, (end-y-px(30))/4)
		for i, s := range left {
			p.textLeft(dc, box(x, y, w/2-px(6), rh), p.table, c.Text, s)
			b := box(x+w/2, y, w/2, rh)
			if e, ok := auditDetailEnv(h); i == 2 && ok {
				env := b
				env.Right = env.Left + px(64)
				d.auditPlainBadge(dc, env, e.shortLabel(), envRiskBg(c, e), envRiskColor(c, e))
				b.Left = env.Right
			}
			p.textLeft(dc, b, p.table, c.Text, right[i])
			y += rh
		}
		y += px(4)
		aaFillRoundRect(dc, p, box(x, y, w, end-y), px(5), c.EditorGutter)
		line := min(px(22), end-y)
		if h.sqlPreview != "" && h.detail != "" {
			line = min(line, (end-y)/2)
		}
		if h.sqlPreview != "" {
			p.textLeft(dc, box(x+px(8), y, w-px(16), line), p.tableMono, c.Text, auditDetailPreview(h.sqlPreview, 600))
			y += line
		}
		if h.detail != "" || h.sqlPreview == "" {
			fg := c.Muted
			label := "消息  "
			if auditError(h) || h.errorKind != "" {
				fg = c.Danger
				label = "错误  " + string(h.errorKind) + "  "
			}
			p.textLeft(dc, box(x+px(8), y, w-px(16), line), p.table, fg, label+orDefault(auditCopyField(h.detail), "—"))
		}
	case 1:
		var lines []string
		dangerAt := -1
		for i, s := range []string{"目标  " + h.target, "SQL  " + orDefault(h.sqlPreview, "—"), "消息  " + string(h.errorKind) + " " + orDefault(h.detail, "—")} {
			if i == 2 && (auditError(h) || h.errorKind != "") {
				dangerAt = len(lines)
			}
			lines = append(lines, wrapTracerText(dc, p.tableMono, s, w-px(12))...)
		}
		a.detailMax = max(0, int32(len(lines))-(end-y)/rh)
		a.detailScroll = min(a.detailScroll, a.detailMax)
		for i := int(a.detailScroll); i < len(lines) && y+rh <= end; i++ {
			fg := c.Text
			if dangerAt >= 0 && i >= dangerAt {
				fg = c.Danger
			}
			p.textLeft(dc, box(x, y, w-px(12), rh), p.tableMono, fg, lines[i])
			y += rh
		}
	case 2:
		if len(a.chainRows) == 0 {
			p.textCenter(dc, box(x, y, w, end-y), p.body, c.Muted, "当前记录无关联重试链路")
			return
		}
		rh = px(28)
		a.detailMax = max(0, int32(len(a.chainRows))-(end-y)/rh)
		a.detailScroll = min(a.detailScroll, a.detailMax)
		for i := int(a.detailScroll); i < len(a.chainRows) && y+rh <= end; i++ {
			rec := a.chainRows[i]
			b := box(x, y, w-px(10), rh)
			if sameAudit(rec, h) {
				p.fillRect(dc, b, c.Selected)
			} else if d.hoverIn(b) {
				p.fillRect(dc, b, c.Hover)
			}
			d.hits.addFocus(b, act("audit-chain", "", i), rec.refID)
			b.Left += px(5)
			b.Right -= px(60)
			p.textLeft(dc, b, p.table, c.Text, fmt.Sprintf("%s  ·  %s  ·  %s  ·  %s  ·  %s", auditStamp(rec.startedAt, rec.time), rec.module, auditActionLabel(rec.title), formatAuditDuration(rec.elapsed), rec.refID+" · "+rec.target+" "+auditDetailPreview(orDefault(rec.sqlPreview, rec.detail), 100)))
			d.auditResult(dc, box(b.Right, y, px(58), rh), rec)
			y += rh
		}
	}
	if a.detailMax > 0 {
		track := end - r.Top - px(42)
		thumb := max(px(14), track*4/(4+a.detailMax))
		aaFillRoundRect(dc, p, box(r.Right-px(9), r.Top+px(42)+(track-thumb)*a.detailScroll/a.detailMax, px(4), thumb), px(2), c.DisabledText)
	}
}
