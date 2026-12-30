package gfx

import (
	"math"
	"time"

	"github.com/soldors/winui/internal/win32"
)

// Raster owns its offscreen DIB and shape cache on one UI thread. A window
// can discard it at any time. The zero value is ready for use.
type Raster struct {
	scratch   *Surface
	masks     map[maskKey][]byte
	tempMask  []byte
	tempBusy  bool
	smallUses int
	lastLarge time.Time
	budget    int64
}

func (r *Raster) Close() {
	if r == nil {
		return
	}
	r.scratch.Close()
	*r = Raster{}
}

// maxMask is the hard pixel limit for one scratch allocation (64 MiB BGRA).
// Tests may lower Raster.budget to exercise the same checks cheaply.
const maxMask = 16 << 20

const (
	// A scratch larger than a request by at least this factor is a candidate
	// for shrinking after scratchShrinkAfter consecutive small uses.
	smallPatchPixels   = 16 * 1024 // at most 64 KiB of BGRA
	scratchShrinkSlack = 4
	scratchShrinkAfter = 16
	// Window-local reusable masks are capped to keep a pathological view from
	// pinning an unbounded per-window buffer. Larger temporary masks still
	// work but fall back to a scoped allocation.
	maxReusableMask = 1 << 20
)

func (r *Raster) pixelBudget() int64 {
	if r != nil && r.budget > 0 {
		return r.budget
	}
	return maxMask
}

func validMaskWithin(w, h int32, budget int64) bool {
	return w > 0 && h > 0 && int64(w)*int64(h) <= budget
}

func validMask(w, h int32) bool { return validMaskWithin(w, h, maxMask) }

func (r *Raster) ensure(dc uintptr, w, h int32) bool {
	if !validMaskWithin(w, h, r.pixelBudget()) {
		return false
	}
	need := int64(w) * int64(h)
	if s := r.scratch; s != nil {
		current := int64(s.Width()) * int64(s.Height())
		if s.Width() >= w && s.Height() >= h {
			// Keep small patches hot. After a shrink, mixed workloads
			// (e.g. a chart followed by many tiny glyphs every frame) must
			// stay small for a while before shrinking again.
			if current > smallPatchPixels && current >= need*scratchShrinkSlack {
				if r.smallUses < scratchShrinkAfter {
					r.smallUses++
				}
				if r.smallUses >= scratchShrinkAfter && (r.lastLarge.IsZero() || time.Since(r.lastLarge) >= 250*time.Millisecond) {
					r.lastLarge = time.Now()
					r.smallUses = 0
					if next := NewDIB(dc, w, h); next != nil {
						r.scratch.Close()
						r.scratch = next
					} // A failed optional shrink must not drop this draw.
				}
			} else {
				if r.smallUses != 0 && !r.lastLarge.IsZero() {
					r.lastLarge = time.Now()
				}
				r.smallUses = 0
			}
			return true
		}
		// Small horizontal and vertical icons often alternate. Only merge
		// dimensions within a fixed small-patch budget, never at chart scale.
		mw, mh := max(w, s.Width()), max(h, s.Height())
		if validMaskWithin(mw, mh, min(smallPatchPixels, r.pixelBudget())) {
			w, h = mw, mh
		}
		r.smallUses = 0
	}
	next := NewDIB(dc, w, h)
	if next == nil {
		return false
	}
	r.scratch.Close()
	r.scratch = next
	return true
}

// WithMask runs draw with a scoped reusable coverage buffer of w*h bytes.
// The buffer is window-local, cleared before draw and valid only until draw
// returns. A nested call receives a private buffer so it cannot alias the
// outer mask. Requests beyond maxReusableMask also use a transient buffer.
func (r *Raster) WithMask(w, h int32, draw func([]byte)) bool {
	if r == nil || draw == nil || !validMask(w, h) {
		return false
	}
	n := int(w) * int(h)
	if r.tempBusy || n > maxReusableMask {
		buf := make([]byte, n)
		draw(buf)
		return true
	}
	if cap(r.tempMask) < n {
		r.tempMask = make([]byte, n)
	}
	buf := r.tempMask[:n:n]
	clear(buf)
	r.tempBusy = true
	defer func() { r.tempBusy = false }()
	draw(buf)
	return true
}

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
	tileW, tileH := tileDims(w, h, r.pixelBudget())
	if tileW <= 0 || tileH <= 0 {
		return
	}
	for y0 := int32(0); y0 < h; {
		y1 := y0 + min(h-y0, tileH)
		for x0 := int32(0); x0 < w; {
			x1 := x0 + min(w-x0, tileW)
			cw, ch := x1-x0, y1-y0
			if !r.ensure(dc, cw, ch) {
				return
			}
			// 复用表面可能比补丁更宽：按表面步长写入，否则补丁行会错位。
			pixels := r.scratch.Pixels()
			stride := int(r.scratch.Width())
			painted := false
			for yy := int32(0); yy < ch; yy++ {
				y := int64(y0) + int64(yy)
				color := from
				if from != to {
					color = Mix(from, to, float64(y)/float64(max(1, h-1)))
				}
				red, green, blue := uint32(color>>16)&255, uint32(color>>8)&255, uint32(color)&255
				row := int(yy) * stride
				source := y*int64(w) + int64(x0)
				for xx := int32(0); xx < cw; xx++ {
					coverage := mask[source+int64(xx)]
					if coverage == 0 {
						pixels[row+int(xx)] = 0
						continue
					}
					painted = true
					alpha := uint32(coverage)
					pixels[row+int(xx)] = alpha<<24 | ((red*alpha+127)/255)<<16 | ((green*alpha+127)/255)<<8 | (blue*alpha+127)/255
				}
			}
			if painted {
				r.scratch.Blend(dc, Point{X: at.X + x0, Y: at.Y + y0}, cw, ch)
			}
			x0 = x1
		}
		y0 = y1
	}
}

