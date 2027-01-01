package main

import (
	"fmt"
	"image"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/uitest"
	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

func p28VisualRect(r gfx.Rect) uitest.VisualRect {
	return uitest.VisualRect{Left: r.Left, Top: r.Top, Right: r.Right, Bottom: r.Bottom}
}

func p28ImageRect(img image.Image) uitest.VisualRect {
	b := img.Bounds()
	return uitest.VisualRect{Left: 0, Top: 0, Right: int32(b.Dx()), Bottom: int32(b.Dy())}
}

func p28ValidRect(r gfx.Rect) bool { return r.Right > r.Left && r.Bottom > r.Top }

func p28ScopeVisualScene(t *testing.T, d *nativeWindow, st *scopeFilterState, themeName, accentName string, dpi int32, img *image.RGBA, fs *gfx.FontSet) uitest.VisualScene {
	t.Helper()
	if st == nil || st.ui == nil || img == nil {
		t.Fatal("P28 scope scene missing modal state or snapshot")
	}
	ui := st.ui
	px := func(v int32) int32 { return uitest.VisualDipToPixels(v, dpi) }
	bounds := p28ImageRect(img)
	theme := modalTheme(d.app.theme)
	measure := func(role gfx.FontRole, text string) (int32, int32) {
		return fs.Font(role).MeasureText(0, text)
	}
	scene := uitest.VisualScene{
		Name:   fmt.Sprintf("p28-scope-%s-%s-%ddpi", themeName, accentName, dpi),
		Units:  uitest.VisualPixels,
		DPI:    dpi,
		Theme:  themeName,
		Accent: accentName,
		Bounds: bounds,
		Pixels: img,
	}

	// The host reserves a 38 DIP custom title bar; real content controls must
	// never enter it. The scope list is a legal clipping container.
	titlebar := uitest.VisualRect{Left: 0, Top: 0, Right: bounds.Right, Bottom: px(38)}
	scene.Nodes = append(scene.Nodes, uitest.VisualNode{
		ID: "titlebar", Parent: "root", Kind: "titlebar", Layout: titlebar, Visible: true, Required: true,
	})
	if p28ValidRect(ui.list) {
		scene.Containers = append(scene.Containers, uitest.VisualContainer{
			ID: "scope-list", Bounds: p28VisualRect(ui.list), Clip: true,
		})
	}

	searchR := p28VisualRect(ui.searchR)
	matchR := p28VisualRect(ui.matchR)
	scene.Nodes = append(scene.Nodes,
		uitest.VisualNode{ID: "scope-search", Parent: "root", Kind: "edit", Layout: searchR, Visible: true, Required: true},
		uitest.VisualNode{ID: "scope-match", Parent: "root", Kind: "label", Layout: matchR, Visible: true, Required: true},
	)
	if w, h := measure(gfx.FontSub, scopeFilterMatchLabel(st)); w > 0 && h > 0 {
		scene.Texts = append(scene.Texts, uitest.VisualTextProbe{
			ID: "scope-match-text", ControlID: "scope-match", Text: scopeFilterMatchLabel(st), Rect: matchR,
			Measured: uitest.VisualTextMetrics{Width: w, Height: h, Lines: 1, Source: "gfx.FontSet.Font(FontSub).MeasureText (GDI)"},
		})
	}
	scene.Contrasts = append(scene.Contrasts, uitest.VisualContrastProbe{
		ID: "scope-match-ink", ControlID: "scope-match", Kind: "text", Rect: matchR,
		Foreground: uint32(theme.Muted), Background: uint32(theme.CardSurface),
	})

	for i, r := range ui.chipRects {
		if i >= len(scopeFilterKindLabels) || !p28ValidRect(r) {
			continue
		}
		id := fmt.Sprintf("scope-kind-%d", i)
		rr := p28VisualRect(r)
		scene.Nodes = append(scene.Nodes, uitest.VisualNode{
			ID: id, Parent: "root", Kind: "button", Layout: rr, Visible: true, Required: true,
		})
		if i > 0 && p28ValidRect(ui.chipRects[i-1]) {
			scene.MinGaps = append(scene.MinGaps, uitest.VisualMinGap{A: fmt.Sprintf("scope-kind-%d", i-1), B: id, Min: px(6)})
		}
		label := scopeFilterKindLabels[i]
		if w, h := measure(gfx.FontBody, label); w > 0 && h > 0 {
			scene.Texts = append(scene.Texts, uitest.VisualTextProbe{
				ID: id + "-text", ControlID: id, Text: label, Rect: rr,
				Measured: uitest.VisualTextMetrics{Width: w, Height: h, Lines: 1, Source: "gfx.FontSet.Font(FontBody).MeasureText (GDI)"},
			})
		}
	}
	if searchR.Valid() && matchR.Valid() {
		scene.MinGaps = append(scene.MinGaps, uitest.VisualMinGap{A: "scope-search", B: "scope-match", Min: px(8)})
	}
	if titlebar.Valid() && searchR.Valid() {
		scene.MinGaps = append(scene.MinGaps, uitest.VisualMinGap{A: "titlebar", B: "scope-search", Min: px(8)})
	}

	// Visible rows: their logical rects may be clipped by the scroll viewport;
	// row text is explicitly allowed to ellipsize because scope detail/schema
	// columns can be narrower than the underlying text.
	for j, row := range ui.rowRects {
		mi := st.scroll.scroll + j
		if mi < 0 || mi >= len(st.matched) || !p28ValidRect(row) {
			continue
		}
		allIdx := st.matched[mi]
		if allIdx < 0 || allIdx >= len(st.all) {
			continue
		}
		item := st.all[allIdx]
		rowID := fmt.Sprintf("scope-row-%d", j)
		rr := p28VisualRect(row)
		scene.Nodes = append(scene.Nodes, uitest.VisualNode{
			ID: rowID, Parent: "scope-list", Kind: "row", Layout: rr, Visible: true, AllowClip: true,
		})
		key := st.itemKey(item)
		selected := st.selectedKeys[key]
		addRowText := func(suffix, text string, role gfx.FontRole, rect gfx.Rect) {
			if text == "" || !p28ValidRect(rect) {
				return
			}
			w, h := measure(role, text)
			if w <= 0 || h <= 0 {
				return
			}
			scene.Texts = append(scene.Texts, uitest.VisualTextProbe{
				ID: rowID + "-" + suffix, ControlID: rowID, Text: text, Rect: p28VisualRect(rect),
				Policy: uitest.VisualTextEllipsis, Ellipsis: "…",
				Measured: uitest.VisualTextMetrics{Width: w, Height: h, Lines: 1, Source: "gfx.FontSet.Font.MeasureText (GDI)"},
			})
		}
		iconRight := row.Left + px(26)
		nameX := iconRight + px(8)
		avail := row.Right - nameX - px(8)
		nameW := max(px(50), avail*45/100)
		schemaW := max(px(36), min(px(120), avail*22/100))
		nameRect := gfx.Rect{Left: nameX, Top: row.Top, Right: nameX + nameW, Bottom: row.Bottom}
		schemaLeft := nameX + nameW + px(6)
		schemaRect := gfx.Rect{Left: schemaLeft, Top: row.Top, Right: schemaLeft + schemaW, Bottom: row.Bottom}
		addRowText("name", item.name, gfx.FontBody, nameRect)
		addRowText("schema", item.schema, gfx.FontSub, schemaRect)
		detailRight := row.Right - px(8)
		if selected {
			detailRight = row.Right - px(18) - px(4)
		}
		detailLeft := max(schemaRect.Right+px(8), detailRight-px(180))
		if item.detail != "" && detailRight-detailLeft >= px(24) {
			addRowText("detail", item.detail, gfx.FontSub, gfx.Rect{Left: detailLeft, Top: row.Top, Right: detailRight, Bottom: row.Bottom})
		}
		if selected {
			check := gfx.Rect{Left: row.Right - px(18), Top: row.Top, Right: row.Right - px(4), Bottom: row.Bottom}
			if p28ValidRect(check) {
				scene.Contrasts = append(scene.Contrasts, uitest.VisualContrastProbe{
					ID: rowID + "-selected-checkmark", ControlID: rowID, Kind: "graphic", Rect: p28VisualRect(check),
					Foreground: uint32(theme.AccentText), Background: uint32(theme.Selected),
				})
			}
		}
	}

	// Footer buttons and their real-font label fit checks.
	type footerButton struct {
		id, label string
		rect      gfx.Rect
		enabled   bool
	}
	_, hasCurrent := st.currentItem()
	footer := []footerButton{
		{"scope-btn-locate", "定位对象", ui.btnLocate, hasCurrent},
		{"scope-btn-preview", "预览前 100 行", ui.btnPreview, hasCurrent},
		{"scope-btn-ddl", "查看 DDL", ui.btnDDL, hasCurrent},
		{"scope-btn-close", "关闭", ui.btnClose, true},
	}
	for i, b := range footer {
		if !p28ValidRect(b.rect) {
			continue
		}
		rr := p28VisualRect(b.rect)
		scene.Nodes = append(scene.Nodes, uitest.VisualNode{
			ID: b.id, Parent: "root", Kind: "button", Layout: rr, Visible: true, Required: true,
		})
		if i > 0 && p28ValidRect(footer[i-1].rect) {
			scene.MinGaps = append(scene.MinGaps, uitest.VisualMinGap{A: footer[i-1].id, B: b.id, Min: px(8)})
		}
		if w, h := measure(gfx.FontBody, b.label); w > 0 && h > 0 {
			scene.Texts = append(scene.Texts, uitest.VisualTextProbe{
				ID: b.id + "-text", ControlID: b.id, Text: b.label, Rect: rr,
				Measured: uitest.VisualTextMetrics{Width: w, Height: h, Lines: 1, Source: "gfx.FontSet.Font(FontBody).MeasureText (GDI)"},
			})
		}
	}
	return scene
}

var (
	p28User32        = windows.NewLazySystemDLL("user32.dll")
	p28Gdi32         = windows.NewLazySystemDLL("gdi32.dll")
	p28GetWindowRgn  = p28User32.NewProc("GetWindowRgn")
	p28CreateRectRgn = p28Gdi32.NewProc("CreateRectRgn")
	p28GetRgnBox     = p28Gdi32.NewProc("GetRgnBox")
	p28DeleteObject  = p28Gdi32.NewProc("DeleteObject")
)

// p28NativeEditAudit reads a real child EDIT's text and actual window region.
// A null region means the child is unclipped; a non-null region is translated
// from child coordinates into the modal client and intersected with expected
// viewport bounds by the caller. This is deliberately not inferred from the
// parent window bitmap.
type p28EditAudit struct {
	HWND       uintptr
	Text       string
	Box        uitest.VisualRect
	Clip       uitest.VisualRect
	RegionKind int
}

func p28InspectNativeEdit(t *testing.T, parent, edit uintptr) p28EditAudit {
	t.Helper()
	x, y, w, h := p19ControlRect(edit, parent)
	box := uitest.VisualRect{Left: x, Top: y, Right: x + w, Bottom: y + h}
	audit := p28EditAudit{
		HWND: edit, Text: nativeEditText(edit), Box: box, Clip: box,
	}
	rgn, _, _ := p28CreateRectRgn.Call(0, 0, 0, 0)
	if rgn == 0 {
		t.Fatal("CreateRectRgn failed")
	}
	defer p28DeleteObject.Call(rgn)
	kind, _, _ := p28GetWindowRgn.Call(edit, rgn)
	audit.RegionKind = int(kind)
	if kind != 0 {
		var rc wapi.RECT
		if ok, _, _ := p28GetRgnBox.Call(rgn, uintptr(unsafe.Pointer(&rc))); ok == 0 {
			t.Fatal("GetRgnBox failed for native edit")
		}
		audit.Clip = uitest.VisualRect{
			Left: box.Left + int32(rc.Left), Top: box.Top + int32(rc.Top),
			Right: box.Left + int32(rc.Right), Bottom: box.Top + int32(rc.Bottom),
		}
	}
	return audit
}

func p28ClickClientPoint(t *testing.T, hwnd uintptr, x, y int32) {
	t.Helper()
	point := uintptr(x) | uintptr(y)<<16
	wapi.SendMessageW(hwnd, 0x0201, 1, point)
	wapi.SendMessageW(hwnd, 0x0202, 0, point)
}

func p28AuditScopeNativeEdit(t *testing.T, d *nativeWindow, st *scopeFilterState, widthName string) {
	t.Helper()
	h := snapshotOwnedModal(t, d)
	w := d.modal.winuiWin
	img := w.Snapshot()
	if img == nil {
		t.Fatalf("%s: modal snapshot nil before edit audit", widthName)
	}
	client := p28ImageRect(img)
	edit := p19VisibleEditInRect(t, d, st.ui.searchR)
	if !wapi.IsWindowVisible(edit) {
		t.Fatalf("%s: native search EDIT is hidden", widthName)
	}
	initialMatched := len(st.matched)
	p19SetEditText(edit, "tbl_00")
	if got := nativeEditText(edit); got != "tbl_00" {
		t.Fatalf("%s: native EDIT content mismatch: got %q want %q", widthName, got, "tbl_00")
	}
	audit := p28InspectNativeEdit(t, h, edit)
	if audit.Box != audit.Clip {
		// Unclipped scope search edit should have no reduced region.
		t.Fatalf("%s: native EDIT unexpectedly clipped: box=%v clip=%v region=%d", widthName, audit.Box, audit.Clip, audit.RegionKind)
	}
	searchView := p28VisualRect(st.ui.searchR)
	if !audit.Clip.Valid() || !audit.Clip.Inside(client) || !audit.Clip.Inside(searchView.Intersect(client)) {
		t.Fatalf("%s: native EDIT visible clip %v is outside modal client %v/search shell %v", widthName, audit.Clip, client, searchView)
	}
	w.Invalidate()
	if w.Snapshot() == nil {
		t.Fatalf("%s: snapshot after native edit text failed", widthName)
	}
	if len(st.matched) == 0 || len(st.matched) >= len(st.all) {
		t.Fatalf("%s: native EDIT content did not update scope filter: matched=%d/%d", widthName, len(st.matched), len(st.all))
	}
	p19SetEditText(edit, "")
	w.Invalidate()
	if w.Snapshot() == nil {
		t.Fatalf("%s: snapshot after clearing native edit failed", widthName)
	}
	if len(st.matched) != initialMatched {
		t.Fatalf("%s: clearing native EDIT did not restore list: %d want %d", widthName, len(st.matched), initialMatched)
	}
	t.Logf("P28 native scope EDIT %s: hwnd=%x text-roundtrip=ok box=%v clip=%v region=%d client=%v", widthName, edit, audit.Box, audit.Clip, audit.RegionKind, client)
}

func p28ScopeSnap(t *testing.T, d *nativeWindow, h uintptr, widthDip, heightDip int32) *image.RGBA {
	t.Helper()
	w := d.modal.winuiWin
	wapi.MoveWindow(h, 0, 0, widthDip, heightDip, false)
	wapi.SendMessageW(h, 0x02E0, 96|96<<16, 0)
	w.Invalidate()
	img := w.Snapshot()
	if img == nil {
		t.Fatal("scope snapshot nil")
	}
	return img
}

func p28ScopeGuardScene(img, baseline *image.RGBA, guardRects []uitest.VisualRect) uitest.VisualScene {
	scene := uitest.VisualScene{
		Name: "p28-scope-detail-column-guard", Units: uitest.VisualPixels, DPI: 96,
		Theme: "light", Accent: "indigo", Bounds: p28ImageRect(img),
		Pixels: img, Baseline: baseline,
	}
	for i, r := range guardRects {
		if !r.Valid() {
			continue
		}
		id := fmt.Sprintf("scope-detail-guard-%d", i)
		scene.Nodes = append(scene.Nodes, uitest.VisualNode{
			ID: id, Parent: "root", Kind: "guard", Layout: r, Visible: true,
		})
		scene.CompareRegions = append(scene.CompareRegions, uitest.VisualCompareRegion{
			ID: id, ControlID: id, Rect: r,
		})
	}
	return scene
}

func TestP28ScopeFilterModal500And600Visual(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	reportRoot := uitest.VisualReportRoot(t)

	d, _ := p19ScopeWindow(t)
	defer d.closeModal()
	d.app.theme = newThemeAccent(false, AccentIndigo)
	p19ActivateOwner(d.hwnd)
	st := p19ScopeState(960)
	d.openScopeFilterModal(st)
	h := snapshotOwnedModal(t, d)
	w := d.modal.winuiWin
	if w == nil {
		t.Fatal("scope modal host missing")
	}
	fs := gfx.NewFontSet(96, gfx.QualityStandard)
	defer fs.Close()

	resetTop := func() {
		st.clearSelection()
		st.scroll.move(0)
		st.scroll.remainder = 0
		w.Invalidate()
		if w.Snapshot() == nil {
			t.Fatal("scope reset snapshot nil")
		}
	}

	for _, width := range []struct {
		name string
		dip  int32
	}{{"wide-600", 600}, {"normal-500", 500}} {
		resetTop()
		img := p28ScopeSnap(t, d, h, width.dip, 460)

		// Unselected baseline and selected state are both checked at 600/500.
		scene := p28ScopeVisualScene(t, d, st, "light", "indigo", 96, img, fs)
		scene.Name = "p28-scope-" + width.name + "-unselected"
		if rep := uitest.CheckVisualScene(scene, reportRoot); len(rep.Defects) > 0 || rep.ArtifactError != "" {
			rep.RequirePass(t, scene)
		}

		// Real mouse hit: an unmodified row center selects the matching row;
		// the half-open right boundary misses it. This exercises the real
		// modal input path, not only our hit model.
		st.clearSelection()
		w.Invalidate()
		if w.Snapshot() == nil {
			t.Fatal("scope pre-click snapshot nil")
		}
		if len(st.ui.rowRects) < 2 {
			t.Fatalf("%s: fixture has too few visible rows: %d", width.name, len(st.ui.rowRects))
		}
		row := st.ui.rowRects[1]
		wantIdx := st.scroll.scroll + 1
		p28ClickClientPoint(t, h, (row.Left+row.Right)/2, (row.Top+row.Bottom)/2)
		w.Invalidate()
		if w.Snapshot() == nil {
			t.Fatal("scope post-click snapshot nil")
		}
		if st.sel != wantIdx {
			t.Fatalf("%s: real hit at row center selected %d, want %d", width.name, st.sel, wantIdx)
		}
		if _, ok := st.currentItem(); !ok {
			t.Fatalf("%s: row hit selected no current item", width.name)
		}
		st.clearSelection()
		w.Invalidate()
		if w.Snapshot() == nil {
			t.Fatal("scope pre-boundary snapshot nil")
		}
		boundaryRow := st.ui.rowRects[1]
		p28ClickClientPoint(t, h, boundaryRow.Right, (boundaryRow.Top+boundaryRow.Bottom)/2)
		w.Invalidate()
		if w.Snapshot() == nil {
			t.Fatal("scope post-boundary snapshot nil")
		}
		if st.sel != -1 || len(st.selectedKeys) != 0 {
			t.Fatalf("%s: click on half-open right edge hit row (sel=%d keys=%d)", width.name, st.sel, len(st.selectedKeys))
		}

		// Native EDIT round-trip and real child clip verification.
		p28AuditScopeNativeEdit(t, d, st, width.name)
		resetTop()
		img = p28ScopeSnap(t, d, h, width.dip, 460)

		st.selectSingle(0)
		w.Invalidate()
		selImg := w.Snapshot()
		if selImg == nil {
			t.Fatalf("%s: selected scope snapshot nil", width.name)
		}
		selScene := p28ScopeVisualScene(t, d, st, "light", "indigo", 96, selImg, fs)
		selScene.Name = "p28-scope-" + width.name + "-selected"
		if rep := uitest.CheckVisualScene(selScene, reportRoot); len(rep.Defects) > 0 || rep.ArtifactError != "" {
			rep.RequirePass(t, selScene)
		}

		// Old 180 DIP detail bug: compare the actual rendered frame before and
		// after adding a long detail at both widths, selected and unselected.
		// Guard regions left/right of the detail column must be pixel-identical;
		// the detail column itself must receive changed pixels.
		px := func(v int32) int32 { return uitest.VisualDipToPixels(v, 96) }
		for _, selected := range []bool{false, true} {
			mi := st.scroll.scroll
			it := &st.all[st.matched[mi]]
			origSchema, origDetail := it.schema, it.detail
			it.schema = strings.Repeat("W", 24)
			it.detail = ""
			st.clearSelection()
			if selected {
				st.selectSingle(0)
			}
			w.Invalidate()
			before := w.Snapshot()
			it.detail = strings.Repeat("M", 36)
			w.Invalidate()
			after := w.Snapshot()
			selectedNow := st.selectedKeys[st.itemKey(*it)]
			it.schema, it.detail = origSchema, origDetail
			if before == nil || after == nil {
				t.Fatalf("%s selected=%v: detail snapshots nil", width.name, selected)
			}
			row := st.ui.rowRects[0]
			avail := row.Right - row.Left - px(42)
			nameW := max(px(50), avail*45/100)
			schemaW := max(px(36), min(px(120), avail*22/100))
			schemaEnd := row.Left + px(34) + nameW + px(6) + schemaW
			detailRight := row.Right - px(8)
			checkLeft, checkRight := row.Right-px(18), row.Right-px(4)
			if selectedNow {
				detailRight = checkLeft - px(4)
			}
			detailLeft := max(schemaEnd+px(8), detailRight-px(180))
			inside, protected := 0, 0
			var firstOutside []string
			for y := int(row.Top); y < int(row.Bottom); y++ {
				for x := int(row.Left); x < int(row.Right); x++ {
					if before.RGBAAt(x, y) == after.RGBAAt(x, y) {
						continue
					}
					if x >= int(detailLeft) && x < int(detailRight) {
						inside++
					}
					// The schema/name side must stay untouched, and selected
					// checkmark glyphs must not be overpainted by detail ink.
					if x < int(detailLeft) || (selectedNow && x >= int(checkLeft) && x < int(checkRight)) {
						protected++
						if len(firstOutside) < 12 {
							firstOutside = append(firstOutside, fmt.Sprintf("(%d,%d)", x, y))
						}
					}
				}
			}
			if inside == 0 || protected != 0 {
				th := modalTheme(d.app.theme)
				var beforePx, afterPx string
				if len(firstOutside) > 0 {
					var bx, by int
					fmt.Sscanf(firstOutside[0], "(%d,%d)", &bx, &by)
					beforePx = fmt.Sprintf("%v", before.RGBAAt(bx, by))
					afterPx = fmt.Sprintf("%v", after.RGBAAt(bx, by))
				}
				t.Fatalf("%s selected=%v: detail changed inside=%d protected=%d (detail=[%d,%d) row=[%d,%d) check=[%d,%d)) firstProtected=%v before=%s after=%s theme AccentText=%06X Muted=%06X Selected=%06X Text=%06X",
					width.name, selected, inside, protected, detailLeft, detailRight, row.Left, row.Right, checkLeft, checkRight, firstOutside, beforePx, afterPx,
					uint32(th.AccentText), uint32(th.Muted), uint32(th.Selected), uint32(th.Text))
			}
			leftGuard := p28VisualRect(gfx.Rect{Left: row.Left, Top: row.Top, Right: detailLeft, Bottom: row.Bottom}).Intersect(p28ImageRect(after))
			guards := []uitest.VisualRect{leftGuard}
			if selectedNow {
				checkGuard := p28VisualRect(gfx.Rect{Left: checkLeft, Top: row.Top, Right: checkRight, Bottom: row.Bottom}).Intersect(p28ImageRect(after))
				guards = append(guards, checkGuard)
			}
			guard := p28ScopeGuardScene(after, before, guards)
			guard.Name = fmt.Sprintf("p28-scope-detail-guard-%s-selected-%v", width.name, selected)
			if rep := uitest.CheckVisualScene(guard, reportRoot); len(rep.Defects) > 0 || rep.ArtifactError != "" {
				rep.RequirePass(t, guard)
			}
		}
		t.Logf("P28 scope %s DIP: selected/unselected layout, native EDIT, hit boundaries, and detail pixel guards passed", width.name)
	}

	// Scroll fixture at 500 DIP after reopening a clean state: footer stays
	// visible, rows are clipped by the list container, and the detail values
	// scroll with their rows. Wheel uses the real modal message path.
	resetTop()
	wapi.MoveWindow(h, 0, 0, 500, 460, false)
	wapi.SendMessageW(h, 0x02E0, 96|96<<16, 0)
	for range 10 {
		p19Wheel(h, -120)
	}
	p19Wheel(h, -60)
	w.Invalidate()
	if w.Snapshot() == nil {
		t.Fatal("scope scrolled snapshot nil")
	}
	if st.scroll.scroll != 30 || st.scroll.remainder == 0 {
		t.Fatalf("scope wheel fixture mismatch: scroll=%d remainder=%d", st.scroll.scroll, st.scroll.remainder)
	}
	scrollImg := w.Snapshot()
	scrollScene := p28ScopeVisualScene(t, d, st, "light", "indigo", 96, scrollImg, fs)
	scrollScene.Name = "p28-scope-500-scrolled"
	if rep := uitest.CheckVisualScene(scrollScene, reportRoot); len(rep.Defects) > 0 || rep.ArtifactError != "" {
		rep.RequirePass(t, scrollScene)
	}
	t.Logf("P28 scope scroll fixture: scroll=%d rows=%d list=%v close=%v", st.scroll.scroll, len(st.ui.rowRects), st.ui.list, st.ui.btnClose)

	// Short scope window: fixed footer remains inside the root and the list
	// clips rows legally; no row/button overlap with the titlebar.
	resetTop()
	wapi.MoveWindow(h, 0, 0, 500, 260, false)
	wapi.SendMessageW(h, 0x02E0, 96|96<<16, 0)
	w.Invalidate()
	shortImg := w.Snapshot()
	if shortImg == nil {
		t.Fatal("scope short snapshot nil")
	}
	shortScene := p28ScopeVisualScene(t, d, st, "light", "indigo", 96, shortImg, fs)
	shortScene.Name = "p28-scope-500-short-260"
	if rep := uitest.CheckVisualScene(shortScene, reportRoot); len(rep.Defects) > 0 || rep.ArtifactError != "" {
		rep.RequirePass(t, shortScene)
	}
	t.Logf("P28 scope short window 500x260: rows=%d list=%v footerClose=%v", len(st.ui.rowRects), st.ui.list, st.ui.btnClose)
}

func p28APINetworkVisualScene(t *testing.T, d *nativeWindow, st *apiNetworkModalState, themeName, accentName string, dpi int32, img *image.RGBA, fs *gfx.FontSet) uitest.VisualScene {
	t.Helper()
	if st == nil || img == nil {
		t.Fatal("P28 API scene missing modal state or snapshot")
	}
	px := func(v int32) int32 { return uitest.VisualDipToPixels(v, dpi) }
	bounds := p28ImageRect(img)
	view := p28VisualRect(st.view)
	theme := modalTheme(d.app.theme)
	measure := func(role gfx.FontRole, text string) (int32, int32) {
		return fs.Font(role).MeasureText(0, text)
	}
	scene := uitest.VisualScene{
		Name:   fmt.Sprintf("p28-api-%s-%s-%ddpi", themeName, accentName, dpi),
		Units:  uitest.VisualPixels,
		DPI:    dpi,
		Theme:  themeName,
		Accent: accentName,
		Bounds: bounds,
		Pixels: img,
	}
	scene.Nodes = append(scene.Nodes, uitest.VisualNode{
		ID: "titlebar", Parent: "root", Kind: "titlebar",
		Layout:  uitest.VisualRect{Left: 0, Top: 0, Right: bounds.Right, Bottom: px(38)},
		Visible: true, Required: true,
	})
	if view.Valid() && view.Inside(bounds) {
		scene.Containers = append(scene.Containers, uitest.VisualContainer{
			ID: "api-viewport", Bounds: view, Clip: true,
		})
	}
	viewValid := view.Valid()
	addScrollNode := func(id, kind string, r gfx.Rect) uitest.VisualRect {
		if !p28ValidRect(r) {
			return uitest.VisualRect{}
		}
		vr := p28VisualRect(r)
		visible := viewValid && vr.Intersects(view) && vr.Intersects(bounds)
		scene.Nodes = append(scene.Nodes, uitest.VisualNode{
			ID: id, Parent: "api-viewport", Kind: kind, Layout: vr,
			Visible: visible, AllowClip: true,
		})
		return vr
	}
	fullyInScene := func(r gfx.Rect) bool {
		if !p28ValidRect(r) || !viewValid {
			return false
		}
		vr := p28VisualRect(r)
		return vr.Inside(view) && vr.Inside(bounds)
	}
	addRequiredText := func(id, controlID, text string, rect gfx.Rect, role gfx.FontRole, wrapped bool) {
		if text == "" || !fullyInScene(rect) {
			return
		}
		vr := p28VisualRect(rect)
		var w, h int32
		if wrapped {
			w = vr.Width()
			h = fs.Font(role).WrappedHeight(0, text, vr.Width())
		} else {
			w, h = measure(role, text)
		}
		if w <= 0 || h <= 0 {
			return
		}
		scene.Texts = append(scene.Texts, uitest.VisualTextProbe{
			ID: id, ControlID: controlID, Text: text, Rect: vr, Wrapped: wrapped,
			Measured: uitest.VisualTextMetrics{Width: w, Height: h, Lines: 1, Source: "gfx.FontSet.Font.MeasureText/WrappedHeight (GDI)"},
		})
	}
	addEllipsisText := func(id, controlID, text string, rect gfx.Rect, role gfx.FontRole) {
		if text == "" || !fullyInScene(rect) {
			return
		}
		w, h := measure(role, text)
		if w <= 0 || h <= 0 {
			return
		}
		scene.Texts = append(scene.Texts, uitest.VisualTextProbe{
			ID: id, ControlID: controlID, Text: text, Rect: p28VisualRect(rect),
			Policy: uitest.VisualTextEllipsis, Ellipsis: "…",
			Measured: uitest.VisualTextMetrics{Width: w, Height: h, Lines: 1, Source: "gfx.FontSet.Font.MeasureText (GDI)"},
		})
	}

	if st.draft.mode == "proxy" {
		addScrollNode("api-proxy-shell", "edit-shell", st.proxyShell)
		if p28ValidRect(st.proxyLabel) {
			addScrollNode("api-proxy-label", "label", st.proxyLabel)
			addEllipsisText("api-proxy-label-text", "api-proxy-label", "代理地址（http / https / socks5 / socks5h）", st.proxyLabel, gfx.FontSub)
		}
	}
	addScrollNode("api-seg", "button-group", st.seg)
	addScrollNode("api-hint", "label", st.hint)
	if p28ValidRect(st.directCard) {
		addScrollNode("api-direct-card", "panel", st.directCard)
	}
	if p28ValidRect(st.sshCard) {
		addScrollNode("api-ssh-card", "panel", st.sshCard)
	}
	addScrollNode("api-tls-toggle", "checkbox-panel", st.insecureRect)
	if p28ValidRect(st.insecureRect) {
		boxR := gfx.Rect{
			Left: st.insecureRect.Left + px(12), Top: st.insecureRect.Top + px(14),
			Right: st.insecureRect.Left + px(38), Bottom: st.insecureRect.Top + px(40),
		}
		titleR := gfx.Rect{
			Left: boxR.Right + px(10), Top: st.insecureRect.Top + px(8),
			Right: st.insecureRect.Right - px(10), Bottom: st.insecureRect.Top + px(30),
		}
		subR := gfx.Rect{
			Left: boxR.Right + px(10), Top: st.insecureRect.Top + px(30),
			Right: st.insecureRect.Right - px(10), Bottom: st.insecureRect.Top + px(50),
		}
		addRequiredText("api-tls-title", "api-tls-toggle", "跳过 TLS 证书校验（仅本次请求）", titleR, gfx.FontBodyBold, false)
		addRequiredText("api-tls-subtitle", "api-tls-toggle", "默认严格校验；仅用于自签名证书或本地测试环境。", subR, gfx.FontSub, false)
		if st.draft.insecureTLS && fullyInScene(st.insecureRect) && fullyInScene(boxR) {
			scene.Contrasts = append(scene.Contrasts, uitest.VisualContrastProbe{
				ID: "api-tls-checkmark", ControlID: "api-tls-toggle", Kind: "graphic",
				Rect:       p28VisualRect(boxR),
				Foreground: uint32(theme.CardSurface), Background: uint32(theme.Warning),
			})
		}
	}
	if p28ValidRect(st.warningRect) {
		addScrollNode("api-warning", "panel", st.warningRect)
		textR := gfx.Rect{
			Left: st.warningRect.Left + px(10), Top: st.warningRect.Top + px(2),
			Right: st.warningRect.Right - px(10), Bottom: st.warningRect.Bottom - px(2),
		}
		if st.draft.insecureTLS {
			addRequiredText("api-tls-warning", "api-warning", apiNetTLSWarning, textR, gfx.FontSub, true)
			if fullyInScene(st.warningRect) && fullyInScene(textR) {
				scene.Contrasts = append(scene.Contrasts, uitest.VisualContrastProbe{
					ID: "api-warning-text", ControlID: "api-warning", Kind: "text",
					Rect:       p28VisualRect(textR),
					Foreground: uint32(theme.Warning), Background: uint32(theme.WarningBg),
				})
			}
		}
	}
	if p28ValidRect(st.noFollowRect) {
		addScrollNode("api-redirect-toggle", "checkbox-panel", st.noFollowRect)
		nfBox := gfx.Rect{
			Left: st.noFollowRect.Left + px(12), Top: st.noFollowRect.Top + px(9),
			Right: st.noFollowRect.Left + px(34), Bottom: st.noFollowRect.Top + px(31),
		}
		labelR := gfx.Rect{
			Left: nfBox.Right + px(10), Top: st.noFollowRect.Top,
			Right: st.noFollowRect.Right - px(10), Bottom: st.noFollowRect.Bottom,
		}
		addRequiredText("api-redirect-label", "api-redirect-toggle",
			"停止自动跟随 3xx 重定向（停在跳转页查看 Location）", labelR, gfx.FontBody, false)
		if st.draft.noFollowRedirects && fullyInScene(st.noFollowRect) && fullyInScene(nfBox) {
			scene.Contrasts = append(scene.Contrasts, uitest.VisualContrastProbe{
				ID: "api-redirect-checkmark", ControlID: "api-redirect-toggle", Kind: "graphic",
				Rect:       p28VisualRect(nfBox),
				Foreground: uint32(theme.CardSurface), Background: uint32(theme.Accent),
			})
		}
	}
	if p28ValidRect(st.mtlsTitle) {
		addScrollNode("api-mtls-title", "label", st.mtlsTitle)
		addRequiredText("api-mtls-title-text", "api-mtls-title", "客户端证书 (mTLS)（可选）", st.mtlsTitle, gfx.FontBodyBold, false)
	}
	if p28ValidRect(st.mtlsHint) {
		addScrollNode("api-mtls-hint", "label", st.mtlsHint)
		addEllipsisText("api-mtls-hint-text", "api-mtls-hint",
			"仅保存本机文件路径；私钥口令请使用 DPAPI 凭据引用，不在此处填明文。", st.mtlsHint, gfx.FontSub)
	}
	for _, pair := range []struct {
		labelID, labelText string
		labelR, r          gfx.Rect
		shellID, browseID  string
		browseR            gfx.Rect
	}{
		{"api-cert-label", "证书文件 (.pem / .crt)", st.certLabel, st.certShell, "api-cert-shell", "api-cert-browse", st.certBrowse},
		{"api-key-label", "私钥文件 (.pem / .key)", st.keyLabel, st.keyShell, "api-key-shell", "api-key-browse", st.keyBrowse},
		{"api-pass-label", "私钥口令凭据引用（可选）", st.passLabel, st.passShell, "api-pass-shell", "api-clear-cert", st.clearCertRect},
	} {
		if p28ValidRect(pair.labelR) {
			addScrollNode(pair.labelID, "label", pair.labelR)
			addEllipsisText(pair.labelID+"-text", pair.labelID, pair.labelText, pair.labelR, gfx.FontSub)
		}
		if p28ValidRect(pair.r) {
			addScrollNode(pair.shellID, "edit-shell", pair.r)
		}
		if p28ValidRect(pair.browseR) {
			addScrollNode(pair.browseID, "button", pair.browseR)
		}
	}
	if p28ValidRect(st.saveRect) {
		scene.Nodes = append(scene.Nodes, uitest.VisualNode{
			ID: "api-save", Parent: "root", Kind: "button", Layout: p28VisualRect(st.saveRect), Visible: true, Required: true,
		})
		addRequiredText("api-save-text", "api-save", "应用", st.saveRect, gfx.FontBody, false)
	}
	if p28ValidRect(st.cancelRect) {
		scene.Nodes = append(scene.Nodes, uitest.VisualNode{
			ID: "api-cancel", Parent: "root", Kind: "button", Layout: p28VisualRect(st.cancelRect), Visible: true, Required: true,
		})
		addRequiredText("api-cancel-text", "api-cancel", "取消", st.cancelRect, gfx.FontBody, false)
	}

	// Explicit minimum gaps from the modal's own layout contract.
	addGap := func(a, b string, min int32) {
		nodeIDs := map[string]bool{}
		for _, n := range scene.Nodes {
			nodeIDs[n.ID] = true
		}
		if nodeIDs[a] && nodeIDs[b] {
			scene.MinGaps = append(scene.MinGaps, uitest.VisualMinGap{A: a, B: b, Min: min})
		}
	}
	if p28ValidRect(st.warningRect) && st.draft.insecureTLS {
		addGap("api-tls-toggle", "api-warning", px(6))
		addGap("api-warning", "api-redirect-toggle", px(8))
	} else {
		addGap("api-tls-toggle", "api-redirect-toggle", px(8))
	}
	addGap("api-cert-shell", "api-cert-browse", px(6))
	addGap("api-key-shell", "api-key-browse", px(6))
	addGap("api-pass-shell", "api-clear-cert", px(8))
	addGap("api-cancel", "api-save", px(8))

	if !st.draft.insecureTLS {
		// When TLS warning is collapsed, there must be no reserved warning
		// rectangle painted; this is verified against the live state above.
		for _, n := range scene.Nodes {
			if n.ID == "api-warning" {
				t.Fatalf("collapsed TLS warning still modeled as visible")
			}
		}
	}
	return scene
}

func p28APINativeEditAudits(t *testing.T, d *nativeWindow, st *apiNetworkModalState, label string, requireVisible bool) []p28EditAudit {
	t.Helper()
	h := snapshotOwnedModal(t, d)
	w := d.modal.winuiWin
	img := w.Snapshot()
	if img == nil {
		t.Fatalf("%s: API snapshot nil before native edit audit", label)
	}
	client := p28ImageRect(img)
	view := p28VisualRect(st.view)
	var audits []p28EditAudit
	for _, e := range p19OwnedModalEdits(t, d) {
		if !wapi.IsWindowVisible(e) {
			continue
		}
		a := p28InspectNativeEdit(t, h, e)
		if !a.Box.Valid() {
			continue
		}
		a.Text = nativeEditText(e)
		audits = append(audits, a)
	}
	if len(audits) == 0 && requireVisible {
		t.Fatalf("%s: no visible native EDIT children", label)
	}
	for _, a := range audits {
		if !a.Clip.Valid() || !a.Clip.Inside(client) {
			t.Fatalf("%s: native EDIT clip %v is outside client %v (box=%v region=%d)", label, a.Clip, client, a.Box, a.RegionKind)
		}
		if view.Valid() && !a.Clip.Inside(view) {
			t.Fatalf("%s: native EDIT clip %v exceeds scroll viewport %v (box=%v region=%d)", label, a.Clip, view, a.Box, a.RegionKind)
		}
	}
	return audits
}

func p28APIContrastResult(rep uitest.VisualReport, id string) (uitest.VisualContrastResult, bool) {
	for _, c := range rep.Contrasts {
		if c.ID == id {
			return c, true
		}
	}
	return uitest.VisualContrastResult{}, false
}

func TestP28APINetworkTLSVisual480And560(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	reportRoot := uitest.VisualReportRoot(t)

	d, a := p19APINetworkWindow(t)
	defer d.closeModal()
	a.collections = []apiCollection{{id: "c1", name: "C", reqs: []apiRequestSpec{{
		id: "r1", name: "R1", method: "GET", url: "https://synthetic.example",
	}}}}
	a.activeColl, a.activeReq = 0, 0
	fs96 := gfx.NewFontSet(96, gfx.QualityStandard)
	defer fs96.Close()
	px96 := func(v int32) int32 { return uitest.VisualDipToPixels(v, 96) }

	for _, width := range []struct {
		name string
		dip  int32
	}{{"wide-560", 560}, {"normal-480", 480}} {
		a.insecureTLS, a.noFollowRedirects = false, false
		d.app.theme = newThemeAccent(false, AccentIndigo)
		p19ActivateOwner(d.hwnd)
		d.openAPINetworkModal()
		st, h := p19APISizeAndShot(t, d, width.dip, 760)
		w := d.modal.winuiWin
		if w == nil {
			t.Fatalf("%s: API modal host missing", width.name)
		}
		wapi.SendMessageW(h, 0x02E0, 96|96<<16, 0)
		st.scroll.Offset = 0
		w.Invalidate()
		if w.Snapshot() == nil {
			t.Fatalf("%s: initial API snapshot nil", width.name)
		}
		checkScene := func(tag string) uitest.VisualReport {
			t.Helper()
			w.Invalidate()
			img := w.Snapshot()
			if img == nil {
				t.Fatalf("%s/%s: API snapshot nil", width.name, tag)
			}
			if w.DPI() != 96 {
				t.Fatalf("%s/%s: host DPI=%d want 96", width.name, tag, w.DPI())
			}
			scene := p28APINetworkVisualScene(t, d, st, "light", "indigo", 96, img, fs96)
			scene.Name = fmt.Sprintf("p28-api-%s-%s", width.name, tag)
			rep := uitest.CheckVisualScene(scene, reportRoot)
			if len(rep.Defects) > 0 || rep.ArtifactError != "" {
				rep.RequirePass(t, scene)
			}
			return rep
		}

		checkScene("initial-unselected")

		// Real mouse hit on the TLS checkbox panel toggles the warning and
		// creates the warning rectangle/recomputed redirect layout.
		clickOwnedModal(t, d, st.insecureRect)
		if !st.draft.insecureTLS {
			t.Fatalf("%s: real click on TLS panel did not toggle insecureTLS", width.name)
		}
		rep := checkScene("tls-on-redirect-off")
		c, ok := p28APIContrastResult(rep, "api-tls-checkmark")
		if !ok || c.SolidPixels < c.RequiredSolidPixels || c.Ratio < 3 {
			t.Fatalf("%s: TLS checkmark contrast evidence missing: %+v ok=%v", width.name, c, ok)
		}
		if _, ok := p28APIContrastResult(rep, "api-warning-text"); !ok {
			t.Fatalf("%s: TLS warning text contrast probe missing (warningRect=%v)", width.name, st.warningRect)
		}

		clickOwnedModal(t, d, st.noFollowRect)
		if !st.draft.noFollowRedirects {
			t.Fatalf("%s: real click on redirect panel did not toggle noFollow", width.name)
		}
		rep = checkScene("both-on")
		for _, id := range []string{"api-tls-checkmark", "api-redirect-checkmark", "api-warning-text"} {
			c, ok := p28APIContrastResult(rep, id)
			if !ok || c.SolidPixels < c.RequiredSolidPixels || c.Ratio < c.Threshold {
				t.Fatalf("%s: contrast evidence %s missing/weak: %+v ok=%v", width.name, id, c, ok)
			}
		}

		clickOwnedModal(t, d, st.insecureRect)
		if st.draft.insecureTLS {
			t.Fatalf("%s: second TLS click did not collapse warning", width.name)
		}
		rep = checkScene("tls-off-redirect-on")
		if _, ok := p28APIContrastResult(rep, "api-warning-text"); ok {
			t.Fatalf("%s: collapsed warning still has contrast probe", width.name)
		}
		if c, ok := p28APIContrastResult(rep, "api-redirect-checkmark"); !ok || c.Ratio < 3 {
			t.Fatalf("%s: redirect checkmark contrast missing after TLS collapse: %+v ok=%v", width.name, c, ok)
		}

		clickOwnedModal(t, d, st.noFollowRect)
		if st.draft.noFollowRedirects {
			t.Fatalf("%s: second redirect click did not clear selection", width.name)
		}
		checkScene("both-off")

		// Network mode switch (proxy) adds a native proxy field at 480/560;
		// verify the same layout/text policies in that mode, then return to
		// direct for the remaining field/edit checks.
		clickOwnedModal(t, d, p19APISegment(st, 1))
		w.Invalidate()
		if w.Snapshot() == nil {
			t.Fatalf("%s: proxy mode snapshot nil", width.name)
		}
		if st.draft.mode != "proxy" {
			t.Fatalf("%s: segment click did not switch to proxy (mode=%q)", width.name, st.draft.mode)
		}
		rep = checkScene("proxy-mode")
		if _, ok := p28APIContrastResult(rep, "api-tls-checkmark"); ok {
			t.Fatalf("%s: unchecked proxy scene has TLS checkmark probe", width.name)
		}
		clickOwnedModal(t, d, p19APISegment(st, 0))
		w.Invalidate()
		if w.Snapshot() == nil || st.draft.mode != "direct" {
			t.Fatalf("%s: segment click did not return to direct (mode=%q)", width.name, st.draft.mode)
		}
		checkScene("direct-again")

		// Tall window: real child EDIT text round-trip and clip audit.
		audits := p28APINativeEditAudits(t, d, st, "tall-"+width.name, true)
		certEdit := p19VisibleEditInRect(t, d, st.certShell)
		const certPath = `C:\synthetic\p28-cert.pem`
		p19SetEditText(certEdit, certPath)
		w.Invalidate()
		if w.Snapshot() == nil {
			t.Fatalf("%s: snapshot after cert EDIT text failed", width.name)
		}
		if got := nativeEditText(certEdit); got != certPath || st.draft.clientCertPath != certPath {
			t.Fatalf("%s: cert native EDIT mirror mismatch: text=%q draft=%q want %q", width.name, got, st.draft.clientCertPath, certPath)
		}
		t.Logf("P28 API native edits %s tall: count=%d cert text=%q", width.name, len(audits), nativeEditText(certEdit))

		// Short window: fixed footer remains inside the root, scroll content
		// is clipped legally, and real child EDITs stay clipped to the viewport.
		wapi.MoveWindow(h, 0, 0, px96(width.dip), px96(360), false)
		wapi.SendMessageW(h, 0x02E0, 96|96<<16, 0)
		st.scroll.Offset = 0
		w.Invalidate()
		if w.Snapshot() == nil {
			t.Fatalf("%s: short window snapshot nil", width.name)
		}
		shortAudits := p28APINativeEditAudits(t, d, st, "short-top-"+width.name, false)
		checkScene("short-360-top")
		t.Logf("P28 API short top %s: visible native edits=%d", width.name, len(shortAudits))

		partialChecked := false
		for step := 0; step < 20; step++ {
			p19Wheel(h, -120)
			w.Invalidate()
			if w.Snapshot() == nil {
				t.Fatalf("%s: short mid-scroll snapshot nil", width.name)
			}
			// When a field enters through the bottom of the viewport it is
			// genuinely clipped by the pool viewport. Audit its real child
			// window region at this partially visible state.
			if !partialChecked && p28ValidRect(st.certShell) && p28ValidRect(st.view) &&
				st.certShell.Top < st.view.Bottom && st.certShell.Bottom > st.view.Bottom {
				partialChecked = true
				partial := p28APINativeEditAudits(t, d, st, "short-partial-"+width.name, true)
				sawClipped := false
				for _, au := range partial {
					t.Logf("P28 API native EDIT %s partial-view: hwnd=%x box=%v clip=%v region=%d", width.name, au.HWND, au.Box, au.Clip, au.RegionKind)
					if au.Box.Bottom > st.view.Bottom {
						if au.RegionKind == 0 || au.Clip.Bottom > st.view.Bottom || au.Clip.Bottom <= au.Clip.Top {
							t.Fatalf("%s: partially visible native EDIT was not verifiably clipped: box=%v clip=%v region=%d view=%+v",
								width.name, au.Box, au.Clip, au.RegionKind, st.view)
						}
						sawClipped = true
					}
				}
				if !sawClipped {
					t.Fatalf("%s: partial certificate field audit saw no clipped native EDIT (shell=%+v view=%+v audits=%d)",
						width.name, st.certShell, st.view, len(partial))
				}
			}
		}
		if !partialChecked {
			t.Fatalf("%s: short window never observed a partially clipped native EDIT", width.name)
		}
		if st.scroll.Offset <= 0 {
			t.Fatalf("%s: wheel did not scroll short API window", width.name)
		}
		checkScene("short-360-scrolled")
		scrolledAudits := p28APINativeEditAudits(t, d, st, "short-scrolled-"+width.name, true)
		passEdit := p19VisibleEditInRect(t, d, st.passShell)
		const passRef = "cred://p28-synthetic"
		p19SetEditText(passEdit, passRef)
		w.Invalidate()
		if w.Snapshot() == nil {
			t.Fatalf("%s: snapshot after pass EDIT text failed", width.name)
		}
		if got := nativeEditText(passEdit); got != passRef || st.draft.clientKeyPassRef != passRef {
			t.Fatalf("%s: pass native EDIT mirror mismatch: text=%q draft=%q", width.name, got, st.draft.clientKeyPassRef)
		}
		for _, au := range scrolledAudits {
			t.Logf("P28 API native EDIT %s short-scrolled: hwnd=%x box=%v clip=%v region=%d", width.name, au.HWND, au.Box, au.Clip, au.RegionKind)
		}
		beforeUp := st.scroll.Offset
		p19Wheel(h, 120)
		w.Invalidate()
		if w.Snapshot() == nil || st.scroll.Offset >= beforeUp {
			t.Fatalf("%s: short window wheel up failed: before=%d after=%d", width.name, beforeUp, st.scroll.Offset)
		}
		t.Logf("P28 API %s 480/560 contract: toggles, warning, checkboxes, short scroll and native EDITs passed (offset %d->%d)",
			width.name, beforeUp, st.scroll.Offset)
		d.closeModal()
	}

	// 192 DPI / 2 themes / 3 accents real-snapshot contrast and layout sweep.
	fs192 := gfx.NewFontSet(192, gfx.QualityStandard)
	defer fs192.Close()
	themeCases := []struct {
		name string
		dark bool
	}{{"light", false}, {"dark", true}}
	accentCases := []struct {
		name   string
		accent AccentMode
	}{{"indigo", AccentIndigo}, {"blue", AccentBlue}, {"green", AccentGreen}}
	for _, tc := range themeCases {
		for _, ac := range accentCases {
			a.insecureTLS, a.noFollowRedirects = true, true
			d.app.theme = newThemeAccent(tc.dark, ac.accent)
			p19ActivateOwner(d.hwnd)
			d.openAPINetworkModal()
			st, h := p19APISizeAndShot(t, d, 560, 760)
			w := d.modal.winuiWin
			physW := uitest.VisualDipToPixels(560, 192)
			physH := uitest.VisualDipToPixels(760, 192)
			wapi.MoveWindow(h, 0, 0, physW, physH, false)
			wapi.SendMessageW(h, 0x02E0, 192|192<<16, 0)
			st.scroll.Offset = 0
			w.Invalidate()
			img := w.Snapshot()
			if img == nil || w.DPI() != 192 {
				t.Fatalf("API 192DPI %s/%s: snapshot=%v hostDPI=%d", tc.name, ac.name, img != nil, w.DPI())
			}
			scene := p28APINetworkVisualScene(t, d, st, tc.name, ac.name, 192, img, fs192)
			scene.Name = fmt.Sprintf("p28-api-192dpi-%s-%s", tc.name, ac.name)
			rep := uitest.CheckVisualScene(scene, reportRoot)
			if len(rep.Defects) > 0 || rep.ArtifactError != "" {
				rep.RequirePass(t, scene)
			}
			for _, id := range []string{"api-tls-checkmark", "api-redirect-checkmark", "api-warning-text"} {
				c, ok := p28APIContrastResult(rep, id)
				if !ok || c.SolidPixels < c.RequiredSolidPixels || c.Ratio < c.Threshold {
					t.Fatalf("API 192DPI %s/%s contrast %s missing/weak: %+v ok=%v", tc.name, ac.name, id, c, ok)
				}
			}
			t.Logf("P28 API 192DPI %s/%s: size=%dx%d hostDPI=%d contrasts=%d", tc.name, ac.name, img.Bounds().Dx(), img.Bounds().Dy(), w.DPI(), len(rep.Contrasts))
			d.closeModal()
		}
	}
}

func p28DistinctColors(img image.Image, step int) int {
	seen := map[uint32]bool{}
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			r, g, bl, _ := img.At(x, y).RGBA()
			seen[uint32(r>>8)<<16|uint32(g>>8)<<8|uint32(bl>>8)] = true
		}
	}
	return len(seen)
}

