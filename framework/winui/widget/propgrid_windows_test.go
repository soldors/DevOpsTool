package widget

import (
	"strconv"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

type propGridPage struct {
	pg  PropertyGrid
	b   gfx.Rect
	got []host.CommandID
}

func (v *propGridPage) Draw(f *host.Frame) {
	v.b = rect(f.Px(10), f.Px(40), f.Bounds.Right-f.Px(10), f.Bounds.Bottom-f.Px(10))
	v.pg.Draw(f, f.ID(1), 71, v.b)
}

func (v *propGridPage) Activate(w *host.Window, id host.WidgetID, cmd host.CommandID) {
	v.got = append(v.got, cmd)
	if k := v.pg.Key(id); k == 104 && cmd == 71 {
		v.pg.OpenSelect(w, id)
	}
}

func TestPropertyGridGroupsSplitAndChildEdits(t *testing.T) {
	edit1 := &host.Edit{Value: "server"}
	edit2 := &host.Edit{Value: "detail"}
	number := &NumberEdit{Edit: host.Edit{Value: "8080"}, Min: 1, Max: 65535, Step: 1}
	props := []Property{
		{Key: 101, Group: "常规", Label: "名称", Kind: PropText, Edit: edit1},
		{Key: 102, Group: "常规", Label: "端口", Kind: PropNumber, Number: number},
		{Key: 103, Group: "常规", Label: "启用", Kind: PropBool, Checked: true},
		{Key: 104, Group: "常规", Label: "模式", Kind: PropSelect, Items: []MenuItem{{Command: 501, Label: "A", Checked: true}, {Command: 502, Label: "B"}}},
		{Key: 105, Group: "常规", Label: "只读", Kind: PropReadOnly, TextValue: "只读值"},
		{Key: 201, Group: "高级", Label: "说明", Kind: PropText, Edit: edit2},
		{Key: 202, Group: "高级", Label: "阈值", Kind: PropReadOnly, TextValue: "3"},
	}
	for i := 0; i < 25; i++ {
		props = append(props, Property{Key: uint64(300 + i), Group: "更多", Label: "字段" + strconv.Itoa(i), Kind: PropReadOnly, TextValue: "占位"})
	}
	v := &propGridPage{pg: PropertyGrid{
		Properties: props, SplitCommand: 301, ScrollCommand: 302, NumberDec: 303, NumberInc: 304,
	}}
	v.pg.Split.Fraction = 0.34
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 520, Height: 340}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		w.Invalidate()
		if h == 0 || w.Snapshot() == nil {
			t.Fatal("missing property grid frame")
		}
		hs := scrollEditHandles(h)
		if len(hs) != 3 {
			t.Fatalf("initial edit handles = %d %v", len(hs), hs)
		}
		byText := map[string]uintptr{}
		for _, hh := range hs {
			byText[win32.ControlText(hh)] = hh
		}
		serverH := byText["server"]
		if serverH == 0 || byText["detail"] == 0 || byText["8080"] == 0 {
			t.Fatalf("edit texts %v", byText)
		}
		probe := newScrollRegionProbe(t)
		if kind, box := probe.windowRgn(serverH); kind != 0 {
			t.Logf("serverH=%x kind=%d box=%+v", serverH, kind, box)
			t.Fatal("fully visible PropText edit had a region")
		}
		var gid host.WidgetID
		for id, g := range v.pg.groups {
			if g == "高级" {
				gid = id
			}
		}
		if gid == 0 || v.pg.Group(gid) != "高级" {
			t.Fatal("Group lookup")
		}
		foundKey := uint64(0)
		var selectID host.WidgetID
		for id, key := range v.pg.keys {
			if key == 103 {
				foundKey = v.pg.Key(id)
			}
			if key == 104 {
				selectID = id
			}
		}
		if foundKey != 103 || selectID == 0 {
			t.Fatal("Key lookup")
		}
		if !v.pg.Wheel(gfx.Point{X: v.b.Left + 40, Y: v.b.Top + 40}, -120) {
			t.Fatal("wheel did not scroll property grid")
		}
		clipped := false
		for step := 0; step < 30; step++ {
			if step > 0 {
				v.pg.scroll.Offset += max(1, w.DPI()/24)
			}
			w.Invalidate()
			w.Snapshot()
			if kind, box := probe.windowRgn(serverH); scrollVisible(serverH) && kind != 0 && box.Bottom > box.Top {
				clipped = true
				break
			}
		}
		if !clipped {
			t.Fatal("scrolled PropText was never partially clipped")
		}
		if !v.pg.ToggleGroup("高级") {
			t.Fatal("group toggle")
		}
		w.Invalidate()
		w.Snapshot()
		if len(scrollEditHandles(h)) != 2 {
			t.Fatalf("collapsed group edits = %d", len(scrollEditHandles(h)))
		}
		v.pg.ToggleGroup("高级")
		w.Invalidate()
		w.Snapshot()
		if len(scrollEditHandles(h)) != 3 {
			t.Fatal("group expand did not restore edits")
		}
		before := v.pg.Split.Fraction
		pt := gfx.Point{X: v.pg.Split.origin + v.pg.Split.first + 2, Y: v.b.Top + 60}
		if !v.pg.SplitDrag(v.pg.splitID, v.pg.SplitCommand, pt, true) ||
			!v.pg.SplitDrag(v.pg.splitID, v.pg.SplitCommand, gfx.Point{X: pt.X + 40, Y: pt.Y}, false) ||
			v.pg.Split.Fraction == before {
			t.Fatalf("split drag fraction %v -> %v", before, v.pg.Split.Fraction)
		}
		w.Invalidate()
		w.Snapshot()
		if !v.pg.OpenSelect(w, selectID) || w.Snapshot() == nil {
			t.Fatal("select menu did not open")
		}
		win32.Send(h, 0x100, 27, 0)
		w.Snapshot()

		for range 20 {
			w.Invalidate()
			w.Snapshot()
		}
		g0, u0 := scrollHandleCounts()
		for range 30 {
			w.Invalidate()
			w.Snapshot()
		}
		g1, u1 := scrollHandleCounts()
		if g1 > g0 || u1 > u0 {
			t.Fatalf("property grid handles GDI %d->%d USER %d->%d", g0, g1, u0, u1)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPropertyGridDerivedCommands(t *testing.T) {
	// The two scope IDs reproduce the split and scrollbar truncations.
	for _, tc := range []struct {
		scope host.WidgetID
		key   uint64
	}{{0x84222321, 4}, {0x84222320, 5}} {
		if hashCommand(tc.scope, tc.key) == 0 {
			t.Fatalf("zero command for %x/%d", tc.scope, tc.key)
		}
	}
	for _, base := range []host.CommandID{0, 21, ^host.CommandID(0) - 1, ^host.CommandID(0)} {
		a, b := numberCommands(base)
		if a == 0 || b == 0 || a == b || a == base || b == base {
			t.Fatalf("invalid number actions for %d: %d/%d", base, a, b)
		}
	}
	v := &derivedCommandPage{}
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 550, Height: 340}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		w.Invalidate()
		if w.Snapshot() == nil || v.split.SplitCommand == 0 || v.scroll.ScrollCommand == 0 || v.scroll.scroll.maxOffset() <= 0 {
			t.Fatal("missing property grid actions or scroll range")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type derivedCommandPage struct{ split, scroll PropertyGrid }

func (v *derivedCommandPage) Draw(f *host.Frame) {
	for i, pg := range []*PropertyGrid{&v.split, &v.scroll} {
		if pg.Properties == nil {
			for key := uint64(1); key <= 40; key++ {
				pg.Properties = append(pg.Properties, Property{Key: key, Label: "字段"})
			}
		}
		b := f.Bounds
		b.Top += int32(i) * f.Px(124)
		b.Bottom = b.Top + f.Px(120)
		pg.Draw(f, host.WidgetID(0x84222321)-host.WidgetID(i), 71, b)
	}
}
func (*derivedCommandPage) Activate(*host.Window, host.WidgetID, host.CommandID) {}