func tileDims(w, h int32, budget int64) (int32, int32) {
	if w <= 0 || h <= 0 || budget <= 0 {
		return 0, 0
	}
	tileW := w
	if int64(tileW) > budget {
		tileW = int32(budget)
	}
	tileH := int32(budget / int64(tileW))
	if tileH < 1 {
		return 0, 0
	}
	if tileH > h {
		tileH = h
	}
	return tileW, tileH
}

// FillAlpha blends one solid color into rect with an 8-bit source opacity.
// Opaque fills take the regular zero-overhead path; partial fills use one
// premultiplied scratch pixel stretched by AlphaBlend, so no per-pixel loop
// or extra GDI object is needed regardless of the rectangle's area.
func (r *Raster) FillAlpha(dc uintptr, rect Rect, color Color, alpha uint8) {
	if dc == 0 || alpha == 0 || rect.Right <= rect.Left || rect.Bottom <= rect.Top {
		return
	}
	if int64(rect.Right)-int64(rect.Left) > math.MaxInt32 || int64(rect.Bottom)-int64(rect.Top) > math.MaxInt32 {
		return
	}
	if alpha == 255 {
		win32.Fill(dc, rect, color.ColorRef())
		return
	}
	if !r.ensure(dc, 1, 1) {
		return
	}
	red, green, blue := uint32(color>>16)&255, uint32(color>>8)&255, uint32(color)&255
	a := uint32(alpha)
	r.scratch.Pixels()[0] = a<<24 | ((red*a+127)/255)<<16 | ((green*a+127)/255)<<8 | (blue*a+127)/255
	win32.BlendStretch(r.scratch, dc, rect, 1, 1)
	win32.Flush()
}

// RoundedAlpha blends a rounded rectangle at one opacity. Its geometry is
// partitioned into four antialiased corner squares and up to three disjoint
// interior strips. No pixel is blended twice, so partial opacity cannot form a
// darker cross at the corner seams. The corner mask uses the same SDF as
// RoundedRectDistance and scales its coverage by alpha before one composite.
func (r *Raster) RoundedAlpha(dc uintptr, rect Rect, radius int32, color Color, alpha uint8) {
	if dc == 0 || alpha == 0 || rect.Right <= rect.Left || rect.Bottom <= rect.Top {
		return
	}
	w64, h64 := int64(rect.Right)-int64(rect.Left), int64(rect.Bottom)-int64(rect.Top)
	if w64 <= 0 || h64 <= 0 || w64 > math.MaxInt32 || h64 > math.MaxInt32 {
		return
	}
	w, h := int32(w64), int32(h64)
	radius = min(radius, w/2, h/2)
	if radius <= 0 {
		r.FillAlpha(dc, rect, color, alpha)
		return
	}
	if !validMask(radius, radius) {
		// Avoid an unbounded temporary mask on degenerate huge radii.
		return
	}
	l, t, x, y := rect.Left+radius, rect.Top+radius, rect.Right-radius, rect.Bottom-radius
	corners := [4]Rect{
		{Left: rect.Left, Top: rect.Top, Right: l, Bottom: t},
		{Left: x, Top: rect.Top, Right: rect.Right, Bottom: t},
		{Left: rect.Left, Top: y, Right: l, Bottom: rect.Bottom},
		{Left: x, Top: y, Right: rect.Right, Bottom: rect.Bottom},
	}
	r.WithMask(radius, radius, func(mask []byte) {
		for _, corner := range corners {
			for row := int32(0); row < radius; row++ {
				for col := int32(0); col < radius; col++ {
					dist := RoundedRectDistance(rect, float64(corner.Left+col)+0.5, float64(corner.Top+row)+0.5, radius)
					cov := uint32(Coverage(dist))
					mask[int(row)*int(radius)+int(col)] = byte((cov*uint32(alpha) + 127) / 255)
				}
			}
			r.Composite(dc, Point{X: corner.Left, Y: corner.Top}, mask, radius, radius, color, color)
		}
	})
	if x > l {
		r.FillAlpha(dc, Rect{Left: l, Top: rect.Top, Right: x, Bottom: t}, color, alpha)
		r.FillAlpha(dc, Rect{Left: l, Top: y, Right: x, Bottom: rect.Bottom}, color, alpha)
	}
	if y > t {
		r.FillAlpha(dc, Rect{Left: rect.Left, Top: t, Right: rect.Right, Bottom: y}, color, alpha)
	}
}

