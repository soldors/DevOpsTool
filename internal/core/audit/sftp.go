package audit

import (
	"time"

	"opstool/internal/core"
)

// RecordForSFTP 把 SFTP 传输事件映射为审计记录（接线示例，G19）。
// target 必须已脱敏（DescribeTarget + 路径），Source 固定 local。
func RecordForSFTP(ev core.Event, target string, started time.Time) (Record, bool) {
	if ev.Kind != core.EventSFTP {
		return Record{}, false
	}
	switch ev.State {
	case "succeeded", "failed", "canceled":
	default:
		return Record{}, false // 非终态不记录
	}
	rec := Record{
		ID:         core.NewID("audit"),
		Module:     ModuleSFTP,
		Action:     "sftp-download",
		RefID:      ev.ID,
		Target:     target,
		State:      ev.State,
		Source:     SourceLocal,
		StartedAt:  started,
		FinishedAt: time.Now(),
	}
	if ev.Err != nil {
		rec.ErrorKind = ev.Err.Kind
		rec.Message = ev.Err.Message
	}
	// 载荷通过接口解耦：适配器的 TransferOutcome 实现 AuditStats。
	if stats, ok := ev.Payload.(interface {
		AuditStats() (int64, time.Duration)
	}); ok {
		bytes, elapsed := stats.AuditStats()
		rec.Counts = map[string]int64{"bytes": bytes}
		rec.Duration = elapsed
	}
	return rec, true
}
