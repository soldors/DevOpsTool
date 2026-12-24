package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	// 刷新前的记录身份：合并时据此识别读盘期间真正新到达的事件。
	prevIDs := make(map[string]struct{}, len(d.app.history))
	for _, h := range d.app.history {
		if h.id != "" {
			prevIDs[h.id] = struct{}{}
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.refreshCancel = cancel
	a.refreshing = true
	go func() {
		defer cancel()
		recs, _, err := store.QuerySnapshot(ctx, store.TakeSnapshot(), audit.Filter{NewestFirst: true}, audit.QueryPage{Limit: auditMemoryLimit})
		rows := make([]historyEntry, len(recs))
		for i, r := range recs {
			rows[i] = auditHistoryEntry(r)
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
				d.app.audit.dropDiskWindow()
				d.app.audit.rowsCache = nil
				d.app.history = mergeRefreshedAuditHistory(d.app.history, rows, prevIDs)
				if notify {
					d.setToast(fmt.Sprintf("已刷新 %d 条审计记录", len(d.app.history)))
				}
			}
			d.invalidate()
		})
	}()
}

// mergeRefreshedAuditHistory 合并刷新结果：读盘期间新到达的事件（有 ID、不在
// 刷新结果里、也不在刷新前的列表里）保留在头部，其余以磁盘刷新结果为准——
// 已被轮转淘汰的旧记录不会从内存列表复活。
func mergeRefreshedAuditHistory(current, refreshed []historyEntry, prevIDs map[string]struct{}) []historyEntry {
	refreshedIDs := make(map[string]struct{}, len(refreshed))
	for _, h := range refreshed {
		if h.id != "" {
			refreshedIDs[h.id] = struct{}{}
		}
	}
	var head []historyEntry
	for _, h := range current {
		if h.id == "" {
			continue
		}
		_, arrived := refreshedIDs[h.id]
		_, known := prevIDs[h.id]
		if !arrived && !known {
			head = append(head, h)
		}
	}
	out := append(head, refreshed...)
	if len(out) > auditMemoryLimit {
		clear(out[auditMemoryLimit:])
		out = out[:auditMemoryLimit]
	}
	return out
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
