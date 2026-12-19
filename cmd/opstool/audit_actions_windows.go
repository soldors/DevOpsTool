package main

import (
	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core/audit"
	"strconv"
	"strings"
	"time"
)

func (d *nativeWindow) auditOptions(kind string) []toolPopupItem {
	a := &d.app.audit
	var items []toolPopupItem
	var labels, values []string
	var active string
	switch kind {
	case "audit-period":
		labels = []string{"全部时间", "今天", "近 24 小时", "近 7 天", "近 30 天"}
		values = []string{"", "today", "24h", "7d", "30d"}
		active = a.period
	case "audit-duration":
		labels = []string{"全部耗时", "≥ 100 ms", "≥ 500 ms", "≥ 2 s", "≥ 10 s"}
		values = []string{"0", "100", "500", "2000", "10000"}
		active = strconv.FormatInt(a.minDuration.Milliseconds(), 10)
	default:
		labels = []string{"导出 CSV", "导出 JSONL"}
		values = []string{"csv", "jsonl"}
	}
	for i, label := range labels {
		items = append(items, toolPopupItem{title: label, value: values[i], checked: values[i] == active})
	}
	return items
}

func (d *nativeWindow) auditChoose(kind, value string) {
	a := &d.app.audit
	switch kind {
	case "audit-period":
		a.period = value
	case "audit-duration":
		ms, _ := strconv.Atoi(value)
		a.minDuration = time.Duration(ms) * time.Millisecond
	case "audit-export":
		d.startAuditExport(audit.ExportFormat(value))
		return
	}
	a.page = 0
	d.invalidate()
}

func (a *auditState) resetFilters() {
	a.search, a.targetFilter, a.view, a.moduleFilter, a.statusFilter, a.period, a.corrFilter = "", "", "", "全部", "", "", ""
	a.page, a.minDuration = 0, 0
}

func (d *nativeWindow) auditDispatch(ev action) bool {
	a := &d.app.audit
	toggle := func(current, value string) string {
		if current == value {
			return ""
		}
		return value
	}
	switch ev.kind {
	case auditSearchEdit:
		return d.focusSidebarFilter(auditSearchEdit)
	case "audit-view":
		if ev.a == "all" {
			a.view, a.moduleFilter, a.statusFilter, a.corrFilter = "", "全部", "", ""
		} else {
			a.view = toggle(a.view, ev.a)
		}
	case "audit-module":
		if ev.a == "" {
			return false
		}
		a.moduleFilter = orDefault(toggle(a.moduleFilter, ev.a), "全部")
	case "audit-status":
		a.statusFilter = toggle(a.statusFilter, ev.a)
	case "audit-reset":
		a.resetFilters()
	case "audit-sort":
		a.ascending = (ev.a == a.sortBy || a.sortBy == "" && ev.a == "time") && !a.ascending
		a.sortBy = ev.a
	case "audit-period", "audit-duration":
		d.openToolPopup(ev.kind, a.anchors[ev.n])
		return true
	case "audit-export":
		if ev.a == "" {
			// 无格式参数的导出入口按锚点序号弹出格式菜单；旧命中未带序号时落在窄窗顶栏导出。
			idx := ev.n
			if idx < 2 || idx >= len(a.anchors) {
				idx = 2
			}
			d.openToolPopup(ev.kind, a.anchors[idx])
		} else {
			d.auditChoose(ev.kind, ev.a)
		}
		return true
	case "audit-refresh":
		d.refreshAudit(true)
		return true
	case "audit-tab":
		a.detailTab, a.detailScroll = ev.n, 0
		d.invalidate()
		return true
	case "audit-chain":
		if ev.n >= 0 && ev.n < len(a.chainRows) {
			h := a.chainRows[ev.n]
			if !a.criteria(time.Now()).matches(h) {
				a.resetFilters()
				a.corrFilter = h.corrID
			}
			d.auditRowOpen(h)
		}
		return true
	case "audit-json":
		if a.detailOpen {
			d.auditCopy(a.detail, "json")
		}
		return true
	default:
		return false
	}
	a.page = 0
	d.invalidate()
	return true
}

func (d *nativeWindow) auditCopy(h historyEntry, kind string) {
	text := h.target
	if kind == "json" {
		text = audit.EvidenceJSON(auditEvidenceRecord(h))
	}
	if clipboardWriter(d.hwnd, text) {
		d.setToast("已复制到剪贴板")
	} else {
		d.setToast("复制失败")
	}
	d.invalidate()
}

func (d *nativeWindow) auditContext(x, y int32) bool {
	if d.app.module != moduleAudit || d.confirm.open || d.modal.open || d.settingsDlg.open {
		return false
	}
	hit, ok := d.hits.at(x, y)
	a := &d.app.audit
	i := hit.action.n
	if !ok || hit.action.kind != "histrow" || i < 0 || i >= len(a.paintedRows) {
		return false
	}
	h := a.paintedRows[i]
	pt := wapi.POINT{X: x, Y: y}
	wapi.ClientToScreen(d.hwnd, &pt)
	d.openContextMenu([]explorerMenuEntry{{label: "复制摘要", kind: "summary"}, {label: "复制脱敏 JSON", kind: "json"}, {label: "复制目标", kind: "target"}, {label: "按此目标筛选", kind: "filter", disabled: strings.TrimSpace(h.target) == ""}, {label: "按关联链路筛选", kind: "corr", disabled: h.corrID == ""}}, pt.X, pt.Y, func(choice string) {
		switch choice {
		case "summary":
			d.copyAuditSummary(h)
		case "json", "target":
			d.auditCopy(h, choice)
		case "filter":
			a.targetFilter = h.target
		case "corr":
			a.corrFilter = h.corrID
		}
		d.invalidate()
	})
	return true
}

func (d *nativeWindow) auditWheel(delta int32) {
	a := &d.app.audit
	x, y := d.windowHover.x, d.windowHover.y
	step := -int32(1)
	if delta < 0 {
		step = 1
	}
	switch {
	case inside(a.sideRect, x, y):
		a.sideScroll = min(a.sideMax, max(0, a.sideScroll+step*d.px(buttonHeight+space4)))
	case a.detailOpen && inside(a.detailRect, x, y):
		a.detailScroll = min(a.detailMax, max(0, a.detailScroll+step*3))
	default:
		d.auditPageShift(int(step))
	}
	d.invalidate()
}
