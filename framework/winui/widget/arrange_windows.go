package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// Padding is a logical DIP inset applied by layout containers before tracks
// and gaps are computed. Negative values are treated as zero.
type Padding struct {
	Left, Top, Right, Bottom int32
}

// StackVAlign selects vertical placement inside a Stack cell.
type StackVAlign uint8

const (
	StackTop StackVAlign = iota
	StackMiddle
	StackBottom
)

// CellSpec describes one cell's size constraints in logical DIP.
// Min is the requested size; Grow=0 pins the cell to Min. Max=0 means no
// upper bound, and a positive Max smaller than Min is treated as Min.
// MinY/MaxY/GrowY are the vertical constraints used only by Stack; when
// all three are zero, the horizontal constraints also apply vertically. Align and VAlign
// only affect Stack; the zero value is top-left.
type CellSpec struct {
	Min, Max   int32
	Grow       uint16
	Align      gfx.Alignment
	VAlign     StackVAlign
	MinY, MaxY int32
	GrowY      uint16
}

func stackHeightSpec(c CellSpec) CellSpec {
	if c.MinY == 0 && c.MaxY == 0 && c.GrowY == 0 {
		return c
	}
	return CellSpec{Min: c.MinY, Max: c.MaxY, Grow: c.GrowY}
}

// maxArrangeCells bounds one call's output so bad track counts cannot force
// an overflowing or unbounded allocation.
const maxArrangeCells = 1 << 20

// Arranger computes reusable physical-pixel rectangles for Row, Column, Grid,
// Stack and SplitPane. Keep one instance per view; the zero value is ready to
// use. The scratch slices grow to the largest layout seen so far and must not
// be shared across goroutines. Returned dst slices belong to the caller and
// remain valid after subsequent Arranger calls.
type Arranger struct {
	w, h []int64
}

func arrangePx(f *host.Frame, n int32) int64 {
	if f == nil || n <= 0 {
		return 0
	}
	return int64(f.Px(min(32767, n)))
}

// arrangeInner insets b by logical padding, clamps the result inside b using
// wide integer arithmetic, and reports whether the inner box is non-empty.
func arrangeInner(b gfx.Rect, pad Padding, f *host.Frame) (gfx.Rect, bool) {
	if b.Right <= b.Left || b.Bottom <= b.Top || f == nil {
		return gfx.Rect{}, false
	}
	l := max(int64(b.Left), int64(b.Left)+arrangePx(f, pad.Left))
	t := max(int64(b.Top), int64(b.Top)+arrangePx(f, pad.Top))
	r := min(int64(b.Right), int64(b.Right)-arrangePx(f, pad.Right))
	bot := min(int64(b.Bottom), int64(b.Bottom)-arrangePx(f, pad.Bottom))
	if r <= l || bot <= t {
		return gfx.Rect{}, false
	}
	return gfx.Rect{Left: int32(l), Top: int32(t), Right: int32(r), Bottom: int32(bot)}, true
}

func arrangeCap(f *host.Frame, c CellSpec, minPx int64) int64 {
	if c.Max <= 0 {
		return -1 // unbounded
	}
	return max(minPx, arrangePx(f, c.Max))
}

