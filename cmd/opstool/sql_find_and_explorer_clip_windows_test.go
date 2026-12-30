package main

import (
	"fmt"
	"runtime"
	"testing"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/sqlstore"
)

func TestSQLFindBarRefocusTypingLiveRefreshAndLocalHover(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _, pane := sqlBugfixEditorWindow(t)
	d.findOverlayOn = true
	t.Cleanup(func() {
		d.findOverlayOn = false
		d.destroyFindBarWindow()
		d.find.open = false
	})
	barRect := box(20, 20, d.px(360), d.px(52))
	syncOverlay := func() {
		d.syncFindBarWindow(layout{findBar: barRect})
	}

	pane.SetText("alpha beta alpha ALPHA")
	d.sqlFindOpen()
	syncOverlay()
	if d.findBarHwnd == 0 {
		t.Fatal("overlay find bar window not created")
	}

	// 1. Append / toggle case / backspace update query and match counts immediately.
	d.sqlFindAppend("alpha")
	if d.find.query != "alpha" || len(d.find.matches) != 3 {
		t.Fatalf("append alpha: query=%q matches=%d want 3", d.find.query, len(d.find.matches))
	}
	d.sqlFindToggleCase() // case-sensitive: "ALPHA" excluded -> 2
	if !d.find.caseSensitive || len(d.find.matches) != 2 {
		t.Fatalf("case toggle: caseSensitive=%v matches=%d want 2", d.find.caseSensitive, len(d.find.matches))
	}
	d.sqlFindBackspace()
	if d.find.query != "alph" || len(d.find.matches) != 2 {
		t.Fatalf("backspace: query=%q matches=%d want alph / 2", d.find.query, len(d.find.matches))
	}

	// 2. Refocus after focus moved to editor: dispatchFindBarAction must not jump next item.
	wapi.SetFocus(pane.Hwnd())
	d.focusAfterPaint = action{}
	d.focusIndex = -1
	d.find.current = 1
	d.dispatchFindBarAction(act("sql-find-input", "", 0))
	if d.find.current != 1 {
		t.Fatalf("clicking find input jumped match index: current=%d want 1", d.find.current)
	}
	if d.focusAfterPaint.kind != "sql-find-input" || !d.keyboardFocus || !d.isSQLFindInputFocused() {
		t.Fatalf("find input not focused: afterPaint=%+v kb=%v isFocused=%v",
			d.focusAfterPaint, d.keyboardFocus, d.isSQLFindInputFocused())
	}

	// 3. Editor live edits passively refresh matches/count and NEVER rewrite user caret/selection.
	d.find.caseSensitive = false
	d.sqlFindRefresh()
	endPos := len(pane.GetText())
	pane.ReplaceRange(endPos, endPos, " alpha")
	hdr := slimNotifyHeader{HwndFrom: pane.Hwnd(), Code: 2008}
	// 模拟主窗 WM_NOTIFY 投递（测试窗口未设为全局 nativeUI，直接走生产通知处理函数）。
	d.handleScintillaScrollNotification(unsafe.Pointer(&hdr))
	if len(d.find.matches) != 4 {
		t.Fatalf("SCN_MODIFIED hook did not refresh matches=%d want 4 after inserting 4th alpha", len(d.find.matches))
	}
	// Set an explicit selection, then force passive refresh and assert selection is untouched.
	pane.SetSelection(6, 12)
	startBefore, endBefore := pane.Selection()
	d.find.document = "" // force passive refresh to recompute against current document
	d.sqlFindRefreshPassive()
	startAfter, endAfter := pane.Selection()
	if startAfter != startBefore || endAfter != endBefore || startBefore != 6 || endBefore != 12 {
		t.Fatalf("passive refresh stole editor selection: before=(%d,%d) after=(%d,%d)", startBefore, endBefore, startAfter, endAfter)
	}
	if len(d.find.matches) != 4 {
		t.Fatalf("passive refresh altered matches: %d want 4", len(d.find.matches))
	}
	// Direct SCN_MODIFIED notification path also refreshes passively without touching caret.
	pane.ReplaceRange(endPos+len(" alpha"), endPos+len(" alpha"), " ALPHA")
	hdr = slimNotifyHeader{HwndFrom: pane.Hwnd(), Code: 2008}
	d.handleScintillaScrollNotification(unsafe.Pointer(&hdr))
	if len(d.find.matches) != 5 {
		t.Fatalf("passive refresh matches=%d want 5 after SCN_MODIFIED", len(d.find.matches))
	}
	pane.SetSelection(3, 8)
	d.handleScintillaScrollNotification(unsafe.Pointer(&hdr)) // same text -> early return, caret untouched
	keepS, keepE := pane.Selection()
	if keepS != 3 || keepE != 8 {
		t.Fatalf("passive refresh on unchanged text moved caret: (%d,%d)", keepS, keepE)
	}

	// 4. Local hoverState matches overlay buttons and paintFindBarOverlay restores d.paintHover.
	w := barRect.Right - barRect.Left
	h := barRect.Bottom - barRect.Top
	edge := max(w, h)
	surfA, pxA, ok := newIconBitmap(0, edge)
	if !ok {
		t.Fatal("DIB A")
	}
	defer surfA.release()
	surfB, pxB, ok := newIconBitmap(0, edge)
	if !ok {
		t.Fatal("DIB B")
	}
	defer surfB.release()

	hover := findBarHoverFor(d.findBarHwnd)
	hover.leave(d.findBarHwnd)
	d.paintFindBarOverlay(surfA.dc, w, h)
	flushIconGDI.Call()

	regVal, _ := findBarHits.Load(d.findBarHwnd)
	reg := regVal.(*hitRegistry)
	kinds := []string{"sql-find-case", "sql-find-prev", "sql-find-next", "sql-find-close"}
	rects := map[string]wapi.RECT{}
	for _, k := range kinds {
		found := false
		for _, r := range reg.regions {
			if r.action.kind == k {
				rects[k] = r.rect
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("overlay local hit missing %s", k)
		}
	}

	// Hover each button in local coords and verify pixel-level highlight change for Aa and clean focus restore.
	savedMainHover := &d.windowHover
	d.paintHover = savedMainHover
	for _, k := range kinds {
		r := rects[k]
		cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
		if hit, ok := reg.at(cx, cy); !ok || hit.action.kind != k {
			t.Fatalf("local coord lookup at (%d,%d) did not hit %s", cx, cy, k)
		}
		hover.update(cx, cy, true)
		d.paintFindBarOverlay(surfB.dc, w, h)
		if d.paintHover != savedMainHover {
			t.Fatal("paintFindBarOverlay did not restore main d.paintHover")
		}
		if k == "sql-find-case" {
			flushIconGDI.Call()
			diff := 0
			for y := r.Top; y < r.Bottom; y++ {
				for x := r.Left; x < r.Right; x++ {
					if pxA[int(y)*int(edge)+int(x)] != pxB[int(y)*int(edge)+int(x)] {
						diff++
					}
				}
			}
			if diff == 0 {
				t.Fatal("Aa button local hover did not change painted pixels")
			}
		}
	}
	findBarProc(d.findBarHwnd, wmMouseLeave, 0, 0)
	if hover.active {
		t.Fatal("WM_MOUSELEAVE did not clear find bar local hover")
	}

	// 5. WM_CHAR = 0x0102 appends/backspaces; 0x0300 (WM_CUT) must NOT append.
	qBefore := d.find.query
	findBarProc(d.findBarHwnd, 0x0102, uintptr('Z'), 0)
	if d.find.query != qBefore+"Z" {
		t.Fatalf("WM_CHAR 0x0102 did not append: before=%q after=%q", qBefore, d.find.query)
	}
	findBarProc(d.findBarHwnd, 0x0102, 0x08, 0)
	if d.find.query != qBefore {
		t.Fatalf("WM_CHAR backspace 0x08 failed: query=%q", d.find.query)
	}
	findBarProc(d.findBarHwnd, 0x0300, 0, 0)
	if d.find.query != qBefore {
		t.Fatalf("0x0300 wrongly handled as append: query=%q", d.find.query)
	}

	// 6. Focus caret & border painted (pixels differ from unfocused state) and open/close GDI stability.
	d.focusSQLFindInputNow()
	if !d.isSQLFindInputFocused() {
		t.Fatal("expected find input focused after focusSQLFindInputNow")
	}
	surfFocus, pxF, ok := newIconBitmap(0, edge)
	if !ok {
		t.Fatal("DIB focus")
	}
	defer surfFocus.release()
	d.paintFindBarOverlay(surfFocus.dc, w, h)
	flushIconGDI.Call()
	hover.update(2, h-2, false)
	hover.leave(d.findBarHwnd)
	wapi.SetFocus(pane.Hwnd())
	d.focusAfterPaint = action{}
	d.paintFindBarOverlay(surfB.dc, w, h)
	flushIconGDI.Call()
	caretDiff := 0
	for y := 0; y < int(h); y++ {
		for x := 0; x < int(w)-int(d.px(180)); x++ {
			if pxF[y*int(edge)+x] != pxB[y*int(edge)+x] {
				caretDiff++
			}
		}
	}
	if caretDiff == 0 {
		t.Fatal("focused find input did not paint focus border / caret")
	}

	d.sqlFindClose()
	d.findOverlayOn = true
	d.sqlFindOpen()
	syncOverlay()
	flushIconGDI.Call()
	gdiBefore := gdiHandleCount()
	for i := 0; i < 10; i++ {
		d.sqlFindClose()
		d.sqlFindOpen()
		syncOverlay()
		d.paintFindBarOverlay(surfA.dc, w, h)
	}
	d.sqlFindClose()
	flushIconGDI.Call()
	gdiAfter := gdiHandleCount()
	if gdiAfter > gdiBefore {
		t.Fatalf("find bar open/close GDI leak: before=%d after=%d", gdiBefore, gdiAfter)
	}
	t.Logf("find bar 10 open/close cycles GDI: before=%d after=%d", gdiBefore, gdiAfter)
}

func TestExplorerHistoryClearNotHijackedWhenScrolled(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(300), Bottom: d.px(760)}
	d.layout = d.computeLayout(rect)
	edge := max(rect.Right, rect.Bottom)
	surface, _, ok := newIconBitmap(0, edge)
	if !ok {
		t.Fatal("DIB")
	}
	defer surface.release()

	s.explorer.tab = v4TabHistory
	s.explorer.hist = make([]explorerHistoryEntry, 20)
	for i := range s.explorer.hist {
		s.explorer.hist[i] = explorerHistoryEntry{
			id:     fmt.Sprintf("h-%d", i),
			label:  fmt.Sprintf("历史查询 %d", i),
			sql:    fmt.Sprintf("SELECT %d FROM t", i),
			status: sqlstore.HistorySuccess,
		}
	}
	d.app.sidebarScroll = d.px(18)

	viewportOf := func() wapi.RECT {
		content := d.v4VisibleContent(rect, s)
		rows := d.v4BuildRows(s, content)
		return d.v4ScrollMetricsOf(surface.dc, content, rows, s).viewport
	}

	// 1. Scroll puts first row partially behind the filter bar; hover directly over "清空".
	d.hits.reset()
	d.paintExplorerV4(surface.dc, rect, s)
	var clearR wapi.RECT
	foundClear := false
	for _, h := range d.hits.regions {
		if h.action.kind == "explorer-hist-clear" {
			clearR, foundClear = h.rect, true
			break
		}
	}
	if !foundClear {
		t.Fatal("explorer-hist-clear button hit missing")
	}
	cx, cy := (clearR.Left+clearR.Right)/2, (clearR.Top+clearR.Bottom)/2
	d.windowHover.update(cx, cy, true)
	d.hits.reset()
	d.paintExplorerV4(surface.dc, rect, s)

	hit, ok := d.hits.at(cx, cy)
	if !ok || hit.action.kind != "explorer-hist-clear" {
		t.Fatalf("clear button hijacked by scrolled row: hit=%+v ok=%v", hit.action, ok)
	}
	vp := viewportOf()
	for _, h := range d.hits.regions {
		if h.action.kind == "explorer-hist" || h.action.kind == "explorer-hist-insert" {
			if h.rect.Top < vp.Top || h.rect.Bottom > vp.Bottom {
				t.Fatalf("history row hit escaped viewport: rect=%+v viewport=%+v", h.rect, vp)
			}
		}
	}

	// 2. Bottom tab bar ("对象 / 收藏 / 历史") must not be hijacked by rows scrolled past bottom.
	var tabR wapi.RECT
	foundTab := false
	for _, h := range d.hits.regions {
		if h.action.kind == "explorer-tab" {
			tabR, foundTab = h.rect, true
			break
		}
	}
	if !foundTab {
		t.Fatal("bottom explorer-tab segment hit missing")
	}
	tx, ty := (tabR.Left+tabR.Right)/2, (tabR.Top+tabR.Bottom)/2
	d.windowHover.update(tx, ty, true)
	d.hits.reset()
	d.paintExplorerV4(surface.dc, rect, s)
	if th, ok := d.hits.at(tx, ty); !ok || th.action.kind != "explorer-tab" {
		t.Fatalf("bottom tab bar hijacked by row hit: hit=%+v ok=%v", th.action, ok)
	}

	// 3. Same viewport containment holds on Objects and Favorites pages.
	s.explorer.tab = v4TabObjects
	d.app.sidebarScroll = d.px(17)
	d.hits.reset()
	d.paintExplorerV4(surface.dc, rect, s)
	vpObj := viewportOf()
	for _, h := range d.hits.regions {
		if h.action.kind == "explorer-node" || h.action.kind == "explorer-toggle" || h.action.kind == "explorer-menu" {
			if h.rect.Top < vpObj.Top || h.rect.Bottom > vpObj.Bottom {
				t.Fatalf("objects row hit escaped viewport: rect=%+v viewport=%+v", h.rect, vpObj)
			}
		}
	}
}
