package main

import (
	"fmt"
	"strings"
)

const (
	apiResponseDiffMaxBytes = 512 << 10
	apiResponseDiffMaxLines = 2000
)

// apiResponseBodyDiff 是最近一次同会话「上一份未截断文本正文 → 当前」
// 的可对比快照（只保留正文和摘要，不持旧响应对象）。
type apiResponseBodyDiff struct {
	Available  bool
	BeforeBody string
	AfterBody  string
	Before     apiResponseSummary
	After      apiResponseSummary
}

func apiResponseBodyEligible(r *apiResponse) bool {
	if r == nil || r.err != "" || r.truncate || r.body == "" || len(r.body) > apiResponseDiffMaxBytes {
		return false
	}
	if strings.ContainsRune(r.body, 0) {
		return false
	}
	for _, h := range r.headers {
		if strings.EqualFold(strings.TrimSpace(h.key), "content-type") {
			ct := strings.ToLower(h.value)
			if strings.Contains(ct, "image/") || strings.Contains(ct, "audio/") ||
				strings.Contains(ct, "video/") || strings.Contains(ct, "octet-stream") {
				return false
			}
		}
	}
	return true
}

func apiCanShowResponseDiff(a *apiState) bool {
	return a != nil && a.responseBodyDiff.Available && apiResponseBodyEligible(a.response)
}

type apiLineDiffKind uint8

const (
	apiLineDiffSame apiLineDiffKind = iota
	apiLineDiffAdd
	apiLineDiffDelete
	apiLineDiffFold
)

type apiLineDiffEntry struct {
	Kind         apiLineDiffKind
	Text         string
	OldNo, NewNo int
}

type apiLineDiffResult struct {
	Entries  []apiLineDiffEntry
	Added    int
	Removed  int
	TooLarge bool
	Message  string
}

func apiDiffSplitLines(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// apiLineDiff 是纯 Go 的行级 LCS Diff；超过 2000 行时退化为提示而非卡顿。
func apiLineDiff(oldText, newText string) apiLineDiffResult {
	a, b := apiDiffSplitLines(oldText), apiDiffSplitLines(newText)
	if len(a) > apiResponseDiffMaxLines || len(b) > apiResponseDiffMaxLines {
		return apiLineDiffResult{TooLarge: true, Message: "响应正文超过 2,000 行，已跳过逐行对比（避免卡顿）"}
	}
	n, m := len(a), len(b)
	dp := make([][]int32, n+1)
	for i := range dp {
		dp[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	res := apiLineDiffResult{}
	i, j := 0, 0
	for i < n || j < m {
		if i < n && j < m && a[i] == b[j] {
			res.Entries = append(res.Entries, apiLineDiffEntry{Kind: apiLineDiffSame, Text: a[i], OldNo: i + 1, NewNo: j + 1})
			i++
			j++
		} else if i < n && (j == m || dp[i+1][j] >= dp[i][j+1]) {
			res.Entries = append(res.Entries, apiLineDiffEntry{Kind: apiLineDiffDelete, Text: a[i], OldNo: i + 1})
			res.Removed++
			i++
		} else {
			res.Entries = append(res.Entries, apiLineDiffEntry{Kind: apiLineDiffAdd, Text: b[j], NewNo: j + 1})
			res.Added++
			j++
		}
	}
	return res
}

// apiLineDiffVisible 只保留变更行及前后各 3 行上下文，其余以折叠提示代替。
func apiLineDiffVisible(entries []apiLineDiffEntry) []apiLineDiffEntry {
	keep := make([]bool, len(entries))
	for i, e := range entries {
		if e.Kind == apiLineDiffSame {
			continue
		}
		for j := max(0, i-3); j <= min(len(entries)-1, i+3); j++ {
			keep[j] = true
		}
	}
	var out []apiLineDiffEntry
	gap := 0
	for i, e := range entries {
		if keep[i] {
			if gap > 0 {
				out = append(out, apiLineDiffEntry{Kind: apiLineDiffFold, Text: fmt.Sprintf("… 已折叠 %d 行未变内容 …", gap)})
				gap = 0
			}
			out = append(out, e)
		} else {
			gap++
		}
	}
	if gap > 0 {
		out = append(out, apiLineDiffEntry{Kind: apiLineDiffFold, Text: fmt.Sprintf("… 已折叠 %d 行未变内容 …", gap)})
	}
	return out
}

func apiUnifiedDiffText(oldText, newText string) string {
	res := apiLineDiff(oldText, newText)
	if res.TooLarge {
		return res.Message
	}
	a, b := apiDiffSplitLines(oldText), apiDiffSplitLines(newText)
	var out strings.Builder
	fmt.Fprintf(&out, "--- before\n+++ after\n@@ -1,%d +1,%d @@\n", len(a), len(b))
	for _, e := range res.Entries {
		switch e.Kind {
		case apiLineDiffAdd:
			out.WriteString("+" + e.Text + "\n")
		case apiLineDiffDelete:
			out.WriteString("-" + e.Text + "\n")
		default:
			out.WriteString(" " + e.Text + "\n")
		}
	}
	return out.String()
}

// openAPIResponseDiff 打开 WinUI 响应正文对比弹窗（保留原入口签名与调用点）。
func (d *nativeWindow) openAPIResponseDiff() bool {
	a := &d.app.api
	if !apiCanShowResponseDiff(a) {
		d.setToast("暂无可对比的上一份未截断文本响应")
		return false
	}
	return d.openWinUIAPIResponseDiff()
}
