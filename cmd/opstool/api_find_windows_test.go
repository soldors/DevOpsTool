package main

// API 响应正文内搜索回归：匹配、环绕导航、高亮切段、换行下的滚动上限与命中定位。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func apiFindWindow(t *testing.T) *nativeWindow {
	t.Helper()
	d := apiUnifyWindow(t)
	d.app.api.response = &apiResponse{
		status: "200 OK", code: 200,
		body: "{\n  \"name\": \"alpha\",\n  \"note\": \"alpha and ALPHA\",\n  \"n\": 1\n}",
	}
	d.app.api.sent = true
	return d
}

// 打开即匹配；追加/退格重算；大小写开关改变匹配数。
func TestAPIFindMatchesAndCaseToggle(t *testing.T) {
	d := apiFindWindow(t)
	a := &d.app.api
	d.apiFindOpen()
	if !a.respFindOpen || a.respFindQuery != "" || len(a.respFindMatches) != 0 {
		t.Fatalf("open state wrong: open=%v query=%q matches=%d", a.respFindOpen, a.respFindQuery, len(a.respFindMatches))
	}
	d.apiFindAppend("alpha")
	// 大小写不敏感：alpha / alpha / ALPHA 三处。
	if len(a.respFindMatches) != 3 {
		t.Fatalf("insensitive matches=%d want 3", len(a.respFindMatches))
	}
	if got := apiFindStatus(a); got != "1/3" {
		t.Fatalf("status=%q want 1/3", got)
	}
	d.apiFindToggleCase()
	if !a.respFindCase || len(a.respFindMatches) != 2 {
		t.Fatalf("case toggle: case=%v matches=%d want 2", a.respFindCase, len(a.respFindMatches))
	}
	d.apiFindBackspace()
	// "alph" 仍命中两处 alpha（大小写敏感），退到 "" 才无匹配。
	if a.respFindQuery != "alph" || len(a.respFindMatches) != 2 {
		t.Fatalf("backspace: query=%q matches=%d want 2", a.respFindQuery, len(a.respFindMatches))
	}
	for i := 0; i < 4; i++ {
		d.apiFindBackspace()
	}
	if a.respFindQuery != "" || len(a.respFindMatches) != 0 {
		t.Fatalf("empty query: query=%q matches=%d", a.respFindQuery, len(a.respFindMatches))
	}
	if got := apiFindStatus(a); got != "" {
		t.Fatalf("status=%q want empty", got)
	}
}

// 下一个/上一个环绕，且无匹配时不移动。
func TestAPIFindMoveWraps(t *testing.T) {
	d := apiFindWindow(t)
	a := &d.app.api
	d.apiFindOpen()
	d.apiFindAppend("alpha")
	d.apiFindMove(true)
	if a.respFindCurrent != 1 {
		t.Fatalf("next current=%d want 1", a.respFindCurrent)
	}
	d.apiFindMove(true)
	d.apiFindMove(true)
	if a.respFindCurrent != 0 {
		t.Fatalf("next should wrap to 0, got %d", a.respFindCurrent)
	}
	d.apiFindMove(false)
	if a.respFindCurrent != 2 {
		t.Fatalf("prev should wrap to last, got %d", a.respFindCurrent)
	}
	for i := 0; i < 5; i++ {
		d.apiFindBackspace()
	}
	if a.respFindQuery != "" {
		t.Fatalf("query=%q want empty", a.respFindQuery)
	}
	if d.apiFindMove(true) {
		t.Fatal("move should report false when there is no match")
	}
}

// 命中区间按显示行裁剪；跨行匹配只高亮落在该行的部分。
func TestAPIFindRowRangesClipToRow(t *testing.T) {
	d := apiFindWindow(t)
	a := &d.app.api
	d.apiFindOpen()
	d.apiFindAppend("alpha")
	// 第 2 行 "  \"name\": \"alpha\"," 的 alpha 起点。
	rows := []apiCodeRow{{text: "  \"name\": \"alpha\",", start: 2}}
	if got := apiFindRowRanges(a, rows[0].start, rows[0].start+len(rows[0].text)); len(got) != 1 {
		t.Fatalf("row ranges=%d want 1", len(got))
	}
	// 只取该行内的那一段，且标记为当前命中。
	all := apiFindRowRanges(a, 0, len(a.response.body))
	if len(all) != 3 {
		t.Fatalf("all ranges=%d want 3", len(all))
	}
	if !all[0].cur {
		t.Fatal("first match should be current")
	}
	if all[1].cur || all[2].cur {
		t.Fatal("only the first match should be current")
	}
	// 空行/无交集行返回 nil。
	if got := apiFindRowRanges(a, 0, 1); len(got) != 0 {
		t.Fatalf("disjoint row should have no range, got %d", len(got))
	}
}

