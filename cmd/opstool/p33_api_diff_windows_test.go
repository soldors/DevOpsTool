package main

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
	"github.com/twgh/xcgui/wapi"
)

func snapshotOwnedModalHWNDForP33(d *nativeWindow) uintptr {
	h, _, _ := user32.NewProc("GetWindow").Call(d.hwnd, 6) // GW_ENABLEDPOPUP
	return h
}

func p33ClickModalPoint(d *nativeWindow, pt gfx.Point) {
	hwnd := snapshotOwnedModalHWNDForP33(d)
	if hwnd == 0 {
		return
	}
	lp := packPoint16(wapi.POINT{X: pt.X, Y: pt.Y})
	wapi.SendMessageW(hwnd, 0x0201, 1, lp)
	wapi.SendMessageW(hwnd, 0x0202, 0, lp)
}

func p33AssertAPIDiffLayoutHealthy(t *testing.T, st *winuiAPIDiffView, hwnd uintptr) {
	t.Helper()
	var client wapi.RECT
	if !wapi.GetClientRect(hwnd, &client) {
		t.Fatal("GetClientRect failed for API diff modal")
	}
	rects := map[string]gfx.Rect{
		"summary": st.summaryR, "msg": st.msgR, "diff": st.diffBox,
		"prev": st.prevR, "next": st.nextR, "copy": st.copyR, "close": st.closeR,
	}
	for name, r := range rects {
		if r.Right <= r.Left || r.Bottom <= r.Top || r.Left < client.Left || r.Top < client.Top || r.Right > client.Right || r.Bottom > client.Bottom {
			t.Fatalf("rect %s invalid/outside client: %+v client=%+v", name, r, client)
		}
	}
	btns := []gfx.Rect{st.prevR, st.nextR, st.copyR, st.closeR}
	for i := 0; i < len(btns); i++ {
		for j := i + 1; j < len(btns); j++ {
			a, b := btns[i], btns[j]
			if a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom {
				t.Fatalf("footer buttons overlap: i=%d %+v j=%d %+v", i, a, j, b)
			}
		}
	}
	if st.summaryR.Bottom > st.diffBox.Top || st.diffBox.Bottom > st.prevR.Top {
		t.Fatalf("summary/diff/footer vertical overlap: summary=%+v diff=%+v btn=%+v", st.summaryR, st.diffBox, st.prevR)
	}
}

func p33SetAPIDiffPair(a *apiState, before, after string) {
	a.acceptAPIResponse(&apiResponse{reqID: 101, status: "200 OK", code: 200, body: before, elapsed: 11 * time.Millisecond})
	a.acceptAPIResponse(&apiResponse{reqID: 102, status: "200 OK", code: 201, body: after, elapsed: 22 * time.Millisecond})
}

func TestP33APIResponseDiffWinUIHostSmoke(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := polishModalWindow(t)
	defer d.closeModal()
	d.app.module = moduleAPI
	d.app.api = newAPIState()
	p33SetAPIDiffPair(&d.app.api, "{\n  \"a\": 1\n}", "{\n  \"a\": 2\n}")
	if !d.openAPIResponseDiff() {
		t.Fatal("openAPIResponseDiff failed")
	}
	if !d.modal.open || d.modal.kind != modalAPIDiff || d.modal.winuiWin == nil {
		t.Fatalf("expected owned WinUI modal for API diff, got open=%v winuiWin=%v", d.modal.open, d.modal.winuiWin != nil)
	}
	if d.modal.width != d.px(860) || d.modal.height != d.px(580) {
		t.Fatalf("API diff DIP size changed: %d x %d", d.modal.width, d.modal.height)
	}
}

