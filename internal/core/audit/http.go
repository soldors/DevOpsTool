package audit

import (
	"net/url"
	"time"

	"opstool/internal/core"
)

// RecordForHTTP 把 HTTP 请求事件映射为审计记录（G31 接线口）。
//
//   - 幂等：配合 Service.RecordOnce 使用，重复终态只写入一次；
//   - 脱敏：目标摘要仅保留 scheme://host/path（查询参数与用户信息
//     整体省略，防止敏感参数与已解析变量进入审计）；错误文案沿用
//     httpsvc 已脱敏的 Err.Message；正文与授权头不入审计。
func RecordForHTTP(ev core.Event, requestURL string, started time.Time) (Record, bool) {
	if ev.Kind != core.EventHTTPRequest {
		return Record{}, false
	}
	switch ev.State {
	case "succeeded", "failed", "canceled":
	default:
		return Record{}, false // 非终态不记录
	}
	rec := Record{
		ID:         core.NewID("audit"),
		Module:     ModuleAPI,
		Action:     "http-request",
		RefID:      ev.ID,
		Target:     SanitizeHTTPURL(requestURL),
		State:      ev.State,
		Source:     SourceLocal,
		StartedAt:  started,
		FinishedAt: time.Now(),
	}
	if ev.Err != nil {
		rec.ErrorKind = ev.Err.Kind
		rec.Message = ev.Err.Message
		rec.Duration = rec.FinishedAt.Sub(rec.StartedAt)
	}
	if payload, ok := ev.Payload.(interface {
		HTTPAuditStats() (int, int64)
	}); ok {
		statusCode, bytes := payload.HTTPAuditStats()
		rec.Counts = map[string]int64{"status": int64(statusCode), "bytes": bytes}
	}
	return rec, true
}

// SanitizeHTTPURL 生成脱敏 URL 摘要："https://host/path"，查询与用户信息省略。
func SanitizeHTTPURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "(url-unparseable)"
	}
	summary := u.Scheme + "://" + u.Host + u.Path
	if len(summary) > 512 {
		summary = summary[:512]
	}
	if u.RawQuery != "" {
		summary += "?(query-omitted)"
	}
	return summary
}
