package widget

import (
	"fmt"
	"math"
	"math/rand"
	"testing"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/uitest"
	"golang.org/x/sys/windows"
)

const (
	p35CmdH host.CommandID = iota + 1
	p35CmdV
	p35CmdBody
	p35CmdEdit
)

func p35Frame(dpi int32, dark bool) *host.Frame {
	return &host.Frame{DPI: dpi, Theme: gfx.DefaultTheme(dark)}
}

func p35Inside(outer, r gfx.Rect) bool {
	return r.Left >= outer.Left && r.Top >= outer.Top && r.Right <= outer.Right && r.Bottom <= outer.Bottom &&
		r.Right >= r.Left && r.Bottom >= r.Top
}

func p35CheckTracks(t *testing.T, f *host.Frame, b gfx.Rect, pad Padding, gap int32, cells []CellSpec, got []gfx.Rect, axis Axis) {
	t.Helper()
	if len(got) != len(cells) {
		t.Fatalf("len(dst)=%d want %d", len(got), len(cells))
	}
	inner, ok := arrangeInner(b, pad, f)
	if !ok {
		for i, r := range got {
			if r != (gfx.Rect{}) {
				t.Fatalf("empty parent left stale rect[%d]=%v", i, r)
			}
		}
		return
	}
	start, end := span(inner, axis)
	edge := start
	for i, r := range got {
		if !p35Inside(inner, r) {
			t.Fatalf("rect[%d]=%v escapes inner=%v", i, r, inner)
		}
		lo, hi := span(r, axis)
		if lo < edge || hi < lo || hi > end {
			t.Fatalf("rect[%d]=%v out of order edge=%d end=%d", i, r, edge, end)
		}
		minPx := arrangePx(f, cells[i].Min)
		cap := arrangeCap(f, cells[i], minPx)
		if cap >= 0 && int64(hi-lo) > cap {
			t.Fatalf("rect[%d] size=%d exceeds cap=%d", i, hi-lo, cap)
		}
		if lo > start && gap == 0 && lo != edge {
			t.Fatalf("unexpected gap at %d: %d != %d", i, lo, edge)
		}
		edge = hi
	}
}

