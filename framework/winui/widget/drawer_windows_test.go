package widget

import (
	"slices"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

type drawerPage struct {
	d          Drawer
	base       host.Edit
	nested     host.Edit
	got        []host.CommandID
	under      bool
	bodyCalls  int
	nestedBox  gfx.Rect
	underPoint gfx.Point
}

func (v *drawerPage) Draw(f *host.Frame) {
	vp := f.Bounds
	if v.d.Open {
		vp = gfx.Rect{}
	}
	v.underPoint = gfx.Point{X: f.Px(100), Y: f.Px(85)}
	Button(f, f.ID(200), 600, rect(f.Px(20), f.Px(70), f.Px(180), f.Px(100)), "底层按钮", 0)
	TextFieldIn(f, f.ID(201), &v.base, rect(f.Px(20), f.Px(110), f.Px(260), f.Px(144)), vp)
	v.d.Draw(f, f.ID(300), 601, f.Bounds, func(ff *host.Frame, content, viewport gfx.Rect) {
		v.bodyCalls++
		v.nestedBox = rect(content.Left, content.Top, content.Right, content.Top+ff.Px(32))
		TextFieldIn(ff, ff.ID(310), &v.nested, v.nestedBox, viewport)
		Button(ff, ff.ID(311), 602, rect(content.Left, content.Top+ff.Px(40), content.Left+ff.Px(100), content.Top+ff.Px(70)), "抽屉按钮", 0)
	})
}

func (v *drawerPage) Activate(_ *host.Window, _ host.WidgetID, cmd host.CommandID) {
	v.got = append(v.got, cmd)
	switch cmd {
	case 600:
		v.under = true
	case 601:
		v.d.Open = false
	}
}

func (v *drawerPage) Key(_ *host.Window, ev host.KeyEvent) bool { return v.d.HandleKey(ev) }

func TestDrawerBackdropClipAndNestedEdit(t *testing.T) {
	v := &drawerPage{d: Drawer{Title: "编辑", ContentHeight: 600}}
	v.base.Value = "底层"
	v.nested.Value = "抽屉输入"
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 760, Height: 520}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		w.Invalidate()
		if h == 0 || w.Snapshot() == nil {
			t.Fatal("missing drawer frame")
		}
		hs := scrollEditHandles(h)
		if len(hs) != 1 || !scrollVisible(hs[0]) {
			t.Fatalf("closed drawer children = %v", hs)
		}
		baseH := hs[0]
		v.d.Open = true
		v.nested.RequestFocus()
		w.Invalidate()
		if w.Snapshot() == nil || v.bodyCalls == 0 || v.nestedBox.Right <= v.nestedBox.Left {
			t.Fatal("drawer body did not draw")
		}
		hs = scrollEditHandles(h)
		if len(hs) != 2 {
			t.Fatalf("open drawer children = %v", hs)
		}
		nestedH := hs[0]
		if nestedH == baseH {
			nestedH = hs[1]
		}
		if nestedH == baseH || !scrollVisible(nestedH) || scrollVisible(baseH) {
			t.Fatalf("drawer child visibility: base %v nested %v", scrollVisible(baseH), scrollVisible(nestedH))
		}
		if win32.ControlText(nestedH) != "抽屉输入" || win32.Focus() != nestedH {
			t.Fatalf("nested edit text/focus: %q %x", win32.ControlText(nestedH), win32.Focus())
		}
		win32.SetText(nestedH, "抽屉新值")
		w.Snapshot()
		if v.nested.Value != "抽屉新值" {
			t.Fatalf("nested edit publish = %q", v.nested.Value)
		}
		box := win32.Client(h)
		blank := uintptr(box.Right-60) | uintptr(box.Bottom-30)<<16
		win32.Send(h, 0x201, 0, blank)
		win32.Send(h, 0x202, 0, blank)
		w.Snapshot()
		if !v.d.Open || slices.Contains(v.got, host.CommandID(601)) {
			t.Fatal("click inside drawer panel closed it")
		}
		up := uintptr(v.underPoint.X) | uintptr(v.underPoint.Y)<<16
		win32.Send(h, 0x201, 0, up)
		win32.Send(h, 0x202, 0, up)
		w.Snapshot()
		if v.d.Open || v.under || !slices.Contains(v.got, host.CommandID(601)) {
			t.Fatalf("backdrop click: open=%v under=%v got=%v", v.d.Open, v.under, v.got)
		}
		if hs = scrollEditHandles(h); len(hs) != 1 || hs[0] != baseH || !scrollVisible(baseH) {
			t.Fatalf("closed drawer child not reclaimed: %v", hs)
		}
		v.d.Open = true
		w.Invalidate()
		if w.Snapshot() == nil || len(scrollEditHandles(h)) != 2 {
			t.Fatal("drawer did not reopen")
		}
		if !v.Key(w, host.KeyEvent{Key: 27}) || v.d.Open {
			t.Fatal("Escape did not close drawer")
		}
		w.Invalidate()
		w.Snapshot()
		if hs = scrollEditHandles(h); len(hs) != 1 {
			t.Fatalf("Escape close left children %v", hs)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
