package main

import (
	"fmt"
	"github.com/twgh/xcgui/wapi"

	"strings"
)

func (d *nativeWindow) auditResult(dc uintptr, r wapi.RECT, h historyEntry) {
	c := d.painter.col()
	switch h.status {
	case statusDone:
		d.auditStatusBadge(dc, r, "成功", c.SuccessBg, c.Success)
	case statusFailed:
		d.auditStatusBadge(dc, r, "失败", c.DangerBg, c.Danger)
	case statusTimeout:
		d.auditStatusBadge(dc, r, "超时", c.WarningBg, c.Warning)
	case statusCanceled:
		d.auditStatusBadge(dc, r, "取消", c.Raised, c.Muted)
	default:
		d.auditStatusBadge(dc, r, h.status.label(), c.Raised, c.Muted)
	}
}

func (d *nativeWindow) paintAuditRows(dc uintptr, r wapi.RECT, rows []historyEntry) {
	a, p, px := &d.app.audit, d.painter, d.px
	c := p.col()
	w := r.Right - r.Left
	if len(rows) == 0 {
		title := "暂无审计记录"
		detail := "运行查询或操作后，执行结果会自动记录在这里。"
		region := r
		if len(d.app.history) > 0 {
			title = "没有匹配的审计记录"
			detail = "调整筛选条件后再试。"
			region.Bottom = max(r.Top+px(120), r.Bottom-px(76))
		}
		drawRichEmptyState(dc, p, c, region, title, detail, "", px, nil)
		if len(d.app.history) > 0 {
			d.auditButton(dc, box(r.Left+w/2-px(52), (r.Top+r.Bottom)/2+px(26), px(104), px(28)), "重置筛选", "audit-reset", "")
		}
		return
	}
	widths := [6]int32{118, 68, 96, 0, 68, 82}
	if w < px(710) {
		// Narrow layout keeps enough room for module pills (SFTP) and dotted
		// result pills (成功/失败/超时/取消) without ellipsis truncation.
		widths = [6]int32{108, 54, 78, 0, 60, 70}
	}
	if w < px(560) {
		widths[2] = 0
	}
	if w < px(420) {
		widths[0] = 0
	}
	remain := w
	for i, n := range widths {
		widths[i] = px(n)
		remain -= widths[i]
	}
	widths[3] = max(0, remain)
	var cols [6]wapi.RECT
	y := r.Top
	hh := px(30)
	x := r.Left
	p.fillRect(dc, box(x, y, w, hh), c.Raised)
	for i, name := range []string{"时间", "模块", "操作", "目标与摘要", "结果", "耗时"} {
		b := box(x, y, widths[i], hh)
		x = b.Right
		cols[i] = b
		if widths[i] == 0 {
			continue
		}
		if i == 0 || i == 5 {
			k := "time"
			if i == 5 {
				k = "duration"
			}
			if a.sortBy == k || a.sortBy == "" && i == 0 {
				if a.ascending {
					name += " ↑"
				} else {
					name += " ↓"
				}
			}
			d.hits.addFocus(b, act("audit-sort", k, 0), name)
		}
		switch i {
		case 0, 2, 3:
			b.Left += px(4)
			p.textLeft(dc, b, p.tableHead, c.Text, name)
		case 5:
			b.Right -= px(4)
			p.textRight(dc, b, p.tableHead, c.Text, name)
		default:
			p.textCenter(dc, b, p.tableHead, c.Text, name)
		}
	}
	for i := 1; i < len(cols); i++ {
		if widths[i] > 0 {
			drawCrispVLine(p, dc, cols[i].Left, r.Top, hh, c.SoftBorder)
		}
	}
	y += hh
	rh := d.preferenceRowHeight(tableRowHeight)
	for i, h := range rows {
		row := box(r.Left, y, w, rh)
		if a.detailOpen && sameAudit(h, a.detail) {
			p.fillRect(dc, row, c.Selected)
		} else if d.hoverIn(row) {
			p.fillRect(dc, row, c.Hover)
		} else if i%2 == 1 {
			p.fillRect(dc, row, c.GridStripe)
		}
		for j, b := range cols {
			if widths[j] == 0 {
				continue
			}
			if j > 0 {
				drawCrispVLine(p, dc, b.Left, y, rh, c.SoftBorder)
			}
			b.Top, b.Bottom = y, y+rh
			switch j {
			case 0:
				b.Left += px(4)
				p.textLeft(dc, b, p.tableMono, c.Muted, auditTimeLabel(h))
			case 1:
				bg, fg := c.AccentSoft, c.AccentText
				switch h.module {
				case "API":
					fg = c.Accent
				case "SSH":
					bg = c.Selected
				case "SFTP":
					bg, fg = c.WarningBg, c.Warning
				}
				d.auditPlainBadge(dc, b, h.module, bg, fg)
			case 2:
				b.Left += px(4)
				p.textLeft(dc, b, p.body, c.Text, auditActionLabel(h.title))
			case 3:
				b.Left += px(4)
				target := auditCopyField(h.target)
				p.textLeft(dc, b, p.body, c.Text, target)
				summary := h.sqlPreview
				if summary == "" && (h.module == "SFTP" || h.module == "SSH" || auditError(h)) {
					summary = h.detail
				}
				if strings.TrimSpace(summary) != "" {
					b.Left += textWidth(dc, p.body, target) + px(6)
					if b.Right-b.Left > px(24) {
						p.textLeft(dc, b, p.tableMono, c.Muted, "· "+auditDetailPreview(summary, 300))
					}
				}
			case 4:
				d.auditResult(dc, b, h)
			case 5:
				b.Right -= px(4)
				p.textRight(dc, b, p.tableMono, c.Text, formatAuditDuration(h.elapsed))
			}
		}
		p.hLine(dc, r.Left, row.Bottom-1, w, c.SoftBorder)
		d.hits.addFocus(row, act("histrow", "", i), fmt.Sprintf("%s · %s", h.module, h.target))
		y += rh
	}
}
