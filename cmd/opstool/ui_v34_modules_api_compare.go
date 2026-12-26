package main

// ui_v34_modules_api_compare.go · v34 G34-02 API 响应会话比较
//
// 交付：同一请求会话内两次响应的最小摘要对照（状态、耗时、正文大小、头、截断），
// 明确比较范围（同请求/异请求/同 ID 异环境/切页/重开）以及响应释放与清空语义。
// 只使用允许字段，正文与认证不进入摘要。

import (
	"fmt"
	"strconv"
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
		return apiResponseSummary{}
	}
	return apiResponseSummary{RequestKey: requestKey, Status: r.status, Code: r.code,
		Size: r.size, Elapsed: r.elapsed, Headers: len(r.headers), Truncated: r.truncate, ErrKind: r.errKind}
}

// apiResponseDiff 是两次响应的对照结果；仅列出发生变化的维度。
type apiResponseDiff struct {
	Comparable    bool
	Why           string
	Changes       []string
	Before, After apiResponseSummary
}

// apiCompareResponses 比较同一请求键的两次响应；不同请求键或环境不同时不可比。
func apiCompareResponses(a, b apiResponseSummary) apiResponseDiff {
	if a.RequestKey == "" || b.RequestKey == "" {
		return apiResponseDiff{Why: "缺少请求会话"}
	}
	if a.RequestKey != b.RequestKey {
		return apiResponseDiff{Why: "不同请求会话不可比"}
	}
	diff := apiResponseDiff{Comparable: true, Before: a, After: b}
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
		return "与上次响应摘要一致"
	}
	a, b := d.Before, d.After
	changes := []string{}
	for _, key := range d.Changes {
		switch key {
		case "code":
			changes = append(changes, fmt.Sprintf("状态码 %d→%d", a.Code, b.Code))
		case "status":
			if a.Code == b.Code {
				changes = append(changes, "状态变化")
			}
		case "size":
			changes = append(changes, fmt.Sprintf("大小 %+d B", b.Size-a.Size))
		case "elapsed":
			ms := b.Elapsed.Milliseconds() - a.Elapsed.Milliseconds()
			if ms != 0 {
				changes = append(changes, fmt.Sprintf("耗时 %+d ms", ms))
			} else {
				changes = append(changes, "耗时变化不足 1 ms")
			}
		case "headers":
			changes = append(changes, fmt.Sprintf("响应头数量 %+d", b.Headers-a.Headers))
		case "truncated":
			if b.Truncated {
				changes = append(changes, "已截断")
			} else {
				changes = append(changes, "不再截断")
			}
		case "errKind":
			changes = append(changes, "错误分类变化")
		}
	}
	return "与上次相比 " + strings.Join(changes, "、")
}

// apiCompareScope 说明比较范围；会话键由请求 ID 与环境 ID 组成。
func apiCompareScope(reqID, envID string) string {
	if reqID == "" {
		return ""
	}
	return strconv.Itoa(len(reqID)) + ":" + reqID + envID
}

func (a *apiState) acceptAPIResponse(resp *apiResponse) {
	a.respMode, a.respRawBody = "", ""
	if a.response != nil && a.response != resp {
		a.response.raw = nil
	}
	a.response, a.sent = resp, true
	current := apiSummarizeResponse(a.sendScope, resp)
	diff := apiCompareResponses(a.lastResponse, current)
	a.compareLine = ""
	if diff.Comparable {
		a.compareLine = apiCompareLine(diff)
	}
	a.responseBodyDiff = apiResponseBodyDiff{}
	if a.lastResponse.RequestKey == a.sendScope && a.lastResponseBody != "" && apiResponseBodyEligible(resp) {
		a.responseBodyDiff = apiResponseBodyDiff{
			Available: true, BeforeBody: a.lastResponseBody, AfterBody: resp.body,
			Before: a.lastResponse, After: current,
		}
	}
	if apiResponseBodyEligible(resp) {
		a.lastResponseBody = resp.body
	} else {
		a.lastResponseBody = ""
	}
	a.lastResponse = current
	// 历史只在响应确实归属当前会话时记录（调用方已过滤迟到响应）。
	a.recordAPIHistory(resp, a.sendScope)
}

func (a *apiState) visibleAPIComparison() string {
	if a.pending || a.lastResponse.RequestKey != apiCompareScope(a.activeRequestID(), a.activeEnvironmentID()) {
		return ""
	}
	return a.compareLine
}

// releaseResponseBody 释放正文及其派生引用，保留查找词和比较摘要供重发使用。
func (a *apiState) releaseResponseBody() {
	if a.response != nil {
		a.response.raw = nil
	}
	a.response = nil
	a.sent = false
	a.respScroll, a.respScrollLimit = 0, 0
	a.respMode = ""
	a.respRawBody = ""
	a.respFindMatches = nil
	a.respFindDoc = ""
	a.respFindCurrent = -1
	a.respFindReveal = false
}

// apiClearResponseSession 清空当前响应会话（保留请求选择）。
func apiClearResponseSession(a *apiState) {
	if a == nil {
		return
	}
	a.releaseResponseBody()
	a.lastResponse = apiResponseSummary{}
	a.compareLine = ""
	a.lastResponseBody = ""
	a.responseBodyDiff = apiResponseBodyDiff{}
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
	return current > 0 && arrived == current
}