func TestP33APIResponseDiffEligibilityAndSizeBounds(t *testing.T) {
	d, _ := polishModalWindow(t)
	defer d.closeModal()
	d.app.module = moduleAPI
	d.app.api = newAPIState()
	a := &d.app.api

	// 不可用响应类型：错误、截断、空正文、NUL、二进制 content-type、512KiB+1。
	ineligible := []*apiResponse{
		{code: 500, err: "request failed", body: "error body"},
		{code: 200, body: "truncated body", truncate: true},
		{code: 200, body: ""},
		{code: 200, body: "abc\x00def"},
		{code: 200, body: "binary-like", headers: []apiHeader{{key: "Content-Type", value: "application/octet-stream"}}},
		{code: 200, body: "png bytes", headers: []apiHeader{{key: "content-type", value: "image/png"}}},
	}
	for i, r := range ineligible {
		if apiResponseBodyEligible(r) {
			t.Fatalf("case %d unexpectedly eligible: %+v", i, r)
		}
	}
	okResp := &apiResponse{code: 200, body: "plain text", headers: []apiHeader{{key: "Content-Type", value: "text/plain; charset=utf-8"}}}
	if !apiResponseBodyEligible(okResp) {
		t.Fatal("plain text response should be eligible")
	}
	if d.openAPIResponseDiff() {
		t.Fatal("openAPIResponseDiff succeeded without response pair")
	}
	if !d.app.toastVisible(time.Now()) || d.modal.open {
		t.Fatalf("unavailable open should show toast and keep modal closed: toast=%v open=%v", d.app.toastVisible(time.Now()), d.modal.open)
	}

	// 512 KiB 字节上限边界（用换行避免 NUL 检查）。
	big512 := strings.Repeat("x", apiResponseDiffMaxBytes)
	if !apiResponseBodyEligible(&apiResponse{code: 200, body: big512}) {
		t.Fatal("exact 512 KiB text body should be eligible")
	}
	if apiResponseBodyEligible(&apiResponse{code: 200, body: big512 + "y"}) {
		t.Fatal("512 KiB + 1 body should be ineligible")
	}
	// 2,000 行边界与 2,001 行超限提示。
	l2000 := strings.TrimRight(strings.Repeat("line\n", apiResponseDiffMaxLines), "\n")
	if r := apiLineDiff(l2000, l2000); r.TooLarge {
		t.Fatal("exact 2000 lines must not degrade as TooLarge")
	}
	l2001 := strings.TrimRight(strings.Repeat("line\n", apiResponseDiffMaxLines+1), "\n")
	p33SetAPIDiffPair(a, "base\n", l2001)
	// 512 KiB 内但超 2000 行的文本正文 eligible 通过、diff 结果标记 TooLarge。
	a.responseBodyDiff.BeforeBody = "x"
	a.responseBodyDiff.AfterBody = l2001
	a.responseBodyDiff.Available = true
	a.response = &apiResponse{code: 200, body: "short", err: "", truncate: false}
	if !apiCanShowResponseDiff(a) {
		t.Fatal("2001-line body below 512KiB should pass response-level eligibility (line guard is diff-level)")
	}
	if !d.openAPIResponseDiff() {
		t.Fatal("openAPIResponseDiff failed for TooLarge pair")
	}
	st := d.modal.apiDiff
	_ = snapshotOwnedModal(t, d)
	if !st.result.TooLarge || st.canNav() || st.dv.HunkCount() != 0 {
		t.Fatalf("TooLarge view must show warning and disable hunk nav: %+v", st.result)
	}
	msg, warn := st.messageText()
	if !warn || msg != st.result.Message {
		t.Fatalf("TooLarge warning text not surfaced: %q warn=%v", msg, warn)
	}
	// 超限复制也严格使用原 apiUnifiedDiffText 返回值。
	prevW := clipboardWriter
	defer func() { clipboardWriter = prevW }()
	clip := ""
	clipboardWriter = func(_ uintptr, s string) bool { clip = s; return true }
	st.copyDiff(nil)
	if clip != apiUnifiedDiffText(st.diff.BeforeBody, st.diff.AfterBody) || clip != st.result.Message {
		t.Fatalf("TooLarge copy did not use original apiUnifiedDiffText: %q", clip)
	}
	d.closeModal()
}