func TestP35LayoutRules(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		f := p35Frame(dpi, false)
		var arr Arranger
		var dst []gfx.Rect

		// Fixed, weighted, max saturation and redistribution.
		cells := []CellSpec{
			{Min: 20},
			{Min: 10, Max: 30, Grow: 8},
			{Min: 10, Grow: 1},
		}
		room := f.Px(300)
		dst = arr.Row(f, rect(-100, -50, -100+room, -50+f.Px(40)), dst[:0], Padding{}, 0, cells)
		if len(dst) != 3 {
			t.Fatal("row count", len(dst))
		}
		w0 := dst[0].Right - dst[0].Left
		w1 := dst[1].Right - dst[1].Left
		w2 := dst[2].Right - dst[2].Left
		if w0 != f.Px(20) || w1 != f.Px(30) || w2 != room-w0-w1 {
			t.Fatalf("dpi=%d redistribution %d %d %d", dpi, w0, w1, w2)
		}
		p35CheckTracks(t, f, rect(-100, -50, -100+room, -50+f.Px(40)), Padding{}, 0, cells, dst, Horizontal)

		// Non-divisible rounding must consume the remainder deterministically.
		odd := []CellSpec{{Grow: 1}, {Grow: 1}, {Grow: 1}}
		dst = arr.Row(f, rect(0, 0, 101, 30), dst[:0], Padding{}, 0, odd)
		sum := int32(0)
		for _, r := range dst {
			sum += r.Right - r.Left
		}
		if sum != 101 {
			t.Fatal("rounding remainder", sum, dst)
		}
		var arr2 Arranger
		again := arr2.Row(f, rect(0, 0, 101, 30), nil, Padding{}, 0, odd)
		if len(again) != len(dst) || again[0] != dst[0] || again[1] != dst[1] || again[2] != dst[2] {
			t.Fatal("determinism", dst, again)
		}

		// Negative sizes clamp to zero, Max < Min behaves as Min, Grow=0 stays at Min.
		weird := []CellSpec{{Min: -20}, {Min: 40, Max: 10}, {Min: 0, Grow: 3}}
		dst = arr.Column(f, rect(0, 0, 80, 200), dst[:0], Padding{Left: -8, Top: -8}, -6, weird)
		if dst[0].Bottom-dst[0].Top != 0 || dst[1].Bottom-dst[1].Top != f.Px(40) {
			t.Fatal("invalid constraint handling", dst)
		}
		p35CheckTracks(t, f, rect(0, 0, 80, 200), Padding{Left: -8, Top: -8}, -6, weird, dst, Vertical)

		// Extreme narrow, empty, reversed and negative-origin parents.
		for _, b := range []gfx.Rect{
			{}, {Left: 10, Top: 10, Right: 10, Bottom: 30}, {Left: 30, Top: 10, Right: 10, Bottom: 30},
			{Left: -50, Top: -80, Right: -49, Bottom: -79}, {Left: -100, Top: -100, Right: -90, Bottom: -95},
			{Left: math.MinInt32 / 2, Top: math.MinInt32 / 2, Right: math.MaxInt32 / 2, Bottom: math.MaxInt32 / 2},
		} {
			for _, axis := range []Axis{Horizontal, Vertical} {
				dst = arr.axis(f, b, dst[:0], Padding{Left: 32767, Top: 32767, Right: 32767, Bottom: 32767}, 32767, cells, axis)
				p35CheckTracks(t, f, b, Padding{Left: 32767, Top: 32767, Right: 32767, Bottom: 32767}, 32767, cells, dst, axis)
				if len(dst) != len(cells) {
					t.Fatal("tail length", len(dst))
				}
			}
		}
	}

	// Grid track multiplication overflow must not trigger a huge allocation.
	var arr Arranger
	rows := make([]CellSpec, 4096)
	cols := make([]CellSpec, 4096)
	if got := arr.Grid(p35Frame(96, false), rect(0, 0, 1000, 1000), nil, Padding{}, 0, 0, rows, cols); len(got) != 0 {
		t.Fatal("grid overflow guard", len(got))
	}

	// Fixed-seed randomized geometry invariants.
	rng := rand.New(rand.NewSource(35))
	for i := 0; i < 2000; i++ {
		dpi := []int32{96, 120, 144, 168, 192}[rng.Intn(5)]
		f := p35Frame(dpi, i%2 == 0)
		ox, oy := int32(rng.Intn(400)-200), int32(rng.Intn(400)-200)
		w, h := int32(rng.Intn(900)), int32(rng.Intn(400))
		b := rect(ox, oy, ox+w, oy+h)
		pad := Padding{Left: int32(rng.Intn(30) - 5), Top: int32(rng.Intn(30) - 5), Right: int32(rng.Intn(30) - 5), Bottom: int32(rng.Intn(30) - 5)}
		gap := int32(rng.Intn(40) - 2)
		n := 1 + rng.Intn(12)
		cs := make([]CellSpec, n)
		for j := range cs {
			cs[j] = CellSpec{Min: int32(rng.Intn(80) - 5), Max: int32(rng.Intn(120) - 10), Grow: uint16(rng.Intn(8))}
		}
		axis := Horizontal
		if i%2 == 1 {
			axis = Vertical
		}
		got := arr.axis(f, b, nil, pad, gap, cs, axis)
		p35CheckTracks(t, f, b, pad, gap, cs, got, axis)
		again := arr.axis(f, b, got[:0], pad, gap, cs, axis)
		if len(again) != len(got) {
			t.Fatal("repeat length")
		}
		for j := range got {
			if got[j] != again[j] {
				t.Fatal("repeat non-determinism", j, got[j], again[j])
			}
		}
	}
}

