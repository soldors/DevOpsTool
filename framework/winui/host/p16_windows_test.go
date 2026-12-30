package host

import (
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/uitest"
	"golang.org/x/sys/windows"
)

type p16HostPage struct {
	edit     Edit
	box      gfx.Rect
	viewport gfx.Rect
	off      bool
	err      error
}

func (p *p16HostPage) Draw(f *Frame) {
	p.box = gfx.Rect{Left: f.Px(20), Top: f.Px(60), Right: f.Px(220), Bottom: f.Px(90)}
	if p.off {
		p.box.Top += f.Px(300)
		p.box.Bottom += f.Px(300)
	}
	p.viewport = gfx.Rect{Left: 0, Top: 0, Right: f.Bounds.Right, Bottom: f.Bounds.Bottom}
	_, p.err = f.Edit(f.ID(1), &p.edit, p.box, p.viewport)
}

func (*p16HostPage) Activate(*Window, WidgetID, CommandID) {}

func p16GuiResources() (int, int) {
	gfx.Flush()
	get := windows.NewLazySystemDLL("user32.dll").NewProc("GetGuiResources")
	g, _, _ := get.Call(^uintptr(0), 0)
	u, _, _ := get.Call(^uintptr(0), 1)
	return int(g), int(u)
}

// TestP16ParkedFocusedEdit verifies that a focused native EDIT scrolled out of
// its viewport keeps focus and IME pre-edit text without publishing it to the
// model, and restores its pixels when the row scrolls back.
func TestP16ParkedFocusedEdit(t *testing.T) {
	p := &p16HostPage{edit: Edit{Value: "committed"}}
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Width: 400, Height: 220}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		draw := func() {
			w.Invalidate()
			win32.Update(w.hwnd)
		}
		draw()
		if p.err != nil || len(w.children) != 1 {
			t.Fatalf("initial edit mount: %v children=%d", p.err, len(w.children))
		}
		var slot *childSlot
		for _, s := range w.children {
			slot = s
		}
		win32.SetFocus(slot.hwnd)
		win32.Send(slot.hwnd, 0x10d, 0, 0) // WM_IME_STARTCOMPOSITION
		win32.SetText(slot.hwnd, "pin")

		p.off = true
		draw()
		if win32.Focus() != slot.hwnd {
			t.Fatalf("parked edit lost focus: %x != %x", win32.Focus(), slot.hwnd)
		}
		if !slot.parked || !slot.visible {
			t.Fatalf("expected parked visible slot, parked=%v visible=%v", slot.parked, slot.visible)
		}
		if p.edit.Value != "committed" || win32.ControlText(slot.hwnd) != "pin" {
			t.Fatalf("composition leaked or lost: model=%q edit=%q", p.edit.Value, win32.ControlText(slot.hwnd))
		}

		if snap := w.Snapshot(); snap == nil {
			t.Fatal("snapshot missing")
		} else {
			for y := slot.cut.Top; y < slot.cut.Bottom; y++ {
				for x := slot.cut.Left; x < slot.cut.Right; x++ {
					pix := snap.RGBAAt(int(x), int(y))
					want := w.buffer.Pixels()[y*w.buffer.Width()+x]
					if pix.R != byte(want>>16) || pix.G != byte(want>>8) || pix.B != byte(want) {
						t.Fatal("snapshot composited a parked edit")
					}
				}
			}
		}
		p.off = false
		draw()
		if slot.parked || !slot.visible {
			t.Fatal("returning edit did not unpark")
		}
		win32.Send(slot.hwnd, 0x10e, 0, 0) // WM_IME_ENDCOMPOSITION
		if p.edit.Value != "pin" {
			t.Fatalf("committed composition missing: %q", p.edit.Value)
		}

		for i := 0; i < 12; i++ {
			p.off = true
			draw()
			p.off = false
			draw()
		}
		g0, u0, err := uitest.StableHandleBaseline(p16GuiResources)
		if err != nil {
			return err
		}
		for i := 0; i < 30; i++ {
			p.off = i%2 == 0
			draw()
		}
		g1, u1 := p16GuiResources()
		t.Logf("parked edit handles: GDI %d -> %d USER %d -> %d", g0, g1, u0, u1)
		if g1 > g0 || u1 > u0 {
			t.Fatalf("parked edit handle growth: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
