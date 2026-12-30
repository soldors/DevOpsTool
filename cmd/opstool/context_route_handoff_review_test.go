package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func contextReviewWindow(t *testing.T) (*nativeWindow, *session) {
	t.Helper()
	d := d5Window(1)
	d.hwnd = v22CreateParent(t)
	d.ready = true
	d.dpi = 96
	d.painter = newNativePainter(96, newTheme(false))
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	t.Cleanup(d.closeContextMenu)
	previous := nativeUI
	nativeUI = d
	t.Cleanup(func() { nativeUI = previous })
	d.layout.results = box(300, 180, 700, 500)
	d.layout.sqlEmpty = false
	d.focusIndex = -1
	s := d.app.currentSession()
	s.result = d4WideResult(8, 10)
	s.status = statusDone
	return d, s
}

func TestContextRouteHandoffKeyboardPreservesGridSelection(t *testing.T) {
	d, s := contextReviewWindow(t)
	d.gridFocused = true
	s.view.selMode = selRange
	s.view.selAnchorRow, s.view.selRow = 0, 1
	s.view.selAnchorCol, s.view.selCol = 0, 1
	s.view.selected = 1
	d.hits.addFocus(box(640, 420, 30, 25), act("cell", "c3", 5), "center cell")
	nativeWindowProc(d.hwnd, 0x007B, d.hwnd, ^uintptr(0))
	if !d.explorerMenu.open {
		t.Fatal("keyboard did not open the result menu")
	}
	if s.view.selMode != selRange || s.view.selRow != 1 || s.view.selCol != 1 || s.view.selected != 1 {
		t.Fatalf("keyboard context menu replaced existing selection: mode=%d row=%d col=%d index=%d",
			s.view.selMode, s.view.selRow, s.view.selCol, s.view.selected)
	}
}

func TestContextRouteHandoffOpenMenuCannotCopyReplacementResult(t *testing.T) {
	d, s := contextReviewWindow(t)
	s.result.rows[0]["c0"] = "original result"
	d.hits.addFocus(box(480, 480, 80, 24), act("cell", "c0", 0), "original cell")
	clipboard := clipboardWriter
	t.Cleanup(func() { clipboardWriter = clipboard })
	var copied []string
	clipboardWriter = func(_ uintptr, text string) bool {
		copied = append(copied, text)
		return true
	}
	nativeWindowProc(d.hwnd, wapi.WM_RBUTTONUP, 0, packPoint16(wapi.POINT{X: 500, Y: 490}))
	if !d.explorerMenu.open {
		t.Fatal("mouse did not open the result menu")
	}
	replacement := d4WideResult(8, 10)
	replacement.rows[0]["c0"] = "replacement result"
	s.runID = "context-review-run"
	d.onRunEvent(runEvent{kind: evtResult, sessionID: s.id, runID: s.runID, status: statusDone, result: replacement})
	for i, item := range d.explorerMenu.items {
		if item.kind == "rs-cell" {
			d.explorerMenuChoose(i)
			break
		}
	}
	for _, text := range copied {
		if text == "replacement result" {
			t.Fatalf("menu from original result copied replacement: %q", copied)
		}
	}
}

func TestResultMenuActionRefusesReplacedSnapshotWithoutClose(t *testing.T) {
	d, s := contextReviewWindow(t)
	s.result.rows[0]["c0"] = "original result"
	d.hits.addFocus(box(480, 480, 80, 24), act("cell", "c0", 0), "original cell")
	clipboard := clipboardWriter
	t.Cleanup(func() { clipboardWriter = clipboard })
	var copied []string
	clipboardWriter = func(_ uintptr, text string) bool {
		copied = append(copied, text)
		return true
	}
	nativeWindowProc(d.hwnd, wapi.WM_RBUTTONUP, 0, packPoint16(wapi.POINT{X: 500, Y: 490}))
	if !d.explorerMenu.open || d.explorerMenu.onChoose == nil {
		t.Fatal("result menu not open")
	}
	replacement := d4WideResult(8, 10)
	replacement.rows[0]["c0"] = "replacement result"
	s.result = replacement // 模拟菜单尚未关闭时快照已被替换
	d.explorerMenu.onChoose("rs-cell")
	for _, text := range copied {
		if text == "replacement result" {
			t.Fatalf("stale menu action copied replacement: %q", copied)
		}
	}
}
