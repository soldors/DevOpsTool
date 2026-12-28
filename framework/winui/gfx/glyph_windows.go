package gfx

// Glyph identifies a reusable line icon. The geometry is shared with
// clients that supply a native fallback for older rendering environments.
type Glyph uint8

const (
	GlyphPlus Glyph = iota
	GlyphMinimize
	GlyphClose
	GlyphCheck
	GlyphArrowUp
	GlyphArrowDown
	GlyphChevronRight
	GlyphChevronDown
)

// Strokes maps the glyph's original 24-unit paths to physical pixels.
func (g Glyph) Strokes(bounds Rect, draw func(from, to Point, width float32)) {
	grid := NewIconGrid(bounds, 24)
	if grid.Edge <= 0 || draw == nil {
		return
	}
	line := func(x, y, x2, y2 float64) {
		draw(Point{X: grid.X(x), Y: grid.Y(y)}, Point{X: grid.X(x2), Y: grid.Y(y2)}, float32(grid.StrokeWidth()))
	}
	switch g {
	case GlyphPlus:
		line(6, 12, 18, 12)
		line(12, 6, 12, 18)
	case GlyphMinimize:
		line(5, 15, 19, 15)
	case GlyphClose:
		line(5, 5, 19, 19)
		line(19, 5, 5, 19)
	case GlyphCheck:
		line(4, 12, 10, 18)
		line(10, 18, 20, 6)
	case GlyphArrowUp:
		line(12, 5, 12, 19)
		line(6, 11, 12, 5)
		line(12, 5, 18, 11)
	case GlyphArrowDown:
		line(12, 5, 12, 19)
		line(6, 13, 12, 19)
		line(12, 19, 18, 13)
	case GlyphChevronRight:
		line(8, 4, 16, 12)
		line(16, 12, 8, 20)
	case GlyphChevronDown:
		line(4, 8, 12, 16)
		line(12, 16, 20, 8)
	}
}

// Glyph draws an icon with round caps using this raster's scratch buffers.
func (r *Raster) Glyph(dc uintptr, bounds Rect, glyph Glyph, ink Color) {
	glyph.Strokes(bounds, func(from, to Point, width float32) { r.Line(dc, from, to, ink, width) })
}