// FillArea composites a vertical alpha gradient area under a curve
// into rect. tops[x] is the curve's top edge relative to rect.Top; negative
// means no fill for that column. Alpha starts at alphaTop on the curve and
// fades linearly to zero at rect.Bottom. Reuses this raster’s scratch DIB so
// repeated chart paints never allocate extra GDI handles.
func (r *Raster) FillArea(dc uintptr, rect Rect, color Color, alphaTop float64, tops []float32) {
	w64, h64 := int64(rect.Right)-int64(rect.Left), int64(rect.Bottom)-int64(rect.Top)
	if dc == 0 || w64 <= 0 || h64 <= 0 || w64 > math.MaxInt32 || h64 > math.MaxInt32 ||
		!(alphaTop > 0 && alphaTop <= 1) || int64(len(tops)) < w64 {
		return
	}
	w, h := int32(w64), int32(h64)
	tileW, tileH := tileDims(w, h, r.pixelBudget())
	if tileW <= 0 || tileH <= 0 {
		return
	}
	red, green, blue := uint32(color>>16)&255, uint32(color>>8)&255, uint32(color)&255
	for y0 := int32(0); y0 < h; {
		y1 := y0 + min(h-y0, tileH)
		for x0 := int32(0); x0 < w; {
			x1 := x0 + min(w-x0, tileW)
			cw, ch := x1-x0, y1-y0
			if !r.ensure(dc, cw, ch) {
				return
			}
			pixels := r.scratch.Pixels()
			stride := int(r.scratch.Width())
			painted := false
			for xx := int32(0); xx < cw; xx++ {
				top := tops[int64(x0)+int64(xx)]
				for yy := int32(0); yy < ch; yy++ {
					var alpha uint32
					if top >= 0 {
						fy := float64(int64(y0) + int64(yy))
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
					index := int(yy)*stride + int(xx)
					if alpha == 0 {
						pixels[index] = 0
						continue
					}
					painted = true
					pixels[index] = alpha<<24 | ((red*alpha+127)/255)<<16 | ((green*alpha+127)/255)<<8 | (blue*alpha+127)/255
				}
			}
			if painted {
				r.scratch.Blend(dc, Point{X: rect.Left + x0, Y: rect.Top + y0}, cw, ch)
			}
			x0 = x1
		}
		y0 = y1
	}
}

func circleGeometry(radius int32, stroke float32) (size, offset int32) {
	pad := int32(0)
	if stroke > 0 {
		pad = int32(math.Ceil(float64(stroke)/2)) + 1
	}
	offset = radius + pad + 1
	size = 2*offset + 1
	if !validMask(size, size) {
		return 0, 0
	}
	return size, offset
}

func fillCircleMask(mask []byte, size, offset int32, radius int32, stroke float32) {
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
}

// circleMask 生成圆形覆盖率掩码，返回掩码、边长与圆心到掩码左上角的偏移。
func (r *Raster) circleMask(radius int32, stroke float32) ([]uint8, int32, int32) {
	size, offset := circleGeometry(radius, stroke)
	if size == 0 {
		return nil, 0, 0
	}
	key := maskKey{circle: true, dx: radius, stroke: stroke}
	if mask, ok := r.masks[key]; ok {
		return mask, size, offset
	}
	mask := make([]uint8, int(size)*int(size))
	fillCircleMask(mask, size, offset, radius, stroke)
	r.store(key, mask)
	return mask, size, offset
}

// Circle draws a filled circle (stroke=0) or a centered outline.
func (r *Raster) Circle(dc uintptr, center Point, radius int32, color Color, stroke float32) {
	if dc == 0 || radius <= 0 || radius > 32768 || !(stroke >= 0 && stroke <= 32768) {
		return
	}
	size, offset := circleGeometry(radius, stroke)
	if size == 0 {
		return
	}
	key := maskKey{circle: true, dx: radius, stroke: stroke}
	if mask, ok := r.masks[key]; ok {
		r.Composite(dc, Point{X: center.X - offset, Y: center.Y - offset}, mask, size, size, color, color)
		return
	}
	if int64(size)*int64(size) <= 16*1024 {
		mask, _, _ := r.circleMask(radius, stroke)
		if mask != nil {
			r.Composite(dc, Point{X: center.X - offset, Y: center.Y - offset}, mask, size, size, color, color)
		}
		return
	}
	r.WithMask(size, size, func(mask []byte) {
		fillCircleMask(mask, size, offset, radius, stroke)
		r.Composite(dc, Point{X: center.X - offset, Y: center.Y - offset}, mask, size, size, color, color)
	})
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
