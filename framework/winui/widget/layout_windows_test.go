package widget

import (
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

func TestLayoutSplit(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		f := &host.Frame{DPI: dpi}
		var dst []gfx.Rect
		for _, axis := range []Axis{Horizontal, Vertical} {
			for width := int32(1); width <= 1001; width++ {
				area := rect(-10, 22, width-10, width+22)
				dst = Layout(dst, f, area, axis, 7, Track{Min: 20}, Track{Min: 50, Grow: 3}, Track{Grow: 1})
				l, r := span(area, axis)
				edge := l
				for i, cell := range dst {
					lo, hi := span(cell, axis)
					if lo < edge || hi < lo || hi > r || i == 0 && lo != l {
						t.Fatal(dpi, width, cell, dst)
					}
					edge = hi
				}
				if edge != r {
					t.Fatal("rounding", dpi, width, dst)
				}
				s := Split{Fraction: 0.33, MinFirst: 25, MinSecond: 40}
				a, g, b := s.geometry(f, area, axis)
				_, ar := span(a, axis)
				gl, gr := span(g, axis)
				bl, _ := span(b, axis)
				if ar != gl || gr != bl || gl < l || gr > r {
					t.Fatal("split gap", a, g, b)
				}
				if width >= 200 {
					pt := gfx.Point{X: gl + 2, Y: gl + 2}
					if !s.Drag(pt, true) || !s.Drag(pt, false) {
						t.Fatal("drag not claimed")
					}
					_, same, _ := s.geometry(f, area, axis)
					if same != g {
						t.Fatal("grip jumped")
					}
					s.Drag(gfx.Point{X: -10000, Y: -10000}, false)
					s.geometry(f, area, axis)
					if s.first != f.Px(25) {
						t.Fatal("minimum", s)
					}
					s.Drag(gfx.Point{X: 10000, Y: 10000}, false)
					s.geometry(f, area, axis)
					if s.first != s.length-f.Px(40) {
						t.Fatal("maximum", s)
					}
				}
			}
		}
		if n := testing.AllocsPerRun(100, func() {
			dst = Layout(dst, f, rect(0, 0, 640, 32), Horizontal, 8, Track{Min: 60}, Track{Grow: 2}, Track{Grow: 1})
		}); n != 0 {
			t.Fatal("layout allocations", n)
		}
	}
}
func TestPageTabLifecycle(t *testing.T) {
	b := TabBar{Pages: []PageTab{{Command: 1}, {Command: 2, Close: 3}, {Command: 4, Close: 5}, {Command: 6, Close: 7}}, Active: 6, previous: 8, next: 9}
	if i, j := b.viewport(300, 116, 30); i != 2 || j != 4 {
		t.Fatal("reveal", i, j)
	}
	b.Handle(8)
	if i, _ := b.viewport(300, 116, 30); i != 1 {
		t.Fatal("scroll", i)
	}
	b.Handle(2)
	b.Handle(3)
	if b.Active != 4 || b.Handle(3) || b.Handle(0) {
		t.Fatal("neighbor", b)
	}
	b.Handle(7)
	b.Handle(5)
	if b.Active != 1 || len(b.Pages) != 1 {
		t.Fatal("pinned", b)
	}
}

type barsPage struct {
	tools Toolbar
	tabs  TabBar
	split Split
	items []Tool
	last  host.CommandID
}

func (p *barsPage) Draw(f *host.Frame) {
	px := f.Px
	p.tools.Draw(f, f.ID(20), rect(px(10), px(48), px(208), px(80)), 99, p.items)
	p.tabs.Draw(f, f.ID(21), rect(px(10), px(92), px(300), px(124)), 90, 91)
	p.split.Draw(f, f.ID(22), 92, rect(px(10), px(130), px(300), px(200)), Horizontal)
}
func (p *barsPage) Activate(w *host.Window, _ host.WidgetID, c host.CommandID) {
	if c == 99 {
		p.tools.OpenMore(w)
	} else if !p.tabs.Handle(c) {
		p.last = c
	}
}
func (p *barsPage) Drag(_ host.WidgetID, c host.CommandID, pt gfx.Point, start bool) bool {
	return c == 92 && p.split.Drag(pt, start)
}
func TestBarsNavigation(t *testing.T) {
	p := &barsPage{tabs: TabBar{Pages: []PageTab{{Command: 1, Label: "固定"}, {Command: 2, Close: 3, Label: "详情"}}, Active: 2}}
	for i := 0; i < 24; i++ {
		p.items = append(p.items, Tool{Command: host.CommandID(i + 10), Label: "操作", Width: 96})
	}
	p.items[1].Style = Disabled
	p.items[2].Style = Selected
	if err := host.Run(func(a *host.App) error {
		w, e := a.Open(host.Options{Width: 342, Height: 244}, p)
		if e != nil {
			return e
		}
		defer w.Close()
		h := win32.Active()
		send := func(msg, wp, lp uintptr) { win32.Send(h, msg, wp, lp); win32.Update(h) }
		mouse := func(msg uintptr, x, y int32) { send(msg, 0, uintptr(x*w.DPI()/96)|uintptr(y*w.DPI()/96)<<16) }
		click := func(x, y int32) { mouse(0x201, x, y); mouse(0x202, x, y) }
		key := func(k uintptr) { send(0x100, k, 0) }
		win32.Update(h)
		if len(p.tools.hidden) != 23 || !p.tools.hidden[0].Disabled || !p.tools.hidden[1].Checked {
			t.Fatal("overflow", p.tools.hidden)
		}
		click(159, 61)
		key(35)
		key(13)
		if p.last != 33 {
			t.Fatal("end navigation", p.last)
		}
		click(159, 61)
		key(36)
		key(13)
		if p.last != 12 {
			t.Fatal("disabled first", p.last)
		}
		click(159, 61)
		send(0x20a, uintptr(65536-120)<<16, 0)
		key(13)
		if p.last != 13 {
			t.Fatal("wheel", p.last)
		}
		click(159, 61)
		key(27)
		key(13)
		key(35)
		key(13)
		if p.last != 33 {
			t.Fatal("restore", p.last)
		}
		mouse(0x201, 155, 154)
		mouse(0x200, 225, 154)
		mouse(0x202, 225, 154)
		if p.split.Fraction < 0.74 || p.split.Fraction > 0.76 {
			t.Fatal("split drag", p.split.Fraction)
		}
		mouse(0x201, 273, 107)
		mouse(0x202, 201, 107)
		if len(p.tabs.Pages) != 2 {
			t.Fatal("unmatched close")
		}
		click(273, 107)
		if len(p.tabs.Pages) != 1 || p.tabs.Active != 1 {
			t.Fatal("close", p.tabs)
		}
		p.items = p.items[:1]
		w.Invalidate()
		win32.Update(h)
		if p.tools.OpenMore(w) || len(p.tools.hidden) != 0 {
			t.Fatal("stale overflow")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
