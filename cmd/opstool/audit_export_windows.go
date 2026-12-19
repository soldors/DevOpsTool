package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"opstool/internal/core"
	"opstool/internal/core/audit"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func (d *nativeWindow) refreshAudit(notify bool) {
	a := &d.app.audit
	if a.refreshing {
		return
	}
	if d.live == nil || d.live.history == nil {
		if notify {
			d.setToast("审计记录已刷新")
			d.invalidate()
		}
		return
	}
	store := d.live.history
	before := len(d.app.history)
	ctx, cancel := context.WithCancel(context.Background())
	a.refreshCancel = cancel
	a.refreshing = true
	go func() {
		defer cancel()
		recs, _, err := store.QuerySnapshot(ctx, store.TakeSnapshot(), audit.Filter{}, audit.QueryPage{Limit: math.MaxInt})
		slices.Reverse(recs)
		rows := make([]historyEntry, len(recs))
		seen := make(map[string]bool, len(rows))
		for i, r := range recs {
			rows[i] = auditHistoryEntry(r)
			seen[r.ID] = true
		}
		d.postToUI(func() {
			a.refreshing = false
			a.refreshCancel = nil
			if d.live == nil || d.live.history != store {
				return
			}
			if err != nil {
				d.setToast("刷新审计失败：" + err.Error())
			} else {
				// Keep events prepended while the frozen snapshot was being read.
				var head []historyEntry
				for _, h := range d.app.history[:max(0, len(d.app.history)-before)] {
					if h.id != "" && !seen[h.id] {
						head = append(head, h)
					}
				}
				d.app.history = append(head, rows...)
				if notify {
					d.setToast(fmt.Sprintf("已刷新 %d 条审计记录", len(d.app.history)))
				}
			}
			d.invalidate()
		})
	}()
}

func auditEvidenceRecord(h historyEntry) audit.Record {
	r := audit.Record{
		Version: h.auditVersion, ID: h.id, Action: h.title, Module: audit.Module(strings.ToLower(h.module)),
		Target: h.target, State: h.rawState, Environment: h.env, ErrorKind: h.errorKind, RefID: h.refID,
		CorrID: h.corrID, StartedAt: h.startedAt, FinishedAt: h.finishedAt, Duration: h.elapsed,
	}
	if h.fromAudit {
		r.Message = h.detail
		if h.countsJSON != "" {
			_ = json.Unmarshal([]byte(h.countsJSON), &r.Counts)
		}
	} else {
		// Legacy UI detail may contain arbitrary text. Never export it.
		r.Version = 1
		r.State = map[status]string{statusDone: "succeeded", statusFailed: "failed", statusCanceled: "canceled", statusTimeout: "timed-out"}[h.status]
		r.Counts = map[string]int64{"rows": int64(h.rows)}
	}
	return r
}

type auditExportJob struct {
	store  *audit.Store
	snap   audit.Snapshot
	filter audit.Filter
	opts   audit.ExportOptions
	mock   []historyEntry
}

func (j auditExportJob) run(ctx context.Context) (*audit.ExportResult, error) {
	if j.store != nil {
		return j.store.ExportAudit(ctx, j.snap, j.filter, j.opts)
	}
	// Offline demos use the same guarded CSV writer and atomic publication as live exports.
	dir, err := os.MkdirTemp("", "opstool-evidence-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	store, err := audit.Open(filepath.Join(dir, "history.jsonl"))
	if err != nil {
		return nil, err
	}
	defer store.Close()
	for _, h := range j.mock {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err = store.Append(auditEvidenceRecord(h)); err != nil {
			return nil, err
		}
	}
	return store.ExportAudit(ctx, store.TakeSnapshot(), audit.Filter{}, j.opts)
}

func (d *nativeWindow) startAuditExport(format audit.ExportFormat) {
	if d.app.audit.exporting {
		return
	}
	dest := d.saveAnyFileDialog("导出脱敏证据", "opstool-audit-"+time.Now().Format("20060102")+"."+string(format))
	if dest == "" {
		return
	}
	job := auditExportJob{opts: audit.ExportOptions{Format: format, Dest: dest}}
	if d.live != nil && d.live.history != nil {
		job.store = d.live.history
		job.snap = d.live.history.TakeSnapshot()
		job.filter = d.app.audit.criteria(time.Now()).exportFilter()
	} else {
		job.mock = slices.Clone(d.auditRows())
	}
	d.submitAuditExport(job)
}

func (d *nativeWindow) submitAuditExport(job auditExportJob) {
	a := &d.app.audit
	if a.exporting {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.exportCancel = cancel
	a.exporting = true
	go func() {
		defer cancel()
		result, err := job.run(ctx)
		d.postToUI(func() {
			a.exporting = false
			a.exportCancel = nil
			var e *core.Error
			switch {
			case err == nil:
				d.setToast(fmt.Sprintf("已导出 %d 条 · %s", result.Rows, result.Dest))
			case !job.opts.Overwrite && errors.As(err, &e) && e.Kind == core.ErrState && e.Op == "audit.export":
				d.showConfirmWith("覆盖审计文件", "目标文件已存在，是否覆盖？\n"+job.opts.Dest, "覆盖", func() { job.opts.Overwrite = true; d.submitAuditExport(job) })
			default:
				d.setToast("导出失败：" + err.Error())
			}
			d.invalidate()
		})
	}()
}
