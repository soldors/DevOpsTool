package main

import (
	"slices"
	"syscall"
	"testing"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

func TestResultGridDragFollowsPaintedThumb(t *testing.T) {
	for _, axis := range []struct {
		name     string
		vertical bool
	}{
		{"horizontal", false},
		{"vertical", true},
	} {
		t.Run(axis.name, func(t *testing.T) {
			bar := &SlimScrollBarCore{Vertical: axis.vertical, DPI: 96}
			track := box(200, 400, 123, 10)
			if axis.vertical {
				track = box(400, 200, 10, 123)
			}
			bar.SetTrack(track)
			bar.SetMetrics(123, 400, 2)

			move := func(along, across int) {
				if axis.vertical {
					bar.OnMouseMove(across, along)
				} else {
					bar.OnMouseMove(along, across)
				}
			}
			thumbStart, thumbEnd := bar.Thumb.Left, bar.Thumb.Right
			if axis.vertical {
				thumbStart, thumbEnd = bar.Thumb.Top, bar.Thumb.Bottom
			}
			grip := int(thumbEnd) - 1
			if axis.vertical {
				bar.OnMouseDown(405, grip)
			} else {
				bar.OnMouseDown(grip, 405)
			}
			if !bar.Dragging || bar.Pos != 2 {
				t.Fatalf("press changed the starting position: dragging=%t pos=%d", bar.Dragging, bar.Pos)
			}

			move(grip+17, 405)
			start := bar.Thumb.Left
			if axis.vertical {
				start = bar.Thumb.Top
			}
			if start != thumbStart+17 {
				t.Fatalf("thumb start=%d, want %d to keep the grabbed pixel under the pointer", start, thumbStart+17)
			}

			pos := bar.Pos
			move(grip+34, 397)
			if bar.Pos <= pos {
				t.Fatalf("a small sideways movement stopped the drag: pos=%d", bar.Pos)
			}
			pos = bar.Pos
			move(grip+60, 380)
			if bar.Pos != pos {
				t.Fatalf("pointer left the rail sideways: pos=%d want=%d", bar.Pos, pos)
			}
			move(grip+60, 405)
			if bar.Pos <= pos {
				t.Fatalf("drag did not resume on the rail: pos=%d", bar.Pos)
			}
			move(1000, 405)
			if bar.Pos != bar.MaxPos {
				t.Fatalf("fast drag past end: pos=%d want=%d", bar.Pos, bar.MaxPos)
			}
			move(grip, 405)
			if bar.Pos != 2 {
				t.Fatalf("return to grab point: pos=%d want=2", bar.Pos)
			}
			move(0, 405)
			if bar.Pos != 0 {
				t.Fatalf("fast drag past start: pos=%d want=0", bar.Pos)
			}
		})
	}
}

func TestResultGridDragShortTrackDoesNotMove(t *testing.T) {
	bar := &SlimScrollBarCore{DPI: 96}
	bar.SetTrack(box(200, 400, 20, 10))
	bar.SetMetrics(20, 400, 100)
	bar.OnMouseDown(210, 405)
	bar.OnMouseMove(300, 405)
	if bar.Dragging || bar.Pos != 100 {
		t.Fatalf("a thumb with no travel started scrolling: dragging=%t pos=%d", bar.Dragging, bar.Pos)
	}
}

func TestResultGridDragNativeCaptureEndsWithoutButton(t *testing.T) {
	d, s, bar := slimReviewGrid()
	d.hwnd = v22CreateParent(t)
	t.Cleanup(func() { procReleaseCapture.Call() })
	previous := nativeUI
	nativeUI = d
	d.ready = true
	t.Cleanup(func() { nativeUI = previous })

	x, y := bar.Thumb.Left+8, (bar.Thumb.Top+bar.Thumb.Bottom)/2
	nativeWindowProc(d.hwnd, wapi.WM_LBUTTONDOWN, 1, slimReviewCoord(x, y))
	if capture, _, _ := getCapture.Call(); capture != d.hwnd || d.gridDragBar != bar {
		t.Fatalf("drag did not acquire capture: capture=%#x", capture)
	}
	nativeWindowProc(d.hwnd, wapi.WM_MOUSEMOVE, 1, slimReviewCoord(x+80, y))
	pos := s.view.gridScrollX
	if pos <= 0 {
		t.Fatal("drag with the button held did not update the result")
	}
	nativeWindowProc(d.hwnd, wapi.WM_MOUSEMOVE, 0, slimReviewCoord(x+180, y))
	if capture, _, _ := getCapture.Call(); capture != 0 || d.gridDragBar != nil || bar.Dragging {
		t.Fatalf("drag stayed active after button release: capture=%#x dragging=%t", capture, bar.Dragging)
	}
	if s.view.gridScrollX != pos {
		t.Fatalf("movement without the button scrolled: pos=%d want=%d", s.view.gridScrollX, pos)
	}

	// A new drag still works after the previous button-up was missed.
	x = bar.Thumb.Left + 8
	nativeWindowProc(d.hwnd, wapi.WM_LBUTTONDOWN, 1, slimReviewCoord(x, y))
	nativeWindowProc(d.hwnd, wapi.WM_LBUTTONUP, 0, slimReviewCoord(bar.Track.Right+100, y))
	if capture, _, _ := getCapture.Call(); capture != 0 || bar.Dragging {
		t.Fatalf("drag remained active after button-up: capture=%#x dragging=%t", capture, bar.Dragging)
	}
	if got := s.view.gridScrollX; got != int32(bar.MaxPos) || s.view.selMode != selNone {
		t.Fatalf("button-up missed last position or selected cells: pos=%d mode=%d", got, s.view.selMode)
	}
}

func TestResultGridDragRepaintsOnlyTheGrid(t *testing.T) {
	d := makeAnchorWindow()
	d.hwnd = v22CreateParent(t)
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	t.Cleanup(d.windowBuffer.release)
	previous := nativeUI
	nativeUI = d
	d.ready = true
	t.Cleanup(func() { nativeUI = previous })
	wapi.MoveWindow(d.hwnd, 0, 0, 1200, 800, false)

	dll := windows.NewLazySystemDLL("comctl32.dll")
	setSubclass := dll.NewProc("SetWindowSubclass")
	removeSubclass := dll.NewProc("RemoveWindowSubclass")
	defSubclass := dll.NewProc("DefSubclassProc")
	callback := syscall.NewCallback(func(hwnd, msg, wParam, lParam, _, _ uintptr) uintptr {
		if uint32(msg) == wapi.WM_PAINT || msg == wmCaptureChanged {
			return nativeWindowProc(hwnd, uint32(msg), wParam, lParam)
		}
		ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
		return ret
	})
	if ok, _, err := setSubclass.Call(d.hwnd, callback, 3, 0); ok == 0 {
		t.Fatalf("install paint callback: %v", err)
	}
	t.Cleanup(func() { removeSubclass.Call(d.hwnd, callback, 3) })
	t.Cleanup(func() { procReleaseCapture.Call() })

	s := d.app.currentSession()
	s.result, s.status = d4WideResult(42, 300), statusDone
	wapi.ShowWindow(d.hwnd, 4 /* SW_SHOWNOACTIVATE */)
	invalidate(d.hwnd)
	wapi.UpdateWindow(d.hwnd)
	if d.paintCount == 0 || s.view.gridVBar == nil {
		t.Fatal("fixture did not paint its grid")
	}

	bar := s.view.gridVBar
	x, y := bar.Thumb.Left+1, bar.Thumb.Top+4
	d.onMouseDown(slimReviewCoord(x, y))
	if d.gridDragBar != bar {
		t.Fatal("fixture did not capture the vertical thumb")
	}

	grid := d.gridPaint
	before := slices.Clone(d.hits.regions[:grid.firstHit])
	after := slices.Clone(d.hits.regions[grid.endHit:])
	// A sentinel after the grid would disappear if a drag rebuilt the entire frame.
	marker := act("drag-test-marker", "", 0)
	d.hits.add(d.layout.statusBar, marker, "")
	start := d.paintCount
	d.onMouseMove(slimReviewCoord(x, y+40))
	grid = d.gridPaint
	if d.paintCount != start+1 || s.view.gridScrollY == 0 {
		t.Fatalf("drag did not present the new frame: paints=%d scroll=%d", d.paintCount-start, s.view.gridScrollY)
	}
	if !slices.Equal(d.hits.regions[:grid.firstHit], before) ||
		!slices.Equal(d.hits.regions[grid.endHit:len(d.hits.regions)-1], after) ||
		d.hits.regions[len(d.hits.regions)-1].action != marker {
		t.Fatal("grid-only repaint rebuilt the surrounding hit regions")
	}
	gridHits := d.hits.regions[grid.firstHit:grid.endHit]
	row := slices.IndexFunc(gridHits, func(hit hitRegion) bool { return hit.action.kind == "grid-row" })
	if row == -1 || gridHits[row].action.n == 0 || gridHits[row].action.resultRow.snapshot != s.result {
		t.Fatal("grid hits did not follow the viewport")
	}

	// Other pending dirty regions still get a full repaint.
	invalidateRegion(d.hwnd, &d.layout.topBar)
	d.onMouseMove(slimReviewCoord(x, y+70))
	if slices.ContainsFunc(d.hits.regions, func(hit hitRegion) bool { return hit.action == marker }) {
		t.Fatal("partial repaint swallowed another control's invalidation")
	}
	d.onMouseUp(slimReviewCoord(x, y+70))
}
