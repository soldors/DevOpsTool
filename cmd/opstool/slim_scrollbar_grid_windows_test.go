package main

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestResultGridScrollbarConsumesMouseWithoutSelection(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1000, Bottom: 720})
	s := d.app.currentSession()
	s.result = d4WideResult(171, 4)
	s.status = statusDone
	body := resultBodyRect(d.layout.results, d.px)
	dc, _, _ := procCreateCompatibleDC.Call(0)
	if dc == 0 {
		t.Skip("no GDI DC")
	}
	defer procDeleteDC.Call(dc)
	bmp, _, _ := createCompatibleBitmap.Call(dc, 1200, 800)
	if bmp == 0 {
		t.Skip("no compatible bitmap")
	}
	defer procDeleteObject.Call(bmp) // runs after restoring the previous selection
	prev, _, _ := procSelectObject.Call(dc, bmp)
	if prev != 0 && prev != ^uintptr(0) {
		defer procSelectObject.Call(dc, prev)
	}
	d.hits.reset()
	d.paintGrid(dc, body, s)
	h := s.view.gridHBar
	if h == nil || !h.Visible {
		t.Fatal("horizontal bar not visible")
	}
	x := h.Track.Left + d.px(40)
	y := (h.Track.Top + h.Track.Bottom) / 2
	d.onMouseDown(uintptr(uint16(x)) | uintptr(uint16(y))<<16)
	if d.gridDragBar != h {
		t.Fatalf("bar not captured: %+v", d.gridDragBar)
	}
	if s.view.selMode != selNone {
		t.Fatalf("scrollbar click changed cell selection: mode=%d", s.view.selMode)
	}
	before := s.view.gridScrollX
	d.onMouseMove(uintptr(uint16(x+d.px(60))) | uintptr(uint16(y))<<16)
	if s.view.gridScrollX == before && h.MaxPos > 0 {
		t.Fatalf("drag did not scroll: x=%d", s.view.gridScrollX)
	}
	d.onMouseUp(uintptr(uint16(x+d.px(60))) | uintptr(uint16(y))<<16)
	if d.gridDragBar != nil {
		t.Fatal("drag not released")
	}
}

func TestResultGridSlimScrollbarMetrics(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1000, Bottom: 720})
	s := d.app.currentSession()
	s.result = d4WideResult(171, 4)
	s.status = statusDone
	body := resultBodyRect(d.layout.results, d.px)

	dc, _, _ := procCreateCompatibleDC.Call(0)
	if dc == 0 {
		t.Skip("no GDI DC")
	}
	defer procDeleteDC.Call(dc)
	bmp, _, _ := createCompatibleBitmap.Call(dc, 1200, 800)
	if bmp == 0 {
		t.Skip("no compatible bitmap")
	}
	defer procDeleteObject.Call(bmp) // runs after restoring the previous selection
	prev, _, _ := procSelectObject.Call(dc, bmp)
	if prev != 0 && prev != ^uintptr(0) {
		defer procSelectObject.Call(dc, prev)
	}
	d.hits.reset()
	d.paintGrid(dc, body, s)
	v, h := s.view.gridVBar, s.view.gridHBar
	if v == nil || h == nil {
		t.Fatal("grid slim bars missing")
	}
	if v.Visible {
		t.Fatal("4-row result must not show vertical thumb")
	}
	if !h.Visible || h.MaxPos <= 0 {
		t.Fatalf("171-col result must scroll horizontally: %+v", h)
	}
	_, contentW := d.resultColumnWidths(dc, s.result, int32(h.Viewport))
	if h.Content != int64(contentW) {
		t.Fatalf("contentW=%d want=%d (frozen # must be excluded)", h.Content, contentW)
	}
	if got := int32(h.Thumb.Bottom - h.Thumb.Top); got != d.px(6) {
		t.Fatalf("thumb thickness=%d want=%d", got, d.px(6))
	}
	if h.Track.Right != body.Right-d.px(10) {
		t.Fatalf("h track right=%d want=%d", h.Track.Right, body.Right-d.px(10))
	}
	if hit, ok := d.hits.at(h.Track.Left+1, h.Track.Top+1); ok && hit.action.kind == "cell" {
		t.Fatal("horizontal track must not be a cell hit region")
	}
	if hit, ok := d.hits.at(v.Track.Left+1, v.Track.Top+1); ok && hit.action.kind == "cell" {
		t.Fatal("vertical track must not be a cell hit region")
	}
}
