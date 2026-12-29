package widget

import (
	"slices"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

type stepperCardPage struct {
	st        Stepper
	r, cardR  gfx.Rect
	body      gfx.Rect
	slot      gfx.Rect
	slotCalls int
	plain     gfx.Rect
	got       []host.CommandID
}

func (v *stepperCardPage) Draw(f *host.Frame) {
	v.r = rect(f.Px(12), f.Px(45), f.Bounds.Right-f.Px(12), f.Px(130))
	v.st.Draw(f, f.ID(1), v.r)
	v.cardR = rect(f.Px(12), f.Px(150), f.Bounds.Right-f.Px(12), f.Bounds.Bottom-f.Px(12))
	v.body = Card(f, v.cardR, "高级设置", "管理高级选项", func(slot gfx.Rect) {
		v.slot = slot
		v.slotCalls++
		Button(f, f.ID(2), 801, slot, "操作", 0)
	})
	if v.body.Right > v.body.Left && v.body.Bottom > v.body.Top {
		Button(f, f.ID(3), 802, rect(v.body.Left, v.body.Top, v.body.Left+f.Px(80), v.body.Top+f.Px(30)), "内部", 0)
	}
	v.plain = Card(f, rect(f.Px(12), f.Bounds.Bottom-f.Px(70), f.Px(120), f.Bounds.Bottom-f.Px(4)), "", "", nil)
}

func (v *stepperCardPage) Activate(_ *host.Window, _ host.WidgetID, cmd host.CommandID) {
	v.got = append(v.got, cmd)
}

func TestStepperStatesAndCardBodyRect(t *testing.T) {
	v := &stepperCardPage{st: Stepper{Steps: []Step{
		{Title: "选择", Subtitle: "第一步", State: StepDone, Command: 91},
		{Title: "配置", Subtitle: "进行中", State: StepActive, Command: 92},
		{Title: "校验", State: StepError},
		{Title: "完成", State: StepPending},
	}}}
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 640, Height: 420}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		w.Invalidate()
		if h == 0 || w.Snapshot() == nil {
			t.Fatal("missing stepper/card frame")
		}
		if v.slotCalls < 1 || v.slot.Right <= v.slot.Left || v.slot.Top < v.cardR.Top || v.slot.Right > v.cardR.Right {
			t.Fatalf("header slot = %+v calls=%d", v.slot, v.slotCalls)
		}
		if v.body.Left <= v.cardR.Left || v.body.Top <= v.cardR.Top || v.body.Right >= v.cardR.Right || v.body.Bottom >= v.cardR.Bottom {
			t.Fatalf("card body = %+v in %+v", v.body, v.cardR)
		}
		if v.plain.Right <= v.plain.Left || v.plain.Bottom <= v.plain.Top {
			t.Fatalf("headerless card = %+v", v.plain)
		}
		colW := (v.r.Right - v.r.Left) / int32(len(v.st.Steps))
		click := func(x int32) {
			pt := uintptr(x) | uintptr(v.r.Top+10)<<16
			win32.Send(h, 0x201, 0, pt)
			win32.Send(h, 0x202, 0, pt)
			w.Snapshot()
		}
		click(v.r.Left + colW/2)
		if !slices.Contains(v.got, host.CommandID(91)) {
			t.Fatal("done step click did not dispatch its command")
		}
		click(v.r.Left + colW + colW/2)
		if slices.Contains(v.got, host.CommandID(92)) {
			t.Fatal("active step unexpectedly clickable")
		}
		bp := uintptr(v.body.Left+10) | uintptr(v.body.Top+10)<<16
		win32.Send(h, 0x201, 0, bp)
		win32.Send(h, 0x202, 0, bp)
		w.Snapshot()
		if !slices.Contains(v.got, host.CommandID(802)) {
			t.Fatal("inside-card button was not reachable")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
