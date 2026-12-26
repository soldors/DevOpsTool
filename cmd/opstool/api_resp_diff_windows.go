package main

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"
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

type apiDiffModalState struct {
	diff      apiResponseBodyDiff
	result    apiLineDiffResult
	visible   []apiLineDiffEntry
	scroll    int32
	maxScroll int32
	scrollBar SlimScrollBarCore
	copyR     wapi.RECT
	closeR    wapi.RECT
}

func (d *nativeWindow) openAPIResponseDiff() bool {
	a := &d.app.api
	if !apiCanShowResponseDiff(a) {
		d.setToast("暂无可对比的上一份未截断文本响应")
		return false
	}
	st := &apiDiffModalState{
		diff: a.responseBodyDiff, scrollBar: SlimScrollBarCore{Vertical: true, DPI: d.dpi},
	}
	st.result = apiLineDiff(st.diff.BeforeBody, st.diff.AfterBody)
	st.visible = apiLineDiffVisible(st.result.Entries)
	if !d.openModalFrame(modalAPIDiff, "响应正文对比", d.px(860), d.px(580), func() { d.modal.apiDiff = st }) {
		return false
	}
	return true
}

func (d *nativeWindow) apiDiffWheel(delta int32) {
	st := d.modal.apiDiff
	if st == nil {
		return
	}
	step := int32(d.px(54))
	if delta > 0 {
		step = -step
	}
	next := min(st.maxScroll, max(0, st.scroll+step))
	if next != st.scroll {
		st.scroll = next
		invalidatePopup(d.modal.hwnd, nil)
	}
}

func (d *nativeWindow) apiDiffModalLayout() (body, copyR, closeR wapi.RECT) {
	w, h := d.modal.width, d.modal.height
	if w == 0 || h == 0 {
		w, h = d.px(860), d.px(580)
	}
	px := d.px
	body = box(px(24), px(92), w-px(48), h-px(148))
	copyR = box(px(24), h-px(42), px(160), px(30))
	closeR = box(w-px(24)-px(72), h-px(42), px(72), px(30))
	return
}

func (d *nativeWindow) apiDiffModalClick(x, y int32) bool {
	st := d.modal.apiDiff
	if st == nil {
		return false
	}
	_, copyR, closeR := d.apiDiffModalLayout()
	if inside(copyR, x, y) {
		d.copyWithToast(apiUnifiedDiffText(st.diff.BeforeBody, st.diff.AfterBody), "已复制 unified diff")
		return true
	}
	if inside(closeR, x, y) {
		d.closeModal()
		return true
	}
	return false
}

func (d *nativeWindow) paintAPIDiffModal(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	c := d.painter.col()
	st := d.modal.apiDiff
	if st == nil {
		return
	}
	st.scrollBar.SetDPI(d.dpi)
	body, copyR, closeR := d.apiDiffModalLayout()
	p.textLeft(dc, box(px(24), px(14), r.Right-px(60), px(30)), p.panelTitle, pal.Text, "响应正文对比")
	line := fmt.Sprintf("状态 %d → %d · 耗时 %d ms → %d ms · 新增 %d 行 · 删除 %d 行",
		st.diff.Before.Code, st.diff.After.Code,
		st.diff.Before.Elapsed.Milliseconds(), st.diff.After.Elapsed.Milliseconds(), st.result.Added, st.result.Removed)
	p.textLeft(dc, box(px(24), px(50), r.Right-px(48), px(22)), p.status, pal.Text2, line)
	if st.result.TooLarge {
		p.textLeft(dc, box(px(24), px(76), r.Right-px(48), px(22)), p.status, c.Warning, st.result.Message)
	} else if st.result.Added == 0 && st.result.Removed == 0 && !st.result.TooLarge {
		p.textLeft(dc, box(px(24), px(76), r.Right-px(48), px(22)), p.status, pal.Text3, "两份响应正文一致")
	}
	p.hLine(dc, px(24), px(88), r.Right-px(48), c.SoftBorder)
	aaFillRoundRect(dc, p, body, px(6), c.Canvas)
	lineH := px(18)
	visible := max(1, int((body.Bottom-body.Top-px(12))/lineH))
	st.maxScroll = max(0, int32(len(st.visible))*lineH-(body.Bottom-body.Top-px(12)))
	st.scroll = max(0, min(st.scroll, st.maxScroll))
	st.scrollBar.SetMetrics(int64(body.Bottom-body.Top-px(12)), int64(len(st.visible))*int64(lineH), int64(st.scroll))
	st.scrollBar.SetTrack(box(r.Right-px(16), body.Top, px(10), body.Bottom-body.Top))
	st.scrollBar.Draw(p, dc, c.CardSurface, d.app.theme.dark)
	saved, _, _ := gdiSaveDC.Call(dc)
	if saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(body.Left), uintptr(body.Top+px(4)), uintptr(body.Right), uintptr(body.Bottom-px(4)))
	}
	first := int(st.scroll / lineH)
	for i := 0; i < visible && first+i < len(st.visible); i++ {
		e := st.visible[first+i]
		y := body.Top + px(4) + int32(i)*lineH
		row := box(body.Left+px(4), y, body.Right-body.Left-px(20), lineH)
		ink := c.Text
		switch e.Kind {
		case apiLineDiffAdd:
			aaFillRoundRect(dc, p, row, px(3), c.SuccessBg)
			ink = c.Success
			p.textLeft(dc, box(row.Left+px(4), y, row.Right-row.Left-px(4), lineH), p.code, ink, "+ "+e.Text)
		case apiLineDiffDelete:
			aaFillRoundRect(dc, p, row, px(3), c.DangerBg)
			ink = c.Danger
			p.textLeft(dc, box(row.Left+px(4), y, row.Right-row.Left-px(4), lineH), p.code, ink, "- "+e.Text)
		case apiLineDiffFold:
			p.textLeft(dc, box(row.Left+px(4), y, row.Right-row.Left-px(4), lineH), p.status, pal.Text3, e.Text)
		default:
			p.textLeft(dc, box(row.Left+px(4), y, row.Right-row.Left-px(4), lineH), p.code, pal.Text2, "  "+e.Text)
		}
	}
	if saved != 0 {
		gdiRestoreDC.Call(dc, saved)
	}
	d.drawAPIGhostButton(dc, copyR, "复制 unified diff", apiGhostButtonStyle{hover: d.hoverIn(copyR)})
	d.drawAPIGhostButton(dc, closeR, "关闭", apiGhostButtonStyle{hover: d.hoverIn(closeR)})
}
