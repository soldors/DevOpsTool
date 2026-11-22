package audit

import (
	"time"

	"opstool/internal/core"
)

// RecordForSSH 把 SSH 会话事件映射为审计记录（G36/G43）。
//
//   - 仅终态 closed 记录；重复终态由 RecordOnce 去重；
//   - 目标摘要为 "user@host:port"（归一化键），不含命令输入、终端输出与文件内容；
//   - 错误文案沿用适配器已脱敏的 Err.Message（不含密码、用户名组合串与服务器原始认证错误）。
func RecordForSSH(ev core.Event, target string, started time.Time) (Record, bool) {
	if ev.Kind != core.EventSSH {
		return Record{}, false
	}
	if ev.State != "closed" {
		return Record{}, false
	}
	rec := Record{
		ID:         core.NewID("audit"),
		Module:     ModuleSSH,
		Action:     "ssh-session",
		RefID:      ev.ID,
		Target:     target,
		State:      "closed",
		Source:     SourceLocal,
		StartedAt:  started,
		FinishedAt: time.Now(),
	}
	if ev.Err != nil {
		rec.ErrorKind = ev.Err.Kind
		rec.Message = ev.Err.Message
	}
	rec.Duration = rec.FinishedAt.Sub(rec.StartedAt)
	return rec, true
}

// RecordForSSHAsset 同 RecordForSSH，并关联发起资产与环境（G43）。
func RecordForSSHAsset(ev core.Event, target string, assetID core.AssetID, env core.Environment, started time.Time) (Record, bool) {
	rec, ok := RecordForSSH(ev, target, started)
	if !ok {
		return Record{}, false
	}
	rec.AssetID = assetID
	rec.Environment = env
	return rec, true
}
