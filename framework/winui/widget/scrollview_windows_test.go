package widget

import (
	"testing"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/uitest"
	"golang.org/x/sys/windows"
)

func TestScrollViewClipAndWheelDrag(t *testing.T) {
	t.Run("withclip", func(t *testing.T) {
		f, s := feedbackFrame(t, 96, false)
		f.Fill(f.Bounds, f.Theme.PageCanvas)
		gfx.Flush()
		before := f.Bounds
		outer := gfx.Rect{Left: 100, Top: 60, Right: 300, Bottom: 150}
		inner := gfx.Rect{Left: 150, Top: 70, Right: 200, Bottom: 110}
		f.WithClip(outer, func() {
			if f.Bounds != before {
				t.Fatal("WithClip changed Frame.Bounds")
			}
			f.Fill(gfx.Rect{Left: 20, Top: 20, Right: 400, Bottom: 200}, f.Theme.Accent)
			f.WithClip(inner, func() { f.Fill(f.Bounds, f.Theme.Success) })
			f.Fill(gfx.Rect{Left: 101, Top: 61, Right: 102, Bottom: 62}, f.Theme.Danger)
		})
		gfx.Flush()
		width := int(s.Width())
		pix := s.Pixels()
		at := func(x, y int32) uint32 { return pix[int(y)*width+int(x)] & 0xffffff }
		if got := at(120, 80); got != uint32(f.Theme.Accent)&0xffffff {
			t.Fatalf("outer clip pixel = %06x", got)
		}
		if got := at(170, 80); got != uint32(f.Theme.Success)&0xffffff {
			t.Fatalf("inner clip pixel = %06x", got)
		}
		if got := at(101, 61); got != uint32(f.Theme.Danger)&0xffffff {
			t.Fatalf("outer clip after nested = %06x", got)
		}
		if got := at(50, 50); got != uint32(f.Theme.PageCanvas)&0xffffff {
			t.Fatalf("clip overflow above = %06x", got)
		}
		if got := at(350, 120); got != uint32(f.Theme.PageCanvas)&0xffffff {
			t.Fatalf("clip overflow right = %06x", got)
		}
		if f.Bounds != before {
			t.Fatal("WithClip did not restore Frame.Bounds")
		}

		get := windows.NewLazySystemDLL("user32.dll").NewProc("GetGuiResources")
		gdi0, _, _ := get.Call(^uintptr(0), 0)
		for range 30 {
			f.WithClip(outer, func() { f.Fill(outer, f.Theme.Accent) })
		}
		gfx.Flush()
		gdi1, _, _ := get.Call(^uintptr(0), 0)
		if gdi1 > gdi0 {
			t.Fatalf("WithClip GDI growth %d -> %d", gdi0, gdi1)
		}
	})

	t.Run("wheel", func(t *testing.T) {
		v := &scrollWheelPage{}
		err := host.Run(func(a *host.App) error {
			w, err := a.Open(host.Options{Width: 420, Height: 320}, v)
			if err != nil {
				return err
			}
			defer w.Close()
			if v.view.Right != v.rect.Right-v.reserve {
				t.Fatalf("scrollbar reserve: view=%+v rect=%+v", v.view, v.rect)
			}
			if v.sv.view != v.view || v.sv.contentH != v.height {
				t.Fatal("scroll view state mismatch")
			}
			center := gfx.Point{X: (v.view.Left + v.view.Right) / 2, Y: (v.view.Top + v.view.Bottom) / 2}
			if v.sv.Wheel(center, -60, 0) || v.sv.Offset != 0 || v.sv.wheel != -60 {
				t.Fatal("wheel remainder was not kept")
			}
			if !v.sv.Wheel(center, -60, 0) || v.sv.Offset != 48 || v.sv.wheel != 0 {
				t.Fatalf("wheel default step: offset=%d remainder=%d", v.sv.Offset, v.sv.wheel)
			}
			v.sv.Offset, v.sv.wheel = 0, 0
			if !v.sv.Wheel(center, -120, v.step) || v.sv.Offset != v.step {
				t.Fatalf("wheel explicit step: %d", v.sv.Offset)
			}
			if !v.sv.Wheel(center, -120*1000, v.step) || v.sv.Offset != v.sv.maxOffset() {
				t.Fatalf("wheel max clamp: %d want %d", v.sv.Offset, v.sv.maxOffset())
			}
			v.sv.Offset, v.sv.wheel = 0, 0
			if v.sv.Wheel(gfx.Point{X: v.view.Left - 1, Y: center.Y}, 120, v.step) || v.sv.wheel != 0 {
				t.Fatal("wheel outside viewport accumulated")
			}
			v.sv.Offset = 0
			h := v.view.Bottom - v.view.Top
			v.sv.EnsureVisible(h+10, h+30)
			if v.sv.Offset <= 0 || v.sv.Offset+h < h+30 || v.sv.Offset > h+10 {
				t.Fatalf("EnsureVisible below: %d h=%d", v.sv.Offset, h)
			}
			v.sv.EnsureVisible(10, 30)
			if v.sv.Offset > 10 || v.sv.Offset+h < 30 {
				t.Fatalf("EnsureVisible above: %d", v.sv.Offset)
			}
			v.sv.Offset = v.sv.maxOffset()
			v.small = true
			w.Invalidate()
			if w.Snapshot() == nil || v.sv.Offset != 0 || v.sv.contentH != v.height || v.view.Right != v.rect.Right {
				t.Fatalf("content shrink did not clamp: off=%d content=%d view=%+v", v.sv.Offset, v.sv.contentH, v.view)
			}
			v.small = false
			w.Invalidate()
			w.Snapshot()
			v.sv.Offset = 0
			w.Invalidate()
			w.Snapshot()
			b := v.sv.bar
			if b.travel <= 0 {
				t.Fatal("missing scrollbar geometry")
			}
			_ = v.sv.Drag(b.thumb+1, true)
			if !v.sv.Drag(b.top+b.travel/2+1, false) || v.sv.Offset <= 0 {
				t.Fatal("scrollbar drag did not move")
			}
			if !v.sv.Drag(b.top+b.travel+1, false) || v.sv.Offset != v.sv.maxOffset() {
				t.Fatalf("scrollbar drag end: %d max=%d", v.sv.Offset, v.sv.maxOffset())
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})
}

type scrollWheelPage struct {
	sv                    ScrollView
	rect, content, view   gfx.Rect
	height, step, reserve int32
	small                 bool
}

func (v *scrollWheelPage) Draw(f *host.Frame) {
	r := gfx.Rect{Left: f.Px(12), Top: f.Bounds.Top + f.Px(12), Right: f.Bounds.Right - f.Px(12), Bottom: f.Bounds.Top + f.Px(132)}
	v.rect = r
	v.step = f.Px(20)
	v.reserve = f.Px(12)
	h := f.Px(300)
	if v.small {
		h = f.Px(60)
	}
	v.height = h
	v.sv.Draw(f, f.ID(1), 2, r, h, func(content, view gfx.Rect) {
		v.content, v.view = content, view
	})
}
func (*scrollWheelPage) Activate(*host.Window, host.WidgetID, host.CommandID) {}

func scrollEditHandles(parent uintptr) []uintptr {
	find := windows.NewLazySystemDLL("user32.dll").NewProc("FindWindowExW")
	class, _ := windows.UTF16PtrFromString("EDIT")
	var out []uintptr
	var after uintptr
	for {
		h, _, _ := find.Call(parent, after, uintptr(unsafe.Pointer(class)), 0)
		if h == 0 {
			break
		}
		out = append(out, h)
		after = h
	}
	return out
}

type scrollEditPage struct {
	sv      ScrollView
	edits   [3]host.Edit
	boxes   [3]gfx.Rect
	content gfx.Rect
	view    gfx.Rect
	errs    [3]error
}

func newScrollEditPage() *scrollEditPage {
	v := &scrollEditPage{}
	v.edits[0].Value = "alpha"
	v.edits[1].Value = "beta"
	v.edits[2].Value = "gamma"
	return v
}

func (v *scrollEditPage) Draw(f *host.Frame) {
	r := gfx.Rect{Left: f.Px(10), Top: f.Bounds.Top + f.Px(12), Right: f.Bounds.Right - f.Px(10), Bottom: f.Bounds.Top + f.Px(132)}
	v.sv.Draw(f, f.ID(10), 900, r, f.Px(300), func(content, view gfx.Rect) {
		v.content, v.view = content, view
		for i := range v.edits {
			top := content.Top + f.Px(int32(i)*70)
			box := gfx.Rect{Left: content.Left + f.Px(8), Top: top, Right: content.Right - f.Px(8), Bottom: top + f.Px(40)}
			v.boxes[i] = box
			if i == 2 {
				_, v.errs[i] = f.Edit(f.ID(uint64(200+i)), &v.edits[i], box, f.Bounds)
			} else {
				_, v.errs[i] = TextFieldIn(f, f.ID(uint64(200+i)), &v.edits[i], box, view)
			}
		}
	})
}
func (*scrollEditPage) Activate(*host.Window, host.WidgetID, host.CommandID) {}

type scrollRegionProbe struct {
	create, get, box, delete *windows.LazyProc
	region                   uintptr
}

func newScrollRegionProbe(t *testing.T) *scrollRegionProbe {
	t.Helper()
	gdi := windows.NewLazySystemDLL("gdi32.dll")
	user := windows.NewLazySystemDLL("user32.dll")
	p := &scrollRegionProbe{
		create: gdi.NewProc("CreateRectRgn"),
		get:    user.NewProc("GetWindowRgn"),
		box:    gdi.NewProc("GetRgnBox"),
		delete: gdi.NewProc("DeleteObject"),
	}
	region, _, _ := p.create.Call(0, 0, 0, 0)
	if region == 0 {
		t.Fatal("cannot allocate test region")
	}
	p.region = region
	t.Cleanup(func() { p.delete.Call(p.region) })
	return p
}

func (p *scrollRegionProbe) windowRgn(h uintptr) (uintptr, gfx.Rect) {
	var box gfx.Rect
	n, _, _ := p.get.Call(h, p.region)
	if n != 0 {
		p.box.Call(p.region, uintptr(unsafe.Pointer(&box)))
	}
	return n, box
}

func scrollVisible(h uintptr) bool {
	n, _, _ := windows.NewLazySystemDLL("user32.dll").NewProc("IsWindowVisible").Call(h)
	return n != 0
}

func scrollHandleCounts() (int, int) {
	gfx.Flush()
	get := windows.NewLazySystemDLL("user32.dll").NewProc("GetGuiResources")
	g, _, _ := get.Call(^uintptr(0), 0)
	u, _, _ := get.Call(^uintptr(0), 1)
	return int(g), int(u)
}

func TestScrollViewClipsChildEditAndNoLeak(t *testing.T) {
	v := newScrollEditPage()
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 420, Height: 320}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		parent := win32.Active()
		if parent == 0 {
			t.Fatal("missing active scroll window")
		}
		hs := scrollEditHandles(parent)
		if len(hs) != 3 {
			t.Fatalf("found %d edit children, want 3", len(hs))
		}
		byText := map[string]uintptr{}
		for _, h := range hs {
			byText[win32.ControlText(h)] = h
		}
		var edits [3]uintptr
		for i, text := range []string{"alpha", "beta", "gamma"} {
			h := byText[text]
			if h == 0 {
				t.Fatalf("missing edit %q in %v", text, byText)
			}
			edits[i] = h
		}
		probe := newScrollRegionProbe(t)
		redraw := func(offset int32) {
			v.sv.Offset = offset
			w.Invalidate()
			if w.Snapshot() == nil || v.errs[0] != nil || v.errs[1] != nil || v.errs[2] != nil {
				t.Fatalf("scroll redraw failed: %v", v.errs)
			}
		}
		redraw(0)
		if !scrollVisible(edits[0]) || !scrollVisible(edits[1]) || scrollVisible(edits[2]) {
			t.Fatal("initial edit visibility wrong")
		}
		if kind, _ := probe.windowRgn(edits[0]); kind != 0 {
			t.Fatal("fully visible edit has a region")
		}
		full := win32.Bounds(edits[0])
		fullClient := win32.ClientPoint(parent, gfx.Point{X: full.Left, Y: full.Top})
		far := v.boxes[2].Top - v.view.Top

		redraw(20)
		if !scrollVisible(edits[0]) || !scrollVisible(edits[1]) || scrollVisible(edits[2]) {
			t.Fatal("half clipped edit visibility wrong")
		}
		kind, box := probe.windowRgn(edits[0])
		want := gfx.Rect{Top: v.view.Top - (fullClient.Y - 20), Right: full.Right - full.Left, Bottom: full.Bottom - full.Top}
		if kind == 0 || box != want || want.Top <= 0 || want.Right <= 0 || want.Bottom <= 0 {
			t.Fatalf("half clipped region: kind=%d box=%+v want=%+v", kind, box, want)
		}

		redraw(far)
		if scrollVisible(edits[0]) || scrollVisible(edits[1]) || !scrollVisible(edits[2]) {
			t.Fatal("fully scrolled-out edit still visible")
		}
		if kind, _ := probe.windowRgn(edits[2]); kind != 0 {
			t.Fatal("fully visible after scroll has a region")
		}
		redraw(0)
		if !scrollVisible(edits[0]) || !scrollVisible(edits[1]) || scrollVisible(edits[2]) {
			t.Fatal("scroll back did not show edit again")
		}

		for i := 0; i < 2; i++ {
			redraw(20)
			redraw(far)
			redraw(0)
		}
		g0, u0, err := uitest.StableHandleBaseline(scrollHandleCounts)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 30; i++ {
			switch i % 3 {
			case 0:
				redraw(20)
			case 1:
				redraw(far)
			default:
				redraw(0)
			}
		}
		g1, u1 := scrollHandleCounts()
		t.Logf("scroll 30 rounds: GDI %d -> %d USER %d -> %d", g0, g1, u0, u1)
		if g1 > g0 || u1 > u0 {
			t.Fatalf("scroll leaked handles: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