func TestP33APIDiffContentTypesLineNumbersFoldsAndHunkNav(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	cases := []struct {
		name          string
		before, after string
	}{
		{"plain", "hello\nworld\nfoo\n", "hello\nearth\nfoo\n"},
		{"chinese", "第一行\n第二行中文\n第三行", "第一行\n第二行改了\n第三行\n第四行"},
		{"json", "{\n  \"a\": 1\n}", "{\n  \"a\": 1,\n  \"b\": 2\n}"},
		{"xml", "<root>\n  <a>1</a>\n</root>", "<root>\n  <a>1</a>\n  <b>2</b>\n</root>"},
	}
	for _, tc := range cases {
		d, _ := polishModalWindow(t)
		d.app.module = moduleAPI
		d.app.api = newAPIState()
		p33SetAPIDiffPair(&d.app.api, tc.before, tc.after)
		if !d.openAPIResponseDiff() {
			t.Fatalf("%s open failed", tc.name)
		}
		st := d.modal.apiDiff
		_ = snapshotOwnedModal(t, d)
		// 行号映射严格对应 apiLineDiff 的 OldNo/NewNo；Add/Delete Op 一一对应。
		vis := apiLineDiffVisible(st.result.Entries)
		if len(st.lines) != len(vis) {
			t.Fatalf("%s converted line count %d != visible %d", tc.name, len(st.lines), len(vis))
		}
		for i, e := range vis {
			ln := st.lines[i]
			switch e.Kind {
			case apiLineDiffAdd:
				if ln.Op != widget.DiffInsert || ln.RightNo != e.NewNo || ln.RightText != e.Text {
					t.Fatalf("%s add mapping wrong at %d: %+v want %+v", tc.name, i, ln, e)
				}
			case apiLineDiffDelete:
				if ln.Op != widget.DiffDelete || ln.LeftNo != e.OldNo || ln.LeftText != e.Text {
					t.Fatalf("%s del mapping wrong at %d: %+v want %+v", tc.name, i, ln, e)
				}
			case apiLineDiffSame:
				if ln.Op != widget.DiffEqual || ln.LeftNo != e.OldNo || ln.RightNo != e.NewNo {
					t.Fatalf("%s same mapping wrong: %+v", tc.name, ln)
				}
			case apiLineDiffFold:
				if ln.Op != widget.DiffEqual || ln.LeftNo != 0 || ln.RightNo != 0 || ln.LeftText != e.Text {
					t.Fatalf("%s fold not neutral DiffEqual: %+v", tc.name, ln)
				}
			}
		}
		// 期望 hunk 数 = 原始非折叠连续变更段数（折叠段不计入）。
		wantHunks := 0
		inHunk := false
		for _, e := range vis {
			if e.Kind == apiLineDiffFold || e.Kind == apiLineDiffSame {
				inHunk = false
				continue
			}
			if !inHunk {
				wantHunks++
				inHunk = true
			}
		}
		if st.dv.HunkCount() != wantHunks {
			t.Fatalf("%s HunkCount=%d want %d (folds excluded)", tc.name, st.dv.HunkCount(), wantHunks)
		}
		d.closeModal()
		if !st.closed || d.modal.apiDiff != nil {
			t.Fatal("view cleanup failed after close")
		}
	}

	// 不变、纯增、纯删、长行、折叠与多 hunk 导航定位。
	d, _ := polishModalWindow(t)
	defer d.closeModal()
	d.app.module = moduleAPI
	d.app.api = newAPIState()
	p33SetAPIDiffPair(&d.app.api, "same\nbody\n", "same\nbody\n")
	if !d.openAPIResponseDiff() {
		t.Fatal("identical open failed")
	}
	stSame := d.modal.apiDiff
	_ = snapshotOwnedModal(t, d)
	if stSame.result.Added != 0 || stSame.result.Removed != 0 || stSame.dv.HunkCount() != 0 || stSame.canNav() {
		t.Fatalf("identical response hunk/nav wrong: %+v", stSame.result)
	}
	if m, _ := stSame.messageText(); !strings.Contains(m, "两份响应正文一致") {
		t.Fatalf("identical message missing: %q", m)
	}
	d.closeModal()

	// 纯增 / 纯删
	p33SetAPIDiffPair(&d.app.api, "", "add1\nadd2\n")
	// 注意 BeforeBody 为空字符串时 apiLineDiffSplitLines 返回 nil 行，直接走行 diff 验证纯增/纯删映射。
	resAdd := apiLineDiff("a\nb", "a\nb\nc\nd")
	resDel := apiLineDiff("a\nb\nc", "a")
	if resAdd.Added != 2 || resAdd.Removed != 0 || resDel.Added != 0 || resDel.Removed != 2 {
		t.Fatalf("pure add/del counts wrong: %+v %+v", resAdd, resDel)
	}
	p33SetAPIDiffPair(&d.app.api, "a\nb", "a\nb\nc\nd")
	_ = d.openAPIResponseDiff()
	stP := d.modal.apiDiff
	_ = snapshotOwnedModal(t, d)
	if stP.result.Added != 2 || stP.result.Removed != 0 {
		t.Fatal("pure add summary wrong")
	}
	d.closeModal()

	// 多 hunk + 折叠段：3 个独立变更段，中间间隔 >= 20 行未变内容。
	var oldLines, newLines []string
	for i := 0; i < 90; i++ {
		oldLine := fmt.Sprintf("ctx line %02d", i)
		newLine := oldLine
		switch i {
		case 5:
			oldLine = "old A"
			newLine = "new A"
		case 40:
			oldLine = "old B"
			newLine = "new B"
		case 80:
			oldLine = "old C"
			newLine = "new C"
		}
		oldLines = append(oldLines, oldLine)
		newLines = append(newLines, newLine)
	}
	longOld := strings.Repeat("LONGOLD-", 400)
	longNew := strings.Repeat("LONGNEW-", 400)
	oldBody := strings.Join(oldLines, "\n") + "\n" + longOld
	newBody := strings.Join(newLines, "\n") + "\n" + longNew
	p33SetAPIDiffPair(&d.app.api, oldBody, newBody)
	if !d.openAPIResponseDiff() {
		t.Fatal("multi-hunk fold open failed")
	}
	stF := d.modal.apiDiff
	_ = snapshotOwnedModal(t, d)
	hc := stF.dv.HunkCount()
	if hc != 4 || stF.folded == 0 {
		// 3 段修改 + 长行修改 = 4 个 hunk（长行也是修改行）。
		t.Fatalf("expected 4 hunks (3 separated + long line) and folds>0: hc=%d folds=%d", hc, stF.folded)
	}
	// 验证折叠段是 DiffEqual：st.lines 中非 DiffEqual 连续段数恰为 hc（折叠行断开并排除在段外）。
	runs := 0
	inRun := false
	for _, ln := range stF.lines {
		if ln.Op == widget.DiffEqual {
			inRun = false
			continue
		}
		if !inRun {
			runs++
			inRun = true
		}
	}
	if runs != hc {
		t.Fatalf("non-equal runs %d != HunkCount %d (folds must break and not count)", runs, hc)
	}
	// NextHunk 每次轮转有效且当前序号按 1..hc 循环；PrevHunk 反向回到 hc-1。
	for k := 1; k <= hc+1; k++ {
		stF.nextChange()
		wantCur := ((k - 1) % hc) + 1
		if stF.curHunk != wantCur {
			t.Fatalf("NextHunk step %d curHunk=%d want %d", k, stF.curHunk, wantCur)
		}
	}
	stF.prevChange()
	if stF.curHunk != hc {
		t.Fatalf("prevChange wrap from hunk 1 curHunk=%d want %d", stF.curHunk, hc)
	}
	stF.prevChange()
	if stF.curHunk != hc-1 {
		t.Fatalf("second prevChange curHunk=%d want %d", stF.curHunk, hc-1)
	}
	// 长行文本完整保留在 Lines 中（不截断数据源）。
	foundLong := false
	for _, l := range stF.lines {
		if strings.Contains(l.RightText, "LONGNEW-") && len(l.RightText) >= 3000 {
			foundLong = true
		}
	}
	if !foundLong {
		t.Fatal("long line was truncated in DiffView source")
	}

	// 复制完整 unified diff：不受折叠、屏幕截断、选区影响；切换响应也不串对 A/B。
	prevW := clipboardWriter
	defer func() { clipboardWriter = prevW }()
	clip := ""
	clipboardWriter = func(_ uintptr, s string) bool { clip = s; return true }
	stF.dv.SetSelection(1, 4)
	stF.dv.Offset = 20
	stF.copyDiff(nil)
	wantUnified := apiUnifiedDiffText(oldBody, newBody)
	if clip != wantUnified || clip == stF.dv.SelectedText() {
		t.Fatal("copy did not equal full original apiUnifiedDiffText independent of selection")
	}
	// 复制按钮真实点击同样复制完整快照。
	_ = snapshotOwnedModal(t, d)
	p33ClickModalPoint(d, gfx.Point{X: (stF.copyR.Left + stF.copyR.Right) / 2, Y: (stF.copyR.Top + stF.copyR.Bottom) / 2})
	if clip != wantUnified {
		t.Fatal("copy button click did not write full unified diff")
	}
	// 收到新响应后，打开的预览仍绑定打开时快照（不会把旧 A 与新 C 配对）。
	p33SetAPIDiffPair(&d.app.api, "totally different A\n", "totally different C\n")
	clip = ""
	stF.copyDiff(nil)
	if clip != wantUnified {
		t.Fatal("new response changed already-open diff copy pairing")
	}
	if stF.summaryText() != fmt.Sprintf("状态 %d → %d · 耗时 %d ms → %d ms · 新增 %d 行 · 删除 %d 行", 200, 201, 11, 22, stF.result.Added, stF.result.Removed) {
		t.Fatalf("open snapshot summary changed after new response: %q", stF.summaryText())
	}
	// 复制失败提示：剪贴板写入器返回 false 时状态显示错误且剪贴板不变。
	clipboardWriter = func(_ uintptr, s string) bool { return false }
	stF.copyDiff(nil)
	if !stF.statusErr || stF.statusMsg == "" {
		t.Fatal("copy failure did not set visible error status")
	}
	d.closeModal()
}

