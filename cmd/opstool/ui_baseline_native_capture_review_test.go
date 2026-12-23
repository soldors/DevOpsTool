package main

// ui_baseline_native_capture_review_test.go · 框选手势作废后的 Win32 捕获回归。
//
// 主动结束框选（结果替换/切标签/切视图/排序/关标签/切模块）时，若窗口仍持有
// 本次手势的鼠标捕获必须立即释放，并消费旧手势随后到达的抬起；处理
// WM_CAPTURECHANGED 只清理状态，不能释放已转给其他窗口的捕获。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
)

func baselineSecondReviewWindow(t *testing.T) (*nativeWindow, *session, wapi.RECT) {
	t.Helper()
	d, s, frame := day26ResultWindow(t)
	d.hwnd = v22CreateParent(t)
	t.Cleanup(func() { procReleaseCapture.Call() })
	return d, s, frame
}

// baselineSecondReviewAttachEditor 给需要切标签/关标签的用例挂真实 Scintilla 面板。
func baselineSecondReviewAttachEditor(t *testing.T, d *nativeWindow) {
	t.Helper()
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor unavailable: %v", err)
	}
	d.editorLib = lib
	if d.panes == nil {
		d.panes = map[int]*editor.Pane{}
	}
	t.Cleanup(d.releaseAllPanes)
}

func baselineSecondReviewCapture(t *testing.T) uintptr {
	t.Helper()
	hwnd, _, _ := getCapture.Call()
	return hwnd
}

func baselineSecondReviewStart(t *testing.T, d *nativeWindow) {
	t.Helper()
	d.onMouseDown(baselineRepairReviewCell(t, d, 0))
	if !d.gridSelecting {
		t.Fatal("fixture did not start selection drag")
	}
	if got := baselineSecondReviewCapture(t); got != d.hwnd {
		t.Fatalf("fixture did not acquire native capture: got=%#x want=%#x", got, d.hwnd)
	}
}

// baselineSecondReviewConsumeOldUp 断言捕获已释放，并确认旧手势的移动/抬起不会再改选新结果。
func baselineSecondReviewConsumeOldUp(t *testing.T, d *nativeWindow, frame wapi.RECT, wantSelected int) {
	t.Helper()
	if got := baselineSecondReviewCapture(t); got != 0 {
		t.Fatalf("invalidated gesture retained native capture: %#x", got)
	}
	d.paintFrame(0, frame, false)
	point := baselineRepairReviewCell(t, d, 2)
	d.onMouseMove(point)
	d.onMouseUp(point)
	if d.gridSelecting {
		t.Fatal("invalidated gesture stayed active")
	}
	if got := baselineSecondReviewCapture(t); got != 0 {
		t.Fatalf("mouse up after invalidation kept capture: %#x", got)
	}
	if got := d.app.currentSession().view.selected; got != wantSelected {
		t.Fatalf("old gesture changed selection: selected=%d want=%d", got, wantSelected)
	}
}

func TestUIBaselineSecondReviewInvalidatedSelectionReleasesNativeCapture(t *testing.T) {
	t.Run("replacement-result", func(t *testing.T) {
		d, s, frame := baselineSecondReviewWindow(t)
		baselineSecondReviewStart(t, d)
		s.runID = "native-capture-review"
		d.onRunEvent(runEvent{kind: evtResult, sessionID: s.id, runID: s.runID, status: statusDone, result: d4WideResult(2, 10)})
		if d.gridSelecting {
			t.Fatal("result replacement kept the gesture alive")
		}
		baselineSecondReviewConsumeOldUp(t, d, frame, -1)
	})

	t.Run("view-switch", func(t *testing.T) {
		d, _, frame := baselineSecondReviewWindow(t)
		baselineSecondReviewStart(t, d)
		d.dispatch(act("restab", "", 1))
		d.dispatch(act("restab", "", 0))
		if d.gridSelecting {
			t.Fatal("view switch kept the gesture alive")
		}
		baselineSecondReviewConsumeOldUp(t, d, frame, 0)
	})

	t.Run("tab-switch", func(t *testing.T) {
		d, s, frame := baselineSecondReviewWindow(t)
		baselineSecondReviewAttachEditor(t, d)
		baselineSecondReviewStart(t, d)
		second := &session{id: s.id + 100, result: d4WideResult(2, 10), view: defaultView(), status: statusDone}
		d.app.sessions = append(d.app.sessions, second)
		d.activateSession(len(d.app.sessions) - 1)
		if d.gridSelecting {
			t.Fatal("tab switch kept the gesture alive")
		}
		baselineSecondReviewConsumeOldUp(t, d, frame, -1)
	})

	t.Run("sort-reorder", func(t *testing.T) {
		d, s, frame := baselineSecondReviewWindow(t)
		baselineSecondReviewStart(t, d)
		d.dispatch(act("sort", s.result.columns[0].key, 0))
		if d.gridSelecting {
			t.Fatal("sort reorder kept the gesture alive")
		}
		baselineSecondReviewConsumeOldUp(t, d, frame, 0)
	})

	t.Run("module-switch", func(t *testing.T) {
		d, _, frame := baselineSecondReviewWindow(t)
		baselineSecondReviewStart(t, d)
		d.dispatch(act("module", "", int(moduleAPI)))
		if got := baselineSecondReviewCapture(t); got != 0 {
			t.Fatalf("module switch retained native capture: %#x", got)
		}
		d.dispatch(act("module", "", int(moduleSQL)))
		baselineSecondReviewConsumeOldUp(t, d, frame, 0)
	})

	t.Run("close-session", func(t *testing.T) {
		d, s, _ := baselineSecondReviewWindow(t)
		baselineSecondReviewAttachEditor(t, d)
		if len(d.app.sessions) < 2 {
			d.app.sessions = append(d.app.sessions, &session{id: s.id + 100, view: defaultView(), status: statusIdle})
		}
		d.app.active = 0
		baselineSecondReviewStart(t, d)
		d.closeQuerySession(0, func() bool { return true })
		if d.gridSelecting {
			t.Fatal("session close kept the gesture alive")
		}
		if got := baselineSecondReviewCapture(t); got != 0 {
			t.Fatalf("session close retained native capture: %#x", got)
		}
		d.onMouseUp(uintptr(10) | uintptr(10)<<16)
		if d.gridReleaseSuppress {
			t.Fatal("old mouse up was not consumed after session close")
		}
		if got := baselineSecondReviewCapture(t); got != 0 {
			t.Fatalf("session close mouse up retained capture: %#x", got)
		}
	})
}

