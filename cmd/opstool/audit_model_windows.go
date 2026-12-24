package main

import (
	"cmp"
	"fmt"
	"opstool/internal/core"
	"opstool/internal/core/audit"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"unsafe"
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

// auditMemoryLimit caps the in-memory UI audit list. Disk storage keeps the
// complete history; only the resident list is bounded to protect long runs.
const auditMemoryLimit = 5000

// prependAuditHistory inserts entry at the head and trims old tail entries,
// releasing their references and invalidating the audit row cache.
func (d *nativeWindow) prependAuditHistory(entry historyEntry) {
	if d == nil || d.app == nil {
		return
	}
	d.app.audit.dropDiskWindow()
	old := d.app.history
	n := min(len(old)+1, auditMemoryLimit)
	next := make([]historyEntry, n)
	next[0] = entry
	copy(next[1:], old[:n-1])
	if len(old) > n-1 {
		clear(old[n-1:])
	}
	d.app.history = next
	d.app.audit.rowsCache = nil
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

// Walk the same rune sequence as strings.ToLower(strings.Join(fields, " ")).
// Preserve every separator (even between empty fields) without building the row.
type auditCursor struct {
	fields []string
	pos    int
}

func (c *auditCursor) next() (rune, bool) {
	if len(c.fields) == 0 {
		return 0, false
	}
	field := c.fields[0]
	if c.pos == len(field) {
		c.fields = c.fields[1:]
		c.pos = 0
		return ' ', len(c.fields) > 0
	}
	r, n := utf8.DecodeRuneInString(field[c.pos:])
	c.pos += n
	return unicode.ToLower(r), true
}

func auditContains(query string, fields ...string) bool {
	if query == "" {
		return true
	}
	first, n := utf8.DecodeRuneInString(query)
	c := auditCursor{fields: fields}
next:
	for {
		r, ok := c.next()
		if !ok {
			return false
		}
		if r != first {
			continue
		}
		probe := c
		for _, want := range query[n:] {
			if got, ok := probe.next(); !ok || got != want {
				continue next
			}
		}
		return true
	}
}

func (f auditCriteria) matches(h historyEntry) bool {
	if f.module != "" && f.module != "全部" && f.module != h.module || f.view == "production" && h.env != core.EnvProduction || f.view == "errors" && !auditError(h) || f.state != "" && f.state != auditStatusKey(h) || f.corr != "" && h.corrID != f.corr || h.elapsed < f.minDuration {
		return false
	}
	at := h.startedAt
	if at.IsZero() {
		at = h.finishedAt
	}
	if at.Before(f.from) || f.target != "" && !auditContains(f.target, h.target, h.assetID) {
		return false
	}
	return f.query == "" || auditContains(f.query, h.title, h.target, h.sqlPreview, h.detail, h.refID, h.corrID, h.module, auditActionLabel(h.title), h.status.label())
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

type auditRowsKey struct {
	data           *historyEntry
	count          int
	first, last    historyEntry
	input          auditCriteria
	period, sortBy string
	ascending      bool
}

type auditRowsCache struct {
	key  auditRowsKey
	rows []historyEntry
}

// The history store publishes new slices on append/refresh. Borrow read-only.
func (d *nativeWindow) auditRows() []historyEntry {
	if w := d.app.audit.disk; w != nil && w.hits != nil {
		return w.rows[:len(w.rows):len(w.rows)]
	}
	return d.auditRowsAt(time.Now())
}

func (d *nativeWindow) auditRowsAt(now time.Time) []historyEntry {
	a := &d.app.audit
	rows := d.app.history
	if len(rows) == 0 {
		a.rowsCache = nil
		return rows[:0:0]
	}
	key := auditRowsKey{data: unsafe.SliceData(rows), count: len(rows), first: rows[0], last: rows[len(rows)-1],
		period: a.period, sortBy: a.sortBy, ascending: a.ascending,
		input: auditCriteria{view: a.view, module: a.moduleFilter, state: a.statusFilter, target: a.targetFilter, query: a.search, corr: a.corrFilter, minDuration: a.minDuration}}
	if a.period != "" {
		key.input.from = now.Truncate(time.Second)
	}
	if c := a.rowsCache; c != nil && c.key == key {
		return c.rows
	}
	f := a.criteria(now)
	filtered := f != (auditCriteria{}) && f != (auditCriteria{module: "全部"})
	if filtered {
		rows = nil
		for _, h := range d.app.history {
			if f.matches(h) {
				rows = append(rows, h)
			}
		}
	}
	if a.sortBy != "" {
		if !filtered {
			rows = slices.Clone(rows)
		}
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
	rows = rows[:len(rows):len(rows)]
	a.rowsCache = &auditRowsCache{key: key, rows: rows}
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
