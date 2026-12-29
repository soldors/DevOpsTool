package host

import (
	"errors"
	"golang.org/x/sys/windows"
	"runtime"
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
	// Repeated activation can lazily initialize Windows input services.
	for i := range 20 {
		cycle(i)
	}
	g, u := childHandles()
	for i := range 20 {
		cycle(i)
	}
	assertHandles(t, g, u)

	// Esc belongs to the overlay or the ongoing composition before the
	// modal. Run after the handle measurement to keep IME startup separate.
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
}
