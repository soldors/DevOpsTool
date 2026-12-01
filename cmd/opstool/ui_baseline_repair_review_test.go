package main

// ui_baseline_repair_review_test.go · 结果集框选手势归属回归。
//
// 框选手势在按下时绑定会话、结果快照和结果视图；切换标签、替换结果、
// 切换结果视图或丢失鼠标捕获都会结束旧手势。旧手势的移动/抬起不得改动
// 新结果的选区；同一结果内的正常框选保持可用。

import "testing"

func baselineRepairReviewCell(t *testing.T, d *nativeWindow, row int) uintptr {
	t.Helper()
	for _, hit := range d.hits.regions {
		if hit.action.kind != "cell" || hit.action.n != row {
			continue
		}
		x, y := (hit.rect.Left+hit.rect.Right)/2, (hit.rect.Top+hit.rect.Bottom)/2
		top, ok := d.hits.at(x, y)
		if ok && top.action.kind == "cell" && top.action.n == row {
			return uintptr(uint16(x)) | uintptr(uint16(y))<<16
		}
	}
	t.Fatalf("no painted cell for visible row %d", row)
	return 0
}

func TestUIBaselineReviewGridSelectionCaptureCannotRetarget(t *testing.T) {
	for _, mode := range []string{"replacement-result", "tab-switch"} {
		t.Run(mode, func(t *testing.T) {
			d, a, frame := day26ResultWindow(t)
			d.onMouseDown(baselineRepairReviewCell(t, d, 0))
			if !d.gridSelecting || a.view.selected != 0 {
				t.Fatal("fixture did not start selection drag")
			}
			replacement := d4WideResult(2, 10)
			if mode == "tab-switch" {
				second := &session{id: a.id + 100, result: replacement, view: defaultView(), status: statusDone}
				d.app.sessions = append(d.app.sessions, second)
				d.activateSession(len(d.app.sessions) - 1)
			} else {
				a.runID = "repair-review"
				d.onRunEvent(runEvent{kind: evtResult, sessionID: a.id, runID: a.runID, status: statusDone, result: replacement})
			}
			d.paintFrame(0, frame, false)
			current := d.app.currentSession()
			if current.result != replacement || current.view.selected != -1 {
				t.Fatal("fixture did not establish new result without selection")
			}
			point := baselineRepairReviewCell(t, d, 2)
			d.onMouseMove(point)
			d.onMouseUp(point)
			if current.view.selected != -1 || current.view.selMode != selNone {
				t.Fatalf("previous result drag selected a new result: selected=%d mode=%d", current.view.selected, current.view.selMode)
			}
		})
	}

	// 切换结果视图（结果 → 消息）会结束手势；切回结果视图后旧手势也不得改动选区。
	t.Run("view-switch", func(t *testing.T) {
		d, a, frame := day26ResultWindow(t)
		d.onMouseDown(baselineRepairReviewCell(t, d, 0))
		if !d.gridSelecting || a.view.selected != 0 {
			t.Fatal("fixture did not start selection drag")
		}
		d.dispatch(act("restab", "", 1))
		if d.gridSelecting {
			t.Fatal("view switch kept the old selection gesture alive")
		}
		d.dispatch(act("restab", "", 0))
		d.paintFrame(0, frame, false)
		point := baselineRepairReviewCell(t, d, 2)
		d.onMouseMove(point)
		d.onMouseUp(point)
		if a.view.selMode == selRange || a.view.selected != 0 {
			t.Fatalf("old gesture changed selection after view switch: selected=%d mode=%d", a.view.selected, a.view.selMode)
		}
	})

	// 丢失鼠标捕获会结束手势，随后到达的抬起不能被当作点击落到新结果。
	t.Run("capture-lost", func(t *testing.T) {
		d, a, frame := day26ResultWindow(t)
		d.onMouseDown(baselineRepairReviewCell(t, d, 0))
		if !d.gridSelecting || a.view.selected != 0 {
			t.Fatal("fixture did not start selection drag")
		}
		previous := nativeUI
		nativeUI = d
		t.Cleanup(func() { nativeUI = previous })
		d.hwnd, d.ready = 1, true
		nativeWindowProc(d.hwnd, wmCaptureChanged, 0, 0)
		if d.gridSelecting {
			t.Fatal("capture loss kept the old selection gesture alive")
		}
		replacement := d4WideResult(2, 10)
		a.runID = "repair-review-capture"
		d.onRunEvent(runEvent{kind: evtResult, sessionID: a.id, runID: a.runID, status: statusDone, result: replacement})
		d.paintFrame(0, frame, false)
		current := d.app.currentSession()
		if current.result != replacement || current.view.selected != -1 {
			t.Fatal("fixture did not establish new result without selection")
		}
		point := baselineRepairReviewCell(t, d, 2)
		d.onMouseMove(point)
		d.onMouseUp(point)
		if current.view.selected != -1 || current.view.selMode != selNone {
			t.Fatalf("captured gesture selected a new result: selected=%d mode=%d", current.view.selected, current.view.selMode)
		}
	})
}

// 同一结果内的正常框选必须保留：按下锚点行，拖到下一行得到矩形选区。
func TestUIBaselineReviewGridSelectionWithinSameResult(t *testing.T) {
	d, s, frame := day26ResultWindow(t)
	d.onMouseDown(baselineRepairReviewCell(t, d, 0))
	if !d.gridSelecting || s.view.selected != 0 {
		t.Fatal("fixture did not start selection drag")
	}
	point := baselineRepairReviewCell(t, d, 2)
	d.onMouseMove(point)
	if s.view.selMode != selRange || s.view.selected != 2 || s.view.selAnchorRow != 0 {
		t.Fatalf("same-result drag lost: mode=%d selected=%d anchor=%d", s.view.selMode, s.view.selected, s.view.selAnchorRow)
	}
	d.onMouseUp(point)
	if d.gridSelecting {
		t.Fatal("selection gesture did not finish on mouse up")
	}
	if s.view.selMode != selRange || s.view.selected != 2 {
		t.Fatalf("selection changed on release: mode=%d selected=%d", s.view.selMode, s.view.selected)
	}
	d.paintFrame(0, frame, false)
	if s.view.selMode != selRange || s.view.selected != 2 {
		t.Fatalf("repaint changed a valid selection: mode=%d selected=%d", s.view.selMode, s.view.selected)
	}
}
