package widget

import (
	"testing"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

type searchBoxPage struct {
	sb         SearchBox
	clearCmd   host.CommandID
	changed    int
	last       string
	err        error
	r          gfx.Rect
	clearPoint gfx.Point
	activated  []host.CommandID
}

func (v *searchBoxPage) Draw(f *host.Frame) {
	v.r = rect(f.Px(10), f.Px(40), f.Px(430), f.Px(76))
	v.clearPoint = gfx.Point{X: v.r.Right - f.Px(14), Y: (v.r.Top + v.r.Bottom) / 2}
	ch, err := v.sb.Draw(f, f.ID(1), v.clearCmd, v.r, f.Bounds)
	v.err = err
	if ch {
		v.changed++
		v.last = v.sb.committed
	}
}

func (v *searchBoxPage) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	v.activated = append(v.activated, cmd)
	if cmd == v.clearCmd {
		v.sb.Clear()
		w.Invalidate()
	}
}

func TestSearchBoxDebounceAndClear(t *testing.T) {
	var zero SearchBox
	if zero.delay() != 250*time.Millisecond {
		t.Fatalf("default delay = %v", zero.delay())
	}
	neg := &SearchBox{Delay: -time.Second}
	if neg.delay() != 250*time.Millisecond {
		t.Fatal("negative delay should fall back to default")
	}

	v := &searchBoxPage{clearCmd: 7}
	v.sb.Delay = 30 * time.Millisecond
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 470, Height: 240}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		if h == 0 || w.Snapshot() == nil || v.err != nil {
			t.Fatalf("initial search frame: %v", v.err)
		}
		if v.changed != 0 || v.sb.committed != "" {
			t.Fatal("initial box should not commit")
		}

		v.sb.Edit.Value = "alpha"
		w.Invalidate()
		w.Snapshot()
		if v.changed != 0 || v.sb.dirtySince.IsZero() || v.err != nil {
			t.Fatalf("debounce did not hold: changed=%d dirty=%v err=%v", v.changed, v.sb.dirtySince, v.err)
		}
		deadline := time.Now().Add(time.Second)
		for v.changed == 0 && time.Now().Before(deadline) {
			time.Sleep(3 * time.Millisecond)
			w.Invalidate()
			w.Snapshot()
		}
		if v.changed != 1 || v.last != "alpha" || v.sb.committed != "alpha" {
			t.Fatalf("debounced commit: changed=%d last=%q committed=%q", v.changed, v.last, v.sb.committed)
		}
		w.Invalidate()
		w.Snapshot()
		if v.changed != 1 {
			t.Fatal("unchanged redraw committed again")
		}

		v.sb.Edit.Value = "alpha1"
		w.Invalidate()
		w.Snapshot()
		first := v.sb.dirtySince
		time.Sleep(5 * time.Millisecond)
		v.sb.Edit.Value = "alpha2"
		w.Invalidate()
		w.Snapshot()
		if !v.sb.dirtySince.After(first) || v.changed != 1 {
			t.Fatal("new input did not restart debounce")
		}
		if got, ok := v.sb.Flush(); !ok || got != "alpha2" || v.sb.committed != "alpha2" {
			t.Fatalf("Flush = %q %v", got, ok)
		}
		w.Invalidate()
		w.Snapshot()
		if v.changed != 1 || !v.sb.dirtySince.IsZero() {
			t.Fatal("Flush left pending debounce")
		}

		pt := uintptr(v.clearPoint.X) | uintptr(v.clearPoint.Y)<<16
		win32.Send(h, 0x201, 0, pt)
		win32.Send(h, 0x202, 0, pt)
		w.Snapshot()
		if len(v.activated) != 1 || v.activated[0] != v.clearCmd {
			t.Fatalf("clear click = %v", v.activated)
		}
		if v.sb.Edit.Value != "" || v.sb.committed != "" || !v.sb.dirtySince.IsZero() || v.sb.lastText != "" {
			t.Fatalf("Clear left state: value=%q committed=%q dirty=%v", v.sb.Edit.Value, v.sb.committed, v.sb.dirtySince)
		}
		if v.changed != 1 {
			t.Fatal("Clear emitted a debounce change")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type pathFieldPage struct {
	p           PathField
	browseCmd   host.CommandID
	clicked     int
	err         error
	r           gfx.Rect
	browsePoint gfx.Point
}

func (v *pathFieldPage) Draw(f *host.Frame) {
	v.r = rect(f.Px(12), f.Px(50), f.Px(448), f.Px(84))
	v.browsePoint = gfx.Point{X: v.r.Right - f.Px(26), Y: (v.r.Top + v.r.Bottom) / 2}
	v.err = v.p.Draw(f, f.ID(1), v.browseCmd, v.r, f.Bounds)
}

func (v *pathFieldPage) Activate(_ *host.Window, _ host.WidgetID, cmd host.CommandID) {
	if cmd == v.browseCmd {
		v.clicked++
	}
}

func TestPathFieldLayoutAndBrowseGuard(t *testing.T) {
	v := &pathFieldPage{browseCmd: 31}
	v.p.Edit.Placeholder = "输入路径"
	v.p.ButtonLabel = ""
	var nilField *PathField
	if _, _, err := nilField.Browse(nil); err == nil {
		t.Fatal("nil path field accepted browse")
	}
	if _, _, err := v.p.Browse(nil); err == nil || v.p.Edit.Value != "" {
		t.Fatal("nil window accepted browse")
	}
	if v.p.AcceptDrop(nil) || v.p.AcceptDrop([]string{"  "}) {
		t.Fatal("accepted empty drop")
	}
	if !v.p.AcceptDrop([]string{"C:\\tmp\\a.txt"}) || v.p.Edit.Value != "C:\\tmp\\a.txt" {
		t.Fatal("drop was not accepted")
	}
	v.p.Edit.Value = ""

	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 470, Height: 260}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		if h == 0 || w.Snapshot() == nil || v.err != nil {
			t.Fatalf("path field draw: %v", v.err)
		}
		pt := uintptr(v.browsePoint.X) | uintptr(v.browsePoint.Y)<<16
		win32.Send(h, 0x201, 0, pt)
		win32.Send(h, 0x202, 0, pt)
		if w.Snapshot() == nil || v.clicked != 1 {
			t.Fatalf("browse button click = %d", v.clicked)
		}
		// A click in the text area must not activate the browse command.
		left := uintptr(v.r.Left+8) | uintptr((v.r.Top+v.r.Bottom)/2)<<16
		win32.Send(h, 0x201, 0, left)
		win32.Send(h, 0x202, 0, left)
		if w.Snapshot() == nil || v.clicked != 1 {
			t.Fatal("text area triggered browse")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
