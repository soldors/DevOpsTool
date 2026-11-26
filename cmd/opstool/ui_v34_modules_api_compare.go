package main

// ui_v34_modules_api_compare.go · v34 G34-02 API 响应会话比较
//
// 交付：同一请求会话内两次响应的最小摘要对照（状态、耗时、正文大小、头、截断），
// 明确比较范围（同请求/异请求/同 ID 异环境/切页/重开）以及响应释放与清空语义。
// 只使用允许字段，正文与认证不进入摘要。

import (
	"strings"
	"time"
)

// apiResponseSummary 是响应比较用的最小摘要。
type apiResponseSummary struct {
	RequestKey string        `json:"requestKey"` // 请求 ID + 环境 ID
	Status     string        `json:"status"`
	Code       int           `json:"code"`
	Size       int           `json:"size"`
	Elapsed    time.Duration `json:"elapsed"`
	Headers    int           `json:"headers"`
	Truncated  bool          `json:"truncated"`
	ErrKind    string        `json:"errKind,omitempty"`
}

// apiSummarizeResponse 生成一次响应的最小摘要（不含正文）。
func apiSummarizeResponse(requestKey string, r *apiResponse) apiResponseSummary {
	if r == nil {
		return apiResponseSummary{RequestKey: requestKey}
	}
	return apiResponseSummary{RequestKey: requestKey, Status: r.status, Code: r.code,
		Size: r.size, Elapsed: r.elapsed, Headers: len(r.headers), Truncated: r.truncate, ErrKind: r.errKind}
}

// apiResponseDiff 是两次响应的对照结果；仅列出发生变化的维度。
type apiResponseDiff struct {
	Comparable bool
	Why        string
	Changes    []string
}

// apiCompareResponses 比较同一请求键的两次响应；不同请求键或环境不同时不可比。
func apiCompareResponses(a, b apiResponseSummary) apiResponseDiff {
	if a.RequestKey == "" || b.RequestKey == "" {
		return apiResponseDiff{Why: "缺少请求会话"}
	}
	if a.RequestKey != b.RequestKey {
		return apiResponseDiff{Why: "不同请求会话不可比"}
	}
	diff := apiResponseDiff{Comparable: true}
	if a.Status != b.Status {
		diff.Changes = append(diff.Changes, "status")
	}
	if a.Code != b.Code {
		diff.Changes = append(diff.Changes, "code")
	}
	if a.Size != b.Size {
		diff.Changes = append(diff.Changes, "size")
	}
	if a.Elapsed != b.Elapsed {
		diff.Changes = append(diff.Changes, "elapsed")
	}
	if a.Headers != b.Headers {
		diff.Changes = append(diff.Changes, "headers")
	}
	if a.Truncated != b.Truncated {
		diff.Changes = append(diff.Changes, "truncated")
	}
	if a.ErrKind != b.ErrKind {
		diff.Changes = append(diff.Changes, "errKind")
	}
	return diff
}

// apiCompareLine 把对照结果渲染为单行可读文本（供 UI 摘要列）。
func apiCompareLine(d apiResponseDiff) string {
	if !d.Comparable {
		return "不可比较：" + d.Why
	}
	if len(d.Changes) == 0 {
		return "一致"
	}
	return "变化：" + strings.Join(d.Changes, ", ")
}

// apiCompareScope 说明比较范围；会话键由请求 ID 与环境 ID 组成。
func apiCompareScope(reqID, envID string) string {
	if reqID == "" {
		return ""
	}
	if envID == "" {
		return reqID
	}
	return reqID + "@" + envID
}

// apiClearResponseSession 清空当前响应会话（保留请求选择）。
func apiClearResponseSession(a *apiState) {
	if a == nil {
		return
	}
	a.response = nil
	a.sent = false
	a.pending = false
	a.draft = ""
}

// apiResponseReleased 报告响应是否已随会话释放（无响应且无发送中）。
func apiResponseReleased(a *apiState) bool {
	if a == nil {
		return true
	}
	return a.response == nil && !a.pending && !a.sent
}

// apiLatestSendWins 判断到达的 sendID 是否为最新在飞请求（旧响应必须丢弃）。
func apiLatestSendWins(current, arrived int) bool {
	if arrived <= 0 {
		return false
	}
	if current <= 0 {
		return true
	}
	return arrived >= current
}
