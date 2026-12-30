package widget

import (
	"math"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// Keep square masks within the 16 MiB raster budget, including on 386.
const maxMaskSide = 4096

const loadingFrame = 33 * time.Millisecond

func spinnerAt(f *host.Frame, r gfx.Rect, color gfx.Color, phase float64) {
	if f == nil || f.Raster == nil || f.DC == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	w, h := r.Right-r.Left, r.Bottom-r.Top
	side := min(w, h)
	if side < 4 || side > maxMaskSide {
		return
	}
	phase -= math.Floor(phase)
	ox, oy := r.Left+(w-side)/2, r.Top+(h-side)/2
	oxf, oyf := float64(ox), float64(oy)
	cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	orbit := float64(side) * 0.30
	dotR := math.Max(1, float64(side)*0.055)
	f.Raster.WithMask(side, side, func(mask []byte) {
		for i := 0; i < 8; i++ {
			ang := 2 * math.Pi * (phase + float64(i)/8)
			px := float64(cx) + math.Cos(ang)*orbit
			py := float64(cy) + math.Sin(ang)*orbit
			rad := dotR * (0.45 + 0.55*float64(i+1)/8)
			weight := 0.28 + 0.72*float64(i+1)/8
			x0, x1 := int32(math.Floor(px-rad-1-oxf)), int32(math.Ceil(px+rad+1-oxf))
			y0, y1 := int32(math.Floor(py-rad-1-oyf)), int32(math.Ceil(py+rad+1-oyf))
			x0, y0 = max(0, x0), max(0, y0)
			x1, y1 = min(side, x1), min(side, y1)
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					d := math.Hypot(float64(ox+x)+0.5-px, float64(oy+y)+0.5-py) - rad
					cov := uint8(float64(gfx.Coverage(d)) * weight)
					if i := int(y)*int(side) + int(x); cov > mask[i] {
						mask[i] = cov
					}
				}
			}
		}
		f.Raster.Composite(f.DC, gfx.Point{X: ox, Y: oy}, mask, side, side, color, color)
	})
}

// Spinner paints an antialiased rotating dot ring. It requests one ~30fps
// WakeAt only while actually drawn; no goroutine or ticker is created.
func Spinner(f *host.Frame, r gfx.Rect, color gfx.Color) {
	if f == nil {
		return
	}
	now := time.Now()
	phase := float64(now.UnixNano()%int64(time.Second)) / float64(time.Second)
	spinnerAt(f, r, color, phase)
	f.WakeAt(now.Add(loadingFrame))
}

func indeterminateAt(f *host.Frame, r gfx.Rect, phase float64) {
	if f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	c, px := f.Theme, f.Px
	radius := min(px(4), (r.Bottom-r.Top)/2)
	rounded(f, r, radius, c.Border)
	width := r.Right - r.Left
	segW := max(px(24), width/3)
	if segW > width {
		segW = width
	}
	phase = math.Mod(phase, 2)
	if phase < 0 {
		phase += 2
	}
	if phase > 1 {
		phase = 2 - phase
	}
	x := r.Left - segW + int32(math.Round(phase*float64(width+segW)))
	f.WithClip(r, func() {
		rounded(f, rect(x, r.Top, x+segW, r.Bottom), radius, c.Accent)
	})
}

// IndeterminateProgress paints a rounded track with a sliding accent segment
// clipped to the track and requests the next animation frame with WakeAt.
func IndeterminateProgress(f *host.Frame, r gfx.Rect) {
	if f == nil {
		return
	}
	now := time.Now()
	phase := float64(now.UnixNano()%int64(1200*time.Millisecond)) / float64(1200*time.Millisecond)
	indeterminateAt(f, r, phase)
	f.WakeAt(now.Add(loadingFrame))
}

// SkeletonRect paints a quiet low-contrast placeholder block.
func SkeletonRect(f *host.Frame, r gfx.Rect, radius int32) {
	if f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	rounded(f, r, radius, f.Theme.Border)
}

// SkeletonLines paints lines evenly over r; the final line is 65% wide.
func SkeletonLines(f *host.Frame, r gfx.Rect, lines int) {
	if f == nil || lines <= 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	gap := f.Px(8)
	h := (r.Bottom - r.Top - int32(lines-1)*gap) / int32(lines)
	if h <= 0 {
		gap = 0
		h = (r.Bottom - r.Top) / int32(lines)
	}
	if h <= 0 {
		return
	}
	radius := min(f.Px(4), h/2)
	for i := 0; i < lines; i++ {
		top := r.Top + int32(i)*(h+gap)
		right := r.Right
		if i == lines-1 {
			right = r.Left + (r.Right-r.Left)*65/100
		}
		SkeletonRect(f, rect(r.Left, top, right, top+h), radius)
	}
}
