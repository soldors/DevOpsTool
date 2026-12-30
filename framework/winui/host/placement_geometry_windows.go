package host

import (
	"math"

	"github.com/soldors/winui/gfx"
)

// placement_geometry_windows.go — P22 pure geometry layer.
// This file contains no Win32 calls, no DPI mutation and no global state. All
// rectangle math uses int64 so int32 Left+Width / Top+Height sums and large
// coordinate offsets never wrap or invert candidate rectangles.

const (
	placementMinValidDPI int32 = 1
	placementMaxValidDPI int32 = 4096
	maxLogicalKeyLen           = 128
)

func validPlacementDPI(d int32) bool { return d >= placementMinValidDPI && d <= placementMaxValidDPI }

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func clampInt64(v, lo, hi int64) int64 {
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

func satMulInt64(a, b int64) int64 {
	if a <= 0 || b <= 0 {
		return 0
	}
	if a > math.MaxInt64/b {
		return math.MaxInt64
	}
	return a * b
}

// mulDivInt64 computes round-half-away-from-zero(v * num / den) using int64 with
// conservative saturation far outside int32 so extreme inputs never wrap.
func mulDivInt64(v, num, den int64) int64 {
	if den <= 0 {
		return 0
	}
	// Bound |v*num| well below MaxInt64 (1<<50 is far beyond any screen coordinate).
	const lim = int64(1) << 50
	av := v
	if av < 0 {
		av = -av
	}
	if av > lim/(maxInt64(num, 1)) {
		if (v < 0) != (num < 0) {
			return -lim
		}
		return lim
	}
	p := v * num
	if p >= 0 {
		return (p + den/2) / den
	}
	return (p - den/2) / den
}

// placementProbeRect constructs the non-inverted int32 probe rectangle used by
// clampPlacement for monitor lookup, computing Left+Width and Top+Height in
// int64 and saturating Right/Bottom to MaxInt32 instead of wrapping negative.
func placementProbeRect(p Placement) gfx.Rect {
	w := maxInt64(int64(p.Width), 1)
	h := maxInt64(int64(p.Height), 1)
	l, t := int64(p.Left), int64(p.Top)
	r := minInt64(l+w, math.MaxInt32)
	b := minInt64(t+h, math.MaxInt32)
	// w, h >= 1 guarantee r >= l and b >= t even at Left == MaxInt32.
	return gfx.Rect{Left: p.Left, Top: p.Top, Right: int32(r), Bottom: int32(b)}
}

// workspaceToScreenRect converts a GetWindowPlacement rcNormalPosition rectangle
// to physical screen coordinates. For ordinary top-level windows (no
// WS_EX_TOOLWINDOW) Windows reports workspace coordinates offset from screen by
// (workArea - monitorRect) of the window's monitor; tool windows already return
// screen coordinates and receive zero offset (never double-converted).
func workspaceToScreenRect(r gfx.Rect, monitorRect, workArea gfx.Rect, isToolWindow bool) (gfx.Rect, bool) {
	w := int64(r.Right) - int64(r.Left)
	h := int64(r.Bottom) - int64(r.Top)
	if w <= 0 || h <= 0 || w > math.MaxInt32 || h > math.MaxInt32 {
		return gfx.Rect{}, false
	}
	var dx, dy int64
	if !isToolWindow {
		dx = int64(workArea.Left) - int64(monitorRect.Left)
		dy = int64(workArea.Top) - int64(monitorRect.Top)
	}
	l := int64(r.Left) + dx
	t := int64(r.Top) + dy
	rr := int64(r.Right) + dx
	bb := int64(r.Bottom) + dy
	if l < math.MinInt32 || rr > math.MaxInt32 || t < math.MinInt32 || bb > math.MaxInt32 {
		return gfx.Rect{}, false
	}
	return gfx.Rect{Left: int32(l), Top: int32(t), Right: int32(rr), Bottom: int32(bb)}, true
}

// screenToWorkspaceRect is the exact inverse of workspaceToScreenRect (used by
// tests and callers that construct WINDOWPLACEMENT values).
func screenToWorkspaceRect(r gfx.Rect, monitorRect, workArea gfx.Rect, isToolWindow bool) (gfx.Rect, bool) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return gfx.Rect{}, false
	}
	var dx, dy int64
	if !isToolWindow {
		dx = int64(workArea.Left) - int64(monitorRect.Left)
		dy = int64(workArea.Top) - int64(monitorRect.Top)
	}
	l := int64(r.Left) - dx
	t := int64(r.Top) - dy
	rr := int64(r.Right) - dx
	bb := int64(r.Bottom) - dy
	if l < math.MinInt32 || rr > math.MaxInt32 || t < math.MinInt32 || bb > math.MaxInt32 {
		return gfx.Rect{}, false
	}
	return gfx.Rect{Left: int32(l), Top: int32(t), Right: int32(rr), Bottom: int32(bb)}, true
}

