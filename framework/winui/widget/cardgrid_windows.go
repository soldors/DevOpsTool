package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

type CardGrid struct {
	MinCardWidth int32
	CardHeight   int32
	Gap          int32
	Offset       int32
	bar          ScrollBar
	view         gfx.Rect
	cols         int
	rows         int
	cardW        int32
	cardH        int32
	stride       int32
	contentH     int32
	wheel        int
}

func (c *CardGrid) gapPx(f *host.Frame) int32 {
	if c.Gap > 0 {
		return f.Px(c.Gap)
	}
	return f.Px(12)
}

func (c *CardGrid) minWidthPx(f *host.Frame) int32 {
	if c.MinCardWidth > 0 {
		return f.Px(c.MinCardWidth)
	}
	return f.Px(240)
}

func (c *CardGrid) cardHeightPx(f *host.Frame) int32 {
	if c.CardHeight > 0 {
		return f.Px(c.CardHeight)
	}
	return f.Px(132)
}

// Cols returns the column count computed by the last Draw.
func (c *CardGrid) Cols() int {
	if c == nil {
		return 0
	}
	return c.cols
}

func (c *CardGrid) layoutCols(viewW int32, minW, gap int32) int {
	cols := int((viewW + gap) / max(1, minW+gap))
	if cols < 1 {
		cols = 1
	}
	return cols
}

func (c *CardGrid) maxOffset() int32 {
	return max(0, c.contentH-(c.view.Bottom-c.view.Top))
}

func (c *CardGrid) clampOffset() {
	c.Offset = max(0, min(c.Offset, c.maxOffset()))
}

// VisibleRange returns the [first,end) card index window of the last layout.
func (c *CardGrid) VisibleRange(total int) (int, int) {
	if c == nil || total <= 0 || c.cols <= 0 || c.stride <= 0 || c.view.Bottom <= c.view.Top {
		return 0, 0
	}
	viewH := c.view.Bottom - c.view.Top
	firstRow := int(c.Offset) / int(c.stride)
	firstRow = max(0, min(firstRow, c.rows-1))
	endRow := min(c.rows, (int(c.Offset)+int(viewH)+int(c.stride)-1)/int(c.stride))
	first, end := firstRow*c.cols, min(total, endRow*c.cols)
	if first > total {
		first = total
	}
	if end < first {
		end = first
	}
	return first, end
}

// Wheel scrolls by three card rows per notch, retaining fractional wheel delta.
func (c *CardGrid) Wheel(pt gfx.Point, delta int) bool {
	if c == nil || delta == 0 || !pointIn(c.view, pt) || c.stride <= 0 {
		return false
	}
	c.wheel += delta
	steps := c.wheel / 120
	if steps == 0 {
		return false
	}
	c.wheel -= steps * 120
	old := c.Offset
	c.Offset -= int32(steps) * 3 * c.stride
	c.clampOffset()
	return c.Offset != old
}

// Drag maps the internal ScrollBar to a clamped pixel offset.
func (c *CardGrid) Drag(y int32, start bool) bool {
	if c == nil {
		return false
	}
	old := c.Offset
	next := c.bar.Drag(y, start)
	c.Offset = int32(max(0, min(next, int(c.contentH))))
	c.clampOffset()
	return c.Offset != old
}

// EnsureVisible scrolls the smallest amount needed to expose a card.
func (c *CardGrid) EnsureVisible(index int) {
	if c == nil || c.cols <= 0 || c.stride <= 0 || c.view.Bottom <= c.view.Top || index < 0 {
		return
	}
	row := int32(index / c.cols)
	top := row * c.stride
	bottom := top + c.cardH
	viewH := c.view.Bottom - c.view.Top
	if top < c.Offset {
		c.Offset = top
	}
	if bottom > c.Offset+viewH {
		c.Offset = bottom - viewH
	}
	c.clampOffset()
}

// Draw lays out a uniform responsive grid and calls drawCard only for the
// visible [first,end) indices. cmd is the internal ScrollBar drag command.
func (c *CardGrid) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, total int, drawCard func(index int, cardRect gfx.Rect)) {
	if c == nil {
		return
	}
	if f == nil || r.Right <= r.Left || r.Bottom <= r.Top || total <= 0 || drawCard == nil {
		c.contentH, c.rows, c.cols, c.Offset, c.stride, c.wheel = 0, 0, 0, 0, 0, 0
		c.view = gfx.Rect{}
		c.bar = ScrollBar{}
		return
	}
	gap := c.gapPx(f)
	minW := c.minWidthPx(f)
	cardH := c.cardHeightPx(f)
	view := r
	cols := c.layoutCols(view.Right-view.Left, minW, gap)
	rows := (total + cols - 1) / cols
	contentH := int32(rows)*cardH + int32(rows-1)*gap
	if contentH > view.Bottom-view.Top {
		view.Right = max(view.Left, r.Right-f.Px(12))
		cols = c.layoutCols(view.Right-view.Left, minW, gap)
		rows = (total + cols - 1) / cols
		contentH = int32(rows)*cardH + int32(rows-1)*gap
	}
	cardW := (view.Right - view.Left - int32(cols-1)*gap) / int32(cols)
	if cardW < 1 {
		cardW = 1
	}
	c.view = view
	c.cols, c.rows, c.cardW = cols, rows, cardW
	c.cardH = cardH
	c.contentH = contentH
	c.stride = cardH + gap
	c.clampOffset()
	first, end := c.VisibleRange(total)
	if first < end {
		f.WithClip(view, func() {
			firstRow, endRow := first/cols, 1+(end-1)/cols
			for row := firstRow; row < endRow; row++ {
				for col := 0; col < cols; col++ {
					index := row*cols + col
					if index >= total {
						break
					}
					x := view.Left + int32(col)*(cardW+gap)
					y := view.Top - c.Offset + int32(row)*c.stride
					drawCard(index, rect(x, y, x+cardW, y+cardH))
				}
			}
		})
	}
	track := rect(r.Right-f.Px(12), r.Top, r.Right, r.Bottom)
	c.bar.Draw(f, host.HashID(id, 1), cmd, track, int(contentH), int(view.Bottom-view.Top), int(c.Offset))
}
