package host

import (
	"errors"
	"testing"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

type testView struct {
	frames, clicks int
	id             WidgetID
	cmd            CommandID
	dpi            int32
}

func (v *testView) Draw(f *Frame) {
	v.frames++
	v.dpi = f.DPI
	f.PushID(91)
	v.id = f.ID(6)
	f.PopID()
	f.Hit(v.id, v.cmd, f.Bounds)
	f.Text(f.Bounds, gfx.FontBody, f.Theme.Text, "窗口测试", gfx.AlignCenter)
	f.Raster.Circle(f.DC, gfx.Point{X: 12, Y: f.Bounds.Top + 16}, 6, f.Theme.Success, 0)
}
func (v *testView) Activate(w *Window, id WidgetID, cmd CommandID) {
	if id == v.id && cmd == v.cmd {
		v.clicks++
	}
}

func TestWindowLifecycle(t *testing.T) {
	var first, second *Window
	a, b := &testView{cmd: 1}, &testView{cmd: 1}
	ran := false
	err := Run(func(app *App) error {
		var err error
		first, err = app.Open(Options{Title: "浅色", Width: 410, Height: 255}, a)
		if err != nil {
			return err
		}
		second, err = app.Open(Options{Title: "深色", Width: 370, Height: 210, Theme: gfx.DefaultTheme(true)}, b)
		if err != nil {
			return err
		}
		if a.frames == 0 || b.frames == 0 || first.fonts == second.fonts || a.id == b.id || first.buffer == second.buffer {
			t.Fatalf("windows not independent: %+v %+v", a, b)
		}
		first.Close()
		if !second.Post(func() {
			defer second.Close()
			ran = true
			select {
			case <-first.Done():
			default:
				t.Error("first window not closed")
			}
			if first.Post(func() {}) || first.buffer != nil || first.fonts != nil || len(app.windows) != 1 {
				t.Error("closed window retained resources")
			}
			if _, live := routes.Load(first.token); live {
				t.Error("leaked dispatch token")
			}
			before := b.frames
			second.SetTheme(gfx.DefaultTheme(false))
			win32.Update(second.hwnd)
			if b.frames <= before || second.frame.Theme != gfx.DefaultTheme(false) {
				t.Error("surviving window did not update")
			}
		}) {
			return errors.New("failed to post work")
		}
		return nil
	})
	if err != nil || !ran || second.hwnd != 0 {
		t.Fatalf("pump: %v ran=%t", err, ran)
	}
}

type shortcutView struct {
	testView
	event  Activation
	copies int
}

func (v *shortcutView) Activate(w *Window, id WidgetID, c CommandID) {
	v.event = w.Activation()
	v.testView.Activate(w, id, c)
}

func (v *shortcutView) Copy(w *Window, id WidgetID, c CommandID) {
	if id == v.id && c == v.cmd {
		v.copies++
	}
}

func TestActivationAndCopy(t *testing.T) {
	v := &shortcutView{testView: testView{cmd: 5}}
	err := Run(func(app *App) error {
		w, err := app.Open(Options{Title: "input"}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		p := uintptr(w.px(66))<<16 | 40
		win32.Send(w.hwnd, wmDouble, 13, p)
		win32.Send(w.hwnd, wmUp, 12, p)
		want := Activation{Pointer: true, Double: true, Ctrl: true, Shift: true, Point: mousePoint(p)}
		if v.clicks != 1 || v.event != want || w.Activation() != (Activation{}) {
			t.Errorf("double click: %+v", v)
		}
		win32.Send(w.hwnd, wmDown, 1, p)
		win32.Send(w.hwnd, wmUp, 0, p)
		if v.clicks != 2 || v.event != (Activation{Pointer: true, Point: mousePoint(p)}) {
			t.Errorf("stale modifiers: %+v", v)
		}
		if w.copyShortcut(false, false) || !w.copyShortcut(true, false) || !w.copyShortcut(true, true) || v.copies != 1 {
			t.Error("copy focus or repeat")
		}
		w.choosingFile = true
		if w.copyShortcut(true, false) {
			t.Error("copy during file dialog")
		}
		w.choosingFile = false
		w.input.focus = target{}
		if w.copyShortcut(true, false) || v.copies != 1 {
			t.Error("copy without focus")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWindowScopedInput(t *testing.T) {
	if HashID(HashID(1, 23), 4) == HashID(HashID(1, 2), 34) {
		t.Fatal("path collision")
	}
	v := &testView{cmd: 2}
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "input"}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		p := uintptr(w.px(67))<<16 | 35
		w.handleInput(wmDown, 0, p)
		v.cmd = 3
		w.Invalidate()
		w.handleInput(wmUp, 0, p)
		if v.clicks != 0 {
			t.Error("command changed during click")
		}
		w.handleInput(wmDown, 0, p)
		w.handleInput(wmUp, 0, p)
		w.handleInput(wmDown, 0, p)
		w.handleInput(wmKeyDown, 27, 0)
		w.handleInput(wmUp, 0, p)
		w.handleInput(wmKeyDown, 9, 0)
		w.handleInput(wmKeyDown, 13, 0)
		w.handleInput(wmKeyDown, 13, 1<<30)
		if v.clicks != 2 {
			t.Errorf("got %d activations", v.clicks)
		}
		b := win32.Client(w.hwnd)
		if w.nonClient(gfx.Point{}, b, false) != 13 || w.nonClient(gfx.Point{X: 70, Y: 20}, b, false) != 2 ||
			w.nonClient(gfx.Point{X: b.Right - 10, Y: 20}, b, false) != 1 || mousePoint(0xfffafffe) != (gfx.Point{X: -2, Y: -6}) {
			t.Error("chrome hit testing")
		}
		user32.NewProc("SendMessageW").Call(w.hwnd, wmCaptionDouble, 2, 0)
		if !win32.Zoomed(w.hwnd) {
			t.Error("not maximized")
		}
		w.activate(target{caption: maxButton})
		if win32.Zoomed(w.hwnd) {
			t.Error("not restored")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWindowDualDPI(t *testing.T) {
	get := user32.NewProc("GetGuiResources")
	count := func() (uintptr, uintptr) {
		gfx.Flush()
		g, _, _ := get.Call(^uintptr(0), 0)
		u, _, _ := get.Call(^uintptr(0), 1)
		return g, u
	}
	err := Run(func(a *App) error {
		other := &testView{cmd: 1}
		base, err := a.Open(Options{Title: "base", Width: 320, Height: 200}, other)
		if err != nil {
			return err
		}
		defer base.Close()
		dpi, font, buffer := other.dpi, base.fonts, base.buffer
		round := func() {
			v := &testView{cmd: 1}
			w, err := a.Open(Options{Title: "dpi", Width: 320, Height: 200}, v)
			if err != nil {
				t.Fatal(err)
			}
			defer win32.Destroy(w.hwnd)
			for _, n := range []int32{96, 120, 144, 168, 192, 96} {
				r := gfx.Rect{Left: 10, Top: 12, Right: 10 + scale(320, n), Bottom: 12 + scale(200, n)}
				user32.NewProc("SendMessageW").Call(w.hwnd, wmDPI, uintptr(n)|uintptr(n)<<16, uintptr(unsafe.Pointer(&r)))
				win32.Update(w.hwnd)
				if v.dpi != n || w.frame.Bounds.Top != scale(38, n) || w.buffer.Width() != r.Right-r.Left || w.input.at(gfx.Point{X: 5, Y: scale(50, n)}).id != v.id {
					t.Fatalf("bad layout at %d: %+v", n, w.frame.Bounds)
				}
				if other.dpi != dpi || base.fonts != font || base.buffer != buffer {
					t.Fatal("changed peer")
				}
			}
		}
		round()
		g, u := count()
		for range 4 {
			round()
		}
		gg, uu := count()
		t.Logf("dual-window GDI %d -> %d USER %d -> %d", g, gg, u, uu)
		if g == 0 || u == 0 || gg > g || uu > u {
			t.Error("window resources grew or invalid baseline")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWindowAbortDrains(t *testing.T) {
	var w *Window
	stop := errors.New("startup error")
	err := Run(func(a *App) error {
		var err error
		w, err = a.Open(Options{}, &testView{cmd: 1})
		if err != nil {
			return err
		}
		for range 64 {
			if !w.Post(func() { t.Error("expired callback executed") }) {
				t.Fatal("post failed")
			}
		}
		if w.Post(func() {}) {
			t.Fatal("unbounded queue")
		}
		return stop
	})
	if err != stop || w.Post(func() {}) {
		t.Fatalf("cleanup after startup failure: %v", err)
	}
	if err := Run(func(a *App) error {
		next, err := a.Open(Options{}, &testView{cmd: 1})
		if err == nil {
			next.Close()
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestWindowPostedClose(t *testing.T) {
	worker := make(chan bool, 1)
	err := Run(func(app *App) error {
		w, err := app.Open(Options{Title: "close"}, &testView{cmd: 1})
		if err != nil {
			return err
		}
		h := w.hwnd
		go func() {
			user32.NewProc("SendMessageW").Call(h, wmClose, 0, 0)
			<-w.Done()
			worker <- w.Post(func() {})
		}()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if <-worker {
		t.Fatal("late delivery after WM_CLOSE")
	}
}

func TestFrameHitScope(t *testing.T) {
	s := &inputState{}
	f := Frame{Bounds: gfx.Rect{Top: 38, Right: 300, Bottom: 200}, scopes: []WidgetID{1}, input: s}
	registerRows := func(rows ...uint64) {
		s.begin()
		for i, key := range rows {
			f.PushID(key)
			f.Hit(f.ID(1), 9, gfx.Rect{Top: int32(30 + i*20), Bottom: int32(50 + i*20), Right: 200})
			f.PopID()
		}
	}
	registerRows(42, 43)
	first := s.at(gfx.Point{X: 50, Y: 40})
	if first.id == 0 || s.at(gfx.Point{X: 50, Y: 37}).id != 0 {
		t.Fatal("client clipping")
	}
	registerRows(43, 42)
	if s.at(gfx.Point{X: 50, Y: 40}) == first || s.at(gfx.Point{X: 50, Y: 50}) != first {
		t.Fatal("IDs followed display row")
	}
	defer func() {
		if recover() == nil {
			t.Fatal("duplicate ID accepted")
		}
	}()
	registerRows(43, 43)
}

func TestWindowOpacityLifecycle(t *testing.T) {
	var last *Window
	count := func() (uintptr, uintptr) {
		gfx.Flush()
		get := user32.NewProc("GetGuiResources")
		g, _, _ := get.Call(^uintptr(0), 0)
		u, _, _ := get.Call(^uintptr(0), 1)
		return g, u
	}
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "opacity", Width: 360, Height: 220}, &testView{cmd: 1})
		if err != nil {
			return err
		}
		last = w
		if w.Opacity() != 255 {
			t.Fatalf("default Opacity = %d, want 255", w.Opacity())
		}
		if alpha, layered := win32.WindowOpacity(w.hwnd); alpha != 255 || layered {
			t.Fatalf("default WindowOpacity = (%d,%t), want (255,false)", alpha, layered)
		}
		if !w.SetOpacity(180) || w.Opacity() != 180 {
			t.Fatalf("SetOpacity(180) failed: opacity=%d", w.Opacity())
		}
		if alpha, layered := win32.WindowOpacity(w.hwnd); alpha != 180 || !layered {
			t.Fatalf("WindowOpacity after 180 = (%d,%t), want (180,true)", alpha, layered)
		}
		if !w.SetOpacity(255) || w.Opacity() != 255 {
			t.Fatal("SetOpacity(255) failed")
		}
		if alpha, layered := win32.WindowOpacity(w.hwnd); alpha != 255 || layered {
			t.Fatalf("WindowOpacity after 255 = (%d,%t), want (255,false)", alpha, layered)
		}
		if !w.SetOpacity(180) {
			t.Fatal("SetOpacity(180) after opaque failed")
		}
		if !w.SetOpacity(0) || w.Opacity() != 255 {
			t.Fatalf("SetOpacity(0) failed: opacity=%d, want 255", w.Opacity())
		}
		if alpha, layered := win32.WindowOpacity(w.hwnd); alpha != 255 || layered {
			t.Fatalf("WindowOpacity after 0 = (%d,%t), want (255,false)", alpha, layered)
		}

		round := func() {
			next, err := a.Open(Options{Title: "opacity-initial", Width: 320, Height: 200, Opacity: 200}, &testView{cmd: 1})
			if err != nil {
				t.Fatal(err)
			}
			if next.Opacity() != 200 {
				t.Fatalf("Options.Opacity: got %d, want 200", next.Opacity())
			}
			if alpha, layered := win32.WindowOpacity(next.hwnd); alpha != 200 || !layered {
				t.Fatalf("initial WindowOpacity = (%d,%t), want (200,true)", alpha, layered)
			}
			win32.Destroy(next.hwnd)
		}
		round() // warm up lazily created process resources before taking a baseline
		g, u := count()
		for range 4 {
			round()
		}
		gg, uu := count()
		t.Logf("opacity lifecycle GDI %d -> %d USER %d -> %d", g, gg, u, uu)
		if g == 0 || u == 0 || gg > g || uu > u {
			t.Fatalf("window opacity handle leak: GDI %d->%d USER %d->%d", g, gg, u, uu)
		}
		w.Close()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if last == nil || last.hwnd != 0 {
		t.Fatal("opacity window did not close")
	}
	if last.SetOpacity(180) {
		t.Fatal("SetOpacity accepted after close")
	}
}

type backdropAlphaProbeView struct {
	seen                  Backdrop
	card, textCard, glass gfx.Rect
}

func (v *backdropAlphaProbeView) Draw(f *Frame) {
	v.seen = f.Backdrop()
	if v.seen == BackdropNone {
		return
	}
	b := f.Bounds
	v.card = gfx.Rect{Left: b.Left + 12, Top: b.Top + 16, Right: b.Left + 200, Bottom: b.Top + 90}
	v.textCard = gfx.Rect{Left: v.card.Left + 10, Top: v.card.Top + 20, Right: v.card.Right - 10, Bottom: v.card.Top + 54}
	v.glass = gfx.Rect{Left: b.Left + 12, Top: v.card.Bottom + 20, Right: b.Left + 240, Bottom: v.card.Bottom + 52}
	f.Fill(v.card, 0x336699)
	f.Text(v.textCard, gfx.FontBody, 0xffffff, "Card Text", gfx.AlignLeft)
	f.Text(v.glass, gfx.FontBody, 0x00ff00, "Glass Text", gfx.AlignLeft)
}

func (*backdropAlphaProbeView) Activate(*Window, WidgetID, CommandID) {}

func TestBackdropAlphaSurfaceAndText(t *testing.T) {
	var v backdropAlphaProbeView
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "backdrop-alpha", Width: 430, Height: 300}, &v)
		if err != nil {
			return err
		}
		defer w.Close()
		if w.Backdrop() != BackdropNone || w.EffectiveBackdrop() != BackdropNone || v.seen != BackdropNone {
			t.Fatal("default window is not flat solid")
		}
		// Isolated test desktops degrade to BackdropNone; force the internal
		// alpha path directly so its pixel contract is exercised offscreen.
		w.effectiveBackdrop = BackdropMica
		w.Invalidate()
		win32.Update(w.hwnd)
		if v.seen != BackdropMica {
			t.Fatalf("view did not observe forced backdrop: %v", v.seen)
		}
		if w.buffer == nil {
			t.Fatal("missing alpha buffer")
		}
		pix := w.buffer.Pixels()
		width, height := int(w.buffer.Width()), int(w.buffer.Height())
		if pix[(height-2)*width+2] != 0 {
			t.Fatalf("untouched glass area = %08x, want A=0 RGB=0", pix[(height-2)*width+2])
		}
		const card = uint32(0xff336699)
		if got := pix[int(v.card.Top+4)*width+int(v.card.Left+4)]; got != card {
			t.Fatalf("opaque Fill pixel = %08x, want %08x", got, card)
		}
		changed := 0
		for y := v.textCard.Top; y < v.textCard.Bottom; y++ {
			for x := v.textCard.Left; x < v.textCard.Right; x++ {
				p := pix[int(y)*width+int(x)]
				if p == card {
					continue
				}
				changed++
				if p>>24 != 255 {
					t.Fatalf("card text pixel (%d,%d) alpha=%d, want 255", x, y, p>>24)
				}
				if p&0xffffff == 0 {
					t.Fatalf("card text pixel (%d,%d) is black", x, y)
				}
			}
		}
		if changed == 0 {
			t.Fatal("card text is not visible")
		}
		visible, strong := 0, 0
		for y := v.glass.Top; y < v.glass.Bottom; y++ {
			for x := v.glass.Left; x < v.glass.Right; x++ {
				p := pix[int(y)*width+int(x)]
				a := p >> 24
				if a == 0 {
					continue
				}
				visible++
				if a >= 200 {
					strong++
				}
				wantG := (uint32(255)*a + 127) / 255
				if p>>16&255 != 0 || p&255 != 0 || (p>>8)&255 != wantG {
					t.Fatalf("glass text pixel (%d,%d) = %08x does not match green ink at alpha %d", x, y, p, a)
				}
			}
		}
		if visible == 0 || strong == 0 {
			t.Fatalf("glass text invisible or too faint: visible=%d strong=%d", visible, strong)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBackdropSwitchAndThemeSyncNoLeak(t *testing.T) {
	if !gfx.DefaultTheme(true).IsDark() || gfx.DefaultTheme(false).IsDark() {
		t.Fatal("Theme.IsDark mismatch")
	}
	count := func() (uintptr, uintptr) {
		gfx.Flush()
		get := user32.NewProc("GetGuiResources")
		g, _, _ := get.Call(^uintptr(0), 0)
		u, _, _ := get.Call(^uintptr(0), 1)
		return g, u
	}
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "backdrop-switch", Width: 360, Height: 220}, &testView{cmd: 1})
		if err != nil {
			return err
		}
		defer w.Close()
		cycle := func(i int) {
			for j, kind := range []Backdrop{BackdropNone, BackdropMica, BackdropAcrylic} {
				got := w.SetBackdrop(kind)
				if w.Backdrop() != kind || w.EffectiveBackdrop() != got || (got != BackdropNone && got != kind) {
					t.Fatalf("backdrop request %d -> %d, actual %d", kind, w.Backdrop(), got)
				}
				w.SetTheme(gfx.DefaultTheme((i+j)%2 == 0))
				win32.Send(w.hwnd, wmDwmCompositionChanged, 0, 0)
				win32.Update(w.hwnd)
			}
		}
		cycle(0) // warm up DWM attributes and text coverage scratch resources
		g, u := count()
		for i := 1; i <= 20; i++ {
			cycle(i)
		}
		gg, uu := count()
		t.Logf("backdrop switch 20 rounds: GDI %d -> %d USER %d -> %d", g, gg, u, uu)
		if gg > g || uu > u {
			t.Fatalf("backdrop switch handle growth: GDI %d->%d USER %d->%d", g, gg, u, uu)
		}
		w.SetBackdrop(BackdropNone)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
