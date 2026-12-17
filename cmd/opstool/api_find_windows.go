package main

// API 响应正文内搜索：字面量匹配、当前命中定位与高亮区间计算。
// 与 SQL 查找共用 findMatchesCase / findStep，但正文是自绘文本而非 Scintilla，
// 因此命中定位改在绘制时按显示行完成（换行会改变行数）。

import "sort"

// apiFindText 返回可搜索的响应正文（无响应时为空串）。
func apiFindText(a *apiState) string {
	if a == nil || a.response == nil {
		return ""
	}
	return a.response.body
}

// apiFindRefresh 重新计算匹配并把当前项夹到合法范围。
func (d *nativeWindow) apiFindRefresh() {
	a := &d.app.api
	text := apiFindText(a)
	a.respFindDoc = text
	a.respFindMatches = findMatchesCase(text, a.respFindQuery, a.respFindCase)
	if len(a.respFindMatches) == 0 {
		a.respFindCurrent = -1
		return
	}
	if a.respFindCurrent < 0 || a.respFindCurrent >= len(a.respFindMatches) {
		a.respFindCurrent = 0
	}
}

// apiFindOpen 打开查找条并聚焦输入框。
func (d *nativeWindow) apiFindOpen() {
	a := &d.app.api
	if a.authModal {
		return
	}
	if a.respMode == "树形" {
		d.setResponseMode("")
	}
	a.respFindOpen = true
	d.apiFindRefresh()
	a.respFindReveal = true
	d.focusAfterPaint = act("api-resp-find", "", 0)
	d.keyboardFocus = true
	d.invalidate()
}

// apiFindClose 关闭查找条（保留查询，便于再次打开）。
func (d *nativeWindow) apiFindClose() {
	d.cancelInputComposition()
	a := &d.app.api
	a.respFindOpen = false
	a.respFindReveal = false
	d.focusAfterPaint = action{}
	d.invalidate()
}

// apiFindAppend 追加查询文本。
func (d *nativeWindow) apiFindAppend(text string) {
	d.app.api.respFindQuery += text
	d.apiFindRefresh()
	d.app.api.respFindReveal = true
	d.invalidate()
}

// apiFindBackspace 删除查询末尾一个字符。
func (d *nativeWindow) apiFindBackspace() {
	a := &d.app.api
	a.respFindQuery = trimLastRune(a.respFindQuery)
	d.apiFindRefresh()
	a.respFindReveal = true
	d.invalidate()
}

// apiFindMove 环绕到下一个/上一个匹配并请求滚动定位。
func (d *nativeWindow) apiFindMove(forward bool) bool {
	a := &d.app.api
	if apiFindText(a) != a.respFindDoc {
		d.apiFindRefresh()
	}
	if len(a.respFindMatches) == 0 {
		return false
	}
	a.respFindCurrent = findStep(len(a.respFindMatches), a.respFindCurrent, forward)
	a.respFindReveal = true
	d.invalidate()
	return true
}

// apiFindToggleCase 切换大小写敏感并重新匹配。
func (d *nativeWindow) apiFindToggleCase() {
	a := &d.app.api
	a.respFindCase = !a.respFindCase
	d.apiFindRefresh()
	a.respFindReveal = true
	d.invalidate()
}

// apiFindStatus 返回「当前/总数」文案。
func apiFindStatus(a *apiState) string {
	if a == nil || a.respFindQuery == "" {
		return ""
	}
	if len(a.respFindMatches) == 0 {
		return "无匹配"
	}
	return itoa(a.respFindCurrent+1) + "/" + itoa(len(a.respFindMatches))
}

// apiFindRowRanges 返回与显示行 [start,end) 相交的高亮区间（行内偏移）。
// matches 按起点升序且互不重叠，因此用二分定位首个可能相交的匹配。
func apiFindRowRanges(a *apiState, start, end int) []apiCodeRange {
	if a == nil || len(a.respFindMatches) == 0 || end <= start {
		return nil
	}
	ms := a.respFindMatches
	i := sort.Search(len(ms), func(i int) bool { return ms[i][1] > start })
	var out []apiCodeRange
	for ; i < len(ms) && ms[i][0] < end; i++ {
		lo, hi := max(ms[i][0], start), min(ms[i][1], end)
		if hi <= lo {
			continue
		}
		out = append(out, apiCodeRange{lo: lo - start, hi: hi - start, cur: i == a.respFindCurrent})
	}
	return out
}

// apiFindRevealRow 返回当前命中起点所在的显示行下标；无匹配返回 -1。
func apiFindRevealRow(a *apiState, rows []apiCodeRow) int {
	if a == nil || len(a.respFindMatches) == 0 || a.respFindCurrent < 0 || a.respFindCurrent >= len(a.respFindMatches) {
		return -1
	}
	start := a.respFindMatches[a.respFindCurrent][0]
	for i, row := range rows {
		if start >= row.start && start < row.start+len(row.text) {
			return i
		}
	}
	return -1
}

// apiFindScrollFor 把目标行滚入视口，返回新的滚动行号。
func apiFindScrollFor(scroll, row, visible int) int {
	if row < 0 {
		return scroll
	}
	if visible < 1 {
		visible = 1
	}
	if row < scroll {
		return row
	}
	if row >= scroll+visible {
		return row - visible + 1
	}
	return scroll
}
