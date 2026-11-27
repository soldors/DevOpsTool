package audit

// G79 · 审计对账契约：逻辑请求/任务身份（CorrID）与尝试序号。
//
//   - RefID 是运行身份（RequestID/TransferID，每次尝试独立）；
//   - CorrID 是逻辑身份（HTTP→冻结请求 ID；SFTP→任务 TaskID；
//     SSH/SQL→会话或留空），重试链的全部尝试共享同一 CorrID，
//     经 Filter.CorrIDs 对账；
//   - 每次尝试只记一条终态（RecordOnce 按 Module+RefID 幂等）；
//   - 归属链契约定义在 core（core.AttemptInfo / core.Correlated），
//     此处为类型别名，载荷无需依赖 audit 包。

import (
	"time"

	"opstool/internal/core"
)

// AttemptInfo / Correlated 是 core 归属链契约的别名。
type (
	AttemptInfo = core.AttemptInfo
	Correlated  = core.Correlated
)

// applyCorrelation 把载荷声明的归属链并入记录（CorrID 与尝试计数）。
func applyCorrelation(rec *Record, payload any) {
	if c, ok := payload.(Correlated); ok {
		info := c.AuditCorrelation()
		if info.CorrID != "" && rec.CorrID == "" {
			rec.CorrID = info.CorrID
		}
		if info.Attempt > 0 {
			if rec.Counts == nil {
				rec.Counts = map[string]int64{}
			}
			rec.Counts["attempt"] = int64(info.Attempt)
		}
	}
}

// applyEventCorrelation 把终态事件自带的最小审计关联并入记录（G80）。
// 失败/取消等无载荷终态经服务侧在 Event.CorrID/Attempt 上携带归属；
// 载荷已声明的信息优先，事件级仅回退补齐。
func applyEventCorrelation(rec *Record, ev core.Event) {
	if rec.CorrID == "" && ev.CorrID != "" {
		rec.CorrID = ev.CorrID
	}
	if ev.Attempt > 0 {
		if rec.Counts == nil {
			rec.Counts = map[string]int64{}
		}
		if _, ok := rec.Counts["attempt"]; !ok {
			rec.Counts["attempt"] = int64(ev.Attempt)
		}
	}
}

// RecordForHTTPCorrelated 与 RecordForHTTP 相同，但由调用方显式提供
// 逻辑身份（失败尝试的终态事件无载荷，需在记录侧补齐 CorrID）。
// corrID 必须是冻结请求 ID 等逻辑身份；URL 经 SanitizeHTTPURL 脱敏。
func RecordForHTTPCorrelated(ev core.Event, requestURL string, corrID string, started time.Time) (Record, bool) {
	rec, ok := RecordForHTTP(ev, requestURL, started)
	if !ok {
		return Record{}, false
	}
	if rec.CorrID == "" {
		rec.CorrID = corrID
	}
	return rec, true
}

// RecordForSFTPCorrelated 与 RecordForSFTP 相同，但由调用方显式提供
// 逻辑身份（失败尝试的终态事件无成功载荷，需在记录侧补齐 TaskID）。
func RecordForSFTPCorrelated(ev core.Event, target string, corrID string, started time.Time) (Record, bool) {
	rec, ok := RecordForSFTP(ev, target, started)
	if !ok {
		return Record{}, false
	}
	if rec.CorrID == "" {
		rec.CorrID = corrID
	}
	return rec, true
}
