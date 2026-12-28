package host

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"testing"
	"time"
)

type noticePage struct {
	*editPage
	show bool
	at   time.Time
}

func (p *noticePage) Draw(f *Frame) {
	p.editPage.Draw(f)
	if p.show && f.CanNotify() {
		f.Notice(p.box)
		f.WakeAt(p.at)
		f.WakeAt(p.at.Add(time.Hour))
	}
}
func TestNoticeChildAndLifetime(t *testing.T) {
	var owner *Window
	withEdit(t, func(w *Window, v *editPage, h uintptr) {
		owner = w
		n := &noticePage{editPage: v, at: time.Now().Add(time.Minute)}
		w.view = n
		cycle := func() {
			n.show = true
			s := v.redraw(t, w)
			if s.hole != v.box || w.wake != n.at {
				t.Fatalf("hole %+v wake %v", s.hole, w.wake)
			}
			win32.Send(w.hwnd, 0x113, win32.WakeID, 0)
			if !w.wake.IsZero() {
				t.Fatal("timer not stopped")
			}
			n.show = false
			if s := v.redraw(t, w); s.hole != (gfx.Rect{}) || s.hwnd != h {
				t.Fatal("child not restored")
			}
		}
		cycle()
		g, u := childHandles()
		for range 30 {
			cycle()
		}
		assertHandles(t, g, u)
		n.show = true
		v.redraw(t, w)
	})
	if !owner.wake.IsZero() || owner.hwnd != 0 {
		t.Fatal("destroy left wake timer")
	}
}

func TestFileOwnerShutdown(t *testing.T) {
	var owner *Window
	withEdit(t, func(w *Window, v *editPage, h uintptr) {
		owner = w
		w.choosingFile = true
		win32.Send(w.hwnd, wmRequestClose, w.token, 0)
		if w.hwnd == 0 || !w.closeAfterFile {
			t.Fatal("dialog lost its owner")
		}
		w.finishFileDialog()
	})
	if owner.hwnd != 0 || owner.choosingFile || owner.closeAfterFile {
		t.Fatal("deferred close failed")
	}
}