func TestP28LargeTextViewerPublicEntryVisual(t *testing.T) {
	d, _ := p25Owner(t)
	d.app.theme = newThemeAccent(false, AccentIndigo)
	p19ActivateOwner(d.hwnd)
	records := []string{
		"P28 合成查看器公共入口",
		"第二行：仅使用公开打开入口与真实子窗口",
		strings.Repeat("合成状态行 ", 12),
	}
	if !d.openLargeText("P28 文本查看器（公共入口）", "合成作用域", records) {
		t.Fatal("public openLargeText entry rejected synthetic records")
	}
	h := snapshotOwnedModal(t, d)
	w := d.modal.winuiWin
	if w == nil {
		t.Fatal("viewer modal host missing")
	}
	// The sample host may advertise the physical display DPI. Force the
	// documented 96 DIP sample explicitly and record the real resulting DPI
	// and size.
	wapi.MoveWindow(h, 0, 0, 880, 580, false)
	wapi.SendMessageW(h, 0x02E0, 96|96<<16, 0)
	w.Invalidate()
	img := w.Snapshot()
	if img == nil || w.DPI() != 96 || img.Bounds().Dx() != 880 || img.Bounds().Dy() != 580 {
		t.Fatalf("viewer public entry 96DPI invalid: dpi=%d imgNil=%v", w.DPI(), img == nil)
	}
	if colors := p28DistinctColors(img, 7); colors < 8 {
		t.Fatalf("viewer public entry rendered only %d sampled colors", colors)
	}
	var edit uintptr
	for _, e := range p19OwnedModalEdits(t, d) {
		if wapi.IsWindowVisible(e) {
			edit = e
			break
		}
	}
	if edit == 0 {
		t.Fatal("viewer public entry has no visible native search EDIT")
	}
	p19SetEditText(edit, "P28")
	if got := nativeEditText(edit); got != "P28" {
		t.Fatalf("viewer native search EDIT content mismatch: %q", got)
	}
	client := p28ImageRect(img)
	audit := p28InspectNativeEdit(t, h, edit)
	if !audit.Clip.Valid() || !audit.Clip.Inside(client) {
		t.Fatalf("viewer native EDIT clip %v outside client %v (box=%v region=%d)", audit.Clip, client, audit.Box, audit.RegionKind)
	}
	t.Logf("P28 viewer public entry 96DPI: snapshot=%dx%d colors=%d search_edit=%x box=%v clip=%v",
		img.Bounds().Dx(), img.Bounds().Dy(), p28DistinctColors(img, 7), edit, audit.Box, audit.Clip)

	// Short window: public entry must still draw, and the real child EDIT stays
	// inside the client after resize.
	wapi.MoveWindow(h, 0, 0, 640, 420, false)
	wapi.SendMessageW(h, 0x02E0, 96|96<<16, 0)
	w.Invalidate()
	shortImg := w.Snapshot()
	if shortImg == nil || shortImg.Bounds().Dx() != 640 || shortImg.Bounds().Dy() != 420 {
		t.Fatalf("viewer short snapshot invalid: nil=%v", shortImg == nil)
	}
	shortAudit := p28InspectNativeEdit(t, h, edit)
	if !wapi.IsWindowVisible(edit) || !shortAudit.Clip.Valid() || !shortAudit.Clip.Inside(p28ImageRect(shortImg)) {
		t.Fatalf("viewer short native EDIT hidden/outside: visible=%v clip=%v box=%v client=%v",
			wapi.IsWindowVisible(edit), shortAudit.Clip, shortAudit.Box, p28ImageRect(shortImg))
	}

	// 192 DPI: verify real host DPI, scaled snapshot and real child clip again;
	// no P27 private layout fields are referenced.
	wapi.MoveWindow(h, 0, 0, 880*2, 580*2, false)
	wapi.SendMessageW(h, 0x02E0, 192|192<<16, 0)
	w.Invalidate()
	hiImg := w.Snapshot()
	if hiImg == nil || w.DPI() != 192 {
		t.Fatalf("viewer 192DPI snapshot=%v hostDPI=%d", hiImg != nil, w.DPI())
	}
	hiAudit := p28InspectNativeEdit(t, h, edit)
	if !wapi.IsWindowVisible(edit) || !hiAudit.Clip.Valid() || !hiAudit.Clip.Inside(p28ImageRect(hiImg)) {
		t.Fatalf("viewer 192DPI native EDIT hidden/outside: visible=%v clip=%v box=%v client=%v",
			wapi.IsWindowVisible(edit), hiAudit.Clip, hiAudit.Box, p28ImageRect(hiImg))
	}
	t.Logf("P28 viewer public entry 192DPI: hostDPI=%d snapshot=%dx%d colors=%d search_edit_clip=%v",
		w.DPI(), hiImg.Bounds().Dx(), hiImg.Bounds().Dy(), p28DistinctColors(hiImg, 11), hiAudit.Clip)
}

