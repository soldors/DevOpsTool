package widget

import (
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

type textViewPage struct {
	log       LogView
	diff      DiffView
	src       logTestSource
	cmd       host.CommandID
	activated int
}

func (v *textViewPage) Draw(f *host.Frame) {
	b := f.Bounds
	mid := (b.Top + b.Bottom) / 2
	v.log.Draw(f, f.ID(1), v.cmd, rect(b.Left, b.Top, b.Right, mid), &v.src)
	v.diff.Draw(f, f.ID(2), v.cmd, rect(b.Left, mid, b.Right, b.Bottom))
}
func (v *textViewPage) Activate(_ *host.Window, id host.WidgetID, _ host.CommandID) {
	v.activated++
	v.log.Click(id, false)
	v.diff.Click(id, false)
}
func (v *textViewPage) Drag(id host.WidgetID, _ host.CommandID, p gfx.Point, start bool) bool {
	switch {
	case v.log.IsScrollBar(id):
		return v.log.Drag(p.Y, start)
	case v.diff.IsScrollBar(id):
		return v.diff.Drag(p.Y, start)
	default:
		return false
	}
}

func TestTextViewSelectionAndDrag(t *testing.T) {
	v := &textViewPage{cmd: 7, src: logTestSource{n: 100}}
	v.diff.Lines = make([]DiffLine, v.src.n)
	for i := range v.diff.Lines {
		v.diff.Lines[i] = DiffLine{LeftNo: i + 1, RightNo: i + 1, LeftText: v.src.text(i), RightText: v.src.text(i)}
	}
	l, d := &v.log, &v.diff
	check := func(want string) {
		t.Helper()
		if a, b := l.SelectedText(&v.src), d.SelectedText(); a != want || b != want {
			t.Fatalf("log=%q diff=%q want=%q", a, b, want)
		}
	}
	check("")
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 530, Height: 390}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		paint := func() {
			w.Invalidate()
			if w.Snapshot() == nil {
				t.Fatal("no text view frame")
			}
		}
		paint()
		check("")
		row := func(hits map[host.WidgetID]int, i int) host.WidgetID {
			for id, n := range hits {
				if n == i {
					return id
				}
			}
			t.Fatalf("missing row %d", i)
			return 0
		}
		if l.IsScrollBar(row(l.hits, 2)) || d.IsScrollBar(row(d.hits, 2)) ||
			!l.Click(row(l.hits, 2), true) || !d.Click(row(d.hits, 2), true) {
			t.Fatal("first Shift click")
		}
		check(v.src.text(2))
		l.Click(row(l.hits, 1), true)
		d.Click(row(d.hits, 1), true)
		check(v.src.text(1) + "\n" + v.src.text(2))
		l.SetSelection(-1, -1)
		d.Reset(d.Lines)
		check("")
		paint()
		if !l.Key(host.KeyEvent{Key: 40}) || l.SelectedText(&v.src) != v.src.text(0) {
			t.Fatal("initial Down skipped row zero")
		}
		l.SetSelection(-1, -1)
		h := win32.Active()
		send := func(msg, buttons uintptr, x, y int32) { win32.Send(h, msg, buttons, uintptr(x)|uintptr(y)<<16) }
		for _, view := range []gfx.Rect{l.view, d.view} {
			send(0x201, 1, view.Left+5, view.Top+3)
			send(0x202, 0, view.Left+5, view.Top+3)
		}
		paint()
		check(v.src.text(0))
		logID, diffID := l.barID, d.barID
		if !l.IsScrollBar(logID) || !d.IsScrollBar(diffID) || l.IsScrollBar(diffID) || d.IsScrollBar(logID) {
			t.Fatal("wrong scrollbar identity")
		}
		for _, view := range []gfx.Rect{l.view, d.view} {
			x := view.Right + 2
			send(0x201, 1, x, view.Top+2)
			send(0x200, 1, x, view.Bottom-3)
			send(0x202, 0, x, view.Bottom-3)
			paint()
		}
		if v.activated != 2 || l.Offset == 0 || d.Offset == 0 || !l.Follow {
			t.Fatalf("drag: activations=%d offsets=%d/%d follow=%v", v.activated, l.Offset, d.Offset, l.Follow)
		}
		check(v.src.text(0))
		v.cmd = 0
		paint()
		if l.IsScrollBar(logID) || d.IsScrollBar(diffID) || l.Drag(0, true) || d.Drag(0, true) || len(l.hits)+len(d.hits) != 0 {
			t.Fatal("passive view retained interactive targets")
		}
		v.cmd = 7
		v.src.n = 1
		d.Reset(d.Lines[:1])
		paint()
		if l.IsScrollBar(logID) || d.IsScrollBar(diffID) {
			t.Fatal("absent scrollbar still active")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPassiveTextViewsOverflow(t *testing.T) {
	for _, n := range []int{1, 100} {
		f, _ := dataPaintFrame(t, 96, false)
		// No input registry in the offscreen frame. Neither rows nor track may register hits.
		(&LogView{}).Draw(f, 1, 0, f.Bounds, &logTestSource{n: n})
		(&DiffView{Lines: make([]DiffLine, n)}).Draw(f, 2, 0, f.Bounds)
	}
}
