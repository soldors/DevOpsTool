package gfx

import "math"

// Raster owns its offscreen DIB and shape cache on one UI thread. A window
// can discard it at any time. The zero value is ready for use.
type Raster struct {
	scratch *Surface
	masks   map[maskKey][]byte
}

func (r *Raster) Close() {
	if r == nil {
		return
	}
	r.scratch.Close()
	*r = Raster{}
}
func (r *Raster) ensure(dc uintptr, w, h int32) bool {
	if w <= 0 || h <= 0 {
		return false
	}
	if s := r.scratch; s != nil {
		if s.Width() >= w && s.Height() >= h {
			return true
		}
		// Avoid allocating the product of unrelated tall and wide requests.
		if int64(max(w, s.Width()))*int64(max(h, s.Height())) <= maxMask {
			w, h = max(w, s.Width()), max(h, s.Height())
		}
	}
	next := NewDIB(dc, w, h)
	if next == nil {
		return false
	}
	r.scratch.Close()
	r.scratch = next
	return true
}

const maxMask = 16 << 20

func validMask(w, h int32) bool { return w > 0 && h > 0 && int64(w)*int64(h) <= maxMask }

type maskKey struct {
	dx, dy int32
	stroke float32
	circle bool
}

func (r *Raster) store(key maskKey, mask []byte) {
	if len(mask) > 16*1024 {
		return
	}
	if r.masks == nil {
		r.masks = make(map[maskKey][]byte)
	}
	if len(r.masks) >= 256 {
		clear(r.masks)
	}
	r.masks[key] = mask
}

// Coverage 把有符号距离换算为 0~255 覆盖率（距离 0 处为 50%）。
func Coverage(dist float64) uint8 {
	c := 0.5 - dist
	if c <= 0 {
		return 0
	}
	if c >= 1 {
		return 255
	}
	return uint8(c*255 + 0.5)
}

// RoundedRectDistance measures from a pixel center to a rounded rectangle.
func RoundedRectDistance(r Rect, x, y float64, radius int32) float64 {
	halfW, halfH := float64(r.Right-r.Left)/2, float64(r.Bottom-r.Top)/2
	cx, cy := float64(r.Left)+halfW, float64(r.Top)+halfH
	rr := float64(radius)
	dx := math.Abs(x-cx) - (halfW - rr)
	dy := math.Abs(y-cy) - (halfH - rr)
	return math.Hypot(max(0, dx), max(0, dy)) + min(0, max(dx, dy)) - rr
}

// Composite applies a coverage mask with a vertical RGB gradient.
func (r *Raster) Composite(dc uintptr, at Point, mask []byte, w, h int32, from, to Color) {
	n := int64(w) * int64(h)
	if dc == 0 || w <= 0 || h <= 0 || int64(len(mask)) < n {
		return
	}
	if !r.ensure(dc, w, h) {
		return
	}
	// 复用表面可能比补丁更宽：按表面步长写入，否则补丁行会错位。
	pixels := r.scratch.Pixels()
	stride := int(r.scratch.Width())
	painted := false
	for y := 0; y < int(h); y++ {
		color := from
		if from != to {
			color = Mix(from, to, float64(y)/float64(max(1, h-1)))
		}
		red, green, blue := uint32(color>>16)&255, uint32(color>>8)&255, uint32(color)&255
		row := y * stride
		source := y * int(w)
		for x := 0; x < int(w); x++ {
			coverage := mask[source+x]
			if coverage == 0 {
				pixels[row+x] = 0
				continue
			}
			painted = true
			alpha := uint32(coverage)
			pixels[row+x] = alpha<<24 | ((red*alpha+127)/255)<<16 | ((green*alpha+127)/255)<<8 | (blue*alpha+127)/255
		}
	}
	if !painted {
		return
	}
	r.scratch.Blend(dc, at, w, h)
}

