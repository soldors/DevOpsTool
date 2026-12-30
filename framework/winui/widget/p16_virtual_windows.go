package widget

import "github.com/soldors/winui/gfx"

// p16VisibleRows returns the half-open index range [first,last) whose row
// rectangles intersect visible. Row i occupies
// [r.Top+i*(rowH+gap), r.Top+i*(rowH+gap)+rowH).
func p16VisibleRows(r, visible gfx.Rect, rowH, gap int32, n int) (int, int) {
	if n <= 0 || rowH <= 0 || r.Right <= r.Left ||
		visible.Right <= visible.Left || visible.Bottom <= visible.Top ||
		r.Right <= visible.Left || r.Left >= visible.Right {
		return 0, 0
	}
	step := rowH + gap
	if step <= 0 {
		step = rowH
	}
	first := 0
	if visible.Top > r.Top {
		first = int((visible.Top - r.Top - rowH) / step)
		if first < 0 {
			first = 0
		}
	}
	for first < n && r.Top+int32(first)*step+rowH <= visible.Top {
		first++
	}
	if first >= n {
		return n, n
	}
	last := first
	for last < n && r.Top+int32(last)*step < visible.Bottom {
		last++
	}
	return first, last
}

// p16ResetMap clears a reusable hit/validation map in place. It only
// reallocates on first use or when a previously reserved hint greatly exceeds
// the current working set (for example after the caller replaces Rows).
func p16ResetMap[K comparable, V any](m map[K]V, hint *int, want int) map[K]V {
	want = max(16, want)
	if m == nil || *hint > max(128, want*4) {
		*hint = want
		return make(map[K]V, want)
	}
	clear(m)
	return m
}