func TestP28ThirtyRoundRealHostHandles(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := p19ScopeWindow(t)
	defer d.closeModal()
	accents := []AccentMode{AccentIndigo, AccentBlue, AccentGreen}
	cycle := func(i int, label string) (int32, int) {
		t.Helper()
		d.app.theme = newThemeAccent(i%2 == 0, accents[i%len(accents)])
		p19ActivateOwner(d.hwnd)
		st := p19ScopeState(64)
		d.openScopeFilterModal(st)
		h := snapshotOwnedModal(t, d)
		w := d.modal.winuiWin
		if w == nil {
			t.Fatalf("%s round %d: scope host missing", label, i)
		}
		wapi.MoveWindow(h, 0, 0, 500, 460, false)
		wapi.SendMessageW(h, 0x02E0, 96|96<<16, 0)
		w.Invalidate()
		img := w.Snapshot()
		if img == nil || img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
			t.Fatalf("%s round %d: snapshot invalid", label, i)
		}
		bytes := img.Bounds().Dx() * img.Bounds().Dy() * 4
		img = nil
		d.closeModal()
		pumpMessages()
		return w.DPI(), bytes
	}
	// Warm up the real owned-modal window class and child controls; no GC is
	// forced at any point and no statistics are awaited to fall.
	for i := 0; i < 24; i++ {
		cycle(i, "warmup")
	}
	g0, u0 := gdiHandleCount(), userHandleCount()
	if g0 == 0 || u0 == 0 {
		t.Fatalf("cannot read handle counts: GDI=%d USER=%d", g0, u0)
	}
	var lastDPI int32
	var lastSnapshotBytes int
	for i := 0; i < 30; i++ {
		lastDPI, lastSnapshotBytes = cycle(i, "measured")
		if i%5 == 4 {
			t.Logf("P28 handle trend measured round %d: GDI=%d USER=%d", i+1, gdiHandleCount(), userHandleCount())
		}
	}
	g1, u1 := gdiHandleCount(), userHandleCount()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	t.Logf("P28 real host 30-round handles: baseline GDI=%d USER=%d; after GDI=%d USER=%d delta=%d/%d; heap_alloc=%d; last_snapshot_rgba_bytes=%d; last_dpi=%d; no GC forced",
		g0, u0, g1, u1, g1-g0, u1-u0, ms.HeapAlloc, lastSnapshotBytes, lastDPI)
	if g1 > g0 || u1 > u0 {
		t.Fatalf("P28 real host handles grew: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
	}
}

