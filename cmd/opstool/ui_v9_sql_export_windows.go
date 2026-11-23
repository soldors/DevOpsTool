package main

import (
	"fmt"

	"opstool/internal/core"
	"opstool/internal/core/export"
)

type exportPhase uint8

const (
	exportIdle exportPhase = iota
	exportChoosing
	exportRunning
	exportCanceling
	exportDone
	exportFailed
	exportCanceled
)

type exportProgress struct {
	id          core.TransferID
	phase       exportPhase
	rowsTotal   int64 // negative when no row progress is available
	rowsWritten int64
	cancel      func()
	done        <-chan struct{} // completion of the local demo writer
}

func (p exportProgress) busy() bool {
	return p.phase == exportChoosing || p.phase == exportRunning || p.phase == exportCanceling
}

func exportProgressLabel(p exportProgress) string {
	switch p.phase {
	case exportRunning:
		if p.rowsTotal > 0 {
			pct := 100 * min(p.rowsWritten, p.rowsTotal) / p.rowsTotal
			return fmt.Sprintf("正在导出 %d%%", pct)
		}
		return "正在导出…"
	case exportCanceling:
		return "正在取消导出…"
	case exportDone:
		return fmt.Sprintf("已导出 %d 行", p.rowsWritten)
	case exportFailed:
		return "导出失败"
	case exportCanceled:
		return "已取消导出"
	}
	return ""
}

func (d *nativeWindow) onExportEvent(e core.Event) {
	p := &d.exportUI
	if p.id == "" || p.id != core.TransferID(e.ID) || !p.busy() {
		return
	}
	switch e.State {
	case "running":
		progress, ok := e.Payload.(*export.Progress)
		if p.phase != exportRunning || !ok || progress.RowsWritten <= p.rowsWritten {
			return
		}
		p.rowsWritten = progress.RowsWritten
		d.invalidate()
		return
	case "succeeded":
		p.phase = exportDone
		if out, ok := e.Payload.(*export.Outcome); ok {
			p.rowsWritten = out.RowsWritten
		}
	case "failed":
		p.phase = exportFailed
	case "canceled":
		p.phase = exportCanceled
	default:
		return
	}
	p.cancel = nil
	msg := exportProgressLabel(*p)
	if e.Err != nil && p.phase == exportFailed {
		msg += "：" + e.Err.Message
	}
	d.setToast(msg)
	d.invalidate()
}

func (d *nativeWindow) cancelExport() {
	p := &d.exportUI
	if p.phase != exportRunning {
		return
	}
	p.phase = exportCanceling
	p.cancel()
	d.invalidate()
}
