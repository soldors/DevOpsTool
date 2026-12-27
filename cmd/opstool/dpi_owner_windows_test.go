//go:build windows

package main

import (
	"github.com/twgh/xcgui/wapi"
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
	old := gDPI
	t.Cleanup(func() { gDPI = old })
	d, _ := polishModalWindow(t)
	d.app.module = moduleAPI
	d.app.api = newAPIState()
	d.app.settings.UIScale = 100
	d.openAPINetworkModal()
	defer d.closeModal()
	ui := d.modal.networkUI
	if ui == nil {
		t.Fatal("network modal")
	}
	setNativeEditText(ui.certEdit, "unsaved")
	d.modal.networkScrollY = d.px(300)
	d.apiNetworkRelayoutEdits(0)
	for _, dpi := range []int32{144, 192, 96} {
		d.onDpiChanged(uintptr(dpi), 0)
		l := d.apiNetworkModalLayout()
		var r wapi.RECT
		wapi.GetWindowRect(ui.certEdit, &r)
		origin := wapi.POINT{}
		wapi.ClientToScreen(d.modal.hwnd, &origin)
		got := box(r.Left-origin.X, r.Top-origin.Y, r.Right-r.Left, r.Bottom-r.Top)
		if !wapi.IsWindowVisible(ui.certEdit) || got != d.flatSingleLineRect(l.certShell, flatEditUI, 0) || nativeEditText(ui.certEdit) != "unsaved" || flatEditBoundFont(ui.certEdit) != d.painter.body {
			t.Fatalf("dpi %d: cert %v shell %v", dpi, got, l.certShell)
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
	st := d.modal.apiEnvBulk
	if st == nil || st.edit == 0 {
		t.Fatal("missing bulk environment edit")
	}
	const draft = "BASE_URL=https://a.test\r\nKEY=1"
	setNativeEditText(st.edit, draft)
	cycle := func() {
		for _, dpi := range []int32{144, 192, 96} {
			d.onDpiChanged(uintptr(dpi), 0)
			editR, cancelR, saveR := d.apiEnvBulkLayout()
			var r wapi.RECT
			var origin wapi.POINT
			if !wapi.GetWindowRect(st.edit, &r) || !wapi.ClientToScreen(d.modal.hwnd, &origin) {
				t.Fatalf("dpi %d: cannot read edit bounds or modal origin", dpi)
			}
			got := box(r.Left-origin.X, r.Top-origin.Y, r.Right-r.Left, r.Bottom-r.Top)
			if want := insetRect(editR, d.px(6), d.px(6)); got != want {
				t.Fatalf("dpi %d: edit bounds %v, want %v", dpi, got, want)
			}
			if d.dpi != dpi || st.editR != editR || st.cancelR != cancelR || st.saveR != saveR {
				t.Fatalf("dpi %d: stale bulk editor layout", dpi)
			}
			if !wapi.IsWindowVisible(st.edit) || nativeEditText(st.edit) != draft {
				t.Fatalf("dpi %d: edit hidden or unsaved text changed", dpi)
			}
			if font := flatEditBoundFont(st.edit); font == 0 || font != d.painter.code {
				t.Fatalf("dpi %d: edit font %v, want %v", dpi, font, d.painter.code)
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
	t.Logf("bulk environment DPI GDI %d -> %d", before, after)
	if before <= 0 || after <= 0 || after > before {
		t.Fatal("invalid or growing GDI handle count")
	}
}