func validMonitorArea(m MonitorArea) bool {
	ww := int64(m.WorkArea.Right) - int64(m.WorkArea.Left)
	wh := int64(m.WorkArea.Bottom) - int64(m.WorkArea.Top)
	bw := int64(m.Bounds.Right) - int64(m.Bounds.Left)
	bh := int64(m.Bounds.Bottom) - int64(m.Bounds.Top)
	return ww > 0 && wh > 0 && bw > 0 && bh > 0 && validPlacementDPI(m.DPI)
}

func filterValidMonitors(monitors []MonitorArea) []MonitorArea {
	out := make([]MonitorArea, 0, len(monitors))
	for _, m := range monitors {
		if validMonitorArea(m) {
			out = append(out, m)
		}
	}
	return out
}

// overlapSizeInt64 returns non-negative intersection width and height in int64.
func overlapSizeInt64(l, t, r, b, wl, wt, wr, wb int64) (int64, int64) {
	iw := minInt64(r, wr) - maxInt64(l, wl)
	ih := minInt64(b, wb) - maxInt64(t, wt)
	return maxInt64(iw, 0), maxInt64(ih, 0)
}

// manhattanGapInt64 returns horizontal + vertical gap between rect and work area
// (0 along an axis when projections overlap). Unlike squared distance, sums of
// int32-derived gaps never overflow int64 even for int32 extreme coordinates.
func manhattanGapInt64(l, t, r, b, wl, wt, wr, wb int64) int64 {
	var dx, dy int64
	if r <= wl {
		dx = wl - r
	} else if wr <= l {
		dx = l - wr
	}
	if b <= wt {
		dy = wt - b
	} else if wb <= t {
		dy = t - wb
	}
	return dx + dy
}

func rectContainsPointHalfOpen(x, y int64, r gfx.Rect) bool {
	return x >= int64(r.Left) && x < int64(r.Right) && y >= int64(r.Top) && y < int64(r.Bottom)
}

