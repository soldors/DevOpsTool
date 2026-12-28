package widget

import (
	"os"
	"slices"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

func TestMain(m *testing.M) { os.Exit(host.RunChecks(0, m.Run)) }

type page struct {
	edit          host.Edit
	anchor        host.WidgetID
	cmds          []host.CommandID
	bar           ScrollBar
	offset        int
	open, focused bool
}

func (p *page) Draw(f *host.Frame) {
	px := f.Px
	p.anchor = f.ID(1)
	p.focused = Button(f, p.anchor, 1, rect(px(100), px(45), px(200), px(75)), "采样", Dropdown).Focused
	Button(f, f.ID(2), 2, rect(px(210), px(45), px(300), px(75)), "执行", Primary)
	Button(f, f.ID(3), 3, rect(px(10), px(45), px(90), px(75)), "禁用", Disabled)
	TextField(f, f.ID(4), &p.edit, rect(px(10), px(90), px(260), px(122)))
	Tabs(f, f.ID(5), rect(px(10), px(140), px(260), px(172)), []Tab{{Command: 10, Label: "全部"}, {Command: 11, Label: "收藏"}}, 11)
	p.bar.Draw(f, f.ID(6), 6, rect(px(310), px(45), px(324), px(245)), 100, 10, p.offset)
}
func (p *page) Activate(w *host.Window, id host.WidgetID, cmd host.CommandID) {
	if cmd == 1 {
		rows := []MenuItem{{Command: 7, Label: "每秒", Checked: true}, {Command: 8, Label: "不可用", Disabled: true}, {Command: 9, Label: "每五秒"}}
		p.open = OpenMenu(w, id, rows)
		rows[0].Command = 77
	} else {
		p.cmds = append(p.cmds, cmd)
	}
}
func (p *page) Drag(_ host.WidgetID, cmd host.CommandID, pt gfx.Point, start bool) bool {
	if cmd != 6 {
		return false
	}
	p.offset = p.bar.Drag(pt.Y, start)
	return true
}

func TestWidgetMenuInput(t *testing.T) {
	err := host.Run(func(a *host.App) error {
		p := &page{edit: host.Edit{Value: "本机进程"}}
		w, err := a.Open(host.Options{Width: 360, Height: 265}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		if h == 0 {
			t.Fatal("missing active test window")
		}
		key := func(k uintptr) { win32.Send(h, 0x100, k, 0) }
		send := func(msg uintptr, x, y int) {
			lp := uintptr(x*int(w.DPI())/96) | uintptr(y*int(w.DPI())/96)<<16
			win32.Send(h, msg, 0, lp)
		}
		click := func(x, y int) { send(0x201, x, y); send(0x202, x, y) }
		open := func() {
			t.Helper()
			p.open = false
			click(150, 60)
			if !p.open || w.Snapshot() == nil {
				t.Fatal("menu did not open")
			}
		}
		if OpenMenu(w, p.anchor, nil) || OpenMenu(w, p.anchor, []MenuItem{{Command: 1}, {Command: 1}}) {
			t.Fatal("invalid menu accepted")
		}
		click(50, 60)
		open()
		key(40)
		key(13) // skip disabled
		if w.Snapshot() == nil || !p.focused {
			t.Fatal("keyboard focus not restored")
		}
		key(13)
		key(35)
		key(36)
		key(32)
		open()
		click(130, 133) // disabled
		click(130, 165)
		open()
		send(0x201, 120, 100)
		send(0x202, 120, 165) // press/release disagree
		key(27)
		open()
		click(250, 60) // dismiss without click-through
		click(250, 60)
		open()
		key(9)
		click(180, 155)
		if !slices.Equal(p.cmds, []host.CommandID{9, 7, 9, 2, 11}) || p.edit.Value != "本机进程" {
			t.Fatalf("unexpected activation %+v, text %q", p.cmds, p.edit.Value)
		}
		send(0x201, 315, 55)
		send(0x200, 340, 140)
		if p.offset < 30 || p.offset > 50 {
			t.Fatalf("drag move %v", p.offset)
		}
		send(0x202, 340, 260)
		if p.offset != 90 || len(p.cmds) != 5 {
			t.Fatalf("release outside track %v %+v", p.offset, p.cmds)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type plotPage struct{ plot Plot }

func (*plotPage) Activate(*host.Window, host.WidgetID, host.CommandID) {}
func (p *plotPage) Draw(f *host.Frame) {
	points := []PlotPoint{
		{Position: gfx.Point{X: -50, Y: 100}},
		{Position: gfx.Point{X: 80, Y: 100}},
		{Position: gfx.Point{X: 150, Y: 100}, Break: true},
		{Position: gfx.Point{X: 500, Y: 100}},
	}
	p.plot.Draw(f, rect(20, 85, 220, 150), points, f.Theme.Accent, -1)
}

func TestWidgetPlotGap(t *testing.T) {
	err := host.Run(func(a *host.App) error {
		p := &plotPage{}
		w, err := a.Open(host.Options{Width: 320, Height: 220}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		img := w.Snapshot()
		if img == nil || len(p.plot.tops) != 200 {
			t.Fatal("plot missing")
		}
		for _, x := range []int{10, 50, 120, 180, 235} {
			pixel := img.RGBAAt(x, 100)
			drawn := gfx.RGB(pixel.R, pixel.G, pixel.B) != gfx.DefaultTheme(false).PageCanvas
			if drawn != (x == 50 || x == 180) {
				t.Fatalf("stroke or gap at x=%d", x)
			}
		}
		old := &p.plot.tops[0]
		w.Invalidate()
		w.Snapshot()
		if old != &p.plot.tops[0] || p.plot.tops[100] != -1 {
			t.Fatal("buffer reuse or gap")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWidgetGeometry(t *testing.T) {
	items := menu{{Command: 1}, {Command: 2, Checked: true, Disabled: true}, {Command: 3, Checked: true}}
	if items.InitialCommand() != 3 {
		t.Fatal("menu ignored the enabled checked item")
	}
	b := rect(0, 40, 300, 250)
	if got := menuRect(b, rect(5, 200, 60, 240), 144, 100, 5); got != rect(0, 95, 144, 195) {
		t.Fatalf("placement %+v", got)
	}
	if got := menuRect(b, rect(5, 50, 330, 80), 800, 100, 5); got != rect(0, 85, 300, 185) {
		t.Fatalf("narrow %+v", got)
	}
	if got := menuRect(b, rect(5, 50, 30, 80), 140, 300, 5); got != (gfx.Rect{}) {
		t.Fatal("oversized menu")
	}
	var s ScrollBar
	if !s.layout(b, 500, 10, 0, 22) || s.length != 22 || s.Drag(50, true) != 0 || s.Drag(238, false) != 490 || s.Drag(-100, false) != 0 {
		t.Fatal("scroll bounds")
	}
	if s.layout(b, 5, 10, 0, 22) || s.Drag(90, true) != 0 {
		t.Fatal("hidden scroll")
	}
	if !s.layout(b, 100000, 30, 9533, 22) || s.Drag(s.thumb+1, true) != 9533 {
		t.Fatal("stationary thumb moved the list")
	}
}
