package host

import (
	"encoding/binary"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"golang.org/x/sys/windows"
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

func TestOpenOwnedModalLifecycleAndFocusRestore(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := windows.UTF16PtrFromString("STATIC")
	h, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, 1<<31, 50, 50, 620, 470, 0, 0, 0, 0)
	if h == 0 {
		t.Fatal(err)
	}
	defer win32.Destroy(h)
	child, _, createErr := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, 1<<30, 0, 0, 60, 20, h, 0, 0, 0)
	if child == 0 {
		t.Fatal(createErr)
	}
	win32.Show(h, 1)
	win32.Show(child, 4)
	win32.Activate(h)
	win32.SetFocus(child)
	view := &testView{cmd: 1}
	opts := Options{Title: "挂接", Width: 320, Height: 210}
	if _, err := OpenOwnedModal(0, opts, view, nil); err == nil {
		t.Fatal("accepted null owner")
	}
	if _, err := OpenOwnedModal(h, opts, nil, nil); err == nil {
		t.Fatal("accepted nil view")
	}
	if _, err := OpenOwnedModal(h, Options{Title: "x\x00y"}, view, func() { t.Error("closed window that never opened") }); err == nil || !win32.Enabled(h) {
		t.Fatal("creation failure disabled owner")
	}
	cycle := func(i int) {
		t.Helper()
		if win32.Focus() != child {
			t.Fatalf("lost owner focus before cycle %d", i)
		}
		var w *Window
		var e error
		calls := 0
		w, e = OpenOwnedModal(h, opts, view, func() {
			calls++
			if _, live := routes.Load(w.token); live || w.hwnd != 0 || w.buffer != nil || w.fonts != nil || len(w.app.windows) != 0 || !win32.Enabled(h) {
				t.Error("callback before cleanup")
			}
			select {
			case <-w.Done():
			default:
				t.Error("window still live")
			}
		})
		if e != nil {
			t.Fatal(e)
		}
		if win32.Enabled(h) || win32.Parent(w.hwnd) != h || w.DPI() != win32.DPI(h) || win32.Bounds(w.hwnd) != w.initialBounds() {
			t.Fatal("wrong modal ownership, placement or DPI")
		}
		if _, err := OpenOwnedModal(h, opts, view, nil); err == nil {
			t.Fatal("accepted disabled owner")
		}
		for _, dpi := range []int32{144, 192, 96} {
			win32.Send(w.hwnd, wmDPI, uintptr(dpi), 0)
			if w.Snapshot() == nil || view.dpi != dpi {
				t.Fatal("missing DPI repaint")
			}
		}
		if i%2 == 0 {
			win32.Send(w.hwnd, wmKeyDown, 27, 0)
		} else {
			w.Close()
		}
		w.Close()
		if !win32.Enabled(h) || win32.Focus() != child || calls != 1 || w.Post(func() {}) {
			t.Fatalf("cycle %d focus=%x want=%x calls=%d", i, win32.Focus(), child, calls)
		}
	}
	// Exercise native EDIT focus and composition before measuring handles.
	// Otherwise lazy initialization may spill into the next test's baseline.
	page := &editPage{e: Edit{Value: "未保存"}}
	page.e.RequestFocus()
	dialog, openErr := OpenOwnedModal(h, opts, page, nil)
	if openErr != nil {
		t.Fatal(openErr)
	}
	defer dialog.Close()
	edit := page.redraw(t, dialog)
	win32.Send(edit.hwnd, 0x10d, 0, 0)
	if !edit.composing {
		t.Fatal("IME composition not started")
	}
	win32.Send(dialog.hwnd, wmKeyDown, 27, 0)
	if dialog.hwnd == 0 || edit.composing || page.e.Value != "未保存" || win32.Enabled(h) {
		t.Fatal("IME cancellation closed the modal or lost committed text")
	}
	anchor := dialog.input.regions[len(dialog.input.regions)-1].who
	if !dialog.OpenOverlay(anchor.id, &testOverlay{}) {
		t.Fatal("missing overlay")
	}
	win32.Send(dialog.hwnd, wmKeyDown, 27, 0)
	if dialog.hwnd == 0 || dialog.overlay.view != nil || win32.Enabled(h) {
		t.Fatal("Esc did not dismiss only the overlay")
	}
	win32.Send(edit.hwnd, wmKeyDown, 27, 0)
	if dialog.hwnd != 0 || !win32.Enabled(h) || win32.Focus() != child {
		t.Fatal("edit Esc did not close and restore focus")
	}

	for i := range 20 {
		cycle(i)
		time.Sleep(60 * time.Millisecond)
	}
	g, u := childHandles()
	for i := range 20 {
		cycle(i)
	}
	assertHandles(t, g, u)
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
				legacy := kind == BackdropMica && got == BackdropBlur
				if w.Backdrop() != kind || w.EffectiveBackdrop() != got || (got != BackdropNone && got != kind && !legacy) {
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

type p0KeyCloseView struct {
	id            WidgetID
	events        []KeyEvent
	handled       map[uint32]bool
	copies        int
	canClose      bool
	canCloseCalls int
}

func (v *p0KeyCloseView) Draw(f *Frame) {
	v.id = f.ID(1)
	f.Hit(v.id, 1, f.Bounds)
}
func (*p0KeyCloseView) Activate(*Window, WidgetID, CommandID) {}
func (v *p0KeyCloseView) Key(_ *Window, e KeyEvent) bool {
	v.events = append(v.events, e)
	return v.handled[e.Key]
}
func (v *p0KeyCloseView) Copy(_ *Window, id WidgetID, c CommandID) {
	if id == v.id && c == 1 {
		v.copies++
	}
}
func (v *p0KeyCloseView) CanClose(*Window) bool {
	v.canCloseCalls++
	return v.canClose
}

func TestWindowKeyViewAndCloseIntercept(t *testing.T) {
	v := &p0KeyCloseView{handled: map[uint32]bool{'S': true, 38: true}}
	var w *Window
	err := Run(func(a *App) error {
		var err error
		w, err = a.Open(Options{Title: "key-close", Width: 320, Height: 220}, v)
		if err != nil {
			return err
		}
		win32.Send(w.hwnd, wmKeyDown, 'S', 0)
		if len(v.events) != 1 || v.events[0] != (KeyEvent{Key: 'S'}) {
			t.Fatalf("KeyView shortcut: %+v", v.events)
		}
		win32.Send(w.hwnd, wmKeyDown, 38, 1<<30)
		if len(v.events) != 2 || v.events[1].Key != 38 || !v.events[1].Repeat {
			t.Fatalf("KeyView repeat arrow: %+v", v.events)
		}
		win32.Send(w.hwnd, wmKeyDown, 'Q', 0)
		if len(v.events) != 3 || v.events[2].Key != 'Q' {
			t.Fatalf("KeyView fallback: %+v", v.events)
		}
		before := len(v.events)
		win32.Send(w.hwnd, wmKeyDown, 9, 0) // Tab built-in focus traversal
		if len(v.events) != before || w.input.focus.id != v.id {
			t.Fatalf("Tab reached KeyView or did not focus: %d %+v", len(v.events), w.input.focus)
		}
		if !w.copyShortcut(true, false) || v.copies != 1 || len(v.events) != before {
			t.Fatal("CopyView lost priority")
		}
		if !w.OpenOverlay(v.id, &testOverlay{}) {
			t.Fatal("overlay anchor missing")
		}
		before = len(v.events)
		win32.Send(w.hwnd, wmKeyDown, 'S', 0)
		if len(v.events) != before {
			t.Fatal("overlay key leaked to KeyView")
		}
		w.CloseOverlay()
		w.choosingFile = true
		win32.Send(w.hwnd, wmKeyDown, 'S', 0)
		w.choosingFile = false
		if len(v.events) != before {
			t.Fatal("choosingFile reached KeyView")
		}
		savedDialog := w.dialog
		w.dialog = &Window{}
		win32.Send(w.hwnd, wmKeyDown, 'S', 0)
		w.dialog = savedDialog
		if len(v.events) != before {
			t.Fatal("dialog reached KeyView")
		}

		if v.canCloseCalls != 0 {
			t.Fatal("CanClose called before user close")
		}
		win32.Send(w.hwnd, wmClose, 0, 0)
		if v.canCloseCalls != 1 || w.hwnd == 0 {
			t.Fatal("WM_CLOSE was not intercepted")
		}
		w.activate(target{caption: closeButton})
		if v.canCloseCalls != 2 || w.hwnd == 0 {
			t.Fatal("caption close was not intercepted")
		}
		w.choosingFile = true
		win32.Send(w.hwnd, wmClose, 0, 0)
		w.choosingFile = false
		if v.canCloseCalls != 2 {
			t.Fatal("choosingFile did not stop WM_CLOSE")
		}
		v.canClose = true
		win32.Send(w.hwnd, wmClose, 0, 0)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if w == nil || w.hwnd != 0 {
		t.Fatal("allowed WM_CLOSE did not close")
	}

	bypass := &p0KeyCloseView{}
	err = Run(func(a *App) error {
		win, err := a.Open(Options{Title: "close-bypass", Width: 280, Height: 180}, bypass)
		if err != nil {
			return err
		}
		win.Close()
		return nil
	})
	if err != nil || bypass.canCloseCalls != 0 {
		t.Fatalf("Window.Close bypassed CloseView: %v calls=%d", err, bypass.canCloseCalls)
	}
}

type p0CursorView struct {
	wide, inner gfx.Rect
}

func (v *p0CursorView) Draw(f *Frame) {
	b := f.Bounds
	v.wide = gfx.Rect{Left: b.Left + 20, Top: b.Top + 20, Right: b.Left + 140, Bottom: b.Top + 90}
	v.inner = gfx.Rect{Left: b.Left + 48, Top: b.Top + 32, Right: b.Left + 90, Bottom: b.Top + 68}
	f.Cursor(v.wide, CursorSizeWE)
	f.Cursor(v.inner, CursorHand)
}
func (*p0CursorView) Activate(*Window, WidgetID, CommandID) {}

func testICO(sizes ...int) []byte {
	n := len(sizes)
	blobs := make([][]byte, n)
	total := 6 + 16*n
	for i, s := range sizes {
		h := make([]byte, 40)
		binary.LittleEndian.PutUint32(h[0:], 40)
		binary.LittleEndian.PutUint32(h[4:], uint32(s))
		binary.LittleEndian.PutUint32(h[8:], uint32(s*2))
		binary.LittleEndian.PutUint16(h[12:], 1)
		binary.LittleEndian.PutUint16(h[14:], 32)
		pix := make([]byte, s*s*4)
		for p := 0; p < s*s; p++ {
			pix[p*4], pix[p*4+1], pix[p*4+2], pix[p*4+3] = byte(p*3), byte(p*5), byte(p*7), 255
		}
		binary.LittleEndian.PutUint32(h[20:], uint32(len(pix)))
		mask := make([]byte, ((s+31)/32)*4*s)
		blob := append(h, pix...)
		blob = append(blob, mask...)
		blobs[i] = blob
		total += len(blob)
	}
	out := make([]byte, total)
	binary.LittleEndian.PutUint16(out[2:], 1)
	binary.LittleEndian.PutUint16(out[4:], uint16(n))
	off := 6 + 16*n
	for i, s := range sizes {
		e := 6 + i*16
		out[e], out[e+1] = byte(s), byte(s)
		if s == 256 {
			out[e], out[e+1] = 0, 0
		}
		binary.LittleEndian.PutUint16(out[e+4:], 1)
		binary.LittleEndian.PutUint16(out[e+6:], 32)
		binary.LittleEndian.PutUint32(out[e+8:], uint32(len(blobs[i])))
		binary.LittleEndian.PutUint32(out[e+12:], uint32(off))
		copy(out[off:], blobs[i])
		off += len(blobs[i])
	}
	return out
}

func TestWindowCursorTopMostIconAndPlacement(t *testing.T) {
	cv := &p0CursorView{}
	ico := testICO(16, 32, 48)
	if err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "cursor-top", Width: 360, Height: 240}, cv)
		if err != nil {
			return err
		}
		defer w.Close()
		p := gfx.Point{X: cv.inner.Left + 2, Y: cv.inner.Top + 2}
		if got := w.input.cursorAt(p); got != CursorHand {
			t.Fatalf("last cursor zone = %d, want Hand", got)
		}
		if got := w.input.cursorAt(gfx.Point{X: cv.wide.Left + 2, Y: cv.wide.Top + 2}); got != CursorSizeWE {
			t.Fatalf("outer cursor zone = %d, want SizeWE", got)
		}
		w.input.point, w.input.inside = p, true
		if got := win32.Send(w.hwnd, wmSetCursor, w.hwnd, 1); got != 1 {
			t.Fatalf("WM_SETCURSOR client = %d, want 1", got)
		}
		getCursor := user32.NewProc("GetCursor")
		loadCursor := user32.NewProc("LoadCursorW")
		want, _, _ := loadCursor.Call(0, 32649)
		if got, _, _ := getCursor.Call(); got != want {
			t.Fatalf("cur hand handle=%x want %x", got, want)
		}
		if got := win32.Send(w.hwnd, wmSetCursor, w.hwnd, 10); got == 1 {
			t.Fatal("non-client WM_SETCURSOR was swallowed")
		}
		if w.TopMost() {
			t.Fatal("new window topmost by default")
		}
		w.SetTopMost(true)
		if !w.TopMost() || !win32.IsTopMost(w.hwnd) {
			t.Fatal("SetTopMost(true) failed")
		}
		w.SetTopMost(false)
		if w.TopMost() {
			t.Fatal("SetTopMost(false) failed")
		}
		if err := w.SetIconICO(ico); err != nil || w.iconLarge == 0 || w.iconSmall == 0 {
			t.Fatalf("SetIconICO valid: %v %x %x", err, w.iconLarge, w.iconSmall)
		}
		checkSlots := func() {
			t.Helper()
			const wmGetIcon = 0x7f
			big := win32.Send(w.hwnd, wmGetIcon, 1, 0)
			small := win32.Send(w.hwnd, wmGetIcon, 0, 0)
			if big != w.iconLarge || small != w.iconSmall || big == small {
				t.Fatalf("WM_GETICON big/small = %x/%x, want %x/%x", big, small, w.iconLarge, w.iconSmall)
			}
		}
		checkSlots()
		large, small := w.iconLarge, w.iconSmall
		if err := w.SetIconICO([]byte("not an ico")); err == nil || w.iconLarge != large || w.iconSmall != small {
			t.Fatal("invalid SetIconICO changed state")
		}
		if err := w.SetIconICO(ico); err != nil {
			t.Fatal("replace valid icon", err)
		}
		checkSlots()
		if w.iconLarge == large || w.iconSmall == small {
			t.Fatal("replacement did not load new handles")
		}
		oldCount := len(a.windows)
		if bad, err := a.Open(Options{Title: "bad-icon", Width: 200, Height: 160, IconICO: []byte("bad")}, cv); err == nil || bad != nil {
			t.Fatal("invalid Options.IconICO accepted")
		}
		if len(a.windows) != oldCount {
			t.Fatal("invalid Options.IconICO leaked window")
		}
		top, err := a.Open(Options{Title: "topmost-initial", Width: 220, Height: 160, TopMost: true}, cv)
		if err != nil {
			return err
		}
		if !top.TopMost() {
			t.Fatal("Options.TopMost was not applied at open")
		}
		win32.Destroy(top.hwnd)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if err := Run(func(a *App) error {
		_, work := win32.WorkArea(0)
		width, height := int32(320), int32(220)
		pl := Placement{Left: work.Left + max(0, (work.Right-work.Left-width)/2), Top: work.Top + max(0, (work.Bottom-work.Top-height)/2), Width: width, Height: height}
		w, err := a.Open(Options{Title: "placement", Placement: &pl}, cv)
		if err != nil {
			return err
		}
		got := w.Placement()
		if got.Left != pl.Left || got.Top != pl.Top || got.Width != width || got.Height != height || got.Maximized {
			t.Fatalf("valid Placement read %+v from %+v", got, pl)
		}
		w.Close()
		bad := Placement{Left: work.Left - 100000, Top: work.Top - 100000, Width: width, Height: height}
		wc, err := a.Open(Options{Title: "placement-clamp", Placement: &bad}, cv)
		if err != nil {
			return err
		}
		_, wcWork := win32.WorkArea(wc.hwnd)
		clamped := wc.Placement()
		if clamped.Left < wcWork.Left || clamped.Top < wcWork.Top ||
			clamped.Left+clamped.Width > wcWork.Right || clamped.Top+clamped.Height > wcWork.Bottom {
			t.Fatalf("off-screen Placement not clamped: %+v in %+v", clamped, wcWork)
		}
		wc.Close()
		maxim := pl
		maxim.Maximized = true
		wm, err := a.Open(Options{Title: "placement-max", Placement: &maxim}, cv)
		if err != nil {
			return err
		}
		gotMax := wm.Placement()
		if !win32.Zoomed(wm.hwnd) || !gotMax.Maximized || gotMax.Width != width || gotMax.Height != height {
			t.Fatalf("maximized placement = %+v zoomed=%t", gotMax, win32.Zoomed(wm.hwnd))
		}
		wm.Close()
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	count := func() (uintptr, uintptr) {
		gfx.Flush()
		get := user32.NewProc("GetGuiResources")
		g, _, _ := get.Call(^uintptr(0), 0)
		u, _, _ := get.Call(^uintptr(0), 1)
		return g, u
	}
	round := func(a *App) error {
		w, err := a.Open(Options{Title: "icon-round", Width: 260, Height: 180, IconICO: ico}, cv)
		if err != nil {
			return err
		}
		if w.iconLarge == 0 || w.iconSmall == 0 {
			return errors.New("icon handles missing")
		}
		w.SetTopMost(true)
		win32.Destroy(w.hwnd)
		return nil
	}
	beforeG, beforeU := uintptr(0), uintptr(0)
	if err := Run(func(a *App) error {
		if err := round(a); err != nil {
			return err
		}
		beforeG, beforeU = count()
		for range 4 {
			if err := round(a); err != nil {
				return err
			}
		}
		afterG, afterU := count()
		t.Logf("icon lifecycle handles: GDI %d -> %d USER %d -> %d", beforeG, afterG, beforeU, afterU)
		if afterG > beforeG || afterU > beforeU {
			return errors.New("icon lifecycle leaked GDI/USER handles")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

type dropLifecycleView struct {
	drops  int
	paths  []string
	pt     gfx.Point
	events []TrayEvent
}

func (*dropLifecycleView) Draw(*Frame)                           {}
func (*dropLifecycleView) Activate(*Window, WidgetID, CommandID) {}
func (v *dropLifecycleView) Drop(_ *Window, paths []string, pt gfx.Point) {
	v.drops++
	v.paths = append([]string(nil), paths...)
	v.pt = pt
}

func makeTestDropHDROP(t *testing.T, paths []string, pt gfx.Point) uintptr {
	t.Helper()
	var units []uint16
	for _, p := range paths {
		units = append(units, utf16.Encode([]rune(p))...)
		units = append(units, 0)
	}
	units = append(units, 0)
	size := 20 + 2*len(units)
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	alloc := kernel.NewProc("GlobalAlloc")
	lock := kernel.NewProc("GlobalLock")
	unlock := kernel.NewProc("GlobalUnlock")
	h, _, _ := alloc.Call(0x42, uintptr(size)) // GHND
	if h == 0 {
		t.Fatal("GlobalAlloc HDROP failed")
	}
	p, _, _ := lock.Call(h)
	if p == 0 {
		t.Fatal("GlobalLock HDROP failed")
	}
	ptr := *(*unsafe.Pointer)(unsafe.Pointer(&p))
	buf := unsafe.Slice((*byte)(ptr), size)
	binary.LittleEndian.PutUint32(buf[0:], 20)
	binary.LittleEndian.PutUint32(buf[4:], uint32(pt.X))
	binary.LittleEndian.PutUint32(buf[8:], uint32(pt.Y))
	binary.LittleEndian.PutUint32(buf[16:], 1) // fWide
	for i, u := range units {
		binary.LittleEndian.PutUint16(buf[20+i*2:], u)
	}
	unlock.Call(h)
	return h
}

func TestDropViewAndShowHideLifecycle(t *testing.T) {
	v := &dropLifecycleView{}
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "drop-life", Width: 380, Height: 260}, v)
		if err != nil {
			return err
		}
		if !win32.AcceptsFiles(w.hwnd) {
			t.Fatal("DropView did not call AcceptFiles")
		}
		if !win32.IsWindowVisible(w.hwnd) {
			t.Fatal("new window not visible")
		}
		w.Hide()
		if win32.IsWindowVisible(w.hwnd) {
			t.Fatal("Hide kept window visible")
		}
		w.Show()
		if !win32.IsWindowVisible(w.hwnd) {
			t.Fatal("Show did not show window")
		}
		win32.Show(w.hwnd, 6) // SW_MINIMIZE
		if !win32.IsIconic(w.hwnd) {
			t.Fatal("window did not minimize")
		}
		w.Show()
		if win32.IsIconic(w.hwnd) || !win32.IsWindowVisible(w.hwnd) {
			t.Fatal("Show did not restore minimized window")
		}

		long := `D:\very-long\` + strings.Repeat("longdir\\", 40) + `file.txt`
		paths := []string{`C:\临时\报告.txt`, long}
		pt := gfx.Point{X: 37, Y: 58}
		win32.Send(w.hwnd, wmDropFiles, makeTestDropHDROP(t, paths, pt), 0)
		if v.drops != 1 || len(v.paths) != 2 || v.paths[0] != paths[0] || v.paths[1] != paths[1] || v.pt != pt {
			t.Fatalf("DropView received %d %v %+v", v.drops, v.paths, v.pt)
		}
		w.choosingFile = true
		win32.Send(w.hwnd, wmDropFiles, makeTestDropHDROP(t, paths, pt), 0)
		w.choosingFile = false
		if v.drops != 1 {
			t.Fatal("Drop during choosingFile reached view")
		}

		get := windows.NewLazySystemDLL("user32.dll").NewProc("GetGuiResources")
		count := func() (uintptr, uintptr) {
			gfx.Flush()
			g, _, _ := get.Call(^uintptr(0), 0)
			u, _, _ := get.Call(^uintptr(0), 1)
			return g, u
		}
		warm, err := w.NewTray(TrayOptions{Tooltip: "warm", IconICO: testICO(16, 32)})
		if err != nil {
			t.Fatal("warm NewTray", err)
		}
		warm.Close()
		g0, u0 := count()
		tray, err := w.NewTray(TrayOptions{Tooltip: "初始提示", IconICO: testICO(16, 32), OnEvent: func(_ *Window, ev TrayEvent) {
			v.events = append(v.events, ev)
		}})
		if err != nil || tray == nil || tray.id == 0 || tray.icon == 0 || len(w.trays) != 1 {
			t.Fatalf("NewTray: %v %+v", err, tray)
		}
		if err := tray.SetTooltip("更新提示"); err != nil {
			t.Fatal("SetTooltip", err)
		}
		if err := tray.SetIconICO(testICO(16)); err != nil {
			t.Fatal("SetIconICO", err)
		}
		if err := tray.Notify("标题", "正文"); err != nil {
			t.Fatal("Notify", err)
		}
		win32.Send(w.hwnd, wmTray, uintptr(tray.id), 0x203)
		win32.Send(w.hwnd, wmTray, uintptr(tray.id), 0x205)
		if len(v.events) != 2 || v.events[0] != TrayDoubleClick || v.events[1] != TrayContextMenu {
			t.Fatalf("tray events = %v", v.events)
		}
		tray.Close()
		if !tray.closed || len(w.trays) != 0 || tray.SetTooltip("x") == nil {
			t.Fatal("Tray.Close did not clear state")
		}
		g1, u1 := count()
		if g1 > g0 || u1 > u0 {
			t.Fatalf("tray lifecycle handles GDI %d->%d USER %d->%d", g0, g1, u0, u1)
		}
		tray2, err := w.NewTray(TrayOptions{Tooltip: "detach", IconICO: testICO(16)})
		if err != nil {
			t.Fatal("second NewTray", err)
		}
		win32.Destroy(w.hwnd)
		if !tray2.closed || len(w.trays) != 0 {
			t.Fatal("detach did not close unclosed tray")
		}
		g2, u2 := count()
		if g2 > g0 || u2 > u0 {
			t.Fatalf("detach tray handles GDI %d->%d USER %d->%d", g0, g2, u0, u2)
		}
		t.Logf("tray handles: baseline GDI %d USER %d, closed GDI %d USER %d", g0, u0, g1, u1)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestModalFrameAndBackdropTint(t *testing.T) {
	err := Run(func(a *App) error {
		v := &testView{cmd: 1}
		w, err := a.Open(Options{Width: 450, Height: 330, BackdropTint: 168}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		style := func(h uintptr) uintptr {
			s, _, _ := user32.NewProc("GetClassLongW").Call(h, ^uintptr(25)) // GCL_STYLE
			return s
		}
		const shadow = 1 << 17
		if style(w.hwnd)&shadow != 0 {
			t.Fatal("shadow applied to main class")
		}
		for _, dark := range []bool{false, true} {
			theme := gfx.DefaultTheme(dark)
			w.SetTheme(theme)
			if w.BackdropTint() != 168 {
				t.Fatalf("initial BackdropTint=%d want 168", w.BackdropTint())
			}
			// Force the compositing path even on desktops without DWM.
			w.effectiveBackdrop = BackdropAcrylic
			w.Invalidate()
			win32.Update(w.hwnd)
			gfx.Flush()
			pix := w.buffer.Pixels()
			stride := w.buffer.Width()
			want := uint32(168)<<24 | uint32(gfx.Mix(0, theme.PageCanvas, 168.0/255))
			if pix[stride+1] != want || pix[(w.buffer.Height()-2)*stride+1] != want {
				t.Fatal("tint missing from caption or client", dark)
			}
			w.effectiveBackdrop = BackdropNone
			w.Invalidate()
			win32.Update(w.hwnd)
			gfx.Flush()
			if got := w.buffer.Pixels()[(w.buffer.Height()-2)*stride+1] & 0xffffff; got != uint32(theme.PageCanvas) {
				t.Fatalf("tinted solid background: %x", got)
			}
			// Runtime tint read/update on forced glass Mica backdrop.
			w.effectiveBackdrop = BackdropMica
			w.SetBackdropTint(0)
			win32.Update(w.hwnd)
			gfx.Flush()
			pix = w.buffer.Pixels()
			if pix[stride+1] != 0 || pix[(w.buffer.Height()-2)*stride+2] != 0 {
				t.Fatalf("SetBackdropTint(0) left tint in Mica buffer: %08x / %08x", pix[stride+1], pix[(w.buffer.Height()-2)*stride+2])
			}
			w.SetBackdropTint(112)
			win32.Update(w.hwnd)
			gfx.Flush()
			pix = w.buffer.Pixels()
			want112 := uint32(112)<<24 | uint32(gfx.Mix(0, theme.PageCanvas, 112.0/255))
			if got := pix[(w.buffer.Height()-2)*stride+2]; got != want112 {
				t.Fatalf("SetBackdropTint(112) pixel=%08x want %08x", got, want112)
			}
			if w.BackdropTint() != 112 {
				t.Fatalf("BackdropTint()=%d want 112", w.BackdropTint())
			}
			// BackdropNone only records config without triggering repaint.
			w.effectiveBackdrop = BackdropNone
			w.SetBackdropTint(64)
			framesBefore := v.frames
			w.SetBackdropTint(64)
			win32.Update(w.hwnd)
			if v.frames != framesBefore || w.BackdropTint() != 64 {
				t.Fatalf("BackdropNone SetBackdropTint repainted or lost value: frames %d->%d val=%d", framesBefore, v.frames, w.BackdropTint())
			}
			// Off-UI-thread call is ignored (Run locks its OS thread).
			done := make(chan struct{})
			go func() {
				w.SetBackdropTint(200)
				close(done)
			}()
			<-done
			if w.BackdropTint() != 64 {
				t.Fatalf("off-thread SetBackdropTint changed value to %d", w.BackdropTint())
			}
			w.SetBackdropTint(168)
			d, err := w.OpenModal(Options{Width: 360, Height: 220}, &testView{cmd: 1})
			if err != nil {
				return err
			}
			if style(d.hwnd)&shadow == 0 {
				t.Fatal("missing popup class shadow")
			}
			for _, dpi := range []int32{96, 120, 144, 168, 192} {
				win32.Send(d.hwnd, wmDPI, uintptr(dpi), 0)
				win32.Update(d.hwnd)
				gfx.Flush()
				p := d.buffer.Pixels()
				width, height := int(d.buffer.Width()), int(d.buffer.Height())
				for _, i := range []int{0, width - 1, width*height - 1, width * (height - 1), width * (height / 2), width*(height/2+1) - 1} {
					if got := p[i] & 0xffffff; got != uint32(theme.BorderStrong) {
						t.Fatalf("dark=%v dpi=%d edge %d got %x", dark, dpi, i, got)
					}
				}
				if got := p[(height-2)*width+1] & 0xffffff; got != uint32(theme.PageCanvas) {
					t.Fatal("modal edge wider than one physical pixel")
				}
			}
			win32.Send(d.hwnd, wmRequestClose, d.token, 0)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMainWindowBorderAndMaximized(t *testing.T) {
	count := func() (uintptr, uintptr) {
		gfx.Flush()
		get := user32.NewProc("GetGuiResources")
		g, _, _ := get.Call(^uintptr(0), 0)
		u, _, _ := get.Call(^uintptr(0), 1)
		return g, u
	}
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "main-border", Width: 420, Height: 280}, &testView{cmd: 1})
		if err != nil {
			return err
		}
		defer w.Close()
		const classShadow = 1 << 17 // CS_DROPSHADOW
		classStyle := func() uintptr {
			s, _, _ := user32.NewProc("GetClassLongW").Call(w.hwnd, ^uintptr(25)) // GCL_STYLE
			return s
		}
		checkEdges := func(theme gfx.Theme, want gfx.Color, label string) {
			t.Helper()
			gfx.Flush()
			p := w.buffer.Pixels()
			width, height := int(w.buffer.Width()), int(w.buffer.Height())
			idx := []int{
				0, width - 1, (height - 1) * width, height*width - 1, // four corners
				width / 2, (height / 2) * width, (height/2)*width + width - 1, (height-1)*width + width/2, // four side midpoints
			}
			for _, i := range idx {
				if got := p[i] & 0xffffff; got != uint32(want) {
					t.Fatalf("%s dark=%v edge index %d got %x want %x", label, theme.IsDark(), i, got, want)
				}
			}
			if got := p[(height-2)*width+1] & 0xffffff; got != uint32(theme.PageCanvas) {
				t.Fatalf("%s inner (1,height-2) got %x want PageCanvas %x (border wider than 1px?)", label, got, theme.PageCanvas)
			}
		}
		repaint := func() {
			w.Invalidate()
			win32.Update(w.hwnd)
			gfx.Flush()
		}

		for _, dark := range []bool{false, true} {
			theme := gfx.DefaultTheme(dark)
			w.SetTheme(theme)
			for _, dpi := range []int32{96, 120, 144, 168, 192} {
				win32.Send(w.hwnd, wmDPI, uintptr(dpi), 0)
				if classStyle()&classShadow != 0 {
					t.Fatalf("main window class gained CS_DROPSHADOW at dpi=%d", dpi)
				}
				// Simulated active then inactive activation states.
				win32.Send(w.hwnd, 6, 1, 0) // WM_ACTIVATE, WA_ACTIVE
				if !w.active {
					t.Fatalf("WM_ACTIVATE(1) did not set w.active")
				}
				repaint()
				checkEdges(theme, theme.BorderStrong, "active")
				win32.Send(w.hwnd, 6, 0, 0) // WM_ACTIVATE, WA_INACTIVE
				if w.active {
					t.Fatalf("WM_ACTIVATE(0) did not clear w.active")
				}
				repaint()
				checkEdges(theme, theme.Border, "inactive")
			}

			// Maximize hides the outer border and restore brings it back.
			w.SetTheme(theme)
			win32.Send(w.hwnd, 6, 1, 0)
			win32.Show(w.hwnd, 3) // SW_SHOWMAXIMIZED
			repaint()
			if !win32.Zoomed(w.hwnd) {
				t.Fatal("SW_SHOWMAXIMIZED did not maximize main window")
			}
			width, height := int(w.buffer.Width()), int(w.buffer.Height())
			for _, r := range []struct {
				x, y int
				want gfx.Color
			}{
				{0, height/2 - 1, theme.PageCanvas}, {width - 1, height/2 - 1, theme.PageCanvas},
				{0, height - 1, theme.PageCanvas}, {width - 1, height - 1, theme.PageCanvas},
				{0, 0, theme.Bar},
			} {
				if got := w.buffer.Pixels()[r.y*width+r.x] & 0xffffff; got != uint32(r.want) {
					t.Fatalf("maximized border not hidden at (%d,%d): got %x want %x", r.x, r.y, got, r.want)
				}
			}
			win32.Show(w.hwnd, 9) // SW_RESTORE
			repaint()
			if win32.Zoomed(w.hwnd) {
				t.Fatal("SW_RESTORE left main window maximized")
			}
			checkEdges(theme, theme.BorderStrong, "restored active")
		}

		// Shadow must stay off while a glass backdrop is active (if supported)
		// and on class GCL_STYLE, and 20 shadow/focus/backdrop cycles must not
		// leak GDI or USER handles. Warm up first for lazy DWM/GDI resources.
		cycle := func(i int) {
			w.SetBackdrop(BackdropNone)
			win32.ApplyWindowShadow(w.hwnd, i%2 == 0)
			win32.Send(w.hwnd, 6, uintptr(i%2), 0)
			win32.Send(w.hwnd, wmDwmCompositionChanged, 0, 0)
			if i%2 == 1 {
				w.SetBackdrop(BackdropMica)
				w.SetBackdrop(BackdropNone)
			}
			win32.Update(w.hwnd)
		}
		if win32.ApplyWindowShadow(0, true) {
			t.Fatal("ApplyWindowShadow(0, true) succeeded on null HWND")
		}
		cycle(0)
		g, u := count()
		for i := 1; i <= 20; i++ {
			cycle(i)
		}
		gg, uu := count()
		t.Logf("main window shadow/focus 20 rounds: GDI %d -> %d USER %d -> %d (shadow applied=%v)", g, gg, u, uu, w.effects.shadowKnown && w.effects.shadowEnabled)
		if g == 0 || u == 0 || gg == 0 || uu == 0 || gg > g || uu > u {
			t.Fatalf("main window shadow handle growth: GDI %d->%d USER %d->%d", g, gg, u, uu)
		}
		if classStyle()&classShadow != 0 {
			t.Fatal("main window class gained CS_DROPSHADOW after shadow cycles")
		}
		w.SetBackdrop(BackdropNone)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Exercise the real window message route with deterministic compositor results.
// These callbacks belong only to this HWND; no process-wide DWM hooks.
func TestWindowShadowTransitions(t *testing.T) {
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Width: 360, Height: 220}, &testView{cmd: 1})
		if err != nil {
			return err
		}
		defer w.Close()
		var calls int
		var enabled bool
		fail := false
		actual := BackdropMica
		resize := func() { win32.Send(w.hwnd, wmSize, 0, 0) }
		w.effects = windowEffects{
			setBackdrop: func(_ uintptr, kind Backdrop, dark bool) Backdrop {
				resize() // reentrant WM_SIZE while resetting the margins
				if kind == BackdropNone {
					return BackdropNone
				}
				return actual
			},
			setShadow: func(_ uintptr, on bool) bool {
				calls++
				enabled = on
				return !fail
			},
		}
		check := func(n int, on bool) {
			t.Helper()
			if calls != n || enabled != on {
				t.Fatalf("shadow calls=%d enabled=%t, want %d/%t", calls, enabled, n, on)
			}
		}
		resize()
		check(1, true)
		for range 100 {
			resize()
		}
		check(1, true)
		t.Logf("100 unchanged WM_SIZE messages: %d additional shadow calls", calls-1)
		win32.Show(w.hwnd, 3)
		resize()
		check(2, false)
		win32.Show(w.hwnd, 9)
		check(3, true)
		w.SetBackdrop(BackdropMica)
		resize()
		check(3, true)
		actual = BackdropNone
		w.SetTheme(gfx.DefaultTheme(true))
		if w.EffectiveBackdrop() != BackdropNone || w.Backdrop() != BackdropMica {
			t.Fatal("theme fallback lost material request")
		}
		check(4, true)
		resize()
		check(4, true)
		actual = BackdropMica
		win32.Send(w.hwnd, wmDwmCompositionChanged, 0, 0)
		resize()
		check(4, true)
		fail = true
		w.SetBackdrop(BackdropNone)
		check(5, true)
		fail = false
		resize()
		resize()
		check(6, true)
		win32.Send(w.hwnd, wmDwmCompositionChanged, 0, 0)
		check(7, true)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestBackdropBlurTintAndRecovery(t *testing.T) {
	err := Run(func(a *App) error {
		v := &backdropAlphaProbeView{}
		w, err := a.Open(Options{Width: 360, Height: 220}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		actual := BackdropBlur
		w.effects.setBackdrop = func(_ uintptr, _ Backdrop, _ bool) Backdrop { return actual }
		check := func(alpha uint8) {
			t.Helper()
			win32.Update(w.hwnd)
			gfx.Flush()
			if w.Backdrop() != BackdropMica || w.EffectiveBackdrop() != actual || v.seen != actual || w.BackdropTint() != alpha {
				t.Fatalf("requested=%d effective=%d frame=%d tint=%d want %d/%d", w.Backdrop(), w.EffectiveBackdrop(), v.seen, w.BackdropTint(), actual, alpha)
			}
			p := w.buffer.Pixels()
			width, height := w.buffer.Width(), w.buffer.Height()
			want := uint32(alpha)<<24 | uint32(gfx.Mix(0, w.options.Theme.PageCanvas, float64(alpha)/255))
			if p[width+1] != want || p[(height-2)*width+1] != want || p[0]>>24 != 255 {
				t.Fatalf("caption=%08x body=%08x want=%08x edge=%08x", p[width+1], p[(height-2)*width+1], want, p[0])
			}
		}
		w.SetBackdrop(BackdropMica)
		check(112)
		w.SetTheme(gfx.DefaultTheme(true))
		check(168)
		w.SetBackdropTint(92)
		check(92)
		w.SetBackdropTint(0)
		check(168)
		actual = BackdropMica
		win32.Send(w.hwnd, wmDwmCompositionChanged, 0, 0)
		check(0)
		actual = BackdropBlur
		win32.Send(w.hwnd, wmDwmCompositionChanged, 0, 0)
		check(168)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
