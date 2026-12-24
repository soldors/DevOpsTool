package main

import (
	"cmp"
	"context"
	"opstool/internal/core/audit"
	"slices"
	"time"
)

// A disk window owns only a bounded block of projected records. Never replace
// app.history: the SQL history and home page still need the recent unfiltered tail.
type auditDiskWindow struct {
	store                  *audit.Store
	filter                 string
	page, capacity, offset int
	rows                   []historyEntry
	all, hits              map[string]int
	cancel                 context.CancelFunc
	expires                time.Time
}
type auditOrdinal struct {
	position int
	at       time.Time
	elapsed  time.Duration
}

func (a *auditState) dropDiskWindow() {
	if w := a.disk; w != nil && w.cancel != nil {
		w.cancel()
	}
	a.disk = nil
}

func (w *auditDiskWindow) read(ctx context.Context, criteria auditCriteria, order string, asc bool) error {
	snap := w.store.TakeSnapshot()
	w.all, w.hits = map[string]int{}, map[string]int{}
	var matches []auditOrdinal
	// Scan once for global counts. Only ordinals and sort keys survive the callback.
	visit := func(r audit.Record) bool {
		h := auditProjection(r)
		if criteria.matches(h) {
			countAudit(w.hits, h)
			matches = append(matches, auditOrdinal{position: w.all["all"], at: auditTime(h), elapsed: h.elapsed})
		}
		countAudit(w.all, h)
		return false
	}
	// Count the unfiltered source as well, including entries outside this filter.
	_, _, err := w.store.QuerySnapshot(ctx, snap, audit.Filter{Additional: visit}, audit.QueryPage{})
	if err != nil {
		return err
	}
	slices.Reverse(matches)
	if order != "" {
		slices.SortStableFunc(matches, func(a, b auditOrdinal) int {
			if !asc {
				a, b = b, a
			}
			if order == "duration" {
				return cmp.Compare(a.elapsed, b.elapsed)
			}
			return a.at.Compare(b.at)
		})
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	w.page = min(max(0, w.page), max(0, (len(matches)-1)/w.capacity))
	first := w.page * w.capacity
	w.offset = max(0, first-2*w.capacity)
	window := matches[w.offset:min(len(matches), first+max(256, w.capacity))]
	if len(window) == 0 {
		return nil
	}
	ranks := make(map[int]int, len(window))
	for i, key := range window {
		ranks[key.position] = i
	}
	w.rows = make([]historyEntry, len(window))
	pos := 0
	_, _, err = w.store.QuerySnapshot(ctx, snap, audit.Filter{Additional: func(r audit.Record) bool {
		if rank, ok := ranks[pos]; ok {
			w.rows[rank] = auditHistoryEntry(r)
		}
		pos++
		return false
	}}, audit.QueryPage{})
	return err
}

func countAudit(m map[string]int, h historyEntry) {
	m["all"]++
	m[h.module]++
	m[auditStatusKey(h)]++
	if auditError(h) {
		m["errors"]++
	}
}

func (d *nativeWindow) requestAuditWindow(capacity int) {
	a := &d.app.audit
	if d.live == nil || d.live.history == nil || len(d.app.history) < auditMemoryLimit {
		a.dropDiskWindow()
		return
	}
	now := time.Now()
	store := d.live.history
	if w := a.disk; w != nil && w.store == store && w.filter == a.filterKey && (w.expires.IsZero() || now.Before(w.expires)) {
		first := a.page * capacity
		if w.page == a.page && w.capacity == capacity || w.hits != nil && first >= w.offset && first < w.hits["all"] && min(w.hits["all"], first+capacity) <= w.offset+len(w.rows) {
			return
		}
	}
	a.dropDiskWindow()
	ctx, cancel := context.WithCancel(context.Background())
	request := &auditDiskWindow{store: store, filter: a.filterKey, page: a.page, capacity: capacity, cancel: cancel}
	a.disk = request
	result := *request
	result.cancel = nil
	criteria, order, asc, period := a.criteria(now), a.sortBy, a.ascending, a.period
	go func() {
		defer cancel()
		err := result.read(ctx, criteria, order, asc)
		d.postToUI(func() {
			if d.app == nil || &d.app.audit != a || a.disk != request || d.live == nil || d.live.history != store {
				return
			}
			request.cancel = nil
			if err != nil {
				d.setToast("刷新审计失败：" + err.Error())
				d.invalidate()
				return
			}
			if period != "" {
				result.expires = time.Now().Truncate(time.Minute).Add(time.Minute)
			}
			a.disk = &result
			a.page = result.page
			d.invalidate()
		})
	}()
}

func (a *auditState) matchedCount(rows []historyEntry) int {
	if a.disk != nil && a.disk.hits != nil {
		return a.disk.hits["all"]
	}
	return len(rows)
}
