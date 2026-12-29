package host

import (
	"errors"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"golang.org/x/sys/windows"
)

type editPage struct {
	e      Edit
	id     WidgetID
	box    gfx.Rect
	skip   bool
	crop   int32
	err    error
	custom *NativeChild
}

func (v *editPage) Draw(f *Frame) {
	v.id = f.ID(7)
	if !v.skip {
		v.box = gfx.Rect{Left: f.Px(20), Top: f.Px(61), Right: f.Px(260), Bottom: f.Px(81)}
		if v.e.Multiline {
			v.box.Bottom = f.Px(179)
		}
		cut := f.Bounds
		cut.Top = v.box.Top + f.Px(v.crop)
		if v.custom == nil {
			_, v.err = f.Edit(v.id, &v.e, v.box, cut)
		} else {
			_, v.err = f.MountChild(v.id, v.custom, v.box, cut)
		}
	}
	f.Hit(f.ID(1), 1, gfx.Rect{Top: f.Px(96), Bottom: f.Px(120), Right: f.Px(100)})
}
func (v *editPage) Activate(*Window, WidgetID, CommandID) {}

func (v *editPage) redraw(t *testing.T, w *Window) *childSlot {
	t.Helper()
	w.Invalidate()
	win32.Update(w.hwnd)
	s := w.children[v.id]
	if v.err != nil || (s == nil) != v.skip {
		t.Fatalf("child missing: %v", v.err)
	}
	return s
}

