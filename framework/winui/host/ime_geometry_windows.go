package host

// ime_geometry_windows.go — P20A pure candidate placement geometry.
//
// All inputs and outputs are physical pixels (int64) with NO DPI scaling inside.
// P20B integration point (not wired in P20A):
//   - Read the real caret inside the native EDIT's owning UI thread:
//     * For a native child EDIT, get caret index via EM_GETSEL (0x00B0,
//       wParam=&start, lParam=&end), then EM_POSFROMCHAR (0x00D1, wParam=start,
//       lParam=0), or GetGUIThreadInfo/
//       GetCaretPos on the UI thread (never create a caret), giving client
//       physical px X/Y; build a caret rect of height = native line height at
//       current DPI (Font.LineHeight scaled once via f.Px).
//     * Clip is the native EDIT's visible client viewport in EDIT client
//       coordinates (mounted child clip rect `cut - box` from child_windows.go).
//     * ScreenOrigin is the EDIT HWND client origin on screen: MapWindowPoints /
//       ClientToScreen(hwndEdit, (0,0)) converted to int64.
//     * WorkArea comes from MonitorFromWindow(hwndEdit, MONITOR_DEFAULTTONEAREST)
//       + GetMonitorInfoW rcWork in screen physical pixels.
//     * CandidateWidth/Height come from the host-owned candidate window if P20B
//       draws its own candidate UI; leave 0 for system-default fallback sizing.
//   - Never call ImmSetCandidateWindow / ImmSetCompositionWindow here and never
//     move a real IME window: P20A only computes and returns pure geometry.
//   - When composition is owned by a third-party IME that renders its own
//     candidate window and no host-drawn candidate surface exists, keep the
//     system default IME candidate positioning (P20B decides whether to apply
//     a computed rect to a host-owned candidate window only).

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

func clampInt64(v, lo, hi int64) int64 {
	// When range is narrower than size (hi < lo), pin to lower work-area bound.
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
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
