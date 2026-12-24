package main

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"

	"opstool/internal/editor"
)

func countScintillaChildren(parent uintptr) int {
	proc := windows.NewLazySystemDLL("user32.dll").NewProc("FindWindowExW")
	cls, _ := windows.UTF16PtrFromString("Scintilla")
	n, after := 0, uintptr(0)
	for {
		h, _, _ := proc.Call(parent, after, uintptr(unsafe.Pointer(cls)), 0)
		if h == 0 {
			break
		}
		n++
		after = h
	}
	return n
}

func TestSQLSinglePaneSupports50TabsWithOneHWND(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor runtime unavailable: %v", err)
	}
	parent := v22CreateParent(t)
	d := &nativeWindow{hwnd: parent, dpi: 96, app: newAppState(), editorLib: lib, panes: map[int]*editor.Pane{}}
	t.Cleanup(d.releaseAllPanes)
	d.app.module = moduleSQL
	d.app.sessions, d.app.active, d.app.nextID = nil, -1, 1

	// Warm up one create/destroy cycle so lazy one-time GDI/font caches are
	// allocated before the measurement baseline.
	for i := 0; i < 3; i++ {
		d.newSession()
		d.removeQuerySession(0)
		pumpMessages()
	}
	gdiBefore := gdiHandleCount()
	lastGDI := gdiBefore
	wsBefore, wsOK := currentWorkingSet()
	seenDocs := map[uintptr]int{}
	var shared uintptr
	for i := 0; i < 50; i++ {
		d.newSession()
		s := d.app.currentSession()
		if s == nil {
			t.Fatalf("tab %d was not created", i)
		}
		pane := d.panes[s.id]
		if pane == nil {
			t.Fatalf("tab %d has no active pane mapping", i)
		}
		if shared == 0 {
			shared = pane.Hwnd()
		} else if pane.Hwnd() != shared || d.sqlPane.Hwnd() != shared {
			t.Fatalf("tab %d changed physical Scintilla HWND: %#x", i, pane.Hwnd())
		}
		if len(d.panes) != 1 || len(d.slimBySci) != 1 {
			t.Fatalf("tab %d: panes=%d slimBySci=%d, want 1/1", i, len(d.panes), len(d.slimBySci))
		}
		if got := countScintillaChildren(parent); got != 1 {
			t.Fatalf("tab %d: physical Scintilla HWND count=%d want 1", i, got)
		}
		if s.docPtr == 0 {
			t.Fatalf("tab %d has zero docPtr", i)
		}
		if prev, dup := seenDocs[s.docPtr]; dup {
			t.Fatalf("tab %d shares docPtr %#x with tab %d", i, s.docPtr, prev)
		}
		seenDocs[s.docPtr] = i
		base := fmt.Sprintf("SELECT %d;", i)
		pane.SetText(base)
		pane.EmptyUndoBuffer()
		pane.SetCaret(pane.TextLength())
		typed := rune('a' + i%26)
		wapi.SendMessageW(pane.Hwnd(), wmChar, uintptr(typed), 1)
		if got := pane.GetText(); got != base+string(typed) {
			t.Fatalf("tab %d draft=%q want %q", i, got, base+string(typed))
		}
		if g := gdiHandleCount(); g != lastGDI {
			t.Logf("GDI changed at tab %d: %d -> %d", i, lastGDI, g)
			lastGDI = g
		}
	}
	gdiAfter := gdiHandleCount()
	wsAfter, _ := currentWorkingSet()
	t.Logf("SQL single pane 50 tabs: physicalScintillaHWND=1 scintillaChildren=%d panes=%d slimBySci=%d docs=%d GDI before=%d after=%d delta=%d workingSet beforeMB=%.1f afterMB=%.1f deltaMB=%.1f",
		countScintillaChildren(parent), len(d.panes), len(d.slimBySci), len(seenDocs), gdiBefore, gdiAfter, gdiAfter-gdiBefore,
		float64(wsBefore)/(1<<20), float64(wsAfter)/(1<<20), float64(int64(wsAfter)-int64(wsBefore))/(1<<20))
	if gdiAfter > gdiBefore {
		t.Logf("GDI grew across 50 blank tabs: before=%d after=%d", gdiBefore, gdiAfter)
	}
	if wsOK && wsAfter > wsBefore {
		// Empty document objects cost bytes; the old per-tab HWND design grew
		// ~11–12 MB per tab. Keep a generous cap to catch that regression only.
		if delta := wsAfter - wsBefore; delta > 64<<20 {
			t.Fatalf("working set grew by %.1f MB across 50 blank tabs", float64(delta)/(1<<20))
		}
	}

	// Per-document draft and undo stacks stay isolated on the shared pane.
	d.activateSession(0)
	s0 := d.app.currentSession()
	p0 := d.panes[s0.id]
	if p0 != d.sqlPane || p0.Hwnd() != shared || !strings.HasSuffix(p0.GetText(), "a") {
		t.Fatalf("tab 0 did not restore its isolated draft: %q", p0.GetText())
	}
	if got := p0.GetText(); got != "SELECT 0;a" {
		t.Fatalf("tab 0 draft = %q", got)
	}
	p0.Undo()
	if got := p0.GetText(); got != "SELECT 0;" {
		t.Fatalf("tab 0 undo = %q", got)
	}
	d.activateSession(1)
	p1 := d.panes[d.app.currentSession().id]
	if got := p1.GetText(); got != "SELECT 1;b" {
		t.Fatalf("tab 1 draft was affected by tab 0 undo: %q", got)
	}

	for len(d.app.sessions) > 0 {
		d.removeQuerySession(len(d.app.sessions) - 1)
	}
	if d.sqlPane != nil || len(d.panes) != 0 || len(d.slimBySci) != 0 || len(d.app.sessions) != 0 {
		t.Fatalf("after closing 50 tabs: sqlPane=%v panes=%d slimBySci=%d sessions=%d",
			d.sqlPane, len(d.panes), len(d.slimBySci), len(d.app.sessions))
	}
	if wapi.IsWindow(shared) {
		t.Fatalf("shared physical Scintilla HWND %#x still alive after all tabs closed", shared)
	}
	runtime.GC()
	pumpMessages()
	gdiEnd := gdiHandleCount()
	t.Logf("SQL single pane after closing 50 tabs: GDI end=%d netDelta=%d", gdiEnd, gdiEnd-gdiBefore)
	if gdiEnd > gdiBefore {
		t.Fatalf("GDI handle net growth after closing 50 tabs: before=%d end=%d", gdiBefore, gdiEnd)
	}
}