func TestP33DiffButtonSpacing(t *testing.T) {
	for _, room := range []int32{820, 464, 183, 91, 20} {
		boxes := p33FitButtonRow(20, 20+room, []int32{108, 108, 152, 72}, 8, 28)
		for i, b := range boxes {
			if b.Left < 20 || b.Right > 20+room || b.Right <= b.Left || (i > 0 && b.Left < boxes[i-1].Right) {
				t.Fatalf("room %d, bad buttons: %+v", room, boxes)
			}
		}
		if last := boxes[3]; last.Right != 20+room || last.Right-last.Left > 72 {
			t.Errorf("close button absorbs spare width: %+v", last)
		}
	}
}

func TestP33APIDiffScrollSelectKeyboardAndCloseModes(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := polishModalWindow(t)
	defer d.closeModal()
	d.app.module = moduleAPI
	d.app.api = newAPIState()

	var b strings.Builder
	var a strings.Builder
	for i := 0; i < 120; i++ {
		fmt.Fprintf(&b, "line %03d old\n", i)
		if i%3 == 0 {
			fmt.Fprintf(&a, "line %03d NEW\n", i)
		} else {
			fmt.Fprintf(&a, "line %03d old\n", i)
		}
	}
	p33SetAPIDiffPair(&d.app.api, b.String(), a.String())
	if !d.openAPIResponseDiff() {
		t.Fatal("open scroll fixture failed")
	}
	_ = snapshotOwnedModal(t, d)
	st := d.modal.apiDiff
	w := d.modal.winuiWin
	mh := snapshotOwnedModalHWNDForP33(d)

	if !st.Key(w, host.KeyEvent{Key: 40, Shift: true}) || st.dv.Anchor != 0 || st.dv.Active != 1 || st.dv.SelectedText() == "" {
		t.Errorf("first Shift+Down produced invalid selection: %d..%d", st.dv.Anchor, st.dv.Active)
	}
	st.dv.SetSelection(-1, -1)
	// 滚轮真实消息滚动列表。
	if st.dv.Offset != 0 {
		t.Fatal("initial offset nonzero")
	}
	ptInDiff := gfx.Point{X: (st.diffBox.Left + st.diffBox.Right) / 2, Y: (st.diffBox.Top + st.diffBox.Bottom) / 2}
	wpt := wapi.POINT{X: int32(ptInDiff.X), Y: int32(ptInDiff.Y)}
	wapi.ClientToScreen(mh, &wpt)
	wapi.SendMessageW(mh, 0x020A, uintptr(65536-120)<<16, packPoint16(wpt))
	wapi.UpdateWindow(mh)
	if st.dv.Offset <= 0 {
		t.Fatalf("WM_MOUSEWHEEL did not scroll DiffView offset=%d", st.dv.Offset)
	}
	st.dv.Offset = 0

	// 键盘 Down/PageDown/Home/End/Shift 扩展与 F3 跳转。
	if !st.Key(w, host.KeyEvent{Key: 40}) || st.dv.Active != 1 {
		t.Fatalf("Down key selection wrong: active=%d", st.dv.Active)
	}
	if !st.Key(w, host.KeyEvent{Key: 34}) || st.dv.Active <= 1 {
		t.Fatal("PageDown did not advance selection")
	}
	if !st.Key(w, host.KeyEvent{Key: 35}) || st.dv.Active != len(st.lines)-1 {
		t.Fatalf("End did not go to last line: %d", st.dv.Active)
	}
	if !st.Key(w, host.KeyEvent{Key: 36}) || st.dv.Active != 0 {
		t.Fatalf("Home did not return to 0: %d", st.dv.Active)
	}
	if !st.Key(w, host.KeyEvent{Key: 40, Shift: true}) || st.dv.Anchor != 0 || st.dv.Active != 1 {
		t.Fatalf("Shift+Down did not extend selection: anchor=%d active=%d", st.dv.Anchor, st.dv.Active)
	}
	if !st.Key(w, host.KeyEvent{Key: 0x72}) { // F3
		t.Fatal("F3 key returned false")
	}
	if st.curHunk != 1 {
		t.Fatalf("F3 did not jump to first hunk: curHunk=%d", st.curHunk)
	}
	// 真实 WM_KEYDOWN 方向键到窗口（非修饰键由宿主分发到 KeyView）。
	wapi.SendMessageW(mh, wapi.WM_KEYDOWN, 40, 0)
	wapi.UpdateWindow(mh)

	// 点击正文行选行（选行命中与滚动条 IsScrollBar 区分）。
	targetIdx := min(st.dv.Offset+2, len(st.lines)-1)
	y := st.diffBox.Top + int32(targetIdx-st.dv.Offset)*st.lineH + st.lineH/2
	p33ClickModalPoint(d, gfx.Point{X: (st.diffBox.Left + st.diffBox.Right/2), Y: y})
	xText := st.diffBox.Left + (st.diffBox.Right-st.diffBox.Left)/4
	p33ClickModalPoint(d, gfx.Point{X: xText, Y: y})
	if st.dv.Active != targetIdx {
		t.Fatalf("body click selected wrong row: active=%d want %d", st.dv.Active, targetIdx)
	}
	lp := packPoint16(wapi.POINT{X: xText, Y: y + st.lineH})
	wapi.SendMessageW(mh, 0x0201, 1|4, lp) // MK_LBUTTON | MK_SHIFT
	wapi.SendMessageW(mh, 0x0202, 4, lp)
	if st.dv.Anchor != targetIdx || st.dv.Active != targetIdx+1 {
		t.Errorf("Shift+click lost anchor: %d..%d", st.dv.Anchor, st.dv.Active)
	}
	selText := st.dv.SelectedText()
	if selText == "" {
		t.Fatal("SelectedText empty after body row selection")
	}

	// 滚动条拖动：id 传非滚动条 id 时 IsScrollBar 为 false；真实滚动条轨道鼠标拖动移动 Offset 且不改变选区。
	if st.dv.IsScrollBar(12345) {
		t.Fatal("IsScrollBar true for bogus id")
	}
	anchorBeforeScroll, _ := st.dv.Anchor, st.dv.Active
	st.dv.Offset = 0
	// 直接用鼠标在 DiffView 自带滚动条轨道区域按下并向下拖。
	trackPt := gfx.Point{X: st.diffBox.Right - (6 * int32(w.DPI()) / 96), Y: st.diffBox.Top + 20}
	trackEnd := gfx.Point{X: trackPt.X, Y: st.diffBox.Top + (st.diffBox.Bottom-st.diffBox.Top)/2}
	mhh := snapshotOwnedModalHWNDForP33(d)
	wapi.SendMessageW(mhh, 0x0201, 1, packPoint16(wapi.POINT{X: int32(trackPt.X), Y: int32(trackPt.Y)}))
	wapi.SendMessageW(mhh, 0x0200, 1, packPoint16(wapi.POINT{X: int32(trackEnd.X), Y: int32(trackEnd.Y)}))
	wapi.SendMessageW(mhh, 0x0202, 0, packPoint16(wapi.POINT{X: int32(trackEnd.X), Y: int32(trackEnd.Y)}))
	wapi.UpdateWindow(mhh)
	if st.dv.Offset <= 0 {
		t.Fatalf("scrollbar track drag did not scroll: offset=%d", st.dv.Offset)
	}
	if st.dv.Anchor != anchorBeforeScroll {
		t.Fatal("scrollbar drag mutated selection anchor index")
	}

	// Ctrl+C 复制完整 unified diff 而非选区文本。
	clip := ""
	prevW := clipboardWriter
	clipboardWriter = func(_ uintptr, s string) bool { clip = s; return true }
	st.Key(w, host.KeyEvent{Key: 'C', Ctrl: true})
	if clip != apiUnifiedDiffText(st.diff.BeforeBody, st.diff.AfterBody) || clip == st.dv.SelectedText() {
		t.Fatal("Ctrl+C did not copy full unified diff")
	}
	clipboardWriter = prevW

	// 标题栏关闭消息（WM_CLOSE）关闭。
	wapi.SendMessageW(mh, wmClose, 0, 0)
	if d.modal.open || d.modal.apiDiff != nil || !st.closed {
		t.Fatal("WM_CLOSE did not close preview and cleanup")
	}
	// 重复关闭安全（幂等不崩溃）。
	d.closeModal()
	d.closeModal()

	// Esc 关闭、关闭按钮关闭、再次打开后宿主先关闭（DestroyWindow owner）。
	for _, mode := range []string{"esc", "button", "owner-destroy"} {
		dd, _ := polishModalWindow(t)
		dd.app.module = moduleAPI
		dd.app.api = newAPIState()
		p33SetAPIDiffPair(&dd.app.api, "a\nb\n", "a\nc\n")
		if !dd.openAPIResponseDiff() {
			t.Fatalf("%s fixture open failed", mode)
		}
		_ = snapshotOwnedModal(t, dd)
		st2 := dd.modal.apiDiff
		mh2 := snapshotOwnedModalHWNDForP33(dd)
		switch mode {
		case "esc":
			wapi.SendMessageW(mh2, wapi.WM_KEYDOWN, 27, 0)
		case "button":
			p33ClickModalPoint(dd, gfx.Point{X: (st2.closeR.Left + st2.closeR.Right) / 2, Y: (st2.closeR.Top + st2.closeR.Bottom) / 2})
		case "owner-destroy":
			wapi.DestroyWindow(dd.hwnd)
		}
		if dd.modal.open || dd.modal.winuiWin != nil || dd.modal.apiDiff != nil || !st2.closed {
			t.Fatalf("%s left state: open=%v winui=%v ref=%v closed=%v", mode, dd.modal.open, dd.modal.winuiWin != nil, dd.modal.apiDiff != nil, st2.closed)
		}
	}
}

