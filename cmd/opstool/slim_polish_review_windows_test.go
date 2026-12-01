package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func slimReviewGrid() (*nativeWindow, *session, *SlimScrollBarCore) {
	d := d5Window(2)
	d.dpi = 96
	d.layout.results = wapi.RECT{Left: 200, Top: 300, Right: 900, Bottom: 650}
	s := d.app.currentSession()
	s.result = d4WideResult(171, 10)
	d.app.sessions[1].result = d4WideResult(171, 10)
	bar := &SlimScrollBarCore{DPI: 96}
	bar.SetTrack(box(200, 620, 675, 10))
	bar.SetMetrics(675, 2700, 0)
	s.view.gridHBar = bar
	s.view.gridVBar = &SlimScrollBarCore{Vertical: true, DPI: 96}
	return d, s, bar
}

func slimReviewCoord(x, y int32) uintptr { return uintptr(uint16(x)) | uintptr(uint16(y))<<16 }

func TestSlimPolishReviewGridDragDoesNotCrossTabs(t *testing.T) {
	d, a, bar := slimReviewGrid()
	b := d.app.sessions[1]
	b.view.gridScrollX = 17
	x, y := bar.Thumb.Left+8, (bar.Thumb.Top+bar.Thumb.Bottom)/2
	d.onMouseDown(slimReviewCoord(x, y))
	if d.gridDragBar != bar {
		t.Fatal("fixture did not start drag")
	}
	d.cycleTab(1)
	if d.app.currentSession() != b {
		t.Fatal("fixture did not switch tabs")
	}
	d.onMouseMove(slimReviewCoord(x+100, y))
	if b.view.gridScrollX != 17 || bar.Dragging || d.gridDragBar != nil {
		t.Fatalf("A drag survived tab switch: A.x=%d B.x=%d (was 17), dragging=%t",
			a.view.gridScrollX, b.view.gridScrollX, bar.Dragging)
	}
}

func TestSlimPolishReviewGridHoverClearsInsideParent(t *testing.T) {
	d, _, bar := slimReviewGrid()
	x, y := bar.Thumb.Left+8, (bar.Thumb.Top+bar.Thumb.Bottom)/2
	d.onMouseMove(slimReviewCoord(x, y))
	if !bar.Hover {
		t.Fatal("fixture did not hover track")
	}
	d.onMouseMove(slimReviewCoord(50, 200))
	if bar.Hover {
		t.Fatalf("grid remains hovered outside results: thumb thickness=%d", bar.Thumb.Bottom-bar.Thumb.Top)
	}
}
