package main

import (
	"runtime"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/twgh/xcgui/wapi"
)

func TestScopeFilterRestartsLongListAndKeepsColumnsSeparate(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := p19ScopeWindow(t)
	defer d.closeModal()
	st := p19ScopeState(960)
	p19ActivateOwner(d.hwnd)
	d.openScopeFilterModal(st)
	h := snapshotOwnedModal(t, d)
	w := d.modal.winuiWin
	wapi.MoveWindow(h, 0, 0, 600, 460, false)
	wapi.SendMessageW(h, 0x02E0, 96|96<<16, 0)
	snapshotOwnedModal(t, d)
	scroll := func() {
		for range 10 {
			p19Wheel(h, -120)
		}
		p19Wheel(h, -60)
		snapshotOwnedModal(t, d)
		if st.scroll.scroll != 30 || st.scroll.remainder == 0 {
			t.Fatal("wheel fixture")
		}
	}
	check := func() {
		t.Helper()
		snapshotOwnedModal(t, d)
		if len(st.matched) <= st.ui.visible || st.scroll.scroll != 0 || st.scroll.remainder != 0 ||
			st.ui.rowKeys[0] != st.itemKey(st.all[st.matched[0]]) {
			t.Fatalf("results=%d scroll=%d remainder=%d", len(st.matched), st.scroll.scroll, st.scroll.remainder)
		}
	}
	scroll()
	p19SetEditText(ownedModalEdit(t, d), "tbl_00")
	check()
	scroll()
	clickOwnedModal(t, d, st.ui.chipRects[scopeKindTable])
	check()
	scroll()
	st.applyScopeFilter()
	if st.scroll.scroll != 30 {
		t.Fatal("data refresh reset scroll")
	}
	clickOwnedModal(t, d, st.ui.chipRects[scopeKindTable])
	check()

	// Compare the pixels before and after adding a long detail. The schema
	// must stay untouched, but there must still be ink in the detail column.
	it := &st.all[st.matched[0]]
	it.schema = strings.Repeat("W", 24)
	for _, width := range []int32{600, 500} {
		wapi.MoveWindow(h, 0, 0, width, 460, false)
		for _, selected := range []bool{false, true} {
			st.clearSelection()
			if selected {
				st.selectSingle(0)
			}
			it.detail = ""
			w.Invalidate()
			a := w.Snapshot()
			it.detail = strings.Repeat("M", 36)
			w.Invalidate()
			b := w.Snapshot()
			row := st.ui.rowRects[0]
			avail := row.Right - row.Left - 42
			schemaEnd := row.Left + 34 + avail*45/100 + 6 + min(120, avail*22/100)
			ink := false
			for x := int(schemaEnd - 70); x < int(row.Right-22); x++ {
				for y := int(row.Top); y < int(row.Bottom); y++ {
					if a.RGBAAt(x, y) == b.RGBAAt(x, y) {
						continue
					}
					if x < int(schemaEnd+8) {
						t.Fatalf("width=%d selected=%v detail entered schema at x=%d", width, selected, x)
					}
					ink = true
				}
			}
			if !ink {
				t.Fatalf("missing detail width=%d selected=%v", width, selected)
			}
		}
	}
}

func TestAPINetworkWarningLayoutAndFocusOffsets(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, a := p19APINetworkWindow(t)
	defer d.closeModal()
	a.insecureTLS = false
	p19ActivateOwner(d.hwnd)
	d.openAPINetworkModal()
	st, h := p19APISizeAndShot(t, d, 560, 740)
	w := d.modal.winuiWin
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		px := func(i int32) int32 { return (i*dpi + 48) / 96 }
		fs := gfx.NewFontSet(dpi, gfx.QualityStandard)
		defer fs.Close()
		font := fs.Font(gfx.FontSub)
		for _, width := range []int32{560, 480, 260} {
			wapi.MoveWindow(h, 0, 0, px(width), px(480), false)
			wapi.SendMessageW(h, 0x02E0, uintptr(dpi)|uintptr(dpi)<<16, 0)
			st.scroll.Offset = 0
			for _, show := range []bool{false, true, false} {
				if st.draft.insecureTLS != show {
					st.toggleTLS()
				}
				w.Invalidate()
				snapshotOwnedModal(t, d)
				if !show {
					if st.warningRect != (gfx.Rect{}) || st.noFollowRect.Top-st.insecureRect.Bottom != px(8) {
						t.Fatalf("unused warning space dpi=%d width=%d", dpi, width)
					}
				} else {
					r := st.warningRect
					need := font.WrappedHeight(0, apiNetTLSWarning, r.Right-r.Left-2*px(10))
					if need <= 0 || need > r.Bottom-r.Top-2*px(2) || r.Bottom+px(8) != st.noFollowRect.Top {
						t.Fatalf("warning dpi=%d width=%d rect=%v text height=%d", dpi, width, r, need)
					}
				}
				for i, r := range []gfx.Rect{st.certShell, st.keyShell, st.passShell} {
					if r.Top-st.content.Top != st.fieldContentY[i+1] || r.Bottom-r.Top != st.fieldHeight[i+1] {
						t.Fatalf("field %d stale focus position", i)
					}
				}
				if st.content.Bottom-st.passShell.Bottom != px(16) {
					t.Fatalf("stale scroll extent dpi=%d width=%d", dpi, width)
				}
			}
		}
	}
}

func TestAPINetworkCheckContrast(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, a := p19APINetworkWindow(t)
	defer d.closeModal()
	for _, dark := range []bool{false, true} {
		for _, accent := range []AccentMode{AccentIndigo, AccentBlue, AccentGreen} {
			d.app.theme = newThemeAccent(dark, accent)
			a.insecureTLS, a.noFollowRedirects = true, true
			p19ActivateOwner(d.hwnd)
			d.openAPINetworkModal()
			st, h := p19APISizeAndShot(t, d, 560, 740)
			w := d.modal.winuiWin
			wapi.MoveWindow(h, 0, 0, 1120, 1480, false)
			wapi.SendMessageW(h, 0x02E0, 192|192<<16, 0)
			w.Invalidate()
			img := w.Snapshot()
			c := modalTheme(d.app.theme)
			// Sample the ink inside the solid square at 200%, excluding its border.
			check := func(name string, cx, cy int32, fill gfx.Color) {
				t.Helper()
				best := 1.0
				for y := int(cy) - 16; y <= int(cy)+16; y++ {
					for x := int(cx) - 16; x <= int(cx)+16; x++ {
						p := img.RGBAAt(x, y)
						ink := uint32(p.R)<<16 | uint32(p.G)<<8 | uint32(p.B)
						best = max(best, contrastRatio(ink, uint32(fill)))
					}
				}
				if best < 3 {
					t.Fatalf("%s dark=%v accent=%v checkmark contrast %.2f < 3:1", name, dark, accent, best)
				}
			}
			check("TLS", st.insecureRect.Left+50, st.insecureRect.Top+54, c.Warning)
			check("redirect", st.noFollowRect.Left+46, st.noFollowRect.Top+40, c.Accent)
			d.closeModal()
		}
	}
}