func TestP35GridStack(t *testing.T) {
	f := p35Frame(144, true)
	var arr Arranger
	rows := []CellSpec{{Min: 30}, {Min: 20, Grow: 1}, {Min: 20, Grow: 2}}
	cols := []CellSpec{{Min: 60}, {Min: 40, Grow: 3}, {Min: 40, Grow: 1}, {Min: 40, Grow: 1}}
	b := rect(-20, 10, 660, 410)
	pad := Padding{Left: 8, Top: 8, Right: 8, Bottom: 8}
	g := arr.Grid(f, b, nil, pad, 6, 10, rows, cols)
	if len(g) != len(rows)*len(cols) {
		t.Fatal("grid length", len(g))
	}
	inner, ok := arrangeInner(b, pad, f)
	if !ok {
		t.Fatal("inner")
	}
	for i, r := range g {
		if !p35Inside(inner, r) {
			t.Fatalf("grid[%d]=%v outside %v", i, r, inner)
		}
		row, col := i/len(cols), i%len(cols)
		if row > 0 {
			prev := g[(row-1)*len(cols)+col]
			if prev.Bottom > r.Top {
				t.Fatal("overlapping rows", prev, r)
			}
		}
		if col > 0 {
			prev := g[i-1]
			if prev.Right > r.Left || prev.Top != r.Top {
				t.Fatal("overlapping columns", prev, r)
			}
		}
	}
	if got := arr.Grid(f, b, nil, pad, 6, 10, nil, cols); len(got) != 0 {
		t.Fatal("empty rows")
	}
	if got := arr.Grid(f, b, nil, pad, 6, 10, rows, nil); len(got) != 0 {
		t.Fatal("empty cols")
	}
	if got := arr.Grid(f, gfx.Rect{}, nil, pad, 6, 10, rows, cols); len(got) != len(rows)*len(cols) {
		t.Fatal("empty parent grid length")
	} else {
		for _, r := range got {
			if r != (gfx.Rect{}) {
				t.Fatal("empty parent stale grid")
			}
		}
	}

	// Stack alignment matrix inside one inner box.
	layers := []CellSpec{
		{Min: 100, MinY: 20, Align: gfx.AlignLeft, VAlign: StackTop},
		{Min: 100, MinY: 20, Align: gfx.AlignCenter, VAlign: StackMiddle},
		{Min: 100, MinY: 20, Align: gfx.AlignRight, VAlign: StackBottom},
	}
	stackPad := Padding{Left: 4, Top: 4, Right: 4, Bottom: 4}
	stackInner, _ := arrangeInner(b, stackPad, f)
	s := arr.Stack(f, b, nil, stackPad, layers)
	if len(s) != len(layers) {
		t.Fatal("stack length")
	}
	for i, r := range s {
		if !p35Inside(stackInner, r) || r.Right-r.Left != f.Px(100) || r.Bottom-r.Top != f.Px(20) {
			t.Fatalf("stack[%d]=%v", i, r)
		}
	}
	if s[0].Left != stackInner.Left || s[0].Top != stackInner.Top {
		t.Fatal("top-left alignment", s[0], stackInner)
	}
	if s[2].Right != stackInner.Right || s[2].Bottom != stackInner.Bottom {
		t.Fatal("bottom-right alignment", s[2], stackInner)
	}
	if s[1].Left <= s[0].Left || s[1].Top <= s[0].Top || s[1].Right >= s[2].Right || s[1].Bottom >= s[2].Bottom {
		t.Fatal("center alignment", s[1])
	}

	// Nesting: a Grid cell becomes the parent of Row and Stack.
	nested := arr.Row(f, g[1*len(cols)+1], nil, Padding{Left: 4, Top: 4, Right: 4, Bottom: 4}, 4, []CellSpec{{Grow: 1}, {Grow: 2}})
	if len(nested) != 2 {
		t.Fatal("nested row")
	}
	for _, r := range nested {
		if !p35Inside(g[1*len(cols)+1], r) {
			t.Fatal("nested escapes grid cell", r)
		}
	}
	over := arr.Stack(f, nested[0], nil, Padding{}, layers)
	for _, r := range over {
		if !p35Inside(nested[0], r) {
			t.Fatal("nested stack escapes", r)
		}
	}
}

type p35SplitView struct {
	arr             Arranger
	h, v            Split
	hFirst, hSecond gfx.Rect
	vFirst, vSecond gfx.Rect
	lastCmd         host.CommandID
	bodyClicks      int
	edit            host.Edit
	focused         bool
}

func (p *p35SplitView) Draw(f *host.Frame) {
	c := f.Theme
	f.Fill(f.Bounds, c.PageCanvas)
	bands := p.arr.Column(f, f.Bounds, nil, Padding{Left: 8, Top: 8, Right: 8, Bottom: 8}, 8, []CellSpec{{Grow: 1}, {Grow: 1}})
	p.hFirst, p.hSecond = p.arr.SplitPane(f, &p.h, f.ID(1), p35CmdH, bands[0], Padding{}, Horizontal)
	p.vFirst, p.vSecond = p.arr.SplitPane(f, &p.v, f.ID(2), p35CmdV, bands[1], Padding{}, Vertical)
	f.Fill(p.hFirst, c.CardSurface)
	f.Fill(p.hSecond, c.SidebarSurface)
	f.Fill(p.vFirst, c.CardSurface)
	f.Fill(p.vSecond, c.SidebarSurface)
	f.Hit(f.ID(10), p35CmdBody, p.hFirst)
	f.Hit(f.ID(11), p35CmdBody, p.hSecond)
	id := f.ID(12)
	_, _ = TextFieldIn(f, id, &p.edit, p.vFirst, p.vFirst)
	p.focused = f.FocusedEditID() == id
}

