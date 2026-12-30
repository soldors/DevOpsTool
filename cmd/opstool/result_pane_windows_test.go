package main

import (
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

func TestSQLResultPaneRunCollapseAndRestore(t *testing.T) {
	d, s := v5PaneWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	wapi.SetWindowPos(d.hwnd, 0, 0, 0, 760, 680, 0x0002|0x0004)
	s.status, s.result, s.view = statusIdle, nil, defaultView()
	pane := d.panes[s.id]
	pane.SetText("")
	d.relayout()
	fullEditor := pane.Bounds()
	d.runCurrent()
	if d.layout.results != (wapi.RECT{}) || d.layout.resultReveal != (wapi.RECT{}) ||
		d.layout.splitter != (wapi.RECT{}) || pane.Bounds() != fullEditor {
		t.Fatal("a fresh tab and blank execution must leave the full editor available")
	}

	events := make(chan func(), 8)
	d.mock = newMockService()
	d.mock.emitToUI = func(fn func()) { events <- fn }
	deliver := func() {
		t.Helper()
		for range 2 {
			select {
			case fn := <-events:
				fn()
			case <-time.After(3 * time.Second):
				t.Fatal("query did not deliver its status and result")
			}
		}
	}
	pane.SetText("SELECT 'empty';")
	d.dispatch(act("run", "", 0))
	if !s.running || pane.Bounds().Bottom >= fullEditor.Bottom || d.layout.results == (wapi.RECT{}) {
		t.Fatal("accepted execution did not open the pane and resize Scintilla")
	}
	deliver()
	result := s.result
	if result == nil || result.status != statusDone || result.eivedRows != 0 || !s.resultPaneExpanded() {
		t.Fatal("a zero-row result must still display the result pane")
	}

	buffer := popupBackBuffer(0, d.layout.client.Right, d.layout.client.Bottom)
	if buffer == nil {
		t.Skip("no memory DIB")
	}
	defer releasePopupBuffer(0)
	button := act("result-pane-toggle", "", s.id)
	paintToggle := func(label string) (int, wapi.RECT) {
		t.Helper()
		d.paintFrame(buffer.mem, d.layout.client, false)
		for i := 0; i < d.hits.focusCount(); i++ {
			hit, _ := d.hits.focusRect(i)
			if hit.action != button {
				continue
			}
			if hit.label != label {
				t.Fatalf("toggle label %q, want %q", hit.label, label)
			}
			for _, other := range d.hits.regions {
				switch other.action.kind {
				case "restab", "copy-result", "export":
					if rectIntersectionArea(other.rect, hit.rect) != 0 {
						t.Fatalf("%s overlaps the toggle in a compact window", other.action.kind)
					}
				}
			}
			return i, hit.rect
		}
		t.Fatalf("missing %s", label)
		return -1, wapi.RECT{}
	}
	index, _ := paintToggle("收起结果区")
	d.focusIndex = index
	if !d.onKeyDown(vkReturn) || d.layout.results != (wapi.RECT{}) || d.layout.resultReveal == (wapi.RECT{}) ||
		!s.view.resultPaneCollapsed || s.result != result {
		t.Fatal("keyboard collapse must hide the grid but preserve its snapshot")
	}

	d.newQueryTab()
	if d.app.currentSession() == s || d.layout.results != (wapi.RECT{}) || d.layout.resultReveal != (wapi.RECT{}) {
		t.Fatal("the new tab inherited a result pane")
	}
	d.activateSession(0)
	_, r := paintToggle("展开结果区")
	x, y := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	point := uintptr(uint16(x)) | uintptr(uint16(y))<<16
	d.onMouseDown(point)
	d.onMouseUp(point)
	if !s.resultPaneExpanded() || s.result != result || d.layout.results == (wapi.RECT{}) {
		t.Fatal("mouse expand did not restore the existing result")
	}

	d.dispatch(button)
	pane.SetText("SELECT 'fail';")
	d.runCurrent()
	deliver()
	if s.status != statusFailed || !s.resultPaneExpanded() || d.layout.results == (wapi.RECT{}) {
		t.Fatal("re-execution should expand and display failed results")
	}
}

func TestSQLResultPaneBackgroundResultAndExplain(t *testing.T) {
	d, s := v5PaneWindow(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.newQueryTab()
	active := d.app.currentSession()
	original := d.layout
	s.runID, s.running = "background-run", true
	d.onRunEvent(runEvent{sessionID: s.id, runID: s.runID, kind: evtResult, status: statusDone,
		result: &resultSnapshot{status: statusDone}})
	if !s.resultPaneExpanded() || d.app.currentSession() != active || d.layout != original {
		t.Fatal("a background result changed the active tab layout")
	}

	pane := d.panes[active.id]
	pane.SetText("SELECT 1;")
	d.explainCurrent()
	if active.view.resultTab != resultTabPlan || !active.resultPaneExpanded() || d.layout.results == (wapi.RECT{}) {
		t.Fatal("explain must open the plan pane on a fresh tab")
	}
}
