package widget

import (
	"slices"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

type popoverPage struct {
	anchorID     host.WidgetID
	anchorR      gfx.Rect
	edit         host.Edit
	editR        gfx.Rect
	body         gfx.Rect
	contentPoint gfx.Point
	contentCalls int
	anchorClicks int
	got          []host.CommandID
}

func (v *popoverPage) Draw(f *host.Frame) {
	f.Fill(f.Bounds, f.Theme.PageCanvas)
	v.editR = rect(f.Px(70), f.Px(110), f.Px(300), f.Px(142))
	TextFieldIn(f, f.ID(3), &v.edit, v.editR, f.Bounds)
	v.anchorR = rect(f.Px(40), f.Px(70), f.Px(120), f.Px(94))
	v.anchorID = f.ID(1)
	Button(f, v.anchorID, 501, v.anchorR, "打开气泡", 0)
}

func (v *popoverPage) drawContent(f *host.Frame, body gfx.Rect) {
	v.body = body
	v.contentCalls++
	btn := rect(body.Left+4, body.Top+4, body.Left+104, body.Top+34)
	v.contentPoint = gfx.Point{X: (btn.Left + btn.Right) / 2, Y: (btn.Top + btn.Bottom) / 2}
	Button(f, f.ID(200), 777, btn, "确认", 0)
}

func (v *popoverPage) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	v.got = append(v.got, cmd)
	switch cmd {
	case 501:
		v.anchorClicks++
		OpenPopover(w, v.anchorID, Popover{Width: 220, Height: 140, DrawContent: v.drawContent})
	case 777:
		w.CloseOverlay()
	}
}

func TestPopoverFlipPlacementAndOverlayClip(t *testing.T) {
	f, _ := feedbackFrame(t, 96, false)
	noop := func(*host.Frame, gfx.Rect) {}
	for _, tc := range []struct {
		name   string
		anchor gfx.Rect
		flip   bool
	}{
		{"bottom", rect(40, 168, 100, 188), true},
		{"top", rect(40, 50, 100, 70), false},
	} {
		card := (&popoverView{p: Popover{Width: 200, Height: 120, DrawContent: noop}}).DrawOverlay(f, tc.anchor)
		if tc.flip {
			if card.Bottom > tc.anchor.Top || card.Right <= card.Left {
				t.Fatalf("%s popover did not flip above: %+v", tc.name, card)
			}
		} else if card.Top < tc.anchor.Bottom {
			t.Fatalf("%s popover did not sit below: %+v", tc.name, card)
		}
		if card.Left != tc.anchor.Left {
			t.Fatalf("%s popover left=%d anchor=%d", tc.name, card.Left, tc.anchor.Left)
		}
	}
	right := rect(500, 50, 520, 70)
	card := (&popoverView{p: Popover{Width: 200, Height: 120, DrawContent: noop}}).DrawOverlay(f, right)
	if card.Right > f.Bounds.Right-4 || card.Left > right.Left {
		t.Fatalf("popover not clamped: %+v", card)
	}
	gotBody := gfx.Rect{}
	withBody := (&popoverView{p: Popover{Width: 200, Height: 120, DrawContent: func(_ *host.Frame, b gfx.Rect) { gotBody = b }}}).DrawOverlay(f, rect(40, 50, 100, 70))
	if gotBody != inset(withBody, 12) {
		t.Fatalf("popover body = %+v card=%+v", gotBody, withBody)
	}

	v := &popoverPage{}
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 560, Height: 420}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		w.Invalidate()
		if h == 0 || w.Snapshot() == nil {
			t.Fatal("missing popover window")
		}
		hs := scrollEditHandles(h)
		if len(hs) != 1 {
			t.Fatalf("base edit children %v", hs)
		}
		editH := hs[0]
		probe := newScrollRegionProbe(t)
		if kind, _ := probe.windowRgn(editH); kind != 0 {
			t.Fatal("fully visible edit had a region")
		}
		ap := uintptr((v.anchorR.Left+v.anchorR.Right)/2) | uintptr((v.anchorR.Top+v.anchorR.Bottom)/2)<<16
		win32.Send(h, 0x201, 0, ap)
		win32.Send(h, 0x202, 0, ap)
		if w.Snapshot() == nil || v.anchorClicks != 1 || v.contentCalls == 0 {
			t.Fatalf("popover did not open: clicks=%d calls=%d", v.anchorClicks, v.contentCalls)
		}
		if kind, box := probe.windowRgn(editH); kind == 0 || box.Right <= box.Left || box.Bottom <= box.Top {
			t.Fatalf("overlay did not clip native edit: kind=%d box=%+v", kind, box)
		}
		cp := uintptr(v.contentPoint.X) | uintptr(v.contentPoint.Y)<<16
		win32.Send(h, 0x201, 0, cp)
		win32.Send(h, 0x202, 0, cp)
		w.Snapshot()
		if !slices.Contains(v.got, host.CommandID(777)) {
			t.Fatalf("content click not activated: %v", v.got)
		}
		// CloseOverlay restores the anchor focus; Enter re-activates it.
		win32.Send(h, 0x100, 13, 0)
		if w.Snapshot() == nil || v.anchorClicks != 2 {
			t.Fatalf("focus was not restored to anchor: clicks=%d", v.anchorClicks)
		}
		win32.Send(h, 0x100, 27, 0)
		w.Snapshot()
		// Reopen and dismiss with a click outside the overlay bounds.
		win32.Send(h, 0x100, 13, 0)
		w.Snapshot()
		if v.anchorClicks != 3 {
			t.Fatalf("Enter did not reopen anchor: %d", v.anchorClicks)
		}
		box := win32.Client(h)
		op := uintptr(6) | uintptr(box.Bottom-8)<<16
		win32.Send(h, 0x201, 0, op)
		win32.Send(h, 0x202, 0, op)
		w.Snapshot()
		if kind, _ := probe.windowRgn(editH); kind != 0 {
			t.Fatal("dismissed popover left edit clipped")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