func (p *p35SplitView) Activate(_ *host.Window, _ host.WidgetID, cmd host.CommandID) {
	p.lastCmd = cmd
	if cmd == p35CmdBody {
		p.bodyClicks++
	}
}

func (p *p35SplitView) Drag(_ host.WidgetID, cmd host.CommandID, pt gfx.Point, start bool) bool {
	switch cmd {
	case p35CmdH:
		return p.h.Drag(pt, start)
	case p35CmdV:
		return p.v.Drag(pt, start)
	}
	return false
}

func p35Grip(first, second gfx.Rect, axis Axis) gfx.Rect {
	if axis == Vertical {
		return rect(first.Left, first.Bottom, first.Right, second.Top)
	}
	return rect(first.Right, first.Top, second.Left, first.Bottom)
}

func p35Mouse(h uintptr, msg uintptr, x, y int32) {
	win32.Send(h, msg, 0, uintptr(x)|uintptr(y)<<16)
	win32.Update(h)
}

func p35Send(h uintptr, msg, wp, lp uintptr) {
	win32.Send(h, msg, wp, lp)
	win32.Update(h)
}

func TestP35SplitPane(t *testing.T) {
	v := &p35SplitView{h: Split{Fraction: 0.33, MinFirst: 40, MinSecond: 40}, v: Split{Fraction: 0.4, MinFirst: 40, MinSecond: 40}}
	err := host.Run(func(a *host.App) error {
		w, e := a.Open(host.Options{Title: "P35 Split", Width: 640, Height: 480, MinWidth: 320, MinHeight: 240}, v)
		if e != nil {
			return e
		}
		defer w.Close()
		h := win32.Active()
		win32.Update(h)

		// Horizontal grip: press, move, release.
		grip := p35Grip(v.hFirst, v.hSecond, Horizontal)
		cx, cy := (grip.Left+grip.Right)/2, (grip.Top+grip.Bottom)/2
		before := v.h.Fraction
		p35Mouse(h, 0x201, cx, cy)
		p35Mouse(h, 0x200, cx+90, cy)
		p35Mouse(h, 0x202, cx+90, cy)
		if v.h.Fraction <= before {
			return fmt.Errorf("horizontal drag did not move: %v -> %v", before, v.h.Fraction)
		}
		grip = p35Grip(v.hFirst, v.hSecond, Horizontal)
		cx = (grip.Left + grip.Right) / 2
		p35Mouse(h, 0x201, cx, cy)
		p35Mouse(h, 0x200, -10000, cy)
		p35Mouse(h, 0x202, -10000, cy)
		if v.h.first != v.h.lo {
			return fmt.Errorf("horizontal lower bound: %d != %d", v.h.first, v.h.lo)
		}
		grip = p35Grip(v.hFirst, v.hSecond, Horizontal)
		cx = (grip.Left + grip.Right) / 2
		p35Mouse(h, 0x201, cx, cy)
		p35Mouse(h, 0x200, 10000, cy)
		p35Mouse(h, 0x202, 10000, cy)
		if v.h.first != v.h.hi {
			return fmt.Errorf("horizontal upper bound: %d != %d", v.h.first, v.h.hi)
		}

		// Vertical grip: real press/move/release and bounds.
		grip = p35Grip(v.vFirst, v.vSecond, Vertical)
		cx, cy = (grip.Left+grip.Right)/2, (grip.Top+grip.Bottom)/2
		before = v.v.Fraction
		p35Mouse(h, 0x201, cx, cy)
		p35Mouse(h, 0x200, cx, cy-60)
		p35Mouse(h, 0x202, cx, cy-60)
		if v.v.Fraction >= before {
			return fmt.Errorf("vertical drag did not move: %v -> %v", before, v.v.Fraction)
		}
		grip = p35Grip(v.vFirst, v.vSecond, Vertical)
		cy = (grip.Top + grip.Bottom) / 2
		p35Mouse(h, 0x201, cx, cy)
		p35Mouse(h, 0x200, cx, 10000)
		p35Mouse(h, 0x202, cx, 10000)
		if v.v.first != v.v.hi {
			return fmt.Errorf("vertical upper bound: %d != %d", v.v.first, v.v.hi)
		}

		// Body click must not be stolen by the divider.
		bodyX := (v.hFirst.Left + v.hFirst.Right) / 2
		bodyY := (v.hFirst.Top + v.hFirst.Bottom) / 2
		beforeClick := v.bodyClicks
		p35Mouse(h, 0x201, bodyX, bodyY)
		p35Mouse(h, 0x202, bodyX, bodyY)
		if v.bodyClicks != beforeClick+1 || v.lastCmd != p35CmdBody {
			return fmt.Errorf("body click lost: %d -> %d cmd=%d", beforeClick, v.bodyClicks, v.lastCmd)
		}

		// Shrink the window then restore: persistent fractions remain valid.
		move := windows.NewLazySystemDLL("user32.dll").NewProc("MoveWindow")
		hf, vf := v.h.Fraction, v.v.Fraction
		move.Call(h, 0, 0, 320, 240, 1)
		p35Send(h, 5, 0, 0)
		if v.hFirst.Right <= v.hFirst.Left || v.vFirst.Bottom <= v.vFirst.Top || !p35Inside(v.hFirst, v.hFirst) {
			return fmt.Errorf("shrunk layout invalid: %v %v", v.hFirst, v.vFirst)
		}
		move.Call(h, 0, 0, 640, 480, 1)
		p35Send(h, 5, 0, 0)
		if math.Abs(v.h.Fraction-hf) > 1e-6 || math.Abs(v.v.Fraction-vf) > 1e-6 {
			return fmt.Errorf("fraction changed on resize: %v %v -> %v %v", hf, vf, v.h.Fraction, v.v.Fraction)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type p35DPIView struct {
	arr    Arranger
	split  Split
	dst    []gfx.Rect
	edit   host.Edit
	grids  []gfx.Rect
	stacks []gfx.Rect
	frames int
	focus  bool
}

var (
	p35DPIRow  = []CellSpec{{Min: 36}, {Grow: 1}}
	p35DPIGrid = []CellSpec{{Min: 32}, {Min: 32}}
	p35DPICols = []CellSpec{{Min: 64}, {Grow: 1}}
)

func (p *p35DPIView) Draw(f *host.Frame) {
	c := f.Theme
	f.Fill(f.Bounds, c.PageCanvas)
	p.frames++
	top := p.arr.Column(f, f.Bounds, p.dst[:0], Padding{Left: 8, Top: 8, Right: 8, Bottom: 8}, 6, p35DPIRow)
	p.dst = top
	first, _ := p.arr.SplitPane(f, &p.split, f.ID(1), p35CmdH, top[1], Padding{}, Horizontal)
	p.grids = p.arr.Grid(f, first, nil, Padding{Left: 6, Top: 6, Right: 6, Bottom: 6}, 6, 8, p35DPIGrid, p35DPICols)
	if len(p.grids) == 4 {
		id := f.ID(10)
		_, _ = TextFieldIn(f, id, &p.edit, p.grids[1], first)
		p.focus = f.FocusedEditID() == id
	}
	p.stacks = p.arr.Stack(f, p.grids[3], nil, Padding{}, []CellSpec{{Min: 80, MinY: 20, Align: gfx.AlignRight, VAlign: StackBottom}})
}

func (*p35DPIView) Activate(*host.Window, host.WidgetID, host.CommandID) {}

func TestP35LayoutDPIAndHandles(t *testing.T) {
	// Pure geometry matrix across DPI x theme with independent Arrangers.
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		for _, dark := range []bool{false, true} {
			f := p35Frame(dpi, dark)
			var a1, a2 Arranger
			b := rect(-30, 20, 530, 320)
			r1 := a1.Row(f, b, nil, Padding{Left: 6, Top: 6, Right: 6, Bottom: 6}, 8, []CellSpec{{Min: 40}, {Grow: 2}, {Grow: 1}})
			r2 := a2.Row(f, b, nil, Padding{Left: 6, Top: 6, Right: 6, Bottom: 6}, 8, []CellSpec{{Min: 40}, {Grow: 2}, {Grow: 1}})
			p35CheckTracks(t, f, b, Padding{Left: 6, Top: 6, Right: 6, Bottom: 6}, 8, []CellSpec{{Min: 40}, {Grow: 2}, {Grow: 1}}, r1, Horizontal)
			for i := range r1 {
				if r1[i] != r2[i] {
					t.Fatal("cross-arranger leak", dpi, dark)
				}
			}
		}
	}

	// Two real windows at different injected DPIs and distinct themes.
	p1 := &p35DPIView{split: Split{Fraction: 0.45, MinFirst: 20, MinSecond: 40}}
	p2 := &p35DPIView{split: Split{Fraction: 0.45, MinFirst: 20, MinSecond: 40}}
	p2.edit.RequestFocus()
	err := host.Run(func(a *host.App) error {
		w1, e := a.Open(host.Options{Title: "P35 DPI 96", Width: 460, Height: 320, Theme: gfx.DefaultTheme(false)}, p1)
		if e != nil {
			return e
		}
		defer w1.Close()
		h1 := win32.Active()
		w2, e := a.Open(host.Options{Title: "P35 DPI 192", Width: 460, Height: 320, Theme: gfx.DefaultTheme(true)}, p2)
		if e != nil {
			return e
		}
		defer w2.Close()
		h2 := win32.Active()
		if h1 == 0 || h2 == 0 || h1 == h2 {
			return fmt.Errorf("dual HWND lookup failed: %d %d", h1, h2)
		}
		p35Send(h1, 0x2e0, 96|96<<16, 0)
		p35Send(h2, 0x2e0, 192|192<<16, 0)
		w1.SetTheme(gfx.DefaultTheme(false))
		w2.SetTheme(gfx.DefaultTheme(true))
		if w1.DPI() != 96 || w2.DPI() != 192 {
			return fmt.Errorf("dual DPI injection failed: %d %d", w1.DPI(), w2.DPI())
		}
		win32.Update(h1)
		win32.Update(h2)
		if !p2.focus || p2.edit.Value != "" || len(p1.grids) != 4 || len(p2.grids) != 4 {
			return fmt.Errorf("native edit or grid missing: focus=%v grids=%d/%d", p2.focus, len(p1.grids), len(p2.grids))
		}
		h96 := p1.grids[1].Bottom - p1.grids[1].Top
		h192 := p2.grids[1].Bottom - p2.grids[1].Top
		if p1.grids[1].Right-p1.grids[1].Left <= 0 || p2.grids[1].Right-p2.grids[1].Left <= 0 || h192 != 2*h96 {
			return fmt.Errorf("DPI scaling did not diverge: %v %v", p1.grids[1], p2.grids[1])
		}
		warm := func() {
			for _, dpi := range []int32{96, 120, 144, 168, 192} {
				for _, dark := range []bool{false, true} {
					p35Send(h1, 0x2e0, uintptr(dpi)|uintptr(dpi)<<16, 0)
					w1.SetTheme(gfx.DefaultTheme(dark))
					win32.Update(h1)
				}
			}
		}
		warm()
		g0, u0, err := uitest.StableHandleBaseline(scrollHandleCounts)
		if err != nil {
			return err
		}
		for round := 0; round < 30; round++ {
			dpi := []int32{96, 120, 144, 168, 192}[round%5]
			w1.SetTheme(gfx.DefaultTheme(round%2 == 0))
			p35Send(h1, 0x2e0, uintptr(dpi)|uintptr(dpi)<<16, 0)
			w2.SetTheme(gfx.DefaultTheme(round%2 == 1))
			win32.Update(h1)
			win32.Update(h2)
			if len(p1.grids) != 4 || len(p2.stacks) != 1 {
				return fmt.Errorf("round %d layout missing", round)
			}
		}
		g1, u1 := scrollHandleCounts()
		t.Logf("P35 DPI/theme handles after 30 rounds: GDI %d -> %d, USER %d -> %d", g0, g1, u0, u1)
		if g1 > g0 || u1 > u0 {
			return fmt.Errorf("handles grew: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestP35LayoutReuse(t *testing.T) {
	f := p35Frame(144, false)
	var arr Arranger
	short := []CellSpec{{Min: 20}, {Grow: 1}}
	long := []CellSpec{{Min: 10}, {Grow: 1}, {Min: 30, Max: 40}, {Grow: 2}, {Min: 15}}
	longCopy := append([]CellSpec(nil), long...)
	pad := Padding{Left: 4, Top: 4, Right: 4, Bottom: 4}
	b := rect(0, 0, 400, 200)
	dst := make([]gfx.Rect, 3, 12)
	for i := range dst {
		dst[i] = gfx.Rect{Left: -99, Top: -99, Right: -99, Bottom: -99}
	}
	_ = arr.Row(f, b, dst[:0], pad, 6, short)
	got := arr.Row(f, b, dst[:0], pad, 6, long)
	if len(got) != len(long) {
		t.Fatal("reuse length")
	}
	for i, r := range got {
		if r == (gfx.Rect{Left: -99, Top: -99, Right: -99, Bottom: -99}) {
			t.Fatal("stale sentinel", i)
		}
	}
	for i := range long {
		if long[i] != longCopy[i] {
			t.Fatal("input mutated", i)
		}
	}
	if pad != (Padding{Left: 4, Top: 4, Right: 4, Bottom: 4}) || b != (rect(0, 0, 400, 200)) {
		t.Fatal("input rect or padding mutated")
	}
	// Empty parent must clear the reused destination.
	got = arr.Column(f, gfx.Rect{}, got[:0], pad, 6, long)
	for i, r := range got {
		if r != (gfx.Rect{}) {
			t.Fatal("stale rect after empty parent", i, r)
		}
	}

	// Warm up capacity, then verify zero allocations on pure geometry paths.
	var warm Arranger
	wdst := make([]gfx.Rect, 0, len(long))
	_ = warm.Row(f, b, wdst, pad, 6, long)
	_ = warm.Column(f, b, wdst, pad, 6, long)
	if n := testing.AllocsPerRun(200, func() {
		wdst = warm.Row(f, b, wdst[:0], pad, 6, long)
	}); n != 0 {
		t.Fatalf("Row allocations = %v", n)
	}
	if n := testing.AllocsPerRun(200, func() {
		wdst = warm.Column(f, b, wdst[:0], pad, 6, long)
	}); n != 0 {
		t.Fatalf("Column allocations = %v", n)
	}
	if size := int(unsafe.Sizeof(gfx.Rect{})); size != 16 {
		t.Fatal("unexpected rect layout", size)
	}
}

var (
	p35BenchRow   = []CellSpec{{Min: 40}, {Grow: 2}, {Min: 60, Max: 120, Grow: 3}, {Grow: 1}}
	p35BenchCol   = []CellSpec{{Min: 36}, {Grow: 1}, {Grow: 2}, {Min: 24, Grow: 1}}
	p35BenchRows  = []CellSpec{{Min: 28}, {Grow: 1}, {Min: 28, Grow: 2}}
	p35BenchCols  = []CellSpec{{Min: 60}, {Grow: 2}, {Min: 80, Max: 160, Grow: 3}, {Grow: 1}}
	p35BenchBox   = rect(0, 0, 960, 640)
	p35BenchPad   = Padding{Left: 8, Top: 8, Right: 8, Bottom: 8}
	p35BenchFrame = &host.Frame{DPI: 144, Theme: gfx.DefaultTheme(false)}
)

func p35LargeSpecs(n int) []CellSpec {
	out := make([]CellSpec, n)
	for i := range out {
		out[i] = CellSpec{Min: 8, Max: 64, Grow: uint16(i%7 + 1)}
	}
	return out
}

func BenchmarkP35Row(b *testing.B) {
	var a Arranger
	var dst []gfx.Rect
	b.ReportAllocs()
	for b.Loop() {
		dst = a.Row(p35BenchFrame, p35BenchBox, dst[:0], p35BenchPad, 8, p35BenchRow)
	}
	_ = dst
}

func BenchmarkP35Column(b *testing.B) {
	var a Arranger
	var dst []gfx.Rect
	b.ReportAllocs()
	for b.Loop() {
		dst = a.Column(p35BenchFrame, p35BenchBox, dst[:0], p35BenchPad, 8, p35BenchCol)
	}
	_ = dst
}

func BenchmarkP35Grid(b *testing.B) {
	var a Arranger
	var dst []gfx.Rect
	b.ReportAllocs()
	for b.Loop() {
		dst = a.Grid(p35BenchFrame, p35BenchBox, dst[:0], p35BenchPad, 6, 8, p35BenchRows, p35BenchCols)
	}
	_ = dst
}

func BenchmarkP35RowReuse(b *testing.B) {
	var a Arranger
	dst := make([]gfx.Rect, 0, len(p35BenchRow))
	b.ReportAllocs()
	for b.Loop() {
		dst = a.Row(p35BenchFrame, p35BenchBox, dst[:0], p35BenchPad, 8, p35BenchRow)
	}
}

func BenchmarkP35ColumnReuse(b *testing.B) {
	var a Arranger
	dst := make([]gfx.Rect, 0, len(p35BenchCol))
	b.ReportAllocs()
	for b.Loop() {
		dst = a.Column(p35BenchFrame, p35BenchBox, dst[:0], p35BenchPad, 8, p35BenchCol)
	}
}

func BenchmarkP35GridReuse(b *testing.B) {
	var a Arranger
	dst := make([]gfx.Rect, 0, len(p35BenchRows)*len(p35BenchCols))
	b.ReportAllocs()
	for b.Loop() {
		dst = a.Grid(p35BenchFrame, p35BenchBox, dst[:0], p35BenchPad, 6, 8, p35BenchRows, p35BenchCols)
	}
}

func BenchmarkP35RowCold(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		var a Arranger
		_ = a.Row(p35BenchFrame, p35BenchBox, nil, p35BenchPad, 8, p35BenchRow)
	}
}

func BenchmarkP35ColumnCold(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		var a Arranger
		_ = a.Column(p35BenchFrame, p35BenchBox, nil, p35BenchPad, 8, p35BenchCol)
	}
}

func BenchmarkP35RowLarge(b *testing.B) {
	specs := p35LargeSpecs(128)
	var a Arranger
	var dst []gfx.Rect
	b.ReportAllocs()
	for b.Loop() {
		dst = a.Row(p35BenchFrame, p35BenchBox, dst[:0], p35BenchPad, 4, specs)
	}
	_ = dst
}

func BenchmarkP35ColumnLarge(b *testing.B) {
	specs := p35LargeSpecs(128)
	var a Arranger
	var dst []gfx.Rect
	b.ReportAllocs()
	for b.Loop() {
		dst = a.Column(p35BenchFrame, p35BenchBox, dst[:0], p35BenchPad, 4, specs)
	}
	_ = dst
}

func BenchmarkP35GridLarge(b *testing.B) {
	rows, cols := p35LargeSpecs(12), p35LargeSpecs(24)
	var a Arranger
	var dst []gfx.Rect
	b.ReportAllocs()
	for b.Loop() {
		dst = a.Grid(p35BenchFrame, p35BenchBox, dst[:0], p35BenchPad, 4, 4, rows, cols)
	}
	_ = dst
}

func TestP35IndependentLayersAndWideSpans(t *testing.T) {
	f := p35Frame(96, false)
	var a Arranger
	b := gfx.Rect{Left: -10, Top: -20, Right: 90, Bottom: 60}
	cells := []CellSpec{{Grow: 1}, {Grow: 1}, {Min: 120, MinY: 90}}
	for i, r := range a.Stack(f, b, nil, Padding{}, cells) {
		if r != b {
			t.Errorf("layer %d shrank because other layers were present: %v", i, r)
		}
	}
	wide := gfx.Rect{Left: math.MinInt32, Top: math.MinInt32, Right: math.MaxInt32, Bottom: math.MaxInt32}
	track := cells[:1]
	for _, r := range []gfx.Rect{a.Row(f, wide, nil, Padding{}, 0, track)[0], a.Column(f, wide, nil, Padding{}, 0, track)[0], a.Grid(f, wide, nil, Padding{}, 0, 0, track, track)[0], a.Stack(f, wide, nil, Padding{}, track)[0]} {
		if r != wide {
			t.Errorf("span wrapped before layout: %v", r)
		}
	}
	b.Right = b.Left + 5
	shrunk := a.Row(f, b, nil, Padding{}, 0, []CellSpec{{Min: 10}, {Min: 10}, {Min: 10}})
	for _, r := range shrunk {
		if r.Right-r.Left > 2 {
			t.Errorf("shrink remainder biased: %v", shrunk)
		}
	}
}
