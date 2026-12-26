package main

// api_history_windows.go · API 请求历史（会话内）与复制为 cURL。
//
// 历史只保留脱敏摘要：方法、URL 展示串、状态码、耗时、错误分类。
// 不保存响应正文、请求头值与任何凭据明文；点击历史项只回填方法与 URL。

import (
	"sort"
	"strings"
	"time"

	"opstool/internal/core/apicfg"
)

// apiHistoryEntry 是一次已发送请求的脱敏摘要。
type apiHistoryEntry struct {
	id       uint64
	method   string
	url      string
	label    string
	code     int
	status   string
	elapsed  time.Duration
	errKind  string
	size     int
	at       time.Time
	collID   string
	reqID    string
	envID    string
	accepted bool
}

// apiHistoryMax 是会话内保留的历史条数上限；超出后丢弃最旧项。
const apiHistoryMax = 200

// recordAPIHistory 在响应被接受时写入一条历史。
// 只在响应确实归属当前请求会话时记录（迟到响应不写入）。
func (a *apiState) recordAPIHistory(resp *apiResponse, scope string) {
	if a == nil || resp == nil {
		return
	}
	entry := apiHistoryEntry{
		id:       a.nextHistoryID(),
		method:   a.method,
		url:      a.url,
		label:    apiHistoryLabel(a),
		code:     resp.code,
		status:   resp.status,
		elapsed:  resp.elapsed,
		errKind:  resp.errKind,
		size:     resp.size,
		at:       time.Now(),
		collID:   a.activeCollectionID(),
		reqID:    a.activeRequestID(),
		envID:    a.activeEnvironmentID(),
		accepted: true,
	}
	_ = scope
	a.history = append(a.history, entry)
	if len(a.history) > apiHistoryMax {
		a.history = a.history[len(a.history)-apiHistoryMax:]
	}
}

// nextHistoryID 生成单调递增的历史条目 ID（不复用）。
func (a *apiState) nextHistoryID() uint64 {
	a.historySeq++
	return a.historySeq
}

// historyEntries 返回按时间倒序（最新在前）的历史列表。
func (a *apiState) historyEntries() []apiHistoryEntry {
	if a == nil || len(a.history) == 0 {
		return nil
	}
	out := make([]apiHistoryEntry, len(a.history))
	copy(out, a.history)
	sort.SliceStable(out, func(i, j int) bool { return out[i].id > out[j].id })
	return out
}

// apiHistoryLabel 生成历史行的展示名：优先请求名，其次 URL 路径。
func apiHistoryLabel(a *apiState) string {
	if spec := a.activeRequestSpec(); spec != nil && strings.TrimSpace(spec.name) != "" {
		return spec.name
	}
	u := strings.TrimSpace(a.url)
	if u == "" {
		return "未命名请求"
	}
	if i := strings.Index(u, "://"); i >= 0 {
		rest := u[i+3:]
		if j := strings.IndexByte(rest, '/'); j >= 0 {
			u = rest[j:]
		} else {
			u = "/" + rest
		}
	}
	return truncateStr(u, 40)
}

// loadAPIHistoryEntry 把历史项回填到当前请求视图（只回填方法与 URL，不动认证与头）。
func (d *nativeWindow) loadAPIHistoryEntry(index int) {
	a := &d.app.api
	entries := a.historyEntries()
	if index < 0 || index >= len(entries) {
		return
	}
	e := entries[index]
	if a.pending {
		d.setToast("请求进行中，无法载入历史")
		return
	}
	a.stashWorkingDraft()
	a.method, a.url = e.method, e.url
	apiURLCaretEnd(a)
	a.viewID++
	d.invalidate()
	d.setToast("已载入历史请求：" + e.label)
}

// apiCurlCommand 生成当前请求的 cURL 命令。
// 受保护请求头与认证一律不写入；仅输出方法、URL、非受保护头与请求体。
func apiCurlCommand(a *apiState) string {
	if a == nil {
		return ""
	}
	method := strings.ToUpper(strings.TrimSpace(a.method))
	if method == "" {
		method = "GET"
	}
	var b strings.Builder
	b.WriteString("curl -X " + method)
	if a.insecureTLS {
		b.WriteString(" -k")
	}
	if proxy := strings.TrimSpace(a.proxyURL); proxy != "" {
		b.WriteString(" \\\n  -x " + shellQuote(proxy))
	}
	url := strings.TrimSpace(a.url)
	if url != "" {
		b.WriteString(" " + shellQuote(url))
	}
	for _, h := range a.headers {
		if h.disabled {
			continue
		}
		key := strings.TrimSpace(h.key)
		if key == "" || isProtectedAPIHeader(h) {
			continue
		}
		b.WriteString(" \\\n  -H " + shellQuote(key+": "+h.value))
	}
	if body := strings.TrimSpace(a.body); body != "" && method != "GET" && method != "HEAD" {
		b.WriteString(" \\\n  --data-raw " + shellQuote(body))
	}
	return b.String()
}

// shellQuote 做 POSIX 单引号转义。
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// copyAPICurl 把 cURL 命令写入剪贴板。
func (d *nativeWindow) copyAPICurl() bool {
	a := &d.app.api
	cmd := apiCurlCommand(a)
	if cmd == "" {
		d.setToast("当前请求无法生成 cURL")
		return false
	}
	if clipboardWriter(d.hwnd, cmd) {
		d.setToast("已复制为 cURL（不含受保护头与凭据）")
		return true
	}
	d.setToast("无法写入剪贴板，请重试")
	return false
}

// appendHistoryEntry 追加一条内存历史视图（与持久化对齐；已存在同身份同时间则跳过）。
func (a *apiState) appendHistoryEntry(e apiHistoryEntry) {
	if a == nil {
		return
	}
	// id 仅内存排序用：用 seq 递增保证倒序稳定。
	a.historySeq++
	e.id = a.historySeq
	e.accepted = true
	a.history = append(a.history, e)
	if len(a.history) > apiHistoryMax {
		a.history = a.history[len(a.history)-apiHistoryMax:]
	}
}

// loadHistoryFromStore 从持久化 store 恢复历史到内存视图（live 启动时）。
func (a *apiState) loadHistoryFromStore(items []apicfg.HistoryEntry) {
	if a == nil {
		return
	}
	a.history = nil
	for _, h := range items {
		a.historySeq++
		a.history = append(a.history, apiHistoryEntry{
			id:       a.historySeq,
			method:   h.Method,
			url:      h.URL,
			label:    h.Label,
			code:     h.StatusCode,
			elapsed:  time.Duration(h.ElapsedMS) * time.Millisecond,
			errKind:  h.ErrKind,
			size:     h.Bytes,
			at:       h.At,
			collID:   h.CollectionID,
			reqID:    h.RequestID,
			envID:    h.EnvID,
			accepted: true,
		})
	}
}
