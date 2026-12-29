package widget

import (
	"os"
	"runtime"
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

func panelAlphaFrame(t *testing.T, dark bool) (*host.Frame, *gfx.Surface) {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	f := &host.Frame{DPI: 96, Theme: gfx.DefaultTheme(dark), Raster: new(gfx.Raster)}
	f.Bounds = rect(0, 0, 420, 260)
	s := gfx.NewDIB(0, f.Bounds.Right, f.Bounds.Bottom)
	if s == nil {
		t.Fatal("panel alpha DIB")
	}
	t.Cleanup(s.Close)
	t.Cleanup(f.Raster.Close)
	f.DC = s.DC()
	return f, s
}

func panelAlphaMix(bg, fg gfx.Color, alpha uint8) gfx.Color {
	a := uint32(alpha)
	channel := func(shift uint) uint32 {
		b, f := (uint32(bg)>>shift)&255, (uint32(fg)>>shift)&255
		premul := (f*a + 127) / 255
		return premul + (b*(255-a)+127)/255
	}
	return gfx.Color(channel(16)<<16 | channel(8)<<8 | channel(0))
}

func TestPanelAlphaRendering(t *testing.T) {
	for _, dark := range []bool{false, true} {
		name := "light"
		if dark {
			name = "dark"
		}
		t.Run(name, func(t *testing.T) { checkPanelAlpha(t, dark) })
	}
}

func checkPanelAlpha(t *testing.T, dark bool) {
	f, s := panelAlphaFrame(t, dark)
	c := f.Theme
	r := rect(40, 36, 376, 214)
	const radius = int32(18)
	width := int(f.Bounds.Right)
	rgb := func(p uint32) uint32 { return p & 0xffffff }
	reset := func() {
		f.Fill(f.Bounds, c.Canvas)
		gfx.Flush()
	}

	reset()
	PanelAlpha(f, r, radius, c.Border, c.CardSurface, 255)
	gfx.Flush()
	wantOpaque := slices.Clone(s.Pixels())
	reset()
	Panel(f, r, radius, c.Border, c.CardSurface)
	gfx.Flush()
	if !slices.Equal(s.Pixels(), wantOpaque) {
		t.Fatal("PanelAlpha(255) is not visually equal to Panel")
	}

	reset()
	before := slices.Clone(s.Pixels())
	PanelAlpha(f, r, radius, c.Border, c.CardSurface, 0)
	gfx.Flush()
	if !slices.Equal(s.Pixels(), before) {
		t.Fatal("PanelAlpha(0) changed pixels")
	}

	reset()
	PanelAlpha(f, r, radius, c.Border, c.CardSurface, 128)
	gfx.Flush()
	pix := s.Pixels()
	wantFill := rgb(uint32(panelAlphaMix(c.Canvas, c.CardSurface, 128)))
	wantEdge := rgb(uint32(panelAlphaMix(c.Canvas, c.Border, 128)))
	centerX, centerY := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	if got := rgb(pix[int(centerY)*width+int(centerX)]); got != wantFill {
		t.Fatalf("center = %06x, want %06x", got, wantFill)
	}
	if got := rgb(pix[int(r.Top)*width+int(centerX)]); got != wantEdge {
		t.Fatalf("top edge = %06x, want %06x", got, wantEdge)
	}
	if got := rgb(pix[int(centerY)*width+int(r.Left)]); got != wantEdge {
		t.Fatalf("left edge = %06x, want %06x", got, wantEdge)
	}
	if got := rgb(pix[int(r.Top)*width+int(r.Left)]); got != rgb(uint32(c.Canvas)) {
		t.Fatalf("outside corner = %06x, want background %06x", got, rgb(uint32(c.Canvas)))
	}

	inner := inset(r, 1)
	inside := 0
	for y := inner.Top; y < inner.Bottom; y++ {
		for x := inner.Left; x < inner.Right; x++ {
			if gfx.Coverage(gfx.RoundedRectDistance(inner, float64(x)+0.5, float64(y)+0.5, radius-1)) != 255 {
				continue
			}
			inside++
			if got := rgb(pix[int(y)*width+int(x)]); got != wantFill {
				t.Fatalf("interior (%d,%d) = %06x, want uniform %06x (seam)", x, y, got, wantFill)
			}
		}
	}
	if inside == 0 {
		t.Fatal("no full-coverage interior pixels")
	}
	for y := r.Top; y < r.Bottom; y++ {
		for x := r.Left; x < r.Right; x++ {
			if pix[int(y)*width+int(x)] == 0 {
				t.Fatalf("black artifact at (%d,%d)", x, y)
			}
		}
	}
}

type controlsExtrasPage struct {
	linkState, disabledState host.State
	linkR, disabledR         gfx.Rect
	groupR                   gfx.Rect
	active                   host.CommandID
	got                      []host.CommandID
}

func (p *controlsExtrasPage) Draw(f *host.Frame) {
	px := f.Px
	p.linkR = rect(px(12), px(40), px(180), px(66))
	p.disabledR = rect(px(12), px(70), px(180), px(96))
	p.linkState = Link(f, f.ID(1), 61, p.linkR, "查看文档", false)
	p.disabledState = Link(f, f.ID(2), 62, p.disabledR, "禁用链接", true)
	p.groupR = rect(px(12), px(120), px(390), px(154))
	ButtonGroup(f, f.ID(3), p.groupR, []Tab{{71, "日志"}, {72, "指标"}, {73, "告警"}}, p.active)
}

func (p *controlsExtrasPage) Activate(_ *host.Window, _ host.WidgetID, cmd host.CommandID) {
	p.got = append(p.got, cmd)
	if cmd >= 71 && cmd <= 73 {
		p.active = cmd
	}
}

func TestLinkAndButtonGroupRendering(t *testing.T) {
	v := &controlsExtrasPage{active: 71}
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 440, Height: 300}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		w.SetTheme(gfx.DefaultTheme(false))
		w.Invalidate()
		snap := w.Snapshot()
		if snap == nil || v.disabledState != (host.State{}) {
			t.Fatalf("initial extras frame: disabled=%+v", v.disabledState)
		}
		h := win32.Active()
		if h == 0 {
			t.Fatal("missing active extras window")
		}
		center := func(r gfx.Rect) gfx.Point {
			return gfx.Point{X: (r.Left + r.Right) / 2, Y: (r.Top + r.Bottom) / 2}
		}
		hover := center(v.linkR)
		hp := uintptr(hover.X) | uintptr(hover.Y)<<16
		win32.Send(h, 0x200, 0, hp)
		snap = w.Snapshot()
		if snap == nil || !v.linkState.Hovered {
			t.Fatalf("link hover state = %+v", v.linkState)
		}
		win32.Send(h, 0x201, 0, hp)
		win32.Send(h, 0x202, 0, hp)
		w.Snapshot()
		if !slices.Contains(v.got, host.CommandID(61)) {
			t.Fatal("link click did not activate")
		}
		dp := center(v.disabledR)
		dpt := uintptr(dp.X) | uintptr(dp.Y)<<16
		win32.Send(h, 0x201, 0, dpt)
		win32.Send(h, 0x202, 0, dpt)
		w.Snapshot()
		if slices.Contains(v.got, host.CommandID(62)) {
			t.Fatal("disabled link activated")
		}

		inner := inset(v.groupR, 1)
		gp := gfx.Point{X: inner.Left + (inner.Right-inner.Left)/2, Y: (inner.Top + inner.Bottom) / 2}
		gpt := uintptr(gp.X) | uintptr(gp.Y)<<16
		win32.Send(h, 0x201, 0, gpt)
		win32.Send(h, 0x202, 0, gpt)
		snap = w.Snapshot()
		if v.active != 72 || !slices.Contains(v.got, host.CommandID(72)) {
			t.Fatalf("button group click active=%d got=%v", v.active, v.got)
		}
		c := gfx.DefaultTheme(false)
		y := inner.Top + 3*int32(w.DPI())/96
		if got := formPixel(snap, gp.X, y); got != c.AccentSoft {
			t.Fatalf("active button group background = %06x want %06x", got, c.AccentSoft)
		}
		width := inner.Right - inner.Left
		for i := int32(1); i < 3; i++ {
			x := inner.Left + width*i/3
			if got := formPixel(snap, x, y); got != c.Border {
				t.Fatalf("separator %d at %d = %06x want %06x", i, x, got, c.Border)
			}
			if got := formPixel(snap, x-1, y); got == c.Border {
				t.Fatalf("double separator at %d", x-1)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