func TestP33APIDiffThemesDPINarrowSwitchAndThirtyRounds(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	oldG := gDPI
	t.Cleanup(func() { gDPI = oldG })
	d, _ := polishModalWindow(t)
	defer d.closeModal()
	d.app.module = moduleAPI
	d.app.settings.UIScale = 100
	d.app.api = newAPIState()
	p33SetAPIDiffPair(&d.app.api, "line1\nline2\nline3\n", "line1\nCHANGED\nline3\nline4\n")

	// 亮暗 × 96/144/192 DPI 命中与矩形不重叠。
	for _, dark := range []bool{false, true} {
		for _, dpi := range []int32{96, 144, 192} {
			if !d.openAPIResponseDiff() {
				t.Fatalf("open dark=%v dpi=%d failed", dark, dpi)
			}
			w := d.modal.winuiWin
			hwnd := snapshotOwnedModalHWNDForP33(d)
			d.app.theme = newTheme(dark)
			w.SetTheme(modalTheme(d.app.theme))
			d.onDpiChanged(uintptr(dpi), 0)
			p19ResizeModal(t, d, hwnd, 860, 580)
			wapi.SendMessageW(hwnd, 0x02E0, uintptr(dpi)|uintptr(dpi)<<16, 0)
			if w.Snapshot() == nil || w.DPI() != dpi {
				t.Fatalf("dark=%v dpi=%d snapshot/DPI failed", dark, dpi)
			}
			st := d.modal.apiDiff
			p33AssertAPIDiffLayoutHealthy(t, st, hwnd)
			// 窄宽窗口：压到 440 DIP 宽时底栏按钮仍不重叠、不出界、不压住关闭键。
			p19ResizeModal(t, d, hwnd, 440, 580)
			p33AssertAPIDiffLayoutHealthy(t, st, hwnd)
			d.closeModal()
			if d.modal.open || d.modal.apiDiff != nil {
				t.Fatal("matrix round close failed")
			}
		}
	}
	d.app.theme = newTheme(false)
	d.dpi = 96

	// 同一实例 144→192→96 动态切换 3 轮，几何始终与当前 DPI 的 f.Bounds 一致。
	d.onDpiChanged(96, 0)
	if !d.openAPIResponseDiff() {
		t.Fatal("dynamic DPI fixture open failed")
	}
	hwnd := snapshotOwnedModalHWNDForP33(d)
	w := d.modal.winuiWin
	for round := 0; round < 3; round++ {
		for _, dpi := range []int32{144, 192, 96} {
			d.onDpiChanged(uintptr(dpi), 0)
			p19ResizeModal(t, d, hwnd, 860, 580)
			wapi.SendMessageW(hwnd, 0x02E0, uintptr(dpi)|uintptr(dpi)<<16, 0)
			w.Invalidate()
			wapi.UpdateWindow(hwnd)
			if w.DPI() != dpi || w.Snapshot() == nil {
				t.Fatalf("dynamic switch dpi=%d not applied", dpi)
			}
			p33AssertAPIDiffLayoutHealthy(t, d.modal.apiDiff, hwnd)
		}
	}
	d.closeModal()

	// 预热后同状态连续 30 轮打开、操作（跳转+复制到内存测试缝）、关闭：GDI/USER 净增 <= 0。
	prevW := clipboardWriter
	defer func() { clipboardWriter = prevW }()
	clipboardWriter = func(_ uintptr, s string) bool { return true }
	runRound := func(i int) {
		if !d.openAPIResponseDiff() {
			t.Fatalf("round %d open failed", i)
		}
		w := d.modal.winuiWin
		hwnd := snapshotOwnedModalHWNDForP33(d)
		_ = snapshotOwnedModal(t, d)
		st := d.modal.apiDiff
		st.nextChange()
		st.copyDiff(w)
		w.Invalidate()
		wapi.UpdateWindow(hwnd)
		if i%2 == 0 {
			wapi.SendMessageW(hwnd, wapi.WM_KEYDOWN, 27, 0)
		} else {
			d.closeModal()
		}
		if d.modal.open || d.modal.apiDiff != nil || d.modal.winuiWin != nil {
			t.Fatalf("round %d did not close cleanly", i)
		}
	}
	for i := 0; i < 5; i++ {
		runRound(i)
	}
	g0, u0 := gdiHandleCount(), userHandleCount()
	for i := 0; i < 30; i++ {
		runRound(100 + i)
	}
	g1, u1 := gdiHandleCount(), userHandleCount()
	t.Logf("P33 API diff 30 rounds open/nav/copy/close GDI %d -> %d USER %d -> %d", g0, g1, u0, u1)
	if g0 <= 0 || u0 <= 0 || g1 > g0 || u1 > u0 {
		t.Fatalf("API diff 30-round handle growth: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
	}
}
