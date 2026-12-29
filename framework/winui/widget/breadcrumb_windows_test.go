package widget

import (
	"slices"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

type breadcrumbPage struct {
	b       Breadcrumb
	crumbs  []Crumb
	moreCmd host.CommandID
	narrow  bool
	r       gfx.Rect
	got     []host.CommandID
	opened  bool
}

func (v *breadcrumbPage) Draw(f *host.Frame) {
	l := f.Px(12)
	right := f.Bounds.Right - f.Px(12)
	if v.narrow {
		right = l + f.Px(200)
	}
	v.r = rect(l, f.Px(50), right, f.Px(86))
	v.b.Draw(f, f.ID(1), v.r, v.crumbs, v.moreCmd)
}

func (v *breadcrumbPage) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	v.got = append(v.got, cmd)
	if cmd == v.moreCmd {
		v.opened = v.b.OpenMore(w)
	}
}

func TestBreadcrumbOverflowMenu(t *testing.T) {
	v := &breadcrumbPage{
		moreCmd: 99,
		crumbs: []Crumb{
			{Command: 1, Label: "主页"},
			{Command: 2, Label: "数据中心"},
			{Command: 3, Label: "华东区"},
			{Command: 4, Label: "主机列表"},
		},
	}
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 600, Height: 260}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		w.Invalidate()
		if h == 0 || w.Snapshot() == nil {
			t.Fatal("missing breadcrumb frame")
		}
		if v.b.moreID != 0 || len(v.b.overflow) != 0 {
			t.Fatal("wide breadcrumb should not overflow")
		}
		pt := uintptr(v.r.Left+4) | uintptr((v.r.Top+v.r.Bottom)/2)<<16
		win32.Send(h, 0x201, 0, pt)
		win32.Send(h, 0x202, 0, pt)
		w.Snapshot()
		if !slices.Contains(v.got, host.CommandID(1)) {
			t.Fatal("first crumb was not clickable")
		}
		v.narrow = true
		w.Invalidate()
		if w.Snapshot() == nil || v.b.moreID == 0 || len(v.b.overflow) == 0 {
			t.Fatalf("no overflow at narrow width: more=%d overflow=%v", v.b.moreID, v.b.overflow)
		}
		for _, it := range v.b.overflow {
			if it.Command == 1 || it.Command == 4 {
				t.Fatalf("overflow includes anchor: %+v", it)
			}
		}
		v.Activate(w, 0, v.moreCmd)
		if !v.opened || w.Snapshot() == nil {
			t.Fatal("overflow more menu did not open")
		}
		win32.Send(h, 0x100, 27, 0)
		w.Snapshot()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