// arrangeSizes returns physical sizes for cells along a span of room pixels.
// It stores minima in scratch first so no additional slice is needed. The
// second result is the per-gap spacing actually reserved between cells.
//
// Overfull spacing is compressed first, then content shrinks proportionally
// to minima. With enough room, minima are satisfied before Grow weights share
// the remainder; saturated cells pass their excess to unsaturated cells, and
// rounding leftovers go to weighted unsaturated cells in stable index order.
// If every weighted cell saturates, the tail stays empty.
func arrangeSizes(scratch []int64, f *host.Frame, room int64, gap int32, cells []CellSpec) ([]int64, int64) {
	scratch = scratch[:0]
	n := len(cells)
	if n == 0 || n > maxArrangeCells {
		return scratch, 0
	}
	if room <= 0 || f == nil {
		for range cells {
			scratch = append(scratch, 0)
		}
		return scratch, 0
	}
	var minSum int64
	for _, c := range cells {
		m := arrangePx(f, c.Min)
		scratch = append(scratch, m)
		minSum += m
	}
	gapPx := arrangePx(f, gap)
	if n > 1 {
		gapPx = min(gapPx, max(0, int64(room)-minSum)/int64(n-1))
	}
	gapTotal := gapPx * int64(n-1)
	avail := max(int64(0), int64(room)-gapTotal)
	if avail < minSum {
		// Distribute rounding error one pixel per track, even when the
		// first minimum is much larger than the remaining budget.
		left := avail
		for i, m := range scratch {
			scratch[i] = avail * m / minSum
			left -= scratch[i]
		}
		for i := 0; left > 0 && i < n; i++ {
			if scratch[i] < arrangePx(f, cells[i].Min) {
				scratch[i]++
				left--
			}
		}
		return scratch, gapPx
	}
	extra := avail - minSum
	// Freeze capped tracks before rounding the shares of the remaining
	// tracks. Each non-final pass saturates at least one track.
	for extra > 0 {
		var weight int64
		for i, c := range cells {
			if c.Grow > 0 && (c.Max <= 0 || scratch[i] < arrangePx(f, c.Max)) {
				weight += int64(c.Grow)
			}
		}
		if weight == 0 {
			break
		}
		budget := extra
		for i, c := range cells {
			if c.Grow == 0 || c.Max <= 0 {
				continue
			}
			roomLeft := arrangePx(f, c.Max) - scratch[i]
			if roomLeft > 0 && roomLeft <= budget*int64(c.Grow)/weight {
				scratch[i] += roomLeft
				extra -= roomLeft
			}
		}
		if extra != budget {
			continue
		}
		for i, c := range cells {
			if c.Grow == 0 || c.Max > 0 && scratch[i] >= arrangePx(f, c.Max) {
				continue
			}
			part := budget * int64(c.Grow) / weight
			scratch[i] += part
			extra -= part
		}
		for i := 0; i < n && extra > 0; i++ {
			c := cells[i]
			if c.Grow > 0 && (c.Max <= 0 || scratch[i] < arrangePx(f, c.Max)) {
				scratch[i]++
				extra--
			}
		}
	}
	return scratch, gapPx
}

func (a *Arranger) axis(f *host.Frame, b gfx.Rect, dst []gfx.Rect, pad Padding, gap int32, cells []CellSpec, axis Axis) []gfx.Rect {
	dst = dst[:0]
	n := len(cells)
	if n == 0 || n > maxArrangeCells {
		return dst
	}
	inner, ok := arrangeInner(b, pad, f)
	if !ok {
		for range cells {
			dst = append(dst, gfx.Rect{})
		}
		return dst
	}
	start, end := span(inner, axis)
	var gapUsed int64
	a.w, gapUsed = arrangeSizes(a.w[:0], f, int64(end)-int64(start), gap, cells)
	x := int64(start)
	for _, size := range a.w {
		hi := x + int64(size)
		dst = append(dst, section(inner, axis, int32(x), int32(hi)))
		x = hi + gapUsed
	}
	return dst
}

// Row partitions b horizontally into len(cells) physical rectangles. pad and
// gap are logical DIP; Gap that cannot fit is compressed before content.
// Reuse dst and the Arranger across frames to avoid per-frame allocations.
func (a *Arranger) Row(f *host.Frame, b gfx.Rect, dst []gfx.Rect, pad Padding, gap int32, cells []CellSpec) []gfx.Rect {
	return a.axis(f, b, dst, pad, gap, cells, Horizontal)
}

// Column partitions b vertically into len(cells) physical rectangles.
func (a *Arranger) Column(f *host.Frame, b gfx.Rect, dst []gfx.Rect, pad Padding, gap int32, cells []CellSpec) []gfx.Rect {
	return a.axis(f, b, dst, pad, gap, cells, Vertical)
}