// 高亮切段保持文本完整：拼回去等于原 span，命中片段数量正确。
func TestAPICodeSplitSpanKeepsText(t *testing.T) {
	span := apiJSONSpan{text: "alpha and ALPHA", kind: apiJSONString}
	ranges := []apiCodeRange{{lo: 0, hi: 5, cur: true}, {lo: 10, hi: 15}}
	segs := apiCodeSplitSpan(span, 0, ranges)
	joined := ""
	hits := 0
	for _, s := range segs {
		joined += s.text
		if s.hit {
			hits++
		}
	}
	if joined != span.text {
		t.Fatalf("split lost text: %q want %q", joined, span.text)
	}
	if hits != 2 {
		t.Fatalf("hit segments=%d want 2", hits)
	}
	if !segs[0].cur {
		t.Fatal("first hit should be current")
	}
	// 无区间时退化为单段原文。
	if got := apiCodeSplitSpan(span, 0, nil); len(got) != 1 || got[0].text != span.text || got[0].hit {
		t.Fatalf("no-range split=%+v", got)
	}
}

// 命中定位把目标行滚入视口；已在视口内则不动。
func TestAPIFindScrollForBringsRowIntoView(t *testing.T) {
	if got := apiFindScrollFor(0, 3, 10); got != 0 {
		t.Fatalf("row already visible should keep scroll, got %d", got)
	}
	if got := apiFindScrollFor(0, 25, 10); got != 16 {
		t.Fatalf("below viewport: got %d want 16", got)
	}
	if got := apiFindScrollFor(20, 5, 10); got != 5 {
		t.Fatalf("above viewport: got %d want 5", got)
	}
	if got := apiFindScrollFor(7, -1, 10); got != 7 {
		t.Fatalf("no row should keep scroll, got %d", got)
	}
}

// 显示行保留原文字节偏移；换行会切出多行且偏移连续。
func TestAPICodeRowsKeepSourceOffsets(t *testing.T) {
	d := apiFindWindow(t)
	a := &d.app.api
	surface, _, ok := newIconBitmap(0, d.px(1200))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	dc := surface.dc
	wide := wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(400)}
	rows := apiCodeRows(d, dc, d.painter, wide, a.response.body, false)
	if len(rows) != 5 {
		t.Fatalf("rows=%d want 5", len(rows))
	}
	if rows[0].start != 0 {
		t.Fatalf("first row start=%d want 0", rows[0].start)
	}
	for i := 1; i < len(rows); i++ {
		if rows[i].start <= rows[i-1].start {
			t.Fatalf("row %d start %d not after row %d start %d", i, rows[i].start, i-1, rows[i-1].start)
		}
	}
	// 拼回去应还原原文（不含换行符）。
	joined := ""
	for _, r := range rows {
		if r.start != len(joined)+countNewlinesBefore(a.response.body, r.start) {
			t.Fatalf("row start %d does not match rebuilt offset %d", r.start, len(joined))
		}
		joined += r.text
	}
	// 窄宽度 + 换行：行数变多，但每行起点仍单调。
	narrow := wapi.RECT{Left: 0, Top: 0, Right: d.px(200), Bottom: d.px(400)}
	wrapped := apiCodeRows(d, dc, d.painter, narrow, a.response.body, true)
	if len(wrapped) <= len(rows) {
		t.Fatalf("wrap should produce more rows: %d vs %d", len(wrapped), len(rows))
	}
	for i := 1; i < len(wrapped); i++ {
		if wrapped[i].start < wrapped[i-1].start {
			t.Fatalf("wrapped row %d start %d went backwards", i, wrapped[i].start)
		}
	}
}

func countNewlinesBefore(s string, off int) int {
	n := 0
	for i := 0; i < off && i < len(s); i++ {
		if s[i] == '\n' {
			n++
		}
	}
	return n
}

