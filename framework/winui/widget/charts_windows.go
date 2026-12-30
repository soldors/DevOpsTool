package widget

import (
	"fmt"
	"math"
	"strconv"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

type BarItem struct {
	Label string
	Value float64
	Tone  Tone
}

type BarChart struct {
	Items      []BarItem
	Horizontal bool
	Max        float64
}

func chartValue(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "-"
	}
	if math.Abs(v) >= 1000 {
		return fmt.Sprintf("%.0f", v)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func barFraction(v, max float64) float64 {
	if math.IsNaN(v) || v <= 0 || max <= 0 || math.IsNaN(max) || math.IsInf(max, 0) {
		return 0
	}
	return min(1, v/max)
}

func (b *BarChart) axisMax() float64 {
	if b.Max > 0 && !math.IsNaN(b.Max) && !math.IsInf(b.Max, 0) {
		return b.Max
	}
	peak := 0.0
	for _, it := range b.Items {
		if !math.IsNaN(it.Value) && !math.IsInf(it.Value, 0) && it.Value > peak {
			peak = it.Value
		}
	}
	if peak <= 0 {
		return 1
	}
	return peak
}

func topRoundedBar(f *host.Frame, r gfx.Rect, color gfx.Color) {
	rad := min(f.Px(5), min(r.Right-r.Left, r.Bottom-r.Top)/2)
	if rad <= 0 {
		f.Fill(r, color)
		return
	}
	rounded(f, r, rad, color)
	if r.Bottom-r.Top > rad {
		f.Fill(rect(r.Left, r.Bottom-rad, r.Right, r.Bottom), color)
	}
}

func chartTip(f *host.Frame, r gfx.Rect, text string) {
	if text == "" {
		return
	}
	w, _ := f.Fonts.Font(gfx.FontSub).MeasureText(f.DC, text)
	w += f.Px(12)
	x := max(r.Left, r.Right-w)
	tip := rect(x, r.Top, x+w, r.Top+f.Px(20))
	Panel(f, tip, f.Px(4), f.Theme.BorderStrong, f.Theme.Panel)
	f.Text(inset(tip, f.Px(2)), gfx.FontSub, f.Theme.Text, text, gfx.AlignCenter)
}

func (b *BarChart) Draw(f *host.Frame, r gfx.Rect) {
	if b == nil || f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	c, px := f.Theme, f.Px
	if len(b.Items) == 0 {
		f.Text(r, gfx.FontBody, c.Muted, "暂无数据", gfx.AlignCenter)
		return
	}
	axisMax := b.axisMax()
	hot := -1
	if b.Horizontal {
		hot = b.drawHorizontal(f, r, axisMax)
	} else {
		hot = b.drawVertical(f, r, axisMax)
	}
	if hot >= 0 && hot < len(b.Items) {
		it := b.Items[hot]
		chartTip(f, rect(r.Left, r.Top, r.Right, r.Top+px(1)), fmt.Sprintf("%s  %s", it.Label, chartValue(it.Value)))
	}
}

func (b *BarChart) drawVertical(f *host.Frame, r gfx.Rect, axisMax float64) int {
	c, px := f.Theme, f.Px
	plot := rect(r.Left+px(34), r.Top+px(20), r.Right-px(2), r.Bottom-px(22))
	if plot.Right <= plot.Left || plot.Bottom <= plot.Top {
		return -1
	}
	for i := 0; i <= 4; i++ {
		v := axisMax * float64(i) / 4
		y := plot.Bottom - int32(math.Round(float64(plot.Bottom-plot.Top)*float64(i)/4))
		f.Fill(rect(plot.Left, y, plot.Right, y+1), c.Border)
		f.Text(rect(r.Left, y-px(9), plot.Left-px(4), y+px(9)), gfx.FontSub, c.Muted, chartValue(v), gfx.AlignRight)
	}
	n := len(b.Items)
	slot := float64(plot.Right-plot.Left) / float64(n)
	hot := -1
	if f.Inside {
		for i := range b.Items {
			x0 := plot.Left + int32(math.Round(slot*float64(i)))
			x1 := plot.Left + int32(math.Round(slot*float64(i+1)))
			if pointIn(rect(x0, plot.Top, x1, plot.Bottom), f.Pointer) {
				hot = i
				break
			}
		}
	}
	for i, it := range b.Items {
		x0 := plot.Left + int32(math.Round(slot*float64(i)))
		x1 := plot.Left + int32(math.Round(slot*float64(i+1)))
		margin := int32(math.Min(float64(px(8)), slot*0.18))
		barW := max(1, x1-x0-2*margin)
		center := (x0 + x1) / 2
		frac := barFraction(it.Value, axisMax)
		top := plot.Bottom - int32(math.Round(frac*float64(plot.Bottom-plot.Top)))
		bar := rect(center-barW/2, top, center+barW/2, plot.Bottom)
		col := toneDotColor(c, it.Tone)
		if i == hot {
			col = gfx.Mix(col, c.Text, 0.18)
			Panel(f, bar, min(px(5), barW/2), c.Accent, col)
		} else {
			topRoundedBar(f, bar, col)
		}
		if frac > 0 {
			f.Text(rect(center-barW/2, top-px(16), center+barW/2, top), gfx.FontSub, c.Text, chartValue(it.Value), gfx.AlignCenter)
		}
		f.Text(rect(x0+px(2), plot.Bottom+px(3), x1-px(2), r.Bottom), gfx.FontSub, c.Muted, it.Label, gfx.AlignCenter)
	}
	return hot
}

func (b *BarChart) drawHorizontal(f *host.Frame, r gfx.Rect, axisMax float64) int {
	c, px := f.Theme, f.Px
	plot := rect(r.Left+px(72), r.Top+px(4), r.Right-px(8), r.Bottom-px(22))
	if plot.Right <= plot.Left || plot.Bottom <= plot.Top {
		return -1
	}
	for i := 0; i <= 4; i++ {
		v := axisMax * float64(i) / 4
		x := plot.Left + int32(math.Round(float64(plot.Right-plot.Left)*float64(i)/4))
		f.Fill(rect(x, plot.Top, x+1, plot.Bottom), c.Border)
		f.Text(rect(x-px(20), plot.Bottom+px(2), x+px(20), r.Bottom), gfx.FontSub, c.Muted, chartValue(v), gfx.AlignCenter)
	}
	n := len(b.Items)
	slot := float64(plot.Bottom-plot.Top) / float64(n)
	hot := -1
	if f.Inside {
		for i := range b.Items {
			y0 := plot.Top + int32(math.Round(slot*float64(i)))
			y1 := plot.Top + int32(math.Round(slot*float64(i+1)))
			if pointIn(rect(plot.Left, y0, plot.Right, y1), f.Pointer) {
				hot = i
				break
			}
		}
	}
	for i, it := range b.Items {
		y0 := plot.Top + int32(math.Round(slot*float64(i)))
		y1 := plot.Top + int32(math.Round(slot*float64(i+1)))
		margin := int32(math.Min(float64(px(4)), slot*0.18))
		barH := max(1, y1-y0-2*margin)
		center := (y0 + y1) / 2
		frac := barFraction(it.Value, axisMax)
		right := plot.Left + int32(math.Round(frac*float64(plot.Right-plot.Left)))
		bar := rect(plot.Left, center-barH/2, right, center+barH/2)
		col := toneDotColor(c, it.Tone)
		if i == hot {
			col = gfx.Mix(col, c.Text, 0.18)
			Panel(f, bar, min(px(4), barH/2), c.Accent, col)
		} else {
			rounded(f, bar, min(px(4), barH/2), col)
		}
		f.Text(rect(r.Left, center-px(10), plot.Left-px(4), center+px(10)), gfx.FontSub, c.Muted, it.Label, gfx.AlignRight)
		vt := chartValue(it.Value)
		vw, _ := f.Fonts.Font(gfx.FontSub).MeasureText(f.DC, vt)
		if right+px(4)+vw <= plot.Right {
			f.Text(rect(right+px(4), center-px(10), right+px(4)+vw+px(2), center+px(10)), gfx.FontSub, c.Text, vt, gfx.AlignLeft)
		} else if right-px(4)-vw >= plot.Left {
			f.Text(rect(right-px(4)-vw, center-px(10), right-px(4), center+px(10)), gfx.FontSub, c.PrimaryText, vt, gfx.AlignLeft)
		}
	}
	return hot
}

func gaugeMaskSide(rad, thick float64) int32 {
	side := int32(math.Ceil(2*(rad+thick/2) + 3))
	if side <= 0 || side > maxMaskSide {
		return 0
	}
	return side
}

func fillGaugeMask(mask []byte, side int32, cx, cy, rad, thick, fraction float64) (left, top int32) {
	left = int32(math.Round(cx - float64(side)/2))
	top = int32(math.Round(cy - float64(side)/2))
	sweep := fraction * 2 * math.Pi
	for y := int32(0); y < side; y++ {
		py := float64(top+y) + 0.5
		for x := int32(0); x < side; x++ {
			px := float64(left+x) + 0.5
			dx, dy := px-cx, py-cy
			d := math.Hypot(dx, dy)
			cov := gfx.Coverage(math.Abs(d-rad) - thick/2)
			if cov == 0 {
				continue
			}
			if fraction < 1 {
				ang := math.Atan2(dx, -dy)
				if ang < 0 {
					ang += 2 * math.Pi
				}
				ac := gfx.Coverage((ang - sweep) * d)
				if ac == 0 {
					continue
				}
				cov = uint8(uint32(cov) * uint32(ac) / 255)
			}
			mask[int(y)*int(side)+int(x)] = cov
		}
	}
	return left, top
}

func gaugeMask(cx, cy, rad, thick, fraction float64) ([]uint8, int32, int32) {
	side := gaugeMaskSide(rad, thick)
	if side == 0 {
		return nil, 0, 0
	}
	mask := make([]uint8, int(side)*int(side))
	left, top := fillGaugeMask(mask, side, cx, cy, rad, thick, fraction)
	_ = top
	return mask, side, left
}

func GaugeRing(f *host.Frame, r gfx.Rect, fraction float64, centerLabel, subLabel string, tone Tone) {
	if f == nil || f.Raster == nil || f.DC == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	if math.IsNaN(fraction) || fraction <= 0 {
		fraction = 0
	} else if fraction > 1 {
		fraction = 1
	}
	c, px := f.Theme, f.Px
	minDim := min(r.Right-r.Left, r.Bottom-r.Top)
	cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	radI := int32(math.Round(float64(minDim) * 0.38))
	thickI := int32(math.Round(max(float64(px(7)), min(float64(px(16)), float64(minDim)*0.10))))
	if radI <= 0 || thickI <= 0 {
		return
	}
	center := gfx.Point{X: cx, Y: cy}
	f.Raster.Circle(f.DC, center, radI, c.Border, float32(thickI))
	if fraction > 0 {
		if side := gaugeMaskSide(float64(radI), float64(thickI)); side > 0 {
			col := toneDotColor(c, tone)
			f.Raster.WithMask(side, side, func(mask []byte) {
				left, top := fillGaugeMask(mask, side, float64(cx), float64(cy), float64(radI), float64(thickI), fraction)
				f.Raster.Composite(f.DC, gfx.Point{X: left, Y: top}, mask, side, side, col, col)
			})
		}
	}
	label := centerLabel
	if label == "" {
		label = fmt.Sprintf("%.0f%%", fraction*100)
	}
	f.Text(rect(cx-radI, cy-radI/2-px(7), cx+radI, cy+radI/4), gfx.FontBodyBold, c.Text, label, gfx.AlignCenter)
	if subLabel != "" {
		f.Text(rect(cx-radI, cy+radI/4, cx+radI, cy+radI/2+px(7)), gfx.FontSub, c.Muted, subLabel, gfx.AlignCenter)
	}
}
