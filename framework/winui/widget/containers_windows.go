package widget

import (
	"strconv"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

type StepState uint8

const (
	StepPending StepState = iota
	StepActive
	StepDone
	StepError
)

type Step struct {
	Title, Subtitle string
	State           StepState
	Command         host.CommandID
}

// Stepper paints a horizontal sequence of steps. A completed step with a
// non-zero Command becomes a click-back hit with that Command.
type Stepper struct {
	Steps []Step
}

func (s *Stepper) Draw(f *host.Frame, id host.WidgetID, r gfx.Rect) {
	if s == nil || f == nil || len(s.Steps) == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	c, px := f.Theme, f.Px
	n := int32(len(s.Steps))
	width := r.Right - r.Left
	colW := width / n
	rad := min(px(13), colW/3, max(1, (r.Bottom-r.Top)/5))
	if colW <= 0 || rad <= 0 {
		return
	}
	cy := r.Top + rad
	centers := make([]gfx.Point, n)
	for i := range centers {
		centers[i] = gfx.Point{X: r.Left + colW*int32(i) + colW/2, Y: cy}
	}
	for i := int32(0); i+1 < n; i++ {
		x1, x2 := centers[i].X+rad+px(4), centers[i+1].X-rad-px(4)
		if x2 <= x1 {
			continue
		}
		line := c.Border
		if s.Steps[i].State == StepDone {
			line = c.Success
		}
		f.Fill(rect(x1, cy-max(1, px(1)), x2, cy+max(1, px(1))), line)
	}
	for i := range s.Steps {
		st := s.Steps[i]
		x0, x1 := r.Left+colW*int32(i), r.Left+colW*int32(i+1)
		center := centers[i]
		if st.State == StepDone && st.Command != 0 {
			stepR := rect(x0, r.Top, x1, r.Bottom)
			f.Hit(host.HashID(id, uint64(st.Command)), st.Command, stepR)
			f.Cursor(stepR, host.CursorHand)
		}
		var ink gfx.Color
		switch st.State {
		case StepActive:
			f.Raster.Circle(f.DC, center, rad+px(2), c.AccentSoft, 0)
			ink = c.PrimaryText
		case StepDone:
			ink = c.PrimaryText
		case StepError:
			ink = c.PrimaryText
		default:
			ink = c.Muted
		}
		switch {
		case st.State == StepDone:
			f.Raster.Circle(f.DC, center, rad, c.Success, 0)
			d := max(2, rad*3/5)
			f.Raster.Glyph(f.DC, rect(center.X-d, center.Y-d, center.X+d, center.Y+d), gfx.GlyphCheck, ink)
		case st.State == StepError:
			f.Raster.Circle(f.DC, center, rad, c.Danger, 0)
			d := max(2, rad*3/5)
			f.Raster.Glyph(f.DC, rect(center.X-d, center.Y-d, center.X+d, center.Y+d), gfx.GlyphClose, ink)
		case st.State == StepActive:
			f.Raster.Circle(f.DC, center, rad, c.Primary, 0)
			f.Text(rect(center.X-rad, center.Y-rad, center.X+rad, center.Y+rad), gfx.FontSub, ink, strconv.Itoa(i+1), gfx.AlignCenter)
		default:
			f.Raster.Circle(f.DC, center, rad, c.BorderStrong, float32(max(1, px(1))))
			f.Text(rect(center.X-rad, center.Y-rad, center.X+rad, center.Y+rad), gfx.FontSub, ink, strconv.Itoa(i+1), gfx.AlignCenter)
		}
		top := center.Y + rad + px(8)
		titleInk := c.Text
		role := gfx.FontBody
		if st.State == StepPending {
			titleInk = c.Muted
		}
		if st.State == StepActive {
			role = gfx.FontBodyBold
		}
		f.Text(rect(x0+px(4), top, x1-px(4), top+px(20)), role, titleInk, st.Title, gfx.AlignCenter)
		if st.Subtitle != "" {
			f.Text(rect(x0+px(4), top+px(19), x1-px(4), top+px(37)), gfx.FontSub, c.Muted, st.Subtitle, gfx.AlignCenter)
		}
	}
}

// Card paints a bordered surface with an optional title header and returns
// the inset body rectangle for callers to lay controls in. headerAction is
// called with a right-aligned slot in the title bar when non-nil.
func Card(f *host.Frame, r gfx.Rect, title, subtitle string, headerAction func(slot gfx.Rect)) gfx.Rect {
	if f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return gfx.Rect{}
	}
	c, px := f.Theme, f.Px
	Panel(f, r, px(8), c.CardBorder, c.CardSurface)
	if title == "" && subtitle == "" && headerAction == nil {
		return inset(r, px(12))
	}
	top := r.Top + px(12)
	right := r.Right - px(16)
	if headerAction != nil {
		slot := rect(right-px(136), r.Top+px(10), right, r.Top+px(40))
		headerAction(slot)
		right = slot.Left - px(8)
		if right < r.Left+px(16) {
			right = r.Left + px(16)
		}
	}
	f.Text(rect(r.Left+px(16), top, right, top+px(22)), gfx.FontBodyBold, c.Text, title, gfx.AlignLeft)
	bottom := top + px(22)
	if subtitle != "" {
		f.Text(rect(r.Left+px(16), bottom, right, bottom+px(18)), gfx.FontSub, c.Muted, subtitle, gfx.AlignLeft)
		bottom += px(18)
	}
	sep := bottom + px(10)
	if sep >= r.Bottom {
		return gfx.Rect{}
	}
	f.Fill(rect(r.Left+px(16), sep, r.Right-px(16), sep+1), c.Border)
	body := rect(r.Left+px(16), sep+px(12), r.Right-px(16), r.Bottom-px(14))
	if body.Right <= body.Left || body.Bottom <= body.Top {
		return gfx.Rect{}
	}
	return body
}
