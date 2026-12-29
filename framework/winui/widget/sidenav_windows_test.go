package widget

import (
	"slices"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

type sideNavPage struct {
	nav               SideNav
	items             []NavItem
	active            host.CommandID
	toggle, scrollCmd host.CommandID
	fb                Feedback
	r                 gfx.Rect
	width             int32
	topPoint          gfx.Point
	bottomPoint       gfx.Point
	rowPoint          gfx.Point
	wheelPoint        gfx.Point
	got               []host.CommandID
}

func (v *sideNavPage) Draw(f *host.Frame) {
	v.width = v.nav.Width(f)
	v.r = rect(f.Px(10), f.Px(40), f.Px(10)+v.width, f.Bounds.Bottom-f.Px(10))
	v.topPoint = gfx.Point{X: v.r.Right - f.Px(24), Y: v.r.Top + f.Px(23)}
	v.bottomPoint = gfx.Point{X: (v.r.Left + v.r.Right) / 2, Y: v.r.Bottom - f.Px(21)}
	v.rowPoint = gfx.Point{X: (v.r.Left + v.r.Right) / 2, Y: v.r.Top + f.Px(46) + f.Px(17)}
	v.wheelPoint = gfx.Point{X: v.r.Left + f.Px(20), Y: v.r.Top + f.Px(70)}
	v.nav.Draw(f, f.ID(1), v.toggle, v.scrollCmd, v.r, v.items, v.active, &v.fb)
	v.fb.Draw(f)
}

func (v *sideNavPage) Activate(_ *host.Window, _ host.WidgetID, cmd host.CommandID) {
	v.got = append(v.got, cmd)
	if cmd == v.toggle {
		v.nav.Toggle()
	} else if cmd >= 1 && cmd <= 3 {
		v.active = cmd
	}
}

func TestSideNavExpandCollapseAndBadge(t *testing.T) {
	v := &sideNavPage{toggle: 88, scrollCmd: 89, active: 2}
	v.items = []NavItem{
		{Command: 1, Group: "工作区", Label: "概览", Icon: gfx.GlyphArrowUp, Badge: "3"},
		{Command: 2, Group: "工作区", Label: "请求", Icon: gfx.GlyphArrowDown},
		{Command: 3, Group: "分析", Label: "统计", Icon: gfx.GlyphCheck},
		{Command: 4, Group: "分析", Label: "旧版", Icon: gfx.GlyphClose, Disabled: true},
	}
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 480, Height: 460}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		w.Invalidate()
		snap := w.Snapshot()
		if h == 0 || snap == nil {
			t.Fatal("missing sidenav frame")
		}
		wide := v.width
		if wide <= 0 {
			t.Fatal("zero nav width")
		}
		withBadge := slices.Clone(snap.Pix)
		v.items[0].Badge = ""
		w.Invalidate()
		if snapNo := w.Snapshot(); slices.Equal(withBadge, snapNo.Pix) {
			t.Fatal("badge did not affect expanded render")
		}
		v.items[0].Badge = "3"
		w.Invalidate()
		w.Snapshot()

		tp := uintptr(v.topPoint.X) | uintptr(v.topPoint.Y)<<16
		win32.Send(h, 0x201, 0, tp)
		win32.Send(h, 0x202, 0, tp)
		w.Snapshot()
		if !v.nav.Collapsed || v.width >= wide {
			t.Fatalf("top toggle: collapsed=%v width=%d/%d", v.nav.Collapsed, v.width, wide)
		}
		w.Invalidate()
		collapsed := slices.Clone(w.Snapshot().Pix)
		v.items[0].Badge = ""
		w.Invalidate()
		if got := w.Snapshot(); !slices.Equal(collapsed, got.Pix) {
			t.Fatal("collapsed nav still painted badge")
		}
		v.items[0].Badge = "3"
		mp := uintptr(v.rowPoint.X) | uintptr(v.rowPoint.Y)<<16
		win32.Send(h, 0x200, 0, mp)
		w.Snapshot()
		if v.fb.tip != "概览" {
			t.Fatalf("collapsed tooltip = %q", v.fb.tip)
		}
		bp := uintptr(v.bottomPoint.X) | uintptr(v.bottomPoint.Y)<<16
		win32.Send(h, 0x201, 0, bp)
		win32.Send(h, 0x202, 0, bp)
		w.Snapshot()
		if !v.nav.Collapsed || len(v.got) != 1 {
			t.Fatal("obsolete footer still toggles navigation")
		}
		// The left edge of a centered 32 DIP button is 12 DIP into the rail.
		tp = uintptr(v.r.Left+13*w.DPI()/96) | uintptr(v.topPoint.Y)<<16
		win32.Send(h, 0x201, 0, tp)
		win32.Send(h, 0x202, 0, tp)
		w.Snapshot()
		if v.nav.Collapsed || v.width != wide || len(v.got) != 2 {
			t.Fatal("centered header toggle did not expand")
		}

		items := make([]NavItem, 30)
		for i := range items {
			items[i] = NavItem{Command: host.CommandID(100 + i), Label: "菜单项目"}
		}
		v.items = items
		w.Invalidate()
		w.Snapshot()
		before := v.nav.scroll.Offset
		if !v.nav.Wheel(v.wheelPoint, -120) || v.nav.scroll.Offset <= before {
			t.Fatalf("wheel did not scroll: %d -> %d", before, v.nav.scroll.Offset)
		}
		if w.Snapshot() == nil {
			t.Fatal("scrolled nav frame failed")
		}
		if !slices.Contains(v.got, host.CommandID(88)) {
			t.Fatal("toggle command was not activated")
		}
		var _ NavRail = v.nav
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSideNavIconAndLabelBounds(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		f, _ := feedbackFrame(t, dpi, false)
		for _, w := range []int32{8, 48, 96, 200} {
			row := rect(0, 0, f.Px(w), f.Px(34))
			icon, label, badge := navItemLayout(f, row, false, "999")
			if icon.Left < row.Left || icon.Right > row.Right || icon.Left >= icon.Right || badge.Right > row.Right {
				t.Fatalf("dpi=%d width=%d invalid icon/badge %+v %+v", dpi, w, icon, badge)
			}
			if w == 200 && (icon.Left != f.Px(10) || label.Left != f.Px(38) || label.Right <= label.Left || badge.Right <= badge.Left) {
				t.Fatalf("dpi=%d invalid item layout %+v %+v %+v", dpi, icon, label, badge)
			}
			if label.Right > label.Left && (label.Left < icon.Right || badge.Right > badge.Left && label.Right+f.Px(6) > badge.Left) {
				t.Fatalf("dpi=%d width=%d overlapping label", dpi, w)
			}
		}
	}
	f, _ := feedbackFrame(t, 96, false)
	for _, collapsed := range []bool{false, true} {
		nav := SideNav{Collapsed: collapsed}
		calls := 0
		// Disabled avoids hits on this offscreen frame, but still paints icons.
		item := NavItem{Disabled: true, Label: "很长的导航名称不会进入右侧的徽章区域", Badge: "999", DrawIcon: func(_ *host.Frame, r gfx.Rect, _ gfx.Color) { calls++ }}
		nav.Draw(f, 12, 0, 0, f.Bounds, []NavItem{item}, 0, nil)
		if calls != 1 {
			t.Fatalf("collapsed=%v: %d icon draws", collapsed, calls)
		}
	}
}
