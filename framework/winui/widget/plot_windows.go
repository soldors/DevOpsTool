package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// PlotPoint is in the same pixel space as the plot rectangle. Break starts
// a new segment, preserving real gaps in the series.
type PlotPoint struct {
	Position gfx.Point
	Break    bool
}

// Plot reuses its interpolation buffer across draws and overlaid series.
type Plot struct{ tops []float32 }

// Draw paints an area and antialiased stroke. Supply ordered points and an
// optional marker index (-1 for none). Reserve space for the marker radius.
func (p *Plot) Draw(f *host.Frame, b gfx.Rect, points []PlotPoint, color gfx.Color, marker int) {
	width := int(b.Right - b.Left)
	if width <= 0 || b.Top >= b.Bottom || len(points) == 0 {
		return
	}
	if cap(p.tops) < width {
		p.tops = make([]float32, width)
	}
	p.tops = p.tops[:width]
	for i := range p.tops {
		p.tops[i] = -1
	}
	pos := func(i int) gfx.Point {
		pt := points[i].Position
		pt.X = max(b.Left, min(b.Right-1, pt.X))
		pt.Y = max(b.Top, min(b.Bottom-1, pt.Y))
		return pt
	}
	for i := 1; i < len(points); i++ {
		if points[i].Break {
			continue
		}
		a, z := pos(i-1), pos(i)
		for x := a.X; x <= z.X; x++ {
			p.tops[x-b.Left] = float32(a.Y-b.Top) + float32(z.Y-a.Y)*float32(x-a.X)/float32(max(1, z.X-a.X))
		}
	}
	f.Raster.FillArea(f.DC, b, color, 0.19, p.tops)
	stroke := float32(f.DPI) * 1.7 / 96
	for i := 1; i < len(points); i++ {
		if !points[i].Break {
			f.Raster.Line(f.DC, pos(i-1), pos(i), color, stroke)
		}
	}
	if marker >= 0 && marker < len(points) {
		at := pos(marker)
		f.Raster.Circle(f.DC, at, f.Px(5), gfx.Mix(color, f.Theme.CardSurface, 0.7), 0)
		f.Raster.Circle(f.DC, at, f.Px(3), color, 0)
	}
}
