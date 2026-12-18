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
	action := "sftp-download"
	if dir, ok := ev.Payload.(interface{ AuditDirection() string }); ok && dir.AuditDirection() == "upload" {
		action = "sftp-upload"
	}
	rec := Record{
		ID:         core.NewID("audit"),
		Module:     ModuleSFTP,
		Action:     action,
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
	applyCorrelation(&rec, ev.Payload) // G79：成功载荷自带任务身份时自动对账
	applyEventCorrelation(&rec, ev)    // G80：失败/取消终态由事件自带归属
	return rec, true
}

// RecordForSFTPAsset 同 RecordForSFTP，并关联发起资产与环境（G43）。
func RecordForSFTPAsset(ev core.Event, target string, assetID core.AssetID, env core.Environment, started time.Time) (Record, bool) {
	rec, ok := RecordForSFTP(ev, target, started)
	if !ok {
		return Record{}, false
	}
	rec.AssetID = assetID
	rec.Environment = env
	return rec, true
}