func TestSQLSinglePaneAppearanceIncludesHiddenPaneOnce(t *testing.T) {
	shared := new(editor.Pane)
	d := &nativeWindow{sqlPane: shared, panes: map[int]*editor.Pane{}}
	for _, visible := range []bool{false, true} {
		if visible {
			d.panes[1] = shared
		}
		count := 0
		for p := range d.sqlEditorPanes {
			if p != shared {
				t.Fatal("unexpected pane")
			}
			count++
		}
		if count != 1 {
			t.Fatalf("visible=%t got %d appearance updates", visible, count)
		}
	}
}

func TestSQLSinglePaneSwitchKeepsCollapsedEditorHidden(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor runtime unavailable: %v", err)
	}
	d := &nativeWindow{hwnd: v22CreateParent(t), dpi: 96, app: newAppState(), editorLib: lib, panes: map[int]*editor.Pane{}}
	t.Cleanup(d.releaseAllPanes)
	d.app.module = moduleSQL
	d.newSession()
	index := d.app.active
	d.app.currentSession().editTable = &editTableState{binding: editTableBinding{SQLCollapsed: true}}
	d.newSession()
	visible := func() bool { return d.sqlPane != nil && wapi.GetWindowLongPtrW(d.sqlPane.Hwnd(), -16)&0x10000000 != 0 }
	if !visible() {
		t.Fatal("query editor not shown")
	}
	d.activateSession(index)
	if visible() {
		t.Fatal("tab activation exposed the collapsed SQL editor")
	}
}