// 作废一次手势后，下一次正常点击与框选仍然可用（抑制标记不能泄漏）。
func TestUIBaselineSecondReviewNextClickAndDragAfterInvalidation(t *testing.T) {
	d, s, frame := baselineSecondReviewWindow(t)
	baselineSecondReviewStart(t, d)
	s.runID = "native-capture-next"
	d.onRunEvent(runEvent{kind: evtResult, sessionID: s.id, runID: s.runID, status: statusDone, result: d4WideResult(2, 10)})
	baselineSecondReviewConsumeOldUp(t, d, frame, -1)

	// 下一次正常点击。
	d.onMouseDown(baselineRepairReviewCell(t, d, 1))
	if !d.gridSelecting {
		t.Fatal("next click did not start a gesture")
	}
	if got := baselineSecondReviewCapture(t); got != d.hwnd {
		t.Fatalf("next click did not reacquire capture: %#x", got)
	}
	d.onMouseUp(baselineRepairReviewCell(t, d, 1))
	if d.gridSelecting || d.app.currentSession().view.selected != 1 {
		t.Fatalf("next click failed: selecting=%t selected=%d", d.gridSelecting, d.app.currentSession().view.selected)
	}
	if got := baselineSecondReviewCapture(t); got != 0 {
		t.Fatalf("next click left capture behind: %#x", got)
	}

	// 下一次正常框选。
	d.onMouseDown(baselineRepairReviewCell(t, d, 0))
	d.onMouseMove(baselineRepairReviewCell(t, d, 2))
	d.onMouseUp(baselineRepairReviewCell(t, d, 2))
	v := d.app.currentSession().view
	if d.gridSelecting || v.selMode != selRange || v.selected != 2 || v.selAnchorRow != 0 {
		t.Fatalf("next drag failed: selecting=%t mode=%d selected=%d anchor=%d", d.gridSelecting, v.selMode, v.selected, v.selAnchorRow)
	}
	if got := baselineSecondReviewCapture(t); got != 0 {
		t.Fatalf("next drag left capture behind: %#x", got)
	}
}

// WM_CAPTURECHANGED 只清理状态：捕获已经转给其他窗口时不得代其释放。
func TestUIBaselineSecondReviewCaptureChangedKeepsForeignCapture(t *testing.T) {
	d, _, _ := baselineSecondReviewWindow(t)
	other := v22CreateParent(t)
	baselineSecondReviewStart(t, d)

	procSetCapture.Call(other)
	if got := baselineSecondReviewCapture(t); got != other {
		t.Fatalf("fixture could not move capture to the other window: %#x", got)
	}
	previous := nativeUI
	nativeUI = d
	t.Cleanup(func() { nativeUI = previous })
	d.ready = true
	nativeWindowProc(d.hwnd, wmCaptureChanged, 0, 0)
	if d.gridSelecting {
		t.Fatal("capture change kept the gesture alive")
	}
	if got := baselineSecondReviewCapture(t); got != other {
		t.Fatalf("capture change released another window's capture: got=%#x want=%#x", got, other)
	}
	// 旧手势随后到达的抬起也应被吞掉，且不触碰其他窗口的捕获。
	d.onMouseUp(uintptr(10) | uintptr(10)<<16)
	if got := baselineSecondReviewCapture(t); got != other {
		t.Fatalf("old mouse up disturbed the other window's capture: %#x", got)
	}
	procReleaseCapture.Call()
}
