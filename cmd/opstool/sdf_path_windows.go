package main

import (
	"math"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

// drawSDFPath rasterizes connected round-capped segments or a filled polygon.
// Combining segments in one mask keeps joins from blending over themselves.
func drawSDFPath(dc uintptr, path []iconPoint, color uint32, width float64, closed, filled bool) {
	if dc == 0 || len(path) < 2 || filled && len(path) < 3 {
		return
	}
	if !sdfBlendAvailable() {
		sdfPathFallback(dc, path, color, width, closed, filled)
		return
	}
	half := max(0.4, width/2)
	pad := half + 1
	x1, x2, y1, y2 := path[0].x, path[0].x, path[0].y, path[0].y
	for _, p := range path[1:] {
		x1, x2, y1, y2 = min(x1, p.x), max(x2, p.x), min(y1, p.y), max(y2, p.y)
	}
	left, top := int32(math.Floor(x1-pad)), int32(math.Floor(y1-pad))
	w, h := int32(math.Ceil(x2+pad))-left, int32(math.Ceil(y2+pad))-top
	mask := make([]uint8, int(w)*int(h))
	edges := len(path) - 1
	if closed {
		edges++
	}
	for y := range h {
		for x := range w {
			px, py := float64(x+left)+0.5, float64(y+top)+0.5
			distSq := math.Inf(1)
			inside := false
			for i := range edges {
				a, b := path[i], path[(i+1)%len(path)]
				distSq = min(distSq, sdfSegmentDistSquared(px, py, a, b))
				if filled && (a.y > py) != (b.y > py) && px < (b.x-a.x)*(py-a.y)/(b.y-a.y)+a.x {
					inside = !inside
				}
			}
			distance := math.Sqrt(distSq)
			if !filled {
				distance -= half
			} else if inside {
				distance = -distance
			}
			mask[y*w+x] = sdfCoverage(distance)
		}
	}
	sdfComposite(dc, left, top, mask, w, h, color)
}

func sdfSegmentDistSquared(x, y float64, a, b iconPoint) float64 {
	dx, dy := b.x-a.x, b.y-a.y
	sq := dx*dx + dy*dy
	if sq != 0 {
		t := min(1, max(0, ((x-a.x)*dx+(y-a.y)*dy)/sq))
		x, y = x-t*dx, y-t*dy
	}
	x, y = x-a.x, y-a.y
	return x*x + y*y
}

func sdfPathFallback(dc uintptr, outline []iconPoint, color uint32, width float64, closed, filled bool) {
	points := make([]wapi.POINT, len(outline))
	for i, p := range outline {
		points[i] = wapi.POINT{X: int32(math.Round(p.x)), Y: int32(math.Round(p.y))}
	}
	if filled {
		brush, _, _ := getStockObject.Call(18) // DC_BRUSH
		pen, _, _ := getStockObject.Call(8)    // NULL_PEN
		oldBrush, _, _ := procSelectObject.Call(dc, brush)
		oldPen, _, _ := procSelectObject.Call(dc, pen)
		setBrushColor.Call(dc, colorRef(color))
		gdiPolygon.Call(dc, uintptr(unsafe.Pointer(&points[0])), uintptr(len(points)))
		procSelectObject.Call(dc, oldPen)
		procSelectObject.Call(dc, oldBrush)
		return
	}
	if closed {
		points = append(points, points[0])
	}
	for i := 1; i < len(points); i++ {
		a, b := points[i-1], points[i]
		sdfNativeLine(dc, a.X, a.Y, b.X, b.Y, color, max(1, int32(math.Round(width))))
	}
}