func TestP28VisualMatrix90ScopeFilter(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	reportRoot := uitest.VisualReportRoot(t)

	dpis := []int32{96, 120, 144, 168, 192}
	themes := []struct {
		name string
		dark bool
	}{{"light", false}, {"dark", true}}
	accents := []struct {
		name   string
		accent AccentMode
	}{{"indigo", AccentIndigo}, {"blue", AccentBlue}, {"green", AccentGreen}}
	widths := []struct {
		name string
		dip  int32
	}{{"narrow", 420}, {"normal", 500}, {"wide", 600}}

	d, _ := p19ScopeWindow(t)
	defer d.closeModal()

	fontSets := map[int32]*gfx.FontSet{}
	defer func() {
		for _, fs := range fontSets {
			fs.Close()
		}
	}()
	getFonts := func(dpi int32) *gfx.FontSet {
		if fs := fontSets[dpi]; fs != nil {
			return fs
		}
		fs := gfx.NewFontSet(dpi, gfx.QualityStandard)
		fontSets[dpi] = fs
		return fs
	}

	samples, hostInstances := 0, 0
	dpiCounts := map[int32]int{}
	hostDPICounts := map[int32]int{}
	themeCounts := map[string]int{}
	accentCounts := map[string]int{}
	widthCounts := map[string]int{}
	hostSizes := map[int32]map[string]string{}
	hostDPICoverage := map[int32]bool{}
	actualDPICoverage := map[int32]bool{}

	for _, th := range themes {
		for _, ac := range accents {
			d.app.theme = newThemeAccent(th.dark, ac.accent)
			for _, dpi := range dpis {
				fs := getFonts(dpi)
				p19ActivateOwner(d.hwnd)
				st := p19ScopeState(960)
				d.openScopeFilterModal(st)
				h := snapshotOwnedModal(t, d)
				w := d.modal.winuiWin
				if w == nil {
					t.Fatalf("theme=%s accent=%s dpi=%d: scope modal host missing", th.name, ac.name, dpi)
				}
				hostInstances++
				var sizes []string
				for _, width := range widths {
					physW := uitest.VisualDipToPixels(width.dip, dpi)
					physH := uitest.VisualDipToPixels(460, dpi)
					wapi.MoveWindow(h, 0, 0, physW, physH, false)
					wapi.SendMessageW(h, 0x02E0, uintptr(dpi)|uintptr(dpi)<<16, 0)
					w.Invalidate()
					img := w.Snapshot()
					if img == nil {
						t.Fatalf("theme=%s accent=%s dpi=%d width=%s: snapshot nil", th.name, ac.name, dpi, width.name)
					}
					actualDPI := w.DPI()
					if actualDPI != dpi {
						t.Fatalf("theme=%s accent=%s requested dpi=%d, host DPI=%d", th.name, ac.name, dpi, actualDPI)
					}
					if img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
						t.Fatalf("empty host snapshot %v", img.Bounds())
					}
					scene := p28ScopeVisualScene(t, d, st, th.name, ac.name, dpi, img, fs)
					scene.Name = fmt.Sprintf("p28-scope-matrix-%s-%s-%ddpi-%s", th.name, ac.name, dpi, width.name)
					rep := uitest.CheckVisualScene(scene, reportRoot)
					if len(rep.Defects) > 0 || rep.ArtifactError != "" {
						rep.RequirePass(t, scene)
					}
					samples++
					dpiCounts[dpi]++
					hostDPICounts[actualDPI]++
					themeCounts[th.name]++
					accentCounts[ac.name]++
					widthCounts[width.name]++
					hostDPICoverage[dpi] = true
					actualDPICoverage[actualDPI] = true
					if hostSizes[dpi] == nil {
						hostSizes[dpi] = map[string]string{}
					}
					hostSizes[dpi][fmt.Sprintf("%s/%s/%s", th.name, ac.name, width.name)] =
						fmt.Sprintf("%dx%d", img.Bounds().Dx(), img.Bounds().Dy())
					sizes = append(sizes, fmt.Sprintf("%s=%dx%d", width.name, img.Bounds().Dx(), img.Bounds().Dy()))
				}
				t.Logf("P28 matrix host arch=%s theme=%s accent=%s requested_dpi=%d actual_dpi=%d sizes=%s",
					runtime.GOARCH, th.name, ac.name, dpi, w.DPI(), strings.Join(sizes, ","))
				d.closeModal()
			}
		}
	}

	if samples != 90 {
		t.Fatalf("P28 matrix sample count=%d want 90", samples)
	}
	if hostInstances != 30 {
		t.Fatalf("P28 matrix host instance count=%d want 30 (one per DPI/theme/accent)", hostInstances)
	}
	for _, dpi := range dpis {
		if dpiCounts[dpi] != 18 || hostDPICounts[dpi] != 18 || !hostDPICoverage[dpi] || !actualDPICoverage[dpi] {
			t.Fatalf("P28 matrix DPI coverage %d: requested=%d host=%d requestedSeen=%v actualSeen=%v",
				dpi, dpiCounts[dpi], hostDPICounts[dpi], hostDPICoverage[dpi], actualDPICoverage[dpi])
		}
	}
	for _, th := range themes {
		if themeCounts[th.name] != 45 {
			t.Fatalf("P28 matrix theme %s count=%d want 45", th.name, themeCounts[th.name])
		}
	}
	for _, ac := range accents {
		if accentCounts[ac.name] != 30 {
			t.Fatalf("P28 matrix accent %s count=%d want 30", ac.name, accentCounts[ac.name])
		}
	}
	for _, width := range widths {
		if widthCounts[width.name] != 30 {
			t.Fatalf("P28 matrix width %s count=%d want 30", width.name, widthCounts[width.name])
		}
	}
	t.Logf("P28 matrix summary arch=%s groups=%d host_instances=%d dpis=%v themes=%v accents=%v widths=%v host_dpi_counts=%v",
		runtime.GOARCH, samples, hostInstances, dpis, themeCounts, accentCounts, widthCounts, hostDPICounts)
}
