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
	t.Cleanup(func() { procDestroyWindow.Call(hwnd) })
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
	want := [3]string{"SELECT 'first';", "SELECT 'middle';", "SELECT 'last';"}
	var shared uintptr
	var docs [3]uintptr
	for index, s := range d.app.sessions {
		d.activateSession(index)
		s = d.app.sessions[index]
		pane := d.panes[s.id]
		if pane == nil || !v22WindowExists(pane.Hwnd()) {
			t.Fatalf("session %d has no live pane", index)
		}
		pane.SetText(want[index])
		if shared == 0 {
			shared = pane.Hwnd()
		} else if shared != pane.Hwnd() {
			t.Fatalf("session %d has a different physical HWND: %#x want %#x", index, pane.Hwnd(), shared)
		}
		if s.docPtr == 0 {
			t.Fatalf("session %d has no document pointer", index)
		}
		for j := 0; j < index; j++ {
			if docs[j] == s.docPtr {
				t.Fatalf("session %d shares docPtr with session %d", index, j)
			}
		}
		docs[index] = s.docPtr
	}
	if d.sqlPane == nil || d.sqlPane.Hwnd() != shared || len(d.panes) != 1 {
		t.Fatalf("single physical pane invariant broken: sqlPane=%v panes=%d", d.sqlPane, len(d.panes))
	}

	d.setNativeTheme(true)
	d.activateSession(1)
	middle := d.app.currentSession()
	middleID, middleDoc := middle.id, middle.docPtr
	d.closeSession(1)
	if d.panes[middleID] != nil || middle.docPtr != 0 || d.sqlPane == nil {
		t.Fatal("closed session retained its document or destroyed shared pane too early")
	}
	if !v22WindowExists(shared) {
		t.Fatal("shared pane destroyed while neighbour tabs still exist")
	}
	_ = middleDoc
	for _, index := range []int{0, 1} {
		d.activateSession(index)
		s := d.app.sessions[index]
		pane := d.panes[s.id]
		wantIndex := index
		if index == 1 {
			wantIndex = 2
		}
		if pane == nil || pane.Hwnd() != shared || !v22WindowExists(pane.Hwnd()) || pane.GetText() != want[wantIndex] {
			t.Fatalf("closing the middle session affected neighbour %d: pane=%v text=%q", index, pane, func() string {
				if pane == nil {
					return ""
				}
				return pane.GetText()
			}())
		}
		if s.docPtr != docs[wantIndex] {
			t.Fatalf("neighbour %d lost its document pointer", wantIndex)
		}
	}
	d.releaseAllPanes()
	if v22WindowExists(shared) || d.sqlPane != nil || len(d.panes) != 0 {
		t.Fatal("workspace retained Scintilla window after cleanup")
	}
}
