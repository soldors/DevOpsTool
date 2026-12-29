package host

import (
	"image"
	"image/color"
	"runtime"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

func TestTrayFailuresClickAndRestore(t *testing.T) {
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "tray", Width: 320, Height: 220, IconICO: testICO(16, 32)}, &testView{cmd: 1})
		if err != nil {
			return err
		}
		defer w.Close()
		win32.Show(w.hwnd, 3)
		w.Hide()
		w.Show()
		if !win32.Zoomed(w.hwnd) {
			t.Fatal("lost maximized state")
		}
		allow := false
		shell := func(op uint32, d *win32.NotifyIconDataW) bool {
			if d.HIcon == 0 || d.HIcon == w.iconLarge {
				t.Fatal("tray did not take a separate copy")
			}
			return allow
		}
		// Warm up the system icon copy path before measuring failed attempts.
		if _, err := w.newTray(TrayOptions{}, shell); err == nil {
			t.Fatal("missing registration failure")
		}
		g, u := childHandles()
		for i := 0; i < 10; i++ {
			if tr, err := w.newTray(TrayOptions{}, shell); err == nil || tr != nil || len(w.trays) != 0 {
				t.Fatal("failed registration left a tray")
			}
		}
		assertHandles(t, g, u)
		allow = true
		var events []TrayEvent
		tr, err := w.newTray(TrayOptions{OnEvent: func(_ *Window, e TrayEvent) { events = append(events, e) }}, shell)
		if err != nil {
			return err
		}
		defer tr.Close()
		if tr.icon == w.iconLarge || !tr.ownsIcon {
			t.Fatal("borrowed window icon")
		}
		old := tr.icon
		if err := w.SetIconICO(testICO(16, 32)); err != nil {
			return err
		}
		if tr.icon != old || tr.icon == w.iconLarge {
			t.Fatal("tray lost its independent icon")
		}
		for _, lp := range []uintptr{0x201, 0x202, 0x203, 0x202, 0x201, 0x202} {
			win32.Send(w.hwnd, wmTray, uintptr(tr.id), lp)
		}
		if len(events) != 3 || events[0] != TrayClick || events[1] != TrayDoubleClick || events[2] != TrayClick {
			t.Fatalf("tray events %v", events)
		}
		allow = false
		w.Hide()
		w.readdTrays()
		if tr.attached || tr.Notify("", "") == nil || tr.SetTooltip("lost") == nil || tr.SetIconICO(testICO(16)) == nil || tr.icon != old || !win32.IsWindowVisible(w.hwnd) {
			t.Fatal("failed re-registration must not strand a hidden window or accept updates")
		}
		allow = true
		w.readdTrays()
		if !tr.attached || tr.Notify("ready", "ok") != nil {
			t.Fatal("tray recovery failed")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestFrameClipTextAndImage(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s := gfx.NewDIB(0, 200, 100)
	if s == nil {
		t.Fatal("DIB")
	}
	defer s.Close()
	fonts := gfx.NewFontSet(96, gfx.QualityStandard)
	defer fonts.Close()
	var raster gfx.Raster
	defer raster.Close()
	f := &Frame{DC: s.DC(), Bounds: gfx.Rect{Right: 200, Bottom: 100}, Raster: &raster, Fonts: fonts, DPI: 96, alphaSurface: s}
	r := gfx.Rect{Right: 100, Bottom: 40}
	im := image.NewRGBA(image.Rect(0, 0, 100, 40))
	for y := 0; y < 40; y++ {
		for x := 0; x < 100; x++ {
			c := color.RGBA{B: 255, A: 255}
			if x < 50 {
				c = color.RGBA{R: 255, A: 255}
			}
			im.SetRGBA(x, y, c)
		}
	}
	img, err := gfx.NewImage(im)
	if err != nil {
		t.Fatal(err)
	}
	defer img.Close()
	text := func() { f.Text(r, gfx.FontBody, gfx.DefaultTheme(false).Text, "WinUI 中文 AB", gfx.AlignLeft) }
	wrapped := func() { f.TextWrapped(r, gfx.FontBody, gfx.DefaultTheme(false).Text, "WinUI 中文\n第二行") }
	for _, mode := range []Backdrop{BackdropNone, BackdropMica, BackdropAcrylic} {
		f.effectiveBackdrop = mode
		for _, draw := range []func(){text, wrapped, func() { f.Image(r, img) }} {
			clear(s.Pixels())
			draw()
			gfx.Flush()
			reference := append([]uint32(nil), s.Pixels()...)
			clear(s.Pixels())
			f.WithClip(gfx.Rect{Left: 12, Right: 110, Bottom: 36}, func() {
				f.WithClip(gfx.Rect{Left: 5, Right: 79, Top: 4, Bottom: 40}, draw)
				f.WithClip(gfx.Rect{Left: 130, Right: 199, Bottom: 40}, draw)
			})
			gfx.Flush()
			visible := 0
			for i, got := range s.Pixels() {
				x, y := i%200, i/200
				want := uint32(0)
				if x >= 12 && x < 79 && y >= 4 && y < 36 {
					want = reference[i]
				}
				if got != want {
					t.Fatalf("mode %d at %d,%d pixel=%08x want=%08x", mode, x, y, got, want)
				}
				if got != 0 {
					visible++
				}
			}
			if visible == 0 {
				t.Fatal("empty visible region")
			}
		}
	}
}

type shortcutEditPage struct {
	editPage
	legacy []uint32
	events []KeyEvent
}

func (v *shortcutEditPage) KeyDown(_ *Window, k uint32) bool {
	v.legacy = append(v.legacy, k)
	return k == 13 || k == 27 || k == 32
}
func (v *shortcutEditPage) Key(_ *Window, k KeyEvent) bool {
	v.events = append(v.events, k)
	return true
}
func TestKeyDispatchModalAndSystem(t *testing.T) {
	err := Run(func(a *App) error {
		v := &shortcutEditPage{}
		w, err := a.Open(Options{Title: "keys", Width: 320, Height: 220}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		edit := v.redraw(t, w)
		for _, k := range []uintptr{13, 27, 32} {
			win32.Send(w.hwnd, wmKeyDown, k, 0)
		}
		if len(v.legacy) != 3 || len(v.events) != 0 {
			t.Fatalf("legacy dispatch: %v %+v", v.legacy, v.events)
		}
		for _, h := range []uintptr{w.hwnd, edit.hwnd} {
			win32.Send(h, wmSysKeyDown, 'K', 1<<29)
		}
		edit.composing = true
		win32.Send(edit.hwnd, wmSysKeyDown, 'K', 1<<29)
		edit.composing = false
		if w.systemShortcut(0x73, 1<<29) || w.systemShortcut(32, 1<<29) {
			t.Fatal("reserved system key")
		}
		if len(v.events) != 2 || v.events[0] != (KeyEvent{Key: 'K', Alt: true}) || v.events[1] != v.events[0] {
			t.Fatalf("Alt shortcut %+v", v.events)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTextWrappedPreservesBackdropAlpha(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s := gfx.NewDIB(0, 320, 140)
	if s == nil {
		t.Fatal("DIB")
	}
	defer s.Close()
	var raster gfx.Raster
	defer raster.Close()
	f := &Frame{DC: s.DC(), Bounds: gfx.Rect{Right: s.Width(), Bottom: s.Height()}, Raster: &raster, alphaSurface: s}
	for _, dpi := range []int32{96, 144, 192} {
		f.DPI = dpi
		f.Fonts = gfx.NewFontSet(dpi, gfx.QualityStandard)
		defer f.Fonts.Close()
		for _, dark := range []bool{false, true} {
			c := gfx.DefaultTheme(dark)
			for _, mode := range []Backdrop{BackdropMica, BackdropAcrylic} {
				f.effectiveBackdrop = mode
				f.Fill(f.Bounds, c.CardSurface)
				text := "Alert 折行正文 1234\n第二行"
				f.TextWrapped(f.Bounds, gfx.FontBody, c.Text, text)
				gfx.Flush()
				line := f.Fonts.Font(gfx.FontBody).WrappedHeight(f.DC, "测试", s.Width())
				first, second := 0, 0
				for i, p := range s.Pixels() {
					if p>>24 != 255 {
						t.Fatalf("dpi=%d dark=%v mode=%d: pixel %d lost alpha: %08x", dpi, dark, mode, i, p)
					}
					if p&0xffffff != uint32(c.CardSurface)&0xffffff {
						if i/int(s.Width()) < int(line) {
							first++
						} else {
							second++
						}
					}
				}
				if first == 0 || second == 0 {
					t.Fatalf("dpi=%d mode=%d missing glyphs %d/%d", dpi, mode, first, second)
				}
			}
		}
	}
}