// Grid partitions b into len(rows)*len(cols) rectangles in row-major order,
// using independent row and column tracks and gaps. Oversized or empty track
// sets yield an empty dst.
func (a *Arranger) Grid(f *host.Frame, b gfx.Rect, dst []gfx.Rect, pad Padding, rowGap, colGap int32, rows, cols []CellSpec) []gfx.Rect {
	dst = dst[:0]
	nr, nc := len(rows), len(cols)
	if nr == 0 || nc == 0 || nr > maxArrangeCells || nc > maxArrangeCells || int64(nr)*int64(nc) > maxArrangeCells {
		return dst
	}
	inner, ok := arrangeInner(b, pad, f)
	if !ok {
		for range int64(nr) * int64(nc) {
			dst = append(dst, gfx.Rect{})
		}
		return dst
	}
	var rowGapUsed, colGapUsed int64
	a.w, rowGapUsed = arrangeSizes(a.w[:0], f, int64(inner.Bottom)-int64(inner.Top), rowGap, rows)
	a.h, colGapUsed = arrangeSizes(a.h[:0], f, int64(inner.Right)-int64(inner.Left), colGap, cols)
	y := int64(inner.Top)
	for _, rh := range a.w {
		y2 := y + int64(rh)
		x := int64(inner.Left)
		for _, cw := range a.h {
			x2 := x + int64(cw)
			dst = append(dst, gfx.Rect{Left: int32(x), Top: int32(y), Right: int32(x2), Bottom: int32(y2)})
			x = x2 + colGapUsed
		}
		y = y2 + rowGapUsed
	}
	return dst
}

func arrangeAlignH(room, size int64, align gfx.Alignment) int64 {
	free := max(int64(0), room-size)
	switch align {
	case gfx.AlignCenter:
		return free / 2
	case gfx.AlignRight:
		return free
	default:
		return 0
	}
}

func arrangeAlignV(room, size int64, align StackVAlign) int64 {
	free := max(int64(0), room-size)
	switch align {
	case StackMiddle:
		return free / 2
	case StackBottom:
		return free
	default:
		return 0
	}
}

func stackExtent(f *host.Frame, room int64, spec CellSpec) int64 {
	m := arrangePx(f, spec.Min)
	if spec.Grow == 0 {
		return min(room, m)
	}
	if limit := arrangeCap(f, spec, m); limit >= 0 {
		return min(room, limit)
	}
	return room
}

// Stack places every cell inside the same padded inner box. Width follows
// Min/Max/Grow and height follows MinY/MaxY/GrowY (falling back to Min/Max/
// Grow when the vertical fields are zero); Align and VAlign position each
// result inside the shared box. Paint and hit order remain the caller's
// responsibility: later Frame.Hit registrations win.
func (a *Arranger) Stack(f *host.Frame, b gfx.Rect, dst []gfx.Rect, pad Padding, cells []CellSpec) []gfx.Rect {
	dst = dst[:0]
	n := len(cells)
	if n == 0 || n > maxArrangeCells {
		return dst
	}
	inner, ok := arrangeInner(b, pad, f)
	if !ok {
		for range cells {
			dst = append(dst, gfx.Rect{})
		}
		return dst
	}
	iw, ih := int64(inner.Right)-int64(inner.Left), int64(inner.Bottom)-int64(inner.Top)
	for _, c := range cells {
		w := stackExtent(f, iw, c)
		h := stackExtent(f, ih, stackHeightSpec(c))
		x := int64(inner.Left) + arrangeAlignH(iw, w, c.Align)
		y := int64(inner.Top) + arrangeAlignV(ih, h, c.VAlign)
		dst = append(dst, gfx.Rect{Left: int32(x), Top: int32(y), Right: int32(x + w), Bottom: int32(y + h)})
	}
	return dst
}

// SplitPane insets b and delegates to Split.Draw, reusing Split's persistent
// Fraction, MinFirst/MinSecond, grip hit and cursor registration. Forward
// matching DragView commands to s.Drag(pt, start); Split does not implement
// keyboard activation. id and cmd must be stable across frames and unique.
func (a *Arranger) SplitPane(f *host.Frame, s *Split, id host.WidgetID, cmd host.CommandID, b gfx.Rect, pad Padding, axis Axis) (gfx.Rect, gfx.Rect) {
	inner, ok := arrangeInner(b, pad, f)
	if s == nil {
		return gfx.Rect{}, gfx.Rect{}
	}
	// Split stores its drag length in signed physical pixels.
	lo, hi := span(inner, axis)
	if !ok || int64(hi)-int64(lo) > 1<<31-1 {
		s.length = 0
		return gfx.Rect{}, gfx.Rect{}
	}
	return s.Draw(f, id, cmd, inner, axis)
}
