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
	// Work in wide coordinates before clamping for windows/386.
	first := max(int64(0), (int64(visible.Top)-int64(r.Top)+int64(gap))/int64(step))
	last := max(first, (int64(visible.Bottom)-int64(r.Top)+int64(step)-1)/int64(step))
	return int(min(first, int64(n))), int(min(last, int64(n)))
}

// p16ResetMap clears a reusable hit/validation map in place. It only
// reallocates on first use or when a previously reserved hint greatly exceeds
// the current working set (for example after the caller replaces Rows).
func p16ResetMap[K comparable, V any](m map[K]V, hint *int, want int) map[K]V {
	want = max(16, want)
	*hint = max(*hint, len(m))
	if m == nil || (*hint > 128 && want < *hint/4) {
		*hint = want
		return make(map[K]V, want)
	}
	*hint = max(*hint, want)
	clear(m)
	return m
}
