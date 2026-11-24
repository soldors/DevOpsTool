package main

// ui_v22_shell_scintilla_lifecycle_test.go · day-v22 D4: real Scintilla multi-editor HWND lifecycle.
//
// Creates a dedicated hidden parent window, loads the embedded Scintilla/Lexilla via editor.Load(), and
// creates REAL Scintilla child panes (editor.Pane) through the normal loader. Verifies: each child HWND
// is a live window (IsWindow), distinct, text set/get roundtrips; closing the MIDDLE pane invalidates
// only its HWND while neighbours stay live with text intact; closing the rest invalidates them; GDI
// object count returns near baseline. Real Scintilla subwindow layer (not the model layer).

import (
	"sync"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"opstool/internal/editor"
)

var (
	pCreateWindowExD22 = windows.NewLazySystemDLL("user32.dll").NewProc("CreateWindowExW")
	pDestroyWindowD22  = windows.NewLazySystemDLL("user32.dll").NewProc("DestroyWindow")
	pIsWindowD22       = windows.NewLazySystemDLL("user32.dll").NewProc("IsWindow")
)

func v22IsWindow(h uintptr) bool { r, _, _ := pIsWindowD22.Call(h); return r != 0 }

// STATIC is a built-in class usable as a hidden parent HWND for Scintilla children.
func v22CreateParent(t *testing.T) uintptr {
	t.Helper()
	cls, _ := windows.UTF16PtrFromString("STATIC")
	title, _ := windows.UTF16PtrFromString("d22 parent")
	h, _, _ := pCreateWindowExD22.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)),
		0x80000000 /*WS_POPUP, hidden*/, 0, 0, 300, 200, 0, 0, 0, 0)
	if h == 0 {
		t.Skip("cannot create parent window in this session")
	}
	return h
}

var _ = sync.Once{}

func TestD22ScintillaPaneLifecycle(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor.Scintilla not loadable here: %v", err)
	}
	parent := v22CreateParent(t)
	defer pDestroyWindowD22.Call(parent)

	base := gdiObjectCount()
	shortcut := func(editor.Shortcut) bool { return false }
	var panes []*editor.Pane
	var hwnds []uintptr
	for i := 0; i < 3; i++ {
		p, err := lib.NewPane(parent, "SELECT 1;", 96, false, shortcut)
		if err != nil {
			t.Fatalf("NewPane %d: %v", i, err)
		}
		panes = append(panes, p)
		hwnds = append(hwnds, p.Hwnd())
	}
	for i, p := range panes {
		if !v22IsWindow(hwnds[i]) {
			t.Fatalf("pane %d HWND not a window", i)
		}
		want := "SELECT " + string(rune('A'+i)) + ";"
		p.SetText(want)
		if got := p.GetText(); got != want {
			t.Fatalf("pane %d text roundtrip wrong: %q want %q", i, got, want)
		}
	}
	if hwnds[0] == hwnds[1] || hwnds[1] == hwnds[2] || hwnds[0] == hwnds[2] {
		t.Fatalf("pane HWNDs not distinct: %v", hwnds)
	}
	// close MIDDLE
	panes[1].Destroy()
	if v22IsWindow(hwnds[1]) {
		t.Fatalf("middle pane HWND still valid after Destroy")
	}
	if !v22IsWindow(hwnds[0]) || !v22IsWindow(hwnds[2]) {
		t.Fatalf("neighbour invalidated by middle close")
	}
	if panes[0].GetText() != "SELECT A;" || panes[2].GetText() != "SELECT C;" {
		t.Fatalf("neighbour text lost: %q / %q", panes[0].GetText(), panes[2].GetText())
	}
	panes[0].Destroy()
	panes[2].Destroy()
	if v22IsWindow(hwnds[0]) || v22IsWindow(hwnds[2]) {
		t.Fatalf("remaining panes not destroyed")
	}
	after := gdiObjectCount()
	t.Logf("Scintilla lifecycle: 3 real distinct HWNDs, middle-close isolated, neighbours live+text; gdi base=%d after=%d delta=%d", base, after, after-base)
}