// selectRestoreMonitor implements the deterministic monitor priority:
//  1. Original monitor: MonitorID match, then identical RefWorkArea, then monitor
//     work area containing RefWorkArea center (largest overlap with RefWorkArea).
//  2. Largest visible intersection area of saved normal rect with WorkArea.
//  3. Nearest available WorkArea by Manhattan gap (no overflow at int32 extremes).
func selectRestoreMonitor(st WindowState, valid []MonitorArea) int {
	// Priority 1a: explicit optional monitor device identifier.
	if st.MonitorID != "" {
		for i, m := range valid {
			if m.DeviceName != "" && m.DeviceName == st.MonitorID {
				return i
			}
		}
	}
	// Priority 1b: exact reference work area match.
	refL, refT := int64(st.RefWorkArea.Left), int64(st.RefWorkArea.Top)
	refR, refB := int64(st.RefWorkArea.Right), int64(st.RefWorkArea.Bottom)
	for i, m := range valid {
		w := m.WorkArea
		if int64(w.Left) == refL && int64(w.Top) == refT && int64(w.Right) == refR && int64(w.Bottom) == refB {
			return i
		}
	}
	// Priority 1c: monitor work area containing reference work area center.
	refCX := refL + (refR-refL)/2
	refCY := refT + (refB-refT)/2
	bestIdx := -1
	bestArea := int64(-1)
	for i, m := range valid {
		if !rectContainsPointHalfOpen(refCX, refCY, m.WorkArea) {
			continue
		}
		iw, ih := overlapSizeInt64(refL, refT, refR, refB, int64(m.WorkArea.Left), int64(m.WorkArea.Top), int64(m.WorkArea.Right), int64(m.WorkArea.Bottom))
		area := satMulInt64(iw, ih)
		if bestIdx < 0 || area > bestArea || (area == bestArea && m.Primary && !valid[bestIdx].Primary) {
			bestIdx, bestArea = i, area
		}
	}
	if bestIdx >= 0 {
		return bestIdx
	}

	// Saved normal window rectangle in screen coordinates (int64 edges).
	sl, stp := int64(st.Normal.Left), int64(st.Normal.Top)
	sr, sb := sl+int64(st.Normal.Width), stp+int64(st.Normal.Height)

	// Priority 2: maximum visible intersection area.
	maxIdx := -1
	maxArea := int64(0)
	for i, m := range valid {
		iw, ih := overlapSizeInt64(sl, stp, sr, sb, int64(m.WorkArea.Left), int64(m.WorkArea.Top), int64(m.WorkArea.Right), int64(m.WorkArea.Bottom))
		area := satMulInt64(iw, ih)
		if area <= 0 {
			continue
		}
		if maxIdx < 0 || area > maxArea || (area == maxArea && m.Primary && !valid[maxIdx].Primary) {
			maxIdx, maxArea = i, area
		}
	}
	if maxIdx >= 0 {
		return maxIdx
	}

	// Priority 3: nearest work area (overflow-safe Manhattan gap).
	nearIdx := 0
	nearDist := int64(math.MaxInt64)
	for i, m := range valid {
		d := manhattanGapInt64(sl, stp, sr, sb, int64(m.WorkArea.Left), int64(m.WorkArea.Top), int64(m.WorkArea.Right), int64(m.WorkArea.Bottom))
		if i == 0 || d < nearDist || (d == nearDist && m.Primary && !valid[nearIdx].Primary) {
			nearIdx, nearDist = i, d
		}
	}
	return nearIdx
}

// ResolveWindowStatePlacement resolves a saved WindowState to a Placement ready
// for Options.Placement, against the supplied target monitors (physical pixels).
// Pure function: never calls Win32, never mutates DPI, and returns ok=false when
// inputs or available work areas are unreliable so callers keep default placement.
func ResolveWindowStatePlacement(st WindowState, monitors []MonitorArea, minWidthPx, minHeightPx int32) (Placement, bool) {
	if st.Validate() != nil || minWidthPx < 0 || minHeightPx < 0 {
		return Placement{}, false
	}
	valid := filterValidMonitors(monitors)
	if len(valid) == 0 {
		return Placement{}, false
	}
	target := valid[selectRestoreMonitor(st, valid)]
	wn := target.WorkArea
	wW := int64(wn.Right) - int64(wn.Left)
	wH := int64(wn.Bottom) - int64(wn.Top)

	// Work-area-relative offset scaled once from source DPI to target DPI.
	relX := int64(st.Normal.Left) - int64(st.RefWorkArea.Left)
	relY := int64(st.Normal.Top) - int64(st.RefWorkArea.Top)
	left := int64(wn.Left) + mulDivInt64(relX, int64(target.DPI), int64(st.DPI))
	top := int64(wn.Top) + mulDivInt64(relY, int64(target.DPI), int64(st.DPI))

	wantW := maxInt64(mulDivInt64(int64(st.Normal.Width), int64(target.DPI), int64(st.DPI)), 1)
	wantH := maxInt64(mulDivInt64(int64(st.Normal.Height), int64(target.DPI), int64(st.DPI)), 1)
	minW := maxInt64(int64(minWidthPx), 1)
	minH := maxInt64(int64(minHeightPx), 1)

	// Satisfy minimum size AND fit work area; when work area is smaller than the
	// minimum size, fit work area so title bar and close button remain reachable.
	outW := minInt64(minInt64(maxInt64(wantW, minW), wW), math.MaxInt32)
	outH := minInt64(minInt64(maxInt64(wantH, minH), wH), math.MaxInt32)
	left = clampInt64(left, int64(wn.Left), int64(wn.Right)-outW)
	top = clampInt64(top, int64(wn.Top), int64(wn.Bottom)-outH)

	return Placement{
		Left:      int32(left),
		Top:       int32(top),
		Width:     int32(outW),
		Height:    int32(outH),
		Maximized: st.Maximized,
	}, true
}