func withEdit(t *testing.T, fn func(*Window, *editPage, uintptr)) {
	t.Helper()
	err := Run(func(a *App) error {
		v := &editPage{e: Edit{Placeholder: "搜索名称或 PID"}}
		w, err := a.Open(Options{Title: "测试", Width: 400, Height: 250}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		h := v.redraw(t, w).hwnd
		fn(w, v, h)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestChildEditClipAndDPI(t *testing.T) {
	withEdit(t, func(w *Window, v *editPage, h uintptr) {
		visible := user32.NewProc("IsWindowVisible")
		onScreen := func() bool { n, _, _ := visible.Call(h); return n != 0 }
		gdi := windows.NewLazySystemDLL("gdi32.dll")
		region, _, _ := gdi.NewProc("CreateRectRgn").Call(0, 0, 0, 0)
		defer gdi.NewProc("DeleteObject").Call(region)
		check := func() {
			for _, n := range []int32{96, 144, 192, 96} {
				r := gfx.Rect{Left: 20, Top: 20, Right: 20 + scale(400, n), Bottom: 20 + scale(250, n)}
				user32.NewProc("SendMessageW").Call(w.hwnd, wmDPI, uintptr(n)*65537, uintptr(unsafe.Pointer(&r)))
				s := v.redraw(t, w)
				b := win32.Bounds(h)
				p := win32.ClientPoint(w.hwnd, gfx.Point{X: b.Left, Y: b.Top})
				if !onScreen() || s.hwnd != h || p.X != v.box.Left || p.Y != v.box.Top ||
					b.Right-b.Left != v.box.Right-v.box.Left || b.Bottom-b.Top != v.box.Bottom-v.box.Top ||
					win32.Send(h, 0x31, 0, 0) != w.fonts.Font(gfx.FontBody).Primary || win32.ControlText(h) != "检索进程" {
					t.Fatalf("edit layout at %d, actual %+v %+v want %+v", n, p, b, v.box)
				}
				v.crop = 7
				v.redraw(t, w)
				var clip gfx.Rect
				user32.NewProc("GetWindowRgn").Call(h, region)
				gdi.NewProc("GetRgnBox").Call(region, uintptr(unsafe.Pointer(&clip)))
				if clip != (gfx.Rect{Top: w.px(7), Right: b.Right - b.Left, Bottom: b.Bottom - b.Top}) {
					t.Fatalf("clip at %d: %+v", n, clip)
				}
				v.crop = 30
				v.redraw(t, w)
				if onScreen() {
					t.Fatal("fully clipped child still visible")
				}
				v.crop = 0
				v.redraw(t, w)
				if kind, _, _ := user32.NewProc("GetWindowRgn").Call(h, region); kind != 0 || !onScreen() {
					t.Fatal("clip not cleared")
				}
			}
		}
		win32.SetText(h, "检索进程")
		check()
		g, u := childHandles()
		for range 3 {
			check()
		}
		assertHandles(t, g, u)
		v.skip = true
		v.redraw(t, w)
		if ok, _, _ := user32.NewProc("IsWindow").Call(h); ok != 0 || len(w.children) != 0 {
			t.Fatal("unmounted child leaked")
		}
		v.skip = false
		if s := v.redraw(t, w); win32.ControlText(s.hwnd) != "检索进程" {
			t.Fatal("remount lost value")
		}
	})
}

func TestChildEditIME(t *testing.T) {
	withEdit(t, func(w *Window, v *editPage, h uintptr) {
		v.e.RequestFocus()
		v.redraw(t, w)
		if win32.Focus() != h {
			t.Fatal("missing focus")
		}
		// A result-only composition may have no START/END pair.
		win32.Send(h, 0x10f, 0, 0x800)
		if w.children[v.id].composing {
			t.Fatal("standalone result latched composition")
		}
		win32.Send(h, 0x10d, 0, 0)
		win32.SetText(h, "pin")
		v.redraw(t, w)
		if v.e.Value != "" || win32.ControlText(h) != "pin" {
			t.Fatal("filtered or overwrote pre-edit")
		}
		win32.SetText(h, "拼音")
		win32.Send(h, 0x10e, 0, 0)
		// WM_SETTEXT positions the caret at the start. Put it after the
		// synthetic composition before sending the next character.
		win32.Send(h, 0xb1, 2, 2)
		win32.Send(h, 0x102, '字', 0)
		if v.e.Value != "拼音字" {
			t.Fatalf("unexpected commit %q", v.e.Value)
		}
		win32.Send(h, 0x10d, 0, 0)
		win32.Send(h, wmKeyDown, 27, 0)
		if v.e.Value != "拼音字" || w.children[v.id].composing {
			t.Fatal("esc lost committed text")
		}
		win32.Send(h, wmKeyDown, 9, 0)
		win32.Send(h, 0x102, 9, 0)
		if win32.Focus() != w.hwnd || v.e.Value != "拼音字" || w.input.focus.command != 1 {
			t.Fatal("bad native Tab navigation")
		}
		win32.Send(w.hwnd, wmKeyDown, 9, 0)
		if win32.Focus() != h {
			t.Fatal("did not tab back to child")
		}
		win32.Send(h, wmKeyDown, 27, 0)
		if v.e.Value != "" {
			t.Fatal("escape did not clear query")
		}
	})
}

type submitPage struct {
	*editPage
	calls int
	got   target
	text  string
}

func (v *submitPage) Activate(_ *Window, id WidgetID, cmd CommandID) {
	v.calls++
	v.got, v.text = target{id: id, command: cmd}, v.e.Value
}

func TestChildEditSubmit(t *testing.T) {
	withEdit(t, func(w *Window, v *editPage, h uintptr) {
		p := &submitPage{editPage: v}
		w.view = p
		enter := func() { win32.Send(h, wmKeyDown, 13, 0); win32.Send(h, 0x102, 13, 0) }
		enter()
		v.e.Submit = 42
		win32.Send(h, 0x10d, 0, 0)
		win32.SetText(h, "pin")
		enter()
		if p.calls != 0 || v.e.Value != "" {
			t.Fatal("submitted pre-edit or zero command")
		}
		win32.Send(h, 0x10e, 0, 0)
		// Simulate an edit whose EN_CHANGE has not published yet.
		s := w.children[v.id]
		s.writing = true
		win32.SetText(h, "最新内容")
		s.writing = false
		if v.e.Value == "最新内容" {
			t.Fatal("expected pending text")
		}
		enter()
		if p.calls != 1 || p.got != (target{id: v.id, command: 42}) || p.text != "最新内容" {
			t.Fatal(p.calls, p.got, p.text)
		}
		w.overlay.view = &testOverlay{}
		enter()
		if w.overlay.view == nil {
			t.Fatal("unexpected overlay dismissal")
		}
		w.overlay.view = nil
		w.choosingFile = true
		enter()
		w.choosingFile = false
		w.dialog = &Window{}
		enter()
		w.dialog = nil
		if p.calls != 1 {
			t.Fatal("submission through modal or overlay")
		}
		v.e.Cancel = 43
		win32.Send(h, 0x10d, 0, 0)
		win32.Send(h, wmKeyDown, 27, 0)
		if p.calls != 1 {
			t.Fatal("cancelled edit during IME")
		}
		win32.Send(h, wmKeyDown, 27, 0)
		if p.calls != 2 || p.got != (target{id: v.id, command: 43}) {
			t.Fatal("missing Escape command")
		}
	})
}

func TestChildEditPlaceholder(t *testing.T) {
	withEdit(t, func(w *Window, v *editPage, h uintptr) {
		v.e.Placeholder = "请输入名称"
		v.redraw(t, w)
		render := func() {
			win32.Refresh(h)
			img := w.Snapshot() // WM_PRINTCLIENT
			if img == nil {
				t.Fatal("missing snapshot")
			}
			for y := v.box.Top; y < v.box.Bottom; y++ {
				for x := v.box.Left + w.px(3); x < v.box.Right; x++ {
					p := img.RGBAAt(int(x), int(y))
					if gfx.RGB(p.R, p.G, p.B) != w.options.Theme.Search {
						return
					}
				}
			}
			t.Fatal("Chinese placeholder missing")
		}
		// Native EDIT text services can initialize asynchronously, especially
		// under WOW64. Exercise both paint paths before taking the baseline.
		for range 12 {
			render()
			time.Sleep(100 * time.Millisecond)
		}
		g, u := childHandles()
		for range 20 {
			render()
		}
		assertHandles(t, g, u)
	})
}

func TestChildEditModes(t *testing.T) {
	withEdit(t, func(w *Window, v *editPage, h uintptr) {
		v.e.RequestFocus()
		v.redraw(t, w)
		v.e.Value = "密码"
		v.e.Password = true
		h = v.redraw(t, w).hwnd
		if win32.Focus() != h || win32.Send(h, 0xd2, 0, 0) == 0 || win32.ControlText(h) != "密码" { // EM_GETPASSWORDCHAR
			t.Fatal("password mode, text or focus missing")
		}
		v.e.Password = false
		v.e.ReadOnly = true
		h = v.redraw(t, w).hwnd
		win32.Send(h, 0x102, '字', 0)
		win32.Send(h, wmKeyDown, 27, 0)
		if win32.Send(h, 0xd2, 0, 0) != 0 || win32.ControlText(h) != "密码" || v.e.Value != "密码" {
			t.Fatal("read-only changed or password mask remained")
		}
		v.e.ReadOnly = false
		v.e.Multiline = true
		v.e.Value = "首行\n次行"
		h = v.redraw(t, w).hwnd
		if win32.ControlText(h) != "首行\r\n次行" || win32.Send(h, 0xba, 0, 0) != 2 {
			t.Fatal("expected two native lines")
		}
		win32.Send(h, 0xb1, 6, 6)
		win32.Send(h, wmKeyDown, 13, 0)
		win32.Send(h, 0x102, 13, 0)
		win32.Send(h, 0x102, '三', 0)
		win32.Send(h, wmKeyDown, 27, 0)
		if v.e.Value != "首行\r\n次行\r\n三" {
			t.Fatalf("unexpected multiline input %q", v.e.Value)
		}
		for range 24 {
			win32.Send(h, 0x102, 13, 0)
			win32.Send(h, 0x102, '文', 0)
		}
		if win32.Send(h, 0xce, 0, 0) == 0 { // EM_GETFIRSTVISIBLELINE
			t.Fatal("multiline edit did not scroll")
		}
		want := v.e.Value
		for _, n := range []int32{144, 192, 96} {
			r := gfx.Rect{Left: 20, Top: 20, Right: 20 + scale(400, n), Bottom: 20 + scale(250, n)}
			user32.NewProc("SendMessageW").Call(w.hwnd, wmDPI, uintptr(n)*65537, uintptr(unsafe.Pointer(&r)))
			if v.redraw(t, w).hwnd != h || win32.Send(h, 0x31, 0, 0) != w.fonts.Font(gfx.FontBody).Primary || win32.ControlText(h) != want {
				t.Fatalf("multiline DPI %d changed text, font or handle", n)
			}
			img := w.Snapshot()
			if img == nil {
				t.Fatal("missing multiline snapshot")
			}
			for x := v.box.Left + win32.Client(h).Right; x < v.box.Right; x++ {
				p := img.RGBAAt(int(x), int(v.box.Top+w.px(30)))
				if gfx.RGB(p.R, p.G, p.B) != w.options.Theme.Search {
					t.Fatalf("unpainted scrollbar strip at %d DPI x=%d: %v", n, x, p)
				}
			}
		}
		win32.Send(h, 0x10d, 0, 0)
		win32.SetText(h, "pin")
		v.e.ReadOnly = true
		h = v.redraw(t, w).hwnd
		if v.e.Value != want || win32.ControlText(h) != want {
			t.Fatal("mode change published IME pre-edit")
		}
		for _, bad := range []Edit{{Multiline: true, Password: true}, {Multiline: true, Submit: 1}} {
			v.e = bad
			w.Invalidate()
			win32.Update(w.hwnd)
			if v.err == nil || len(w.children) != 0 {
				t.Fatal("invalid edit mode accepted")
			}
		}
	})
}

func TestChildEditFirstFrame(t *testing.T) {
	withEdit(t, func(w *Window, v *editPage, h uintptr) {
		for _, dark := range []bool{false, true} {
			palette := gfx.DefaultTheme(dark)
			w.SetTheme(palette)
			img := w.Snapshot()
			if img == nil {
				t.Fatal("missing snapshot")
			}
			hasCue, hasFill := false, false
			for y := v.box.Top; y < v.box.Bottom; y++ {
				for x := v.box.Left; x < v.box.Right; x++ {
					p := img.RGBAAt(int(x), int(y))
					col := gfx.RGB(p.R, p.G, p.B)
					if p.A != 255 {
						t.Fatal("transparent edit")
					}
					hasCue = hasCue || col != palette.Search
					hasFill = hasFill || col == palette.Search
				}
			}
			if !hasCue || !hasFill {
				t.Fatalf("placeholder/background not painted dark=%v", dark)
			}
		}
	})
}

func TestOwnerDialogFocus(t *testing.T) {
	withEdit(t, func(w *Window, v *editPage, h uintptr) {
		win32.SetFocus(h)
		enabled := user32.NewProc("IsWindowEnabled")
		one := func() {
			page := &editPage{e: Edit{Value: "未保存"}}
			page.e.RequestFocus()
			o := Options{Title: "设置", Width: 320, Height: 180}
			dialog, err := w.OpenModal(o, page)
			if err != nil {
				t.Fatal(err)
			}
			child := page.redraw(t, dialog).hwnd
			if ok, _, _ := enabled.Call(w.hwnd); ok != 0 || win32.Focus() != child {
				t.Fatal("dialog not modal")
			}
			if _, err := w.OpenModal(o, &editPage{}); err == nil {
				t.Fatal("duplicate dialog")
			}
			win32.Send(child, 0x10d, 0, 0)
			win32.Send(child, wmKeyDown, 27, 0)
			if page.e.Value != "未保存" || !dialog.children[page.id].visible {
				t.Fatal("lost edit")
			}
			win32.Send(dialog.hwnd, wmRequestClose, dialog.token, 0)
			if ok, _, _ := enabled.Call(w.hwnd); ok == 0 || win32.Focus() != h || w.dialog != nil {
				t.Fatalf("focus %v, expected %v", win32.Focus(), h)
			}
		}
		// The first focused EDIT starts asynchronous Windows text services.
		// Warm up both focus transfer and native composition cancellation.
		for range 12 {
			one()
			time.Sleep(100 * time.Millisecond)
		}
		g, u := childHandles()
		for range 12 {
			one()
		}
		assertHandles(t, g, u)
	})
}

func TestNativeChildMount(t *testing.T) {
	withEdit(t, func(w *Window, v *editPage, h uintptr) {
		calls := 0
		v.custom = &NativeChild{Create: win32.CreateEdit, Layout: func(hwnd uintptr, dpi int32, c gfx.Theme) { calls++ }}
		s := v.redraw(t, w)
		v.redraw(t, w)
		if calls != 1 || s.hwnd == h {
			t.Fatal("not reused")
		}
		w.SetTheme(gfx.DefaultTheme(true))
		v.redraw(t, w)
		if calls != 2 {
			t.Fatal("missing theme update")
		}
		v.custom = &NativeChild{Create: func(uintptr) (uintptr, error) { return 0, errors.New("failed") }}
		w.Invalidate()
		win32.Update(w.hwnd)
		if v.err == nil || len(w.children) != 0 {
			t.Fatal("factory error lost")
		}
	})
}

func childHandles() (uintptr, uintptr) {
	gfx.Flush()
	get := user32.NewProc("GetGuiResources")
	g, _, _ := get.Call(^uintptr(0), 0)
	u, _, _ := get.Call(^uintptr(0), 1)
	return g, u
}
func assertHandles(t *testing.T, g, u uintptr) {
	t.Helper()
	gg, uu := childHandles()
	t.Logf("child handles GDI %d -> %d USER %d -> %d", g, gg, u, uu)
	if g == 0 || u == 0 || gg > g || uu > u {
		t.Fatal("invalid resource counts")
	}
}
