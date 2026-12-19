package main

import (
	"cmp"
	"fmt"
	"opstool/internal/core"
	"opstool/internal/core/audit"
	"slices"
	"strings"
	"time"
)

func auditCounts(m map[string]int64) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for i, k := range keys {
		keys[i] = fmt.Sprintf("%s=%d", k, m[k])
	}
	return strings.Join(keys, " · ")
}

func auditClock(r audit.Record) string {
	t := r.FinishedAt
	if t.IsZero() {
		t = r.StartedAt
	}
	if t.IsZero() {
		return "—"
	}
	return t.Local().Format("15:04:05")
}

func auditTime(h historyEntry) time.Time {
	if h.finishedAt.IsZero() {
		return h.startedAt
	}
	return h.finishedAt
}

func auditTimeLabel(h historyEntry) string {
	t := auditTime(h).Local()
	if t.IsZero() {
		return h.time
	}
	if t.Year() != time.Now().Year() {
		return t.Format("2006-01-02 15:04")
	}
	return t.Format("01-02 15:04:05")
}

func sameAudit(a, b historyEntry) bool { return a.id != "" && a.id == b.id || a == b }
func formatAuditDuration(t time.Duration) string {
	switch {
	case t < time.Second:
		return fmt.Sprintf("%d ms", t.Milliseconds())
	case t < time.Minute:
		return fmt.Sprintf("%.2f s", t.Seconds())
	case t < time.Hour:
		return fmt.Sprintf("%dm %ds", t/time.Minute, t/time.Second%60)
	default:
		return fmt.Sprintf("%dh %dm", t/time.Hour, t/time.Minute%60)
	}
}

var auditLabels = map[string]string{
	"run-query":       "SQL 查询",
	"export":          "结果导出",
	"test-connection": "连接测试",
	"http-request":    "HTTP 请求",
	"ssh-session":     "SSH 会话",
	"sftp-download":   "文件下载",
	"sftp-upload":     "文件上传",
	"sftp-chmod":      "修改权限",
	"sftp-mkdir":      "新建目录",
	"sftp-rename":     "重命名",
	"sftp-remove":     "删除文件",
	"safe-update":     "安全更新",
	"grid-update":     "表格更新",
}

func auditActionLabel(s string) string { return orDefault(auditLabels[s], s) }

type auditCriteria struct {
	view, module, state, target, query, corr string
	minDuration                              time.Duration
	from                                     time.Time
}

func (a *auditState) criteria(now time.Time) auditCriteria {
	f := auditCriteria{view: a.view, module: a.moduleFilter, state: a.statusFilter, target: lowerTrim(a.targetFilter), query: lowerTrim(a.search), corr: a.corrFilter, minDuration: a.minDuration}
	switch a.period {
	case "today":
		f.from = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	case "24h":
		f.from = now.Add(-24 * time.Hour)
	case "7d":
		f.from = now.AddDate(0, 0, -7)
	case "30d":
		f.from = now.AddDate(0, 0, -30)
	}
	return f
}

func auditStatusKey(h historyEntry) string {
	switch h.status {
	case statusDone:
		return "success"
	case statusFailed:
		return "failed"
	case statusTimeout, statusCanceled:
		return "cancel"
	}
	return ""
}

func auditError(h historyEntry) bool { return h.status == statusFailed || h.status == statusTimeout }
func (f auditCriteria) matches(h historyEntry) bool {
	if f.module != "" && f.module != "全部" && f.module != h.module || f.view == "production" && h.env != core.EnvProduction || f.view == "errors" && !auditError(h) || f.state != "" && f.state != auditStatusKey(h) || f.corr != "" && h.corrID != f.corr || h.elapsed < f.minDuration {
		return false
	}
	at := h.startedAt
	if at.IsZero() {
		at = h.finishedAt
	}
	if at.Before(f.from) || f.target != "" && !strings.Contains(strings.ToLower(h.target+" "+h.assetID), f.target) {
		return false
	}
	return f.query == "" || strings.Contains(strings.ToLower(strings.Join([]string{h.title, h.target, h.sqlPreview, h.detail, h.refID, h.corrID, h.module, auditActionLabel(h.title), h.status.label()}, " ")), f.query)
}

func (f auditCriteria) exportFilter() audit.Filter {
	filter := audit.Filter{TimeFrom: f.from, MinDuration: f.minDuration, NewestFirst: true, Additional: func(r audit.Record) bool { return f.matches(auditProjection(r)) }}
	if f.module != "" && f.module != "全部" {
		filter.Modules = []audit.Module{audit.Module(strings.ToLower(f.module))}
	}
	if f.view == "production" {
		filter.Environments = []core.Environment{core.EnvProduction}
	}
	if f.corr != "" {
		filter.CorrIDs = []string{f.corr}
	}
	return filter
}

func (d *nativeWindow) auditRows() []historyEntry {
	a := &d.app.audit
	f := a.criteria(time.Now())
	rows := d.app.history
	if f != (auditCriteria{}) && f != (auditCriteria{module: "全部"}) {
		rows = nil
		for _, h := range d.app.history {
			if f.matches(h) {
				rows = append(rows, h)
			}
		}
	}
	if a.sortBy != "" {
		rows = slices.Clone(rows)
		slices.SortStableFunc(rows, func(x, y historyEntry) int {
			if !a.ascending {
				x, y = y, x
			}
			if a.sortBy == "duration" {
				return cmp.Compare(x.elapsed, y.elapsed)
			}
			if auditTime(x).IsZero() && auditTime(y).IsZero() {
				return cmp.Compare(x.time, y.time)
			}
			return auditTime(x).Compare(auditTime(y))
		})
	}
	return rows
}

func (d *nativeWindow) auditChain(h historyEntry) []historyEntry {
	var rows []historyEntry
	if h.corrID != "" {
		for _, r := range d.app.history {
			if r.corrID == h.corrID {
				rows = append(rows, r)
			}
		}
	}
	slices.SortStableFunc(rows, func(a, b historyEntry) int { return a.startedAt.Compare(b.startedAt) })
	return rows
}
