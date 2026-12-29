package widget

import (
	"slices"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

type sliderTestView struct {
	s            Slider
	sec          Section
	sliderState  host.State
	sectionState host.State
	sectionRect  gfx.Rect
}

func (v *sliderTestView) Draw(f *host.Frame) {
	r := rect(f.Px(20), f.Bounds.Top+f.Px(20), f.Bounds.Right-f.Px(20), f.Bounds.Top+f.Px(62))
	v.sliderState = v.s.Draw(f, f.ID(1), 1, r)
	sr := rect(f.Px(20), f.Bounds.Top+f.Px(80), f.Bounds.Right-f.Px(20), f.Bounds.Top+f.Px(114))
	v.sectionRect = sr
	v.sectionState = SectionHeader(f, f.ID(2), v.sec, sr)
}
func (v *sliderTestView) Activate(_ *host.Window, _ host.WidgetID, cmd host.CommandID) {
	if cmd == v.sec.Command {
		v.sec.Expanded = !v.sec.Expanded
	}
}

func TestSliderDragAndStep(t *testing.T) {
	v := &sliderTestView{
		s:   Slider{Min: 0, Max: 100, Step: 5, Value: 0},
		sec: Section{Command: 10, Title: "高级设置", Summary: "3 项", Expanded: false},
	}
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 420, Height: 300}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		s := &v.s
		h := win32.Active()
		if h == 0 {
			t.Fatal("missing active window")
		}
		if s.track.Right <= s.track.Left {
			t.Fatalf("empty slider track: %+v", s.track)
		}
		if !s.Drag(s.track.Right, false) || s.Value != 100 {
			t.Fatalf("right endpoint: %v %v", s.Value, s.Drag(s.track.Right, false))
		}
		mid := s.track.Left + (s.track.Right-s.track.Left)/2
		if !s.Drag(mid, true) || s.Value != 50 {
			t.Fatalf("midpoint: %v", s.Value)
		}
		s.Value = 0
		s.Step = 25
		x60 := s.track.Left + (s.track.Right-s.track.Left)*3/5
		if !s.Drag(x60, false) || s.Value != 50 {
			t.Fatalf("step snap: %v", s.Value)
		}
		s.Value = 50
		if !s.Drag(s.track.Left-100, false) || s.Value != 0 {
			t.Fatalf("left clamp: %v", s.Value)
		}
		if !s.Drag(s.track.Right+100, false) || s.Value != 100 {
			t.Fatalf("right clamp: %v", s.Value)
		}
		s.Step = 5
		s.Value = 50
		if !s.StepBy(1) || s.Value != 55 {
			t.Fatalf("step up: %v", s.Value)
		}
		if !s.StepBy(-100) || s.Value != 0 {
			t.Fatalf("step clamp low: %v", s.Value)
		}
		if !s.StepBy(100) || s.Value != 100 || s.StepBy(1) {
			t.Fatalf("step clamp high: %v", s.Value)
		}
		s.Value = 30
		s.Disabled = true
		w.Invalidate()
		if w.Snapshot() == nil {
			t.Fatal("disabled slider draw")
		}
		if v.sliderState != (host.State{}) || s.Drag(mid, false) || s.StepBy(1) || s.Value != 30 {
			t.Fatal("disabled slider accepted input")
		}
		s.Disabled = false

		w.Invalidate()
		before := w.Snapshot()
		v.sec.Expanded = true
		w.Invalidate()
		after := w.Snapshot()
		if before == nil || after == nil || slices.Equal(before.Pix, after.Pix) {
			t.Fatal("accordion expansion did not change pixels")
		}
		x := (v.sectionRect.Left + v.sectionRect.Right) / 2
		y := (v.sectionRect.Top + v.sectionRect.Bottom) / 2
		p := uintptr(x) | uintptr(y)<<16
		win32.Send(h, 0x201, 0, p)
		win32.Send(h, 0x202, 0, p)
		if v.sec.Expanded {
			t.Fatal("section click did not collapse")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
