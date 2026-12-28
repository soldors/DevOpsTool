package widget

import (
	"image"
	"math"
	"runtime"
	"slices"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

type formPage struct {
	rows             [4]gfx.Rect
	states           [4]host.State
	checked          [3]bool
	disabled, opened bool
	items            []MenuItem
	commands         []host.CommandID
	width            int32
}

func (p *formPage) Draw(f *host.Frame) {
	for i := range p.rows {
		y := int32(48 + i*36)
		p.rows[i] = rect(f.Px(12), f.Px(y), f.Px(12)+p.width, f.Px(y+30))
	}
	p.states[0] = CheckBox(f, f.ID(1), 1, p.rows[0], "复选", p.checked[0], p.disabled)
	p.states[1] = Radio(f, f.ID(2), 2, p.rows[1], "单选", p.checked[1], p.disabled)
	p.states[2] = Switch(f, f.ID(3), 3, p.rows[2], "开关", p.checked[2], p.disabled)
	p.states[3] = Select(f, f.ID(4), 4, p.rows[3], p.items, "请选择", p.disabled)
}

func (p *formPage) Activate(w *host.Window, id host.WidgetID, cmd host.CommandID) {
	p.commands = append(p.commands, cmd)
	switch cmd {
	case 1, 3:
		p.checked[cmd-1] = !p.checked[cmd-1]
	case 2:
		p.checked[1] = true
	case 4:
		p.opened = OpenMenu(w, id, p.items)
	default:
		for i := range p.items {
			p.items[i].Checked = p.items[i].Command == cmd
		}
	}
}

func TestFormInput(t *testing.T) {
	err := host.Run(func(a *host.App) error {
		items := []MenuItem{
			{Command: 5, Label: "每秒", Checked: true},
			{Command: 6, Label: "不可用", Disabled: true},
			{Command: 7, Label: "每分钟"},
		}
		p := &formPage{width: 200, items: slices.Clone(items)}
		w, err := a.Open(host.Options{Width: 320, Height: 340}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		if h == 0 {
			t.Fatal("missing active form window")
		}
		key := func(k uintptr) { win32.Send(h, 0x100, k, 0) }
		mouse := func(msg uintptr, row int) {
			r := p.rows[row]
			// Hit the trailing blank space, well beyond the indicator and text.
			win32.Send(h, msg, 0, uintptr(r.Right-1)|uintptr((r.Top+r.Bottom)/2)<<16)
		}
		for i := range p.rows {
			mouse(0x200, i)
			if w.Snapshot() == nil || !p.states[i].Hovered {
				t.Fatalf("hover row %d: %+v", i, p.states)
			}
			mouse(0x201, i)
			if w.Snapshot() == nil || !p.states[i].Focused || !p.states[i].Pressed {
				t.Fatalf("press row %d: %+v", i, p.states)
			}
			mouse(0x202, i)
		}
		if !p.opened || !slices.Equal(items, p.items) || p.checked != [3]bool{true, true, true} {
			t.Fatalf("clicks: %+v", p)
		}
		key(40) // Down skips the disabled item.
		key(13)
		if w.Snapshot() == nil || !p.states[3].Focused || !p.items[2].Checked {
			t.Fatalf("selection or focus restoration: %+v", p)
		}
		for _, k := range []uintptr{32, 13, 32, 13} {
			key(9)
			key(k)
		}
		key(27) // Dismiss the reopened menu.
		if !slices.Equal(p.commands, []host.CommandID{1, 2, 3, 4, 7, 1, 2, 3, 4}) || p.checked != [3]bool{false, true, false} {
			t.Fatalf("keyboard: %+v", p)
		}

		p.disabled = true
		p.commands = nil
		w.Invalidate()
		for i := range p.rows {
			mouse(0x201, i)
			mouse(0x202, i)
			key(9)
			key(32)
		}
		if w.Snapshot() == nil || p.states != [4]host.State{} || len(p.commands) != 0 {
			t.Fatalf("disabled controls: %+v", p)
		}
		p.disabled = false
		for _, rows := range [][]MenuItem{
			nil,
			{{Label: "未绑定"}},
			{{Command: 5, Label: "不可用", Checked: true, Disabled: true}},
		} {
			p.items = rows
			w.Invalidate()
			mouse(0x201, 3)
			mouse(0x202, 3)
			if w.Snapshot() == nil || p.states[3] != (host.State{}) || len(p.commands) != 0 {
				t.Fatalf("select without enabled items: %+v", p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func formPixel(img *image.RGBA, x, y int32) gfx.Color {
	p := img.RGBAAt(int(x), int(y))
	return gfx.RGB(p.R, p.G, p.B)
}

func TestFormRendering(t *testing.T) {
	err := host.Run(func(a *host.App) error {
		p := &formPage{checked: [3]bool{true, true, true}, width: 240}
		w, err := a.Open(host.Options{Width: 320, Height: 400}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		if h == 0 {
			t.Fatal("missing active form window")
		}
		for _, dpi := range []uintptr{96, 120, 144, 168, 192} {
			win32.Send(h, 0x2e0, dpi|dpi<<16, 0) // WM_DPICHANGED
			for _, dark := range []bool{false, true} {
				c := gfx.DefaultTheme(dark)
				w.SetTheme(c)
				p.width = 240
				w.Invalidate()
				img := w.Snapshot()
				if img == nil || w.DPI() != int32(dpi) {
					t.Fatalf("missing frame at %d DPI", dpi)
				}
				radius := int32((9*dpi + 48) / 96)
				for i, want := range []gfx.Color{c.Accent, c.AccentOnFill, c.AccentOnFill} {
					r := p.rows[i]
					x, y := r.Left+radius, (r.Top+r.Bottom)/2
					switch i {
					case 0: // Sample the fill above the check.
						y -= radius / 2
					case 2: // The checked thumb sits on the right.
						x += 2 * radius
					}
					if got := formPixel(img, x, y); got != want {
						t.Fatalf("dpi=%d dark=%v row=%d: got %x want %x", dpi, dark, i, got, want)
					}
				}
				for _, width := range []int32{1, 4, 7, 17, 31} {
					p.width = width
					w.Invalidate()
					img = w.Snapshot()
					if img == nil {
						t.Fatal("missing narrow frame")
					}
					for i, r := range p.rows {
						for y := r.Top; y < r.Bottom; y++ {
							if formPixel(img, r.Left-1, y) != c.PageCanvas || formPixel(img, r.Right, y) != c.PageCanvas {
								t.Fatalf("dpi=%d dark=%v row=%d width=%d overflow at y=%d", dpi, dark, i, width, y)
							}
						}
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestFormSelectLabel(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s := gfx.NewDIB(0, 200, 32)
	if s == nil {
		t.Fatal("missing select surface")
	}
	defer s.Close()
	f := &host.Frame{
		DC: s.DC(), DPI: 96, Theme: gfx.DefaultTheme(false),
		Fonts: gfx.NewFontSet(96, gfx.QualityStandard), Raster: &gfx.Raster{},
	}
	defer f.Fonts.Close()
	defer f.Raster.Close()
	r := rect(0, 0, 200, 32)
	items := []MenuItem{
		{Command: 5, Label: "每秒"},
		{Command: 6, Label: "每分钟", Disabled: true},
		{Command: 7, Label: "每小时"},
	}
	for _, checked := range []bool{false, true} {
		items[1].Checked, items[2].Checked = checked, checked
		before := slices.Clone(items)
		f.Fill(r, f.Theme.PageCanvas)
		Select(f, 0, 0, r, items, "请选择", true)
		gfx.Flush()
		got := slices.Clone(s.Pixels())

		want := "请选择"
		if checked {
			want = "每分钟"
		}
		f.Fill(r, f.Theme.PageCanvas)
		Button(f, 0, 0, r, want, Dropdown|Disabled)
		gfx.Flush()
		if !slices.Equal(got, s.Pixels()) || !slices.Equal(items, before) {
			t.Fatalf("expected label %q and unchanged items: %+v", want, items)
		}
	}
}

func TestFormProgress(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s := gfx.NewDIB(0, 80, 16)
	if s == nil {
		t.Fatal("missing progress surface")
	}
	defer s.Close()
	f := &host.Frame{DC: s.DC(), DPI: 96, Raster: &gfx.Raster{}}
	defer f.Raster.Close()
	for _, dark := range []bool{false, true} {
		c := gfx.DefaultTheme(dark)
		f.Theme = c
		for _, tc := range []struct {
			fraction float64
			width    int
		}{
			{math.NaN(), 0}, {math.Inf(-1), 0}, {-1, 0}, {0, 0}, {1.0 / 64, 1}, {0.5, 32}, {1, 64}, {2, 64}, {math.Inf(1), 64},
		} {
			f.Fill(rect(0, 0, 80, 16), c.PageCanvas)
			Progress(f, rect(8, 1, 72, 2), tc.fraction)
			Progress(f, rect(8, 4, 72, 12), tc.fraction)
			Progress(f, rect(10, 13, 8, 15), tc.fraction)
			gfx.Flush()
			for i, px := range s.Pixels() {
				x, y := i%80, i/80
				want := c.PageCanvas
				if x >= 8 && x < 72 && (y == 1 || y >= 4 && y < 12) {
					// Check the full one-pixel bar and the center of both
					// halves of the rounded bar, away from antialiased edges.
					if y != 1 && !(y == 8 && (x == 24 || x == 56)) {
						continue
					}
					want = c.Border
					if x-8 < tc.width {
						want = c.Accent
					}
				}
				if got := gfx.RGB(byte(px>>16), byte(px>>8), byte(px)); got != want {
					t.Fatalf("dark=%v fraction=%v at (%d,%d): got %x want %x", dark, tc.fraction, x, y, got, want)
				}
			}
		}
	}
}
