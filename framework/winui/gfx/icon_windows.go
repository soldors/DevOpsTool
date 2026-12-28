package gfx

import (
	"math"

	"github.com/soldors/winui/internal/win32"
)

const (
	IconGridSize    = 16
	IconStrokeWidth = 1.5
	iconSampleScale = 4
	iconCacheLimit  = 128
)

// IconGrid maps vector coordinates to a centered square in physical pixels.
// Use a 16-unit grid for new art, or pass the original vector viewBox size.
type IconGrid struct {
	Square Rect
	Edge   int32
	units  float64
}

func NewIconGrid(r Rect, units float64) IconGrid {
	w, h := r.Right-r.Left, r.Bottom-r.Top
	edge := min(w, h)
	if units <= 0 || edge <= 0 {
		return IconGrid{}
	}
	x, y := r.Left+w/2-edge/2, r.Top+h/2-edge/2
	return IconGrid{Square: Rect{Left: x, Top: y, Right: x + edge, Bottom: y + edge}, Edge: edge, units: units}
}

func (g IconGrid) X(x float64) int32 {
	if g.units <= 0 {
		return 0
	}
	return g.Square.Left + int32(math.Round(x/g.units*float64(g.Edge)))
}
func (g IconGrid) Y(y float64) int32 {
	if g.units <= 0 {
		return 0
	}
	return g.Square.Top + int32(math.Round(y/g.units*float64(g.Edge)))
}
func (g IconGrid) StrokeWidth() float64 { return float64(g.Edge) * IconStrokeWidth / IconGridSize }

// IconID identifies immutable geometry within one cache.
type IconID uint32
type iconKey struct {
	id   IconID
	edge int32
	ink  Color
}

// IconCache owns up to 128 tinted DIBs on a single UI thread. Its zero
// value is ready to use. Close releases the images and permits reuse.
type IconCache struct {
	images map[iconKey]*Surface
	// Optional allocation recovery for hosts with disposable backing buffers.
	OnAllocationFailure func()
}

func (c *IconCache) Len() int {
	if c == nil {
		return 0
	}
	return len(c.images)
}

// Bitmap returns the borrowed cached HBITMAP, or zero on a miss.
// The next draw or Close may invalidate it. Do not delete or select it.
func (c *IconCache) Bitmap(id IconID, edge int32, ink Color) uintptr {
	if c != nil {
		if s := c.images[iconKey{id, edge, ink}]; s != nil {
			return s.Bitmap()
		}
	}
	return 0
}

func (c *IconCache) Close() {
	if c == nil {
		return
	}
	for _, s := range c.images {
		s.Close()
	}
	clear(c.images)
}

func (c *IconCache) dib(dc uintptr, edge int32) *Surface {
	s := NewDIB(dc, edge, edge)
	if s == nil && c.OnAllocationFailure != nil {
		c.OnAllocationFailure()
		s = NewDIB(dc, edge, edge)
	}
	return s
}

// Draw calls paint synchronously with a white ink on a black 4x mask on
// cache misses. Oversize or unavailable bitmaps use the original DC and
// requested ink. The callback is never retained.
func (c *IconCache) Draw(dc uintptr, r Rect, id IconID, ink Color, paint func(uintptr, Rect, Color)) {
	w, h := r.Right-r.Left, r.Bottom-r.Top
	edge := min(w, h)
	if dc == 0 || edge <= 0 || paint == nil {
		return
	}
	if c != nil && edge <= 64 {
		key := iconKey{id, edge, ink}
		img := c.images[key]
		if img == nil {
			img = c.rasterize(dc, edge, ink, paint)
			if img != nil {
				if len(c.images) >= iconCacheLimit {
					c.Close()
				}
				if old := c.images[key]; old != nil {
					old.Close()
				}
				if c.images == nil {
					c.images = make(map[iconKey]*Surface)
				}
				c.images[key] = img
			}
		}
		at := Point{X: r.Left + (w-edge)/2, Y: r.Top + (h-edge)/2}
		if img != nil && win32.BlendImage(img, dc, at, edge, edge) {
			return
		}
	}
	paint(dc, r, ink)
}

func (c *IconCache) rasterize(dc uintptr, edge int32, ink Color, paint func(uintptr, Rect, Color)) *Surface {
	sampleEdge := edge * iconSampleScale
	sample := c.dib(dc, sampleEdge)
	if sample == nil {
		return nil
	}
	defer sample.Close()
	source := sample.Pixels()
	clear(source)
	paint(sample.DC(), Rect{Right: sampleEdge, Bottom: sampleEdge}, maskWhite)
	Flush()
	output := c.dib(dc, edge)
	if output == nil {
		return nil
	}
	pixels := output.Pixels()
	color := uint32(ink)
	const samples = iconSampleScale * iconSampleScale
	red, green, blue := (color>>16)&255, (color>>8)&255, color&255
	for y := range edge {
		for x := range edge {
			var coverage uint32
			for row := range int32(iconSampleScale) {
				start := (y*iconSampleScale+row)*sampleEdge + x*iconSampleScale
				for _, pixel := range source[start : start+iconSampleScale] {
					coverage += pixel & 255
				}
			}
			a := (coverage + samples/2) / samples
			pixels[y*edge+x] = a<<24 | ((red*a+127)/255)<<16 | ((green*a+127)/255)<<8 | (blue*a+127)/255
		}
	}
	return output
}
