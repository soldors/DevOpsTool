package widget

import (
	"reflect"
	"slices"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

func loadingWakeSet(w *host.Window) bool {
	return !reflect.ValueOf(w).Elem().FieldByName("wake").IsZero()
}

type loadingTestPage struct {
	spinner, progress bool
	buttonStyle       Style
	btnR              gfx.Rect
	btnState          host.State
	clicks            int
}

func (v *loadingTestPage) Draw(f *host.Frame) {
	f.Fill(f.Bounds, f.Theme.PageCanvas)
	if v.spinner {
		Spinner(f, rect(f.Px(16), f.Px(16), f.Px(48), f.Px(48)), f.Theme.Accent)
	}
	if v.progress {
		IndeterminateProgress(f, rect(f.Px(16), f.Px(56), f.Px(240), f.Px(66)))
	}
	v.btnR = rect(f.Px(16), f.Px(90), f.Px(156), f.Px(122))
	v.btnState = Button(f, f.ID(2), 55, v.btnR, "保存", v.buttonStyle)
}

func (v *loadingTestPage) Activate(_ *host.Window, _ host.WidgetID, cmd host.CommandID) {
	if cmd == 55 {
		v.clicks++
	}
}

func TestLoadingSpinnerProgressSkeletonAndButtonLoading(t *testing.T) {
	f, s := feedbackFrame(t, 96, false)
	r := rect(40, 40, 100, 100)
	f.Fill(f.Bounds, f.Theme.PageCanvas)
	gfx.Flush()
	spinnerAt(f, r, f.Theme.Accent, 0)
	gfx.Flush()
	a := slices.Clone(s.Pixels())
	f.Fill(f.Bounds, f.Theme.PageCanvas)
	gfx.Flush()
	spinnerAt(f, r, f.Theme.Accent, 0.25)
	gfx.Flush()
	b := slices.Clone(s.Pixels())
	if slices.Equal(a, b) {
		t.Fatal("spinner phase did not change pixels")
	}
	if len(a) == 0 {
		t.Fatal("empty spinner frame")
	}

	for _, dpi := range []int32{96, 144, 192} {
		f2, _ := feedbackFrame(t, dpi, false)
		draw := func() {
			f2.Fill(f2.Bounds, f2.Theme.PageCanvas)
			Spinner(f2, rect(f2.Px(20), f2.Px(20), f2.Px(52), f2.Px(52)), f2.Theme.Accent)
			IndeterminateProgress(f2, rect(f2.Px(20), f2.Px(60), f2.Px(260), f2.Px(68)))
			SkeletonRect(f2, rect(f2.Px(20), f2.Px(80), f2.Px(180), f2.Px(96)), f2.Px(4))
			SkeletonLines(f2, rect(f2.Px(20), f2.Px(110), f2.Px(300), f2.Px(170)), 3)
			Button(f2, host.WidgetID(1), 9, rect(f2.Px(20), f2.Px(180), f2.Px(140), f2.Px(212)), "保存", Primary|Loading)
		}
		for range 3 {
			draw()
		}
		g0, u0 := scrollHandleCounts()
		for range 30 {
			draw()
		}
		g1, u1 := scrollHandleCounts()
		if g1 > g0 || u1 > u0 {
			t.Fatalf("dpi %d loading handles grew GDI %d->%d USER %d->%d", dpi, g0, g1, u0, u1)
		}
	}

	v := &loadingTestPage{spinner: true}
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 420, Height: 260}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		w.Invalidate()
		if w.Snapshot() == nil || !loadingWakeSet(w) {
			t.Fatal("spinner did not call WakeAt")
		}
		win32.Send(h, 0x113, win32.WakeID, 0)
		if loadingWakeSet(w) {
			t.Fatal("WM_TIMER did not clear wake")
		}
		v.spinner = false
		w.Invalidate()
		w.Snapshot()
		if loadingWakeSet(w) {
			t.Fatal("idle loading page kept wake scheduled")
		}
		v.progress = true
		w.Invalidate()
		w.Snapshot()
		if !loadingWakeSet(w) {
			t.Fatal("indeterminate progress did not call WakeAt")
		}
		win32.Send(h, 0x113, win32.WakeID, 0)
		v.progress = false
		w.Invalidate()
		w.Snapshot()
		if loadingWakeSet(w) {
			t.Fatal("progress left wake scheduled when not drawn")
		}
		v.buttonStyle = Primary | Loading
		w.Invalidate()
		w.Snapshot()
		if v.btnState != (host.State{}) || !loadingWakeSet(w) {
			t.Fatalf("loading button state=%+v wake=%v", v.btnState, loadingWakeSet(w))
		}
		pt := uintptr(v.btnR.Left+20) | uintptr((v.btnR.Top+v.btnR.Bottom)/2)<<16
		win32.Send(h, 0x201, 0, pt)
		win32.Send(h, 0x202, 0, pt)
		w.Snapshot()
		if v.clicks != 0 {
			t.Fatal("loading button activated")
		}
		v.buttonStyle = 0
		w.Invalidate()
		w.Snapshot()
		win32.Send(h, 0x201, 0, pt)
		win32.Send(h, 0x202, 0, pt)
		w.Snapshot()
		if v.clicks != 1 {
			t.Fatalf("normal button after loading clicks=%d", v.clicks)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
