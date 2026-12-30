//go:build windows

package main

import (
	"github.com/twgh/xcgui/wapi"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestDynamicDPITransitionWindows(t *testing.T) {
	old := gDPI
	t.Cleanup(func() { gDPI = old })
	d, _, pane := sqlBugfixEditorWindow(t)
	d.app.settings.UIScale = 100
	d.find.open = true
	d.findOverlayOn = true
	defer d.destroyFindBarWindow()
	edit := d.createFlatEdit(d.hwnd, 0, flatEditCode)
	if edit == 0 {
		t.Fatal("EDIT")
	}
	defer wapi.DestroyWindow(edit)
	cycle := func() {
		for _, dpi := range []int32{96, 144, 192, 96} {
			r := box(-1600, -50, 15*dpi, 9*dpi)
			d.tipPopupWanted = true
			d.hits.add(box(0, 0, 10, 10), act("old", "", 0), "old")
			d.onDpiChanged(uintptr(dpi)|uintptr(dpi)<<16, uintptr(unsafe.Pointer(&r)))
			var got wapi.RECT
			wapi.GetWindowRect(d.hwnd, &got)
			if got != r || d.dpi != dpi || flatEditBoundFont(edit) != d.painter.code || pane.MarginWidth() < 48*int(dpi)/96 {
				t.Fatalf("dpi=%d bounds=%v font=%v margin=%d", dpi, got, flatEditBoundFont(edit), pane.MarginWidth())
			}
			if d.findBarHwnd == 0 {
				t.Fatalf("missing find bar at %d", dpi)
			}
			wapi.GetWindowRect(d.findBarHwnd, &got)
			want := d.layout.findBar
			if got != box(r.Left+want.Left, r.Top+want.Top, want.Right-want.Left, want.Bottom-want.Top) || intersectRect(want, d.layout.editor) != want {
				t.Fatalf("find %v vs %v", got, want)
			}
			if d.tipPopupWanted || len(d.hits.regions) > 0 {
				t.Fatal("stale hover or hit")
			}
		}
		flushIconGDI.Call()
	}
	cycle()
	before := gdiHandleCount()
	for i := 0; i < 5; i++ {
		cycle()
	}
	after := gdiHandleCount()
	t.Logf("DPI GDI %d -> %d", before, after)
	if before <= 0 || after > before {
		t.Fatal("GDI regression")
	}
	wapi.MoveWindow(d.hwnd, 0, 0, 90, 85, false)
	d.relayout()
	if d.findBarHwnd != 0 {
		t.Fatal("find bar outside editor")
	}
}

func TestDynamicDPIViewportRestore(t *testing.T) {
	d, _, _ := sqlBugfixEditorWindow(t)
	e := d.createFlatEdit(d.hwnd, 0, flatEditUI)
	defer wapi.DestroyWindow(e)
	style := syscall.NewLazyDLL("user32.dll").NewProc("GetWindowLongW")
	region := syscall.NewLazyDLL("user32.dll").NewProc("GetWindowRgnBox")
	for _, scale := range []int32{1, 2, 1} {
		view := box(0, 40*scale, 300*scale, 100*scale)
		p := editPlacement{hwnd: e, rect: box(5, 30*scale, 100*scale, 30*scale), visible: true}
		apply := func() { d.deferRelayoutEdits(view, []editPlacement{p}, 0) }
		apply()
		var rc wapi.RECT
		if ok, _, _ := region.Call(e, uintptr(unsafe.Pointer(&rc))); ok == 0 || rc != box(0, 10*scale, 100*scale, 20*scale) {
			t.Fatalf("clip %v", rc)
		}
		p.visible = false
		apply()
		if s, _, _ := style.Call(e, ^uintptr(15)); s&0x10000000 != 0 {
			t.Fatal("hide-only batch was dropped")
		}
		p.visible = true
		p.rect = box(5, 50*scale, 100*scale, 30*scale)
		apply()
		if ok, _, _ := region.Call(e, uintptr(unsafe.Pointer(&rc))); ok != 0 {
			t.Fatalf("stale clip %v", rc)
		}
		if s, _, _ := style.Call(e, ^uintptr(15)); s&0x10000000 == 0 {
			t.Fatal("not restored")
		}
	}
}

func TestDynamicDPIRemoteEditorIsolation(t *testing.T) {
	d, _ := newSFTPEditorTestWindow(t)
	d.app.settings.UIScale = 100
	if !d.openSFTPEditorWindow(1, "h", "host", "/tmp/test.txt", []byte("keep"), time.Time{}, 0) {
		t.Fatal("open")
	}
	defer d.closeSFTPEditor()
	ed := d.sftpEditor
	original := d.painter.body
	cycle := func() {
		for _, dpi := range []int32{144, 192, 96} {
			wapi.SendMessageW(ed.hwnd, wmDpiChanged, uintptr(dpi), 0)
			if d.dpi != 96 || d.painter.body != original || ed.pane.GetText() != "keep" || ed.contentRect().Top != (38*dpi+48)/96 || ed.closeRect.Right != ed.width-ed.px(12) {
				t.Fatalf("independent DPI %d failed", dpi)
			}
		}
		flushIconGDI.Call()
	}
	cycle()
	before := gdiHandleCount()
	for i := 0; i < 6; i++ {
		cycle()
	}
	after := gdiHandleCount()
	t.Logf("remote DPI GDI %d -> %d", before, after)
	if after > before {
		t.Fatal("leak")
	}
}
func TestDynamicDPIOpenNetworkModal(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	old := gDPI
	t.Cleanup(func() { gDPI = old })
	d, _ := polishModalWindow(t)
	d.app.module = moduleAPI
	d.app.api = newAPIState()
	d.app.settings.UIScale = 100
	p19ActivateOwner(d.hwnd)
	d.openAPINetworkModal()
	defer d.closeModal()
	if d.modal.networkUI == nil || d.modal.winuiWin == nil {
		t.Fatal("network modal")
	}
	ui := d.modal.networkUI
	h := snapshotOwnedModal(t, d)
	p19ResizeModal(t, d, h, 560, 520)
	// Scroll a short modal to the mTLS section so the native cert edit is visible.
	for range 20 {
		p19Wheel(h, -120)
	}
	_ = d.modal.winuiWin.Snapshot()
	if ui.scroll.Offset <= 0 {
		t.Fatal("short network modal did not scroll to mTLS fields")
	}
	edit := p19VisibleEditInRect(t, d, ui.certShell)
	p19SetEditText(edit, "unsaved")
	_ = d.modal.winuiWin.Snapshot()
	if ui.cert.Value != "unsaved" {
		t.Fatalf("cert draft not updated: %q", ui.cert.Value)
	}
	for _, dpi := range []int32{144, 192, 96} {
		d.onDpiChanged(uintptr(dpi), 0)
		wapi.MoveWindow(h, 0, 0, d.px(560), d.px(520), false)
		wapi.SendMessageW(h, 0x02E0, uintptr(dpi)|uintptr(dpi)<<16, 0)
		w := d.modal.winuiWin
		if w.Snapshot() == nil || w.DPI() != dpi || d.dpi != dpi {
			t.Fatalf("dpi %d: host/owner dpi mismatch: host=%d owner=%d", dpi, w.DPI(), d.dpi)
		}
		edit = p19VisibleEditInRect(t, d, ui.certShell)
		x, y, cw, ch := p19ControlRect(edit, h)
		r := ui.certShell
		if nativeEditText(edit) != "unsaved" || ui.cert.Value != "unsaved" || flatEditBoundFont(edit) == 0 ||
			ui.certShell.Left != d.px(24) || int32(x) < r.Left || int32(y) < r.Top ||
			int32(x)+int32(cw) > r.Right || int32(y)+int32(ch) > r.Bottom {
			t.Fatalf("dpi %d: cert edit %d,%d %dx%d shell=%+v text=%q font=%x", dpi, x, y, cw, ch, r, nativeEditText(edit), flatEditBoundFont(edit))
		}
	}
}

func TestDynamicDPIOpenEnvBulkModal(t *testing.T) {
	old := gDPI
	t.Cleanup(func() { gDPI = old })
	d, _ := polishModalWindow(t)
	d.app.module = moduleAPI
	d.app.settings.UIScale = 100
	d.app.api = newAPIState()
	d.app.api.environments = []apiEnvironment{{id: "env-bulk", name: "批量环境"}}
	d.app.api.activeEnv = 0
	if !d.openAPIEnvBulkEditor() {
		t.Fatal("openAPIEnvBulkEditor failed")
	}
	defer d.closeModal()
	h := snapshotOwnedModal(t, d)
	w := d.modal.winuiWin
	st := d.modal.apiEnvBulk
	edit := ownedModalEdit(t, d)
	if st == nil || !st.ready || edit == 0 {
		t.Fatal("missing bulk environment edit")
	}
	const draft = "BASE_URL=https://a.test\r\nKEY=1"
	setNativeEditText(edit, draft)
	seenHeight := map[int32]int32{}
	cycle := func() {
		for _, dpi := range []int32{144, 192, 96} {
			d.onDpiChanged(uintptr(dpi), 0)
			var bounds wapi.RECT
			if !wapi.GetWindowRect(h, &bounds) {
				t.Fatalf("dpi %d: cannot read modal bounds", dpi)
			}
			wapi.MoveWindow(h, bounds.Left, bounds.Top, d.px(640), d.px(480), false)
			wapi.SendMessageW(h, 0x02E0, uintptr(dpi)|uintptr(dpi)<<16, 0)
			shot := w.Snapshot()
			if w.DPI() != dpi || shot == nil {
				t.Fatalf("dpi %d: host window did not accept DPI", dpi)
			}
			editR := box(d.px(24), d.px(38)+d.px(56), d.px(640)-d.px(48), d.px(480)-d.px(190))
			editIn := insetRect(editR, d.px(6), d.px(6))
			cancelR := box(d.px(640)-d.px(24)-d.px(76)-d.px(8)-d.px(104), d.px(480)-d.px(50), d.px(76), d.px(30))
			saveR := box(d.px(640)-d.px(24)-d.px(104), d.px(480)-d.px(50), d.px(104), d.px(30))
			var r wapi.RECT
			var origin wapi.POINT
			if !wapi.GetWindowRect(edit, &r) || !wapi.ClientToScreen(h, &origin) {
				t.Fatalf("dpi %d: cannot read edit bounds or modal origin", dpi)
			}
			got := box(r.Left-origin.X, r.Top-origin.Y, r.Right-r.Left, r.Bottom-r.Top)
			if got != editIn {
				t.Fatalf("dpi %d: edit bounds %v, want %v; shot=%v edit=%v st.in=%v editR=%v", dpi, got, editIn, shot.Bounds(), st.editR, st.editIn, editR)
			}
			if d.dpi != dpi ||
				int32(st.editR.Left) != editR.Left || int32(st.editR.Top) != editR.Top || int32(st.editR.Right) != editR.Right || int32(st.editR.Bottom) != editR.Bottom ||
				int32(st.cancelR.Left) != cancelR.Left || int32(st.cancelR.Top) != cancelR.Top || int32(st.cancelR.Right) != cancelR.Right || int32(st.cancelR.Bottom) != cancelR.Bottom ||
				int32(st.saveR.Left) != saveR.Left || int32(st.saveR.Top) != saveR.Top || int32(st.saveR.Right) != saveR.Right || int32(st.saveR.Bottom) != saveR.Bottom {
				t.Fatalf("dpi %d: stale bulk editor layout", dpi)
			}
			if !wapi.IsWindowVisible(edit) || nativeEditText(edit) != draft || st.editor.Value != draft {
				t.Fatalf("dpi %d: edit hidden or unsaved text changed", dpi)
			}
			if font := flatEditBoundFont(edit); font == 0 || font != st.font || st.font == 0 {
				t.Fatalf("dpi %d: edit font %x, want state font %x (painter code %x)", dpi, font, st.font, d.painter.code)
			}
			if hgt := d.fontLineHeight(st.font); hgt <= 0 || (seenHeight[dpi] != 0 && hgt != seenHeight[dpi]) {
				t.Fatalf("dpi %d: bad mono font height %d (seen %d)", dpi, hgt, seenHeight[dpi])
			} else {
				seenHeight[dpi] = hgt
			}
		}
		flushIconGDI.Call()
	}
	for i := 0; i < 3; i++ {
		cycle()
	}
	beforeG, beforeU := stableModalHandleCounts(t)
	for i := 0; i < 10; i++ {
		cycle()
	}
	afterG, afterU := gdiHandleCount(), userHandleCount()
	t.Logf("bulk environment DPI GDI %d -> %d USER %d -> %d", beforeG, afterG, beforeU, afterU)
	if beforeG <= 0 || beforeU <= 0 || afterG > beforeG || afterU > beforeU {
		t.Fatal("invalid or growing bulk environment DPI handles")
	}
}
