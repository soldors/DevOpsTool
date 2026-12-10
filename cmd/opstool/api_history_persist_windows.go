package main

// api_history_persist_windows.go · API 历史持久化接线（阶段二·1）。
//
// 在发送收口处按冻结快照身份写入脱敏摘要；重启后由 loadIntoUI 恢复。
// 只保存方法/脱敏 URL/标签/身份/状态/耗时/错误分类，绝不落盘敏感头、认证值与正文。

import (
	"time"

	"opstool/internal/core/apicfg"
)

// recordPersistedHistory 依据冻结快照写一条脱敏历史到本地 store（live 模式）。
// 返回 true 表示已写入（并已回填内存视图）。
func (b *apiLive) recordPersistedHistory(frozen apicfg.FrozenRequest, resp responseInfo, errKind string, started time.Time) (apiHistoryEntry, bool) {
	if b == nil || b.store == nil {
		return apiHistoryEntry{}, false
	}
	label := frozen.Name
	if label == "" {
		label = apiHistoryDisplayURL(frozen.URL)
	}
	entry := apicfg.HistoryEntry{
		Method:       string(frozen.Method),
		URL:          apicfg.RedactURLForHistory(frozen.URL),
		Label:        label,
		StatusCode:   resp.code,
		ErrKind:      errKind,
		ElapsedMS:    resp.elapsed.Milliseconds(),
		Bytes:        resp.size,
		CollectionID: frozen.CollectionID,
		RequestID:    frozen.RequestID,
		EnvID:        frozen.EnvironmentID,
		At:           time.Now().UTC(),
	}
	if entry.Method == "" {
		entry.Method = "GET"
	}
	if err := b.store.AppendHistory(entry); err != nil {
		return apiHistoryEntry{}, false
	}
	return apiHistoryEntry{
		method:  entry.Method,
		url:     entry.URL,
		label:   entry.Label,
		code:    entry.StatusCode,
		elapsed: time.Duration(entry.ElapsedMS) * time.Millisecond,
		errKind: entry.ErrKind,
		size:    entry.Bytes,
		at:      entry.At,
		collID:  entry.CollectionID,
		reqID:   entry.RequestID,
		envID:   entry.EnvID,
	}, true
}

// responseInfo 是写历史所需的最小状态码/耗时/字节摘要。
type responseInfo struct {
	code    int
	elapsed time.Duration
	size    int
}

// apiHistoryDisplayURL 从 URL 提取路径作为标签（脱敏）。
func apiHistoryDisplayURL(raw string) string {
	red := apicfg.RedactURLForHistory(raw)
	if red == "" {
		return "未命名请求"
	}
	if i := indexOf(red, "://"); i >= 0 {
		rest := red[i+3:]
		if j := indexByte(rest, '/'); j >= 0 {
			rest = rest[j:]
		} else {
			rest = "/" + rest
		}
		return truncateStr(rest, 40)
	}
	return truncateStr(red, 40)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func indexByte(s string, b byte) int {
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			return i
		}
	}
	return -1
}