// 查找条登记输入框与按钮命中区；关闭后不再登记。
func TestAPIFindBarRegistersHits(t *testing.T) {
	d := apiFindWindow(t)
	a := &d.app.api
	d.hits.reset()
	d.paintAPI(0, v5WorkArea(1200, 800))
	kinds := nightHits(d)
	if len(kinds["api-resp-find-open"]) != 1 {
		t.Fatalf("find toggle hit=%d want 1", len(kinds["api-resp-find-open"]))
	}
	if len(kinds["api-resp-find"]) != 0 {
		t.Fatalf("find input should be absent while closed, got %d", len(kinds["api-resp-find"]))
	}
	d.dispatch(act("api-resp-find-open", "", 0))
	if !a.respFindOpen {
		t.Fatal("find bar should open")
	}
	d.hits.reset()
	d.paintAPI(0, v5WorkArea(1200, 800))
	kinds = nightHits(d)
	for _, want := range []string{"api-resp-find", "api-resp-find-next", "api-resp-find-prev", "api-resp-find-case", "api-resp-find-close"} {
		if len(kinds[want]) != 1 {
			t.Fatalf("find bar hit %s=%d want 1", want, len(kinds[want]))
		}
	}
	// 输入链路：字符与退格都落到查询上。
	field := wapi.RECT{}
	for _, h := range d.hits.regions {
		if h.action.kind == "api-resp-find" {
			field = h.rect
			break
		}
	}
	if field.Right <= field.Left {
		t.Fatal("find field rect not registered")
	}
	// 按焦点链定位测地：避免响应区几何变化后坐标命中落到相邻控件。
	d.focusIndex = -1
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok && r.action.kind == "api-resp-find" {
			d.focusIndex = i
			break
		}
	}
	if d.focusIndex < 0 {
		t.Fatal("find field not in focus chain")
	}
	if !d.applyTextToFocus("al") {
		t.Fatal("text input should be accepted by find field")
	}
	if a.respFindQuery != "al" {
		t.Fatalf("query=%q want al", a.respFindQuery)
	}
	if !d.applyBackspaceToFocus() || a.respFindQuery != "a" {
		t.Fatalf("backspace: query=%q want a", a.respFindQuery)
	}
	d.dispatch(act("api-resp-find-close", "", 0))
	if a.respFindOpen {
		t.Fatal("find bar should close")
	}
}

// 光标映射：输入框为 I-beam，按钮为手型。
func TestAPIFindCursorMapping(t *testing.T) {
	if apiCursorID("api-resp-find") != 32513 {
		t.Fatal("find input should be I-beam")
	}
	for _, kind := range []string{"api-resp-find-open", "api-resp-find-close", "api-resp-find-next", "api-resp-find-prev", "api-resp-find-case"} {
		if apiCursorID(kind) != 32649 {
			t.Fatalf("%s should be hand cursor", kind)
		}
	}
}

// 响应体变化后重算匹配，避免高亮落在旧偏移上。
func TestAPIFindRefreshesWhenBodyChanges(t *testing.T) {
	d := apiFindWindow(t)
	a := &d.app.api
	d.apiFindOpen()
	d.apiFindAppend("alpha")
	before := len(a.respFindMatches)
	if before != 3 {
		t.Fatalf("matches=%d want 3", before)
	}
	a.response.body = `{"only":"one alpha here"}`
	d.hits.reset()
	d.paintAPI(0, v5WorkArea(1200, 800))
	if len(a.respFindMatches) != 1 {
		t.Fatalf("after body change matches=%d want 1", len(a.respFindMatches))
	}
	if a.respFindDoc != a.response.body {
		t.Fatal("find doc should track the new body")
	}
}

// 换行打开时滚动上限按实际显示行计算（此前按未折行行数，滚不到底）。
func TestAPIRespScrollLimitFollowsWrappedRows(t *testing.T) {
	d := apiFindWindow(t)
	a := &d.app.api
	a.response.body = ""
	for i := 0; i < 60; i++ {
		a.response.body += "{\"key\":\"a rather long value that will need wrapping in a narrow pane\"}\n"
	}
	surface, _, ok := newIconBitmap(0, 400)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	dc := surface.dc
	a.respWrap = true
	short := wapi.RECT{Left: 0, Top: 0, Right: 300, Bottom: 260}
	d.paintAPIResponse(dc, short)
	wrappedLimit := a.respScrollLimit
	a.respWrap = false
	d.paintAPIResponse(dc, short)
	flatLimit := a.respScrollLimit
	if wrappedLimit <= flatLimit {
		t.Fatalf("wrapped limit %d should exceed flat limit %d", wrappedLimit, flatLimit)
	}
}