// RecheckWindowPlacement computes an explicit recheck correction for an already
// open normal window given its current physical rect and live work areas.
// Returns ok=true only when a correction is needed and differs from current;
// windows still in a reasonable position (title bar top-center reachable in a
// work area, size fitting work area and bottom inside work area, including
// horizontally straddling windows) return ok=false and must not be moved.
func RecheckWindowPlacement(current Placement, monitors []MonitorArea, minWidthPx, minHeightPx int32) (Placement, bool) {
	if current.Width < 1 || current.Height < 1 || minWidthPx < 0 || minHeightPx < 0 {
		return current, false
	}
	valid := filterValidMonitors(monitors)
	if len(valid) == 0 {
		return current, false
	}
	cl, ct := int64(current.Left), int64(current.Top)
	cr, cb := cl+int64(current.Width), ct+int64(current.Height)
	cw, ch := int64(current.Width), int64(current.Height)
	topCX := cl + cw/2

	// Candidate evaluation monitor: work area containing top-center point first,
	// else max visible intersection, else nearest work area.
	containIdx := -1
	containArea := int64(-1)
	maxIdx := -1
	maxArea := int64(0)
	nearIdx := 0
	nearDist := int64(math.MaxInt64)
	for i, m := range valid {
		w := m.WorkArea
		wl, wt, wr, wb := int64(w.Left), int64(w.Top), int64(w.Right), int64(w.Bottom)
		iw, ih := overlapSizeInt64(cl, ct, cr, cb, wl, wt, wr, wb)
		area := satMulInt64(iw, ih)
		if area > 0 && (maxIdx < 0 || area > maxArea) {
			maxIdx, maxArea = i, area
		}
		if rectContainsPointHalfOpen(topCX, ct, w) {
			if containIdx < 0 || area > containArea {
				containIdx, containArea = i, area
			}
		}
		d := manhattanGapInt64(cl, ct, cr, cb, wl, wt, wr, wb)
		if i == 0 || d < nearDist {
			nearIdx, nearDist = i, d
		}
	}
	evalIdx := containIdx
	if evalIdx < 0 {
		evalIdx = maxIdx
	}
	if evalIdx < 0 {
		evalIdx = nearIdx
	}
	wn := valid[evalIdx].WorkArea
	wW := int64(wn.Right) - int64(wn.Left)
	wH := int64(wn.Bottom) - int64(wn.Top)

	reasonable := rectContainsPointHalfOpen(topCX, ct, wn) &&
		cw <= wW && ch <= wH && cb <= int64(wn.Bottom)
	if reasonable {
		// A second live display can still contain the close button of a
		// straddling window. A disconnected display cannot.
		for _, m := range valid {
			if rectContainsPointHalfOpen(cr-1, ct, m.WorkArea) {
				return current, false
			}
		}
	}

	minW := maxInt64(int64(minWidthPx), 1)
	minH := maxInt64(int64(minHeightPx), 1)
	// Never DPI-scale current geometry during an open-window recheck.
	outW := minInt64(minInt64(maxInt64(cw, minW), wW), math.MaxInt32)
	outH := minInt64(minInt64(maxInt64(ch, minH), wH), math.MaxInt32)
	left := clampInt64(cl, int64(wn.Left), int64(wn.Right)-outW)
	top := clampInt64(ct, int64(wn.Top), int64(wn.Bottom)-outH)

	out := Placement{Left: int32(left), Top: int32(top), Width: int32(outW), Height: int32(outH), Maximized: current.Maximized}
	if out == current {
		return current, false
	}
	return out, true
}
