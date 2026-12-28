package host

import (
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"golang.org/x/sys/windows"
)

type testOverlay struct{ cover gfx.Rect }

func (o *testOverlay) DrawOverlay(f *Frame, anchor gfx.Rect) gfx.Rect {
	o.cover = gfx.Rect{Left: f.Px(80), Top: f.Px(55), Right: f.Px(160), Bottom: max(f.Px(96), anchor.Top)}
	f.Fill(o.cover, f.Theme.Accent)
	f.Hit(f.ID(1), 2, o.cover)
	return o.cover
}

func TestOverlayChildClip(t *testing.T) {
	withEdit(t, func(w *Window, v *editPage, h uintptr) {
		v.crop = 4
		v.e.Value = "临时输入"
		var o testOverlay
		gdi := windows.NewLazySystemDLL("gdi32.dll")
		region, _, _ := gdi.NewProc("CreateRectRgn").Call(0, 0, 0, 0)
		defer gdi.NewProc("DeleteObject").Call(region)
		in := func(x, y int32) bool {
			present, _, _ := gdi.NewProc("PtInRegion").Call(region, uintptr(x), uintptr(y))
			return present != 0
		}
		check := func() {
			s := v.redraw(t, w)
			anchor := w.input.regions[len(w.input.regions)-1].who
			if !w.OpenOverlay(anchor.id, &o) || w.OpenOverlay(anchor.id, &o) {
				t.Fatal("overlay ownership")
			}
			img := w.Snapshot()
			if img == nil || s.hwnd != h || s.hole != intersect(o.cover, s.cut) || len(w.input.regions) != 1 {
				t.Fatal("overlay missing")
			}
			x, y := w.px(100), w.px(70)
			color := img.RGBAAt(int(x), int(y))
			if gfx.RGB(color.R, color.G, color.B) != w.options.Theme.Accent {
				t.Fatal("snapshot edit overwrote overlay")
			}
			user32.NewProc("GetWindowRgn").Call(h, region)
			if in(x-s.box.Left, y-s.box.Top) || !in(w.px(10), w.px(10)) || in(w.px(10), 0) {
				t.Fatal("invalid native overlay clip")
			}
			win32.Send(w.hwnd, wmKeyDown, 27, 0)
			v.redraw(t, w)
			user32.NewProc("GetWindowRgn").Call(h, region)
			if w.overlay.view != nil || w.input.focus != anchor || !in(x-s.box.Left, y-s.box.Top) || in(w.px(10), 0) || win32.ControlText(h) != v.e.Value || v.e.Value != "临时输入" {
				t.Fatal("dismissal lost viewport, focus or text")
			}
		}
		for i, dpi := range []int32{96, 120, 144, 168, 192, 96} {
			w.changeDPI(dpi)
			w.SetTheme(gfx.DefaultTheme(i%2 == 1))
			check()
		}
		g, u := childHandles()
		for range 25 {
			check()
		}
		assertHandles(t, g, u)
		anchor := w.input.focus.id
		for _, msg := range []uintptr{wmCancel, wmCaptureChanged, wmKillFocus, wmSize} {
			if !w.OpenOverlay(anchor, &o) {
				t.Fatal("open")
			}
			v.redraw(t, w)
			win32.Send(w.hwnd, msg, 0, 0)
			s := v.redraw(t, w)
			if w.overlay.view != nil || s.hole != (gfx.Rect{}) {
				t.Fatalf("message %x left overlay", msg)
			}
		}
		if !w.OpenOverlay(anchor, &o) {
			t.Fatal("DPI open")
		}
		w.changeDPI(144)
		if w.overlay.view != nil {
			t.Fatal("DPI change left overlay")
		}
	})
}

func TestOverlayAnchorIdentity(t *testing.T) {
	err := Run(func(a *App) error {
		v := &testView{cmd: 1}
		w, err := a.Open(Options{}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		if w.OpenOverlay(0, &testOverlay{}) || !w.OpenOverlay(v.id, &testOverlay{}) {
			t.Fatal("anchor validation")
		}
		v.cmd = 3
		win32.Update(w.hwnd)
		if w.overlay.view != nil || v.clicks != 0 {
			t.Fatal("changed command kept popup")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