// FillArea composites a vertical alpha gradient area under a curve
// into rect. tops[x] is the curve's top edge relative to rect.Top; negative
// means no fill for that column. Alpha starts at alphaTop on the curve and
// fades linearly to zero at rect.Bottom. Reuses this raster’s scratch DIB so
// repeated chart paints never allocate extra GDI handles.
func (r *Raster) FillArea(dc uintptr, rect Rect, color Color, alphaTop float64, tops []float32) {
	w, h := int(rect.Right-rect.Left), int(rect.Bottom-rect.Top)
	if dc == 0 || w <= 0 || h <= 0 || !(alphaTop > 0 && alphaTop <= 1) || len(tops) < w {
		return
	}
	if !r.ensure(dc, rect.Right-rect.Left, rect.Bottom-rect.Top) {
		return
	}
	pixels := r.scratch.Pixels()
	stride := int(r.scratch.Width())
	red, green, blue := uint32(color>>16)&255, uint32(color>>8)&255, uint32(color)&255
	painted := false
	for x := 0; x < w; x++ {
		top := tops[x]
		for y := 0; y < h; y++ {
			var alpha uint32
			if top >= 0 {
				fy := float64(y)
				ft := float64(top)
				if fy+1 > ft {
					coverage := min(1.0, fy+1-ft)
					frac := 1.0
					if bottom := float64(h - 1); bottom > ft {
						frac = max(0.0, min(1.0, (bottom-fy)/(bottom-ft)))
					}
					alpha = uint32(alphaTop*frac*coverage*255 + 0.5)
				}
			}
			if alpha == 0 {
				pixels[y*stride+x] = 0
				continue
			}
			painted = true
			pixels[y*stride+x] = alpha<<24 | ((red*alpha+127)/255)<<16 | ((green*alpha+127)/255)<<8 | (blue*alpha+127)/255
		}
	}
	if !painted {
		return
	}
	r.scratch.Blend(dc, Point{X: rect.Left, Y: rect.Top}, int32(w), int32(h))
}

// circleMask 生成圆形覆盖率掩码，返回掩码、边长与圆心到掩码左上角的偏移。
func (r *Raster) circleMask(radius int32, stroke float32) ([]uint8, int32, int32) {
	pad := int32(0)
	if stroke > 0 {
		pad = int32(math.Ceil(float64(stroke)/2)) + 1
	}
	offset := radius + pad + 1
	size := 2*offset + 1
	if !validMask(size, size) {
		return nil, 0, 0
	}
	key := maskKey{circle: true, dx: radius, stroke: stroke}
	if mask, ok := r.masks[key]; ok {
		return mask, size, offset
	}
	mask := make([]uint8, int(size)*int(size))
	center := float64(offset)
	half := float64(stroke) / 2
	for y := int32(0); y < size; y++ {
		dy := float64(y) + 0.5 - center
		row := y * size
		for x := int32(0); x < size; x++ {
			dx := float64(x) + 0.5 - center
			dist := math.Hypot(dx, dy) - float64(radius)
			if stroke > 0 {
				dist = math.Abs(dist) - half
			}
			mask[row+x] = Coverage(dist)
		}
	}
	r.store(key, mask)
	return mask, size, offset
}

// Circle draws a filled circle (stroke=0) or a centered outline.
func (r *Raster) Circle(dc uintptr, center Point, radius int32, color Color, stroke float32) {
	if dc == 0 || radius <= 0 || radius > 32768 || !(stroke >= 0 && stroke <= 32768) {
		return
	}
	mask, edge, offset := r.circleMask(radius, stroke)
	r.Composite(dc, Point{X: center.X - offset, Y: center.Y - offset}, mask, edge, edge, color, color)
}

// Line uses round caps and a stroke width in physical pixels.
func (r *Raster) Line(dc uintptr, from, to Point, color Color, width float32) {
	x1, y1, x2, y2 := from.X, from.Y, to.X, to.Y
	if dc == 0 {
		return
	}
	if width <= 0 {
		width = 1
	}
	if !(width <= 32768) || math.Abs(float64(x2)-float64(x1)) > maxMask || math.Abs(float64(y2)-float64(y1)) > maxMask {
		return
	}
	half := float64(width) / 2
	ax, ay := float64(x1)+0.5, float64(y1)+0.5
	bx, by := float64(x2)+0.5, float64(y2)+0.5
	pad := int32(math.Ceil(half)) + 1
	left := int32(math.Floor(math.Min(ax, bx))) - pad
	top := int32(math.Floor(math.Min(ay, by))) - pad
	w := int32(math.Ceil(math.Max(ax, bx))) + pad - left
	h := int32(math.Ceil(math.Max(ay, by))) + pad - top
	if !validMask(w, h) {
		return
	}
	key := maskKey{dx: x2 - x1, dy: y2 - y1, stroke: width}
	mask, ok := r.masks[key]
	if !ok {
		mask = make([]uint8, int(w)*int(h))
		dx, dy := bx-ax, by-ay
		lengthSquared := dx*dx + dy*dy
		for y := int32(0); y < h; y++ {
			py := float64(top+y) + 0.5
			row := y * w
			for x := int32(0); x < w; x++ {
				px := float64(left+x) + 0.5
				ratio := 0.0
				if lengthSquared > 0 {
					ratio = ((px-ax)*dx + (py-ay)*dy) / lengthSquared
					if ratio < 0 {
						ratio = 0
					} else if ratio > 1 {
						ratio = 1
					}
				}
				dist := math.Hypot(px-(ax+ratio*dx), py-(ay+ratio*dy)) - half
				mask[row+x] = Coverage(dist)
			}
		}
		r.store(key, mask)
	}
	r.Composite(dc, Point{X: left, Y: top}, mask, w, h, color, color)
}
