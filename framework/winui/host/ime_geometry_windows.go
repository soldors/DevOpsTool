package host

import (
	"github.com/soldors/winui/internal/win32"
	"golang.org/x/sys/windows"
)

// IMECandidateBounds returns a screen-pixel anchor for a caller-owned candidate
// surface. Query on the UI thread after layout. Native IMEs keep their own UI.
func (w *Window) IMECandidateBounds(width, height int32) IMECandidatePlacement {
	if w == nil || w.app == nil || w.app.thread != windows.GetCurrentThreadId() || w.hwnd == 0 ||
		w.dialog != nil || w.choosingFile || w.overlay.view != nil || !win32.IsWindowVisible(w.hwnd) || win32.IsIconic(w.hwnd) {
		return IMECandidatePlacement{}
	}
	s := w.childByHandle(win32.Focus())
	if s == nil || s.edit == nil || s.edit.Password || !s.composing || !s.visible || s.parked || !s.mounted || s.writing {
		return IMECandidatePlacement{}
	}
	caret, origin, ok := win32.EditCaret(s.hwnd)
	if !ok {
		return IMECandidatePlacement{}
	}
	_, work := win32.WorkArea(s.hwnd)
	local := func(r win32.Rect) PhysicalRect {
		return PhysicalRect{int64(r.Left) - int64(s.box.Left), int64(r.Top) - int64(s.box.Top), int64(r.Right) - int64(s.box.Left), int64(r.Bottom) - int64(s.box.Top)}
	}
	cr := PhysicalRect{int64(caret.Left), int64(caret.Top), int64(caret.Right), int64(caret.Bottom)}
	if !physClipEmpty(local(s.hole)) && caretOverlapsRect(cr, local(s.hole)) {
		return IMECandidatePlacement{}
	}
	return ComputeIMECandidatePlacement(IMECandidateGeometryInput{Caret: cr, Clip: local(s.cut),
		WorkArea:     PhysicalRect{int64(work.Left), int64(work.Top), int64(work.Right), int64(work.Bottom)},
		ScreenOrigin: PhysicalPoint{int64(origin.X), int64(origin.Y)}, CandidateWidth: int64(width), CandidateHeight: int64(height)})
}

const (
	defaultCandidateWidthPx  int64 = 200
	defaultCandidateHeightPx int64 = 160
)

// PhysicalPoint is a point in physical pixels (screen or client space), int64.
type PhysicalPoint struct {
	X, Y int64
}

// PhysicalRect is a half-open rectangle [Left,Right) x [Top,Bottom) in physical pixels.
type PhysicalRect struct {
	Left, Top, Right, Bottom int64
}

// IMECandidatePlacementKind records whether placement targeted below or above caret.
type IMECandidatePlacementKind uint8

const (
	IMECandidateBelow IMECandidatePlacementKind = iota + 1
	IMECandidateAbove
)

// IMECandidateGeometryInput is the complete pure input for candidate placement.
// Caret and Clip are in EDIT client-area physical pixels; ScreenOrigin and
// WorkArea are in screen physical pixels. CaretWidth/Height must already be
// scaled to current DPI by the caller; this function never scales them again.
type IMECandidateGeometryInput struct {
	Caret        PhysicalRect
	Clip         PhysicalRect
	ScreenOrigin PhysicalPoint
	WorkArea     PhysicalRect

	// Optional candidate window size in physical pixels. Non-positive values
	// fall back to documented default bounds (200x160 physical px).
	CandidateWidth  int64
	CandidateHeight int64
}

// IMECandidatePlacement is the computed candidate top-left position on screen.
// X/Y/Width/Height are physical pixels and never exceed int64 precision.
type IMECandidatePlacement struct {
	X, Y      int64
	Width     int64
	Height    int64
	Kind      IMECandidatePlacementKind
	Available bool
}

func physClipEmpty(r PhysicalRect) bool { return r.Left >= r.Right || r.Top >= r.Bottom }
func physWorkEmpty(r PhysicalRect) bool { return r.Left >= r.Right || r.Top >= r.Bottom }

func physOffsetRect(r PhysicalRect, dx, dy int64) PhysicalRect {
	return PhysicalRect{Left: r.Left + dx, Top: r.Top + dy, Right: r.Right + dx, Bottom: r.Bottom + dy}
}

// caretOverlapsRect tests whether a valid caret rect overlaps half-open b.
// Zero-width insertion carets (Left == Right) are valid and overlap when
// their x lies inside [b.Left, b.Right).
func caretOverlapsRect(caret, b PhysicalRect) bool {
	if caret.Bottom <= caret.Top {
		return false
	}
	var horiz bool
	if caret.Left == caret.Right {
		horiz = caret.Left >= b.Left && caret.Left < b.Right
	} else {
		horiz = caret.Left < b.Right && caret.Right > b.Left
	}
	return horiz && caret.Top < b.Bottom && caret.Bottom > b.Top
}

// ComputeIMECandidatePlacement computes pure candidate placement:
//   - unavailable when clip or work area is empty, caret has invalid/zero height,
//     or caret is completely outside valid clip or monitor work area;
//   - prefers below caret; when space below is insufficient switches to above;
//     then clamps X and Y inside the monitor work area (int64 arithmetic);
//   - never scales coordinates and never touches Win32/IME APIs.
func ComputeIMECandidatePlacement(in IMECandidateGeometryInput) IMECandidatePlacement {
	if physWorkEmpty(in.WorkArea) || physClipEmpty(in.Clip) {
		return IMECandidatePlacement{}
	}
	// Caret height must be positive; width may be zero (insertion caret bar).
	if in.Caret.Top >= in.Caret.Bottom || in.Caret.Left > in.Caret.Right {
		return IMECandidatePlacement{}
	}
	candW := in.CandidateWidth
	if candW <= 0 {
		candW = defaultCandidateWidthPx
	}
	candH := in.CandidateHeight
	if candH <= 0 {
		candH = defaultCandidateHeightPx
	}

	sCaret := physOffsetRect(in.Caret, in.ScreenOrigin.X, in.ScreenOrigin.Y)
	sClip := physOffsetRect(in.Clip, in.ScreenOrigin.X, in.ScreenOrigin.Y)
	if !caretOverlapsRect(sCaret, sClip) || !caretOverlapsRect(sCaret, in.WorkArea) {
		return IMECandidatePlacement{Available: false}
	}

	belowSpace := in.WorkArea.Bottom - sCaret.Bottom

	var y int64
	kind := IMECandidateBelow
	if belowSpace >= candH {
		y = sCaret.Bottom
		kind = IMECandidateBelow
	} else {
		// Below space insufficient -> switch above then clamp into work area.
		y = sCaret.Top - candH
		kind = IMECandidateAbove
	}

	x := clampInt64(sCaret.Left, in.WorkArea.Left, in.WorkArea.Right-candW)
	y = clampInt64(y, in.WorkArea.Top, in.WorkArea.Bottom-candH)
	return IMECandidatePlacement{
		X: x, Y: y, Width: candW, Height: candH, Kind: kind, Available: true,
	}
}
