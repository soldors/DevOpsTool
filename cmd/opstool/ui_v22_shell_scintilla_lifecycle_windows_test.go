package main

import (
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"opstool/internal/editor"
)

var (
	v22CreateWindowEx = windows.NewLazySystemDLL("user32.dll").NewProc("CreateWindowExW")
	v22DestroyWindow  = windows.NewLazySystemDLL("user32.dll").NewProc("DestroyWindow")
	v22IsWindow       = windows.NewLazySystemDLL("user32.dll").NewProc("IsWindow")
)

func v22WindowExists(hwnd uintptr) bool {
	result, _, _ := v22IsWindow.Call(hwnd)
	return result != 0
}

func v22CreateParent(t *testing.T) uintptr {
	t.Helper()
	// Window creation, Scintilla calls and destruction share this GUI thread.
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	class, _ := windows.UTF16PtrFromString("STATIC")
	hwnd, _, err := v22CreateWindowEx.Call(0, uintptr(unsafe.Pointer(class)), 0,
		0x80000000 /* WS_POPUP without WS_VISIBLE */, 0, 0, 600, 400, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatalf("create hidden Scintilla parent: %v", err)
	}
	t.Cleanup(func() { v22DestroyWindow.Call(hwnd) })
	return hwnd
}

func TestD22ScintillaPaneLifecycle(t *testing.T) {
	parent := v22CreateParent(t)
	lib, err := editor.Load()
	if err != nil {
		t.Fatal(err)
	}
	d := &nativeWindow{hwnd: parent, dpi: 96, app: newAppState(), editorLib: lib, panes: map[int]*editor.Pane{}}
	t.Cleanup(d.releaseAllPanes)

	d.activateSession(0)
	d.activateSession(1)
	d.newSession()
	var handles [3]uintptr
	want := [3]string{"SELECT 'first';", "SELECT 'middle';", "SELECT 'last';"}
	for index, s := range d.app.sessions {
		pane := d.panes[s.id]
		if pane == nil || !v22WindowExists(pane.Hwnd()) {
			t.Fatalf("session %d has no live pane", index)
		}
		pane.SetText(want[index])
		handles[index] = pane.Hwnd()
	}
	if handles[0] == handles[1] || handles[0] == handles[2] || handles[1] == handles[2] {
		t.Fatalf("duplicate pane handles: %v", handles)
	}

	d.setNativeTheme(true)
	d.activateSession(1)
	middleID := d.app.currentSession().id
	d.closeSession(1)
	if v22WindowExists(handles[1]) || d.panes[middleID] != nil {
		t.Fatal("closed session retained its child window")
	}
	for _, index := range []int{0, 1} {
		s := d.app.sessions[index]
		pane := d.panes[s.id]
		if pane == nil || pane.Hwnd() != handles[2*index] ||
			!v22WindowExists(pane.Hwnd()) || pane.GetText() != want[2*index] {
			t.Fatalf("closing the middle session affected neighbour %d", index)
		}
	}
	d.releaseAllPanes()
	if v22WindowExists(handles[0]) || v22WindowExists(handles[2]) || len(d.panes) != 0 {
		t.Fatal("workspace retained Scintilla windows after cleanup")
	}
}
