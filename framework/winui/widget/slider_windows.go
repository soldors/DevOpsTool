package widget

import (
	"math"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// Slider is a continuous single-value control. Min/Max bound Value; Step of
// zero disables snapping and StepBy uses a unit step in that case.
type Slider struct {
	Min, Max, Step float64
	Value          float64
	Disabled       bool
	track          gfx.Rect
}

func (s *Slider) fraction() float64 {
	if s == nil || !(s.Max > s.Min) || math.IsNaN(s.Value) || math.IsInf(s.Value, 0) {
		return 0
	}
	return max(0, min(1, (s.Value-s.Min)/(s.Max-s.Min)))
}

func (s *Slider) snap(v float64) float64 {
	step := math.Abs(s.Step)
	if step == 0 || math.IsNaN(step) || math.IsInf(step, 0) {
		return v
	}
	return s.Min + math.Round((v-s.Min)/step)*step
}

// Draw paints the rounded track, filled progress and antialiased knob. A
// non-disabled slider registers a hit cell and hand cursor.
func (s *Slider) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect) host.State {
	if f == nil || s == nil || r.Right <= r.Left || r.Bottom <= r.Top || !(s.Max > s.Min) {
		return host.State{}
	}
	c := f.Theme
	h := r.Bottom - r.Top
	radius := min(f.Px(8), max(f.Px(4), h/2))
	left, right := r.Left+radius, r.Right-radius
	if right < left {
		left, right = r.Left, r.Right
	}
	trackH := max(f.Px(4), min(f.Px(7), h/2))
	cy := (r.Top + r.Bottom) / 2
	s.track = rect(left, cy-trackH/2, right, cy+trackH/2)
	var st host.State
	if !s.Disabled {
		st = f.Hit(id, cmd, r)
		f.Cursor(r, host.CursorHand)
	}
	trackColor, fillColor, knobColor := c.BorderStrong, c.Accent, c.Accent
	if s.Disabled {
		trackColor, fillColor, knobColor = c.DisabledText, c.DisabledText, c.DisabledText
	}
	rounded(f, s.track, trackH/2, trackColor)
	frac := s.fraction()
	knobX := left + int32(math.Round(frac*float64(right-left)))
	if knobX > left {
		rounded(f, rect(left, s.track.Top, knobX, s.track.Bottom), trackH/2, fillColor)
	}
	center := gfx.Point{X: knobX, Y: cy}
	if !s.Disabled && (st.Hovered || st.Focused) {
		f.Raster.Circle(f.DC, center, radius+f.Px(2), c.AccentSoft, 0)
	}
	f.Raster.Circle(f.DC, center, radius, knobColor, 0)
	return st
}

// Drag maps a client x coordinate to the track range, snaps to Step and
// clamps to [Min, Max]. It reports whether Value changed.
func (s *Slider) Drag(x int32, start bool) bool {
	if s == nil || s.Disabled || !(s.Max > s.Min) || s.track.Right <= s.track.Left {
		return false
	}
	frac := min(1, max(0, float64(x-s.track.Left)/float64(s.track.Right-s.track.Left)))
	v := s.snap(s.Min + frac*(s.Max-s.Min))
	if v < s.Min {
		v = s.Min
	}
	if v > s.Max {
		v = s.Max
	}
	if v == s.Value {
		return false
	}
	s.Value = v
	return true
}

// StepBy moves Value by delta steps, clamped to the bounds.
func (s *Slider) StepBy(delta int) bool {
	if s == nil || s.Disabled || delta == 0 || !(s.Max > s.Min) {
		return false
	}
	step := math.Abs(s.Step)
	if step == 0 || math.IsNaN(step) || math.IsInf(step, 0) {
		step = 1
	}
	v := s.Value + float64(delta)*step
	if v < s.Min {
		v = s.Min
	}
	if v > s.Max {
		v = s.Max
	}
	if v == s.Value {
		return false
	}
	s.Value = v
	return true
}
