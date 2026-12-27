package apicfg

// history.go · API 请求历史的脱敏摘要持久化（阶段二·1）。
//
// 契约：
//   - 只保留必要字段：方法、脱敏 URL、标签、集合/请求/环境身份、状态码、耗时、错误分类、时间；
//   - URL 去除查询值与用户信息（userinfo）后再落盘；
//   - 绝不保存敏感请求头、认证值或请求正文；
//   - 历史按发送时冻结的身份写入，重启后可恢复。
//   - 历史不进入请求/集合/环境的写入路径，仅追加式写入独立段。

import (
	"net/url"
	"strings"
	"time"
)

// HistoryEntry 是一条脱敏的已发送请求摘要（可持久化）。
type HistoryEntry struct {
	ID           uint64    `json:"id"`
	Method       string    `json:"method"`
	URL          string    `json:"url"` // 已脱敏：去用户信息与查询值
	Label        string    `json:"label"`
	StatusCode   int       `json:"statusCode,omitempty"`
	ErrKind      string    `json:"errKind,omitempty"` // "" 表示成功
	ElapsedMS    int64     `json:"elapsedMs,omitempty"`
	Bytes        int       `json:"bytes,omitempty"`
	CollectionID string    `json:"collectionId,omitempty"`
	RequestID    string    `json:"requestId,omitempty"`
	EnvID        string    `json:"envId,omitempty"`
	At           time.Time `json:"at"`
}

// HistoryMax 是持久化历史上限（超出丢弃最旧）。
const HistoryMax = 200

// RedactURLForHistory 去除 URL 的用户信息与全部查询值，仅保留查询键（脱敏）。
// 解析失败时退化为去掉 `?` 之后的内容并去除 `@` 前用户信息。
func RedactURLForHistory(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	raw = stripURLUserinfoForHistory(raw)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" {
		// 退化路径：userinfo 已在上方预剥离，这里只需截断查询值与 #fragment。
		if q := strings.IndexByte(raw, '?'); q >= 0 {
			raw = raw[:q] + "?…"
		}
		if h := strings.IndexByte(raw, '#'); h >= 0 {
			raw = raw[:h]
		}
		return raw
	}
	u.User = nil
	if u.RawQuery != "" {
		// 保留键、抹掉值：k1=…&k2=…
		vals := u.Query()
		keys := make([]string, 0, len(vals))
		for k := range vals {
			keys = append(keys, k)
		}
		sortStrings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, url.QueryEscape(k)+"=…")
		}
		u.RawQuery = strings.Join(parts, "&")
	}
	u.Fragment = ""
	return u.String()
}

// stripURLUserinfoForHistory 在 URL 解析前直接按文本剥离 userinfo：
// 兼容 scheme://authority、无 // 的 scheme:opaque（url.Parse 会把它当 scheme:opaque 而不填 u.User）
// 以及非法端口导致的 url.Parse 失败场景；密码含 @ 时按 authority 内最后一个 @ 剥离。
func stripURLUserinfoForHistory(raw string) string {
	if i := strings.Index(raw, "://"); i >= 0 {
		rest := raw[i+3:]
		end := len(rest)
		if j := strings.IndexAny(rest, "/?#"); j >= 0 {
			end = j
		}
		auth := rest[:end]
		if at := strings.LastIndexByte(auth, '@'); at >= 0 {
			return raw[:i+3] + auth[at+1:] + rest[end:]
		}
		return raw
	}
	// 无 :// 形式（如 scheme:user:pass@host 或裸 authority）：仅在首个 /?# 之前取最后 @。
	end := len(raw)
	if j := strings.IndexAny(raw, "/?#"); j >= 0 {
		end = j
	}
	if at := strings.LastIndexByte(raw[:end], '@'); at >= 0 {
		return raw[at+1:]
	}
	return raw
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j-1] > s[j]; j-- {
			s[j-1], s[j] = s[j], s[j-1]
		}
	}
}

// ListHistory 返回按时间倒序（最新在前）的持久化历史。
func (s *Store) ListHistory() []HistoryEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]HistoryEntry(nil), s.persisted.History...)
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

// AppendHistory 追加一条脱敏历史（调用方需已脱敏 URL 并确保不含敏感字段）。
// 自动裁剪到 HistoryMax。
func (s *Store) AppendHistory(e HistoryEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.At.IsZero() {
		e.At = time.Now().UTC()
	}
	var nextID uint64
	for _, h := range s.persisted.History {
		if h.ID >= nextID {
			nextID = h.ID + 1
		}
	}
	e.ID = nextID
	hist := append(append([]HistoryEntry(nil), s.persisted.History...), e)
	if len(hist) > HistoryMax {
		hist = hist[len(hist)-HistoryMax:]
	}
	next := s.snapshotEnv()
	next.History = hist
	return s.writeAll(next, func() {
		s.persisted.History = hist
	})
}
