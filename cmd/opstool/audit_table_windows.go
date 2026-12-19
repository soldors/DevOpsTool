package main

import (
	"fmt"
	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core"
	"strings"
)

func (d *nativeWindow) auditEnvironment(dc uintptr, r wapi.RECT, h historyEntry) {
	p := d.painter
	c := p.col()
	switch h.env {
	case core.EnvProduction:
		d.auditBadge(dc, r, "生产", c.DangerBg, c.Danger)
	case core.EnvTesting:
		d.auditBadge(dc, r, "测试", c.Raised, c.Muted)
	case core.EnvDevelopment:
		d.auditBadge(dc, r, "开发", c.SuccessBg, c.Success)
	default:
		p.textCenter(dc, r, p.status, c.Muted, orDefault(string(h.env), "—"))
	}
}

func (d *nativeWindow) auditResult(dc uintptr, r wapi.RECT, h historyEntry) {
	c := d.painter.col()
	switch h.status {
	case statusDone:
		d.auditBadge(dc, r, "成功", c.SuccessBg, c.Success)
	case statusFailed:
		d.auditBadge(dc, r, "失败", c.DangerBg, c.Danger)
	case statusTimeout:
		d.auditBadge(dc, r, "超时", c.WarningBg, c.Warning)
	case statusCanceled:
		d.auditBadge(dc, r, "取消", c.Raised, c.Muted)
	default:
		d.auditBadge(dc, r, h.status.label(), c.Raised, c.Muted)
	}
}

func (d *nativeWindow) paintAuditRows(dc uintptr, r wapi.RECT, rows []historyEntry) {
	a, p, px := &d.app.audit, d.painter, d.px
	c := p.col()
	w := r.Right - r.Left
	if len(rows) == 0 {
		title := "暂无审计记录"
		if len(d.app.history) > 0 {
			title = "没有匹配的审计记录"
		}
		p.textCenter(dc, box(r.Left, (r.Top+r.Bottom)/2-px(30), w, px(26)), p.panelTitle, c.Muted, title)
		if len(d.app.history) > 0 {
			d.auditButton(dc, box(r.Left+w/2-px(52), (r.Top+r.Bottom)/2, px(104), px(28)), "重置筛选", "audit-reset", "")
		}
		return
	}
	widths := [7]int32{118, 68, 96, 0, 58, 68, 82}
	if w < px(710) {
		widths = [7]int32{108, 54, 78, 0, 48, 50, 70}
	}
	if w < px(560) {
		widths[2], widths[4] = 0, 0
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
	var cols [7]wapi.RECT
	y := r.Top
	hh := px(30)
	x := r.Left
	p.fillRect(dc, box(x, y, w, hh), c.Raised)
	for i, name := range []string{"时间", "模块", "操作", "目标与摘要", "环境", "结果", "耗时"} {
		b := box(x, y, widths[i], hh)
		x = b.Right
		cols[i] = b
		if widths[i] == 0 {
			continue
		}
		if i == 0 || i == 6 {
			k := "time"
			if i == 6 {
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
		case 6:
			b.Right -= px(4)
			p.textRight(dc, b, p.tableHead, c.Text, name)
		default:
			p.textCenter(dc, b, p.tableHead, c.Text, name)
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
		}
		for j, b := range cols {
			if widths[j] == 0 {
				continue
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
				d.auditBadge(dc, b, h.module, bg, fg)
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
				d.auditEnvironment(dc, b, h)
			case 5:
				d.auditResult(dc, b, h)
			case 6:
				b.Right -= px(4)
				p.textRight(dc, b, p.tableMono, c.Text, formatAuditDuration(h.elapsed))
			}
		}
		p.hLine(dc, r.Left, row.Bottom-1, w, c.SoftBorder)
		d.hits.addFocus(row, act("histrow", "", i), fmt.Sprintf("%s · %s", h.module, h.target))
		y += rh
	}
}
