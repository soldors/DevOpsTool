package widget

import (
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

type treeTableSrc struct {
	calls int
}

func (s *treeTableSrc) CellText(key, column uint64) string {
	s.calls++
	if column == 101 {
		return "节点"
	}
	return "值"
}

type treeTablePage struct {
	tt   TreeTable
	cols []Column
	src  *treeTableSrc
	got  []host.CommandID
}

func (v *treeTablePage) Draw(f *host.Frame) {
	v.tt.Draw(f, f.ID(1), 1, 2, rect(f.Px(10), f.Px(40), f.Bounds.Right-f.Px(10), f.Px(260)), v.cols, v.src)
}

func (v *treeTablePage) Activate(_ *host.Window, id host.WidgetID, cmd host.CommandID) {
	v.got = append(v.got, cmd)
	if cmd == 2 {
		v.tt.Toggle(v.tt.Node(id))
	}
}

func TestTreeTableHierarchyVirtualAndResize(t *testing.T) {
	tt := &TreeTable{}
	nodes := []TreeTableNode{
		{Key: 1, Depth: 0, Expanded: true, HasChild: true},
		{Key: 2, Depth: 1, Expanded: false, HasChild: true},
		{Key: 3, Depth: 2},
		{Key: 4, Depth: 1},
		{Key: 5, Depth: 0},
	}
	if err := tt.Reset(nodes); err != nil || tt.Count() != 4 {
		t.Fatalf("reset count=%d err=%v", tt.Count(), err)
	}
	if !tt.Toggle(2) || tt.Count() != 5 || tt.Toggle(3) || tt.Toggle(999) {
		t.Fatalf("toggle count=%d", tt.Count())
	}
	if !tt.Toggle(1) || tt.Count() != 2 {
		t.Fatal("collapse root")
	}
	tt.Toggle(1)
	if tt.Count() != 5 {
		t.Fatal("descendant expanded state was lost")
	}
	if err := tt.Reset([]TreeTableNode{{Key: 1, Depth: 1}}); err == nil {
		t.Fatal("accepted root depth 1")
	}

	src := &treeTableSrc{}
	v := &treeTablePage{tt: *tt, src: src, cols: []Column{
		{Key: 101, Label: "名称", Width: 220, MinWidth: 80},
		{Key: 102, Label: "大小", Width: 110, MinWidth: 80},
		{Key: 103, Label: "类型", Width: 100, MinWidth: 80},
	}}
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 380, Height: 420}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		w.Invalidate()
		if h == 0 || w.Snapshot() == nil {
			t.Fatal("missing tree table frame")
		}
		if v.tt.Count() != 5 || v.tt.Visible < 1 {
			t.Fatalf("visible=%d count=%d", v.tt.Visible, v.tt.Count())
		}
		src.calls = 0
		w.Invalidate()
		w.Snapshot()
		if src.calls == 0 || src.calls > v.tt.Visible*len(v.cols) {
			t.Fatalf("calls=%d visible=%d cols=%d", src.calls, v.tt.Visible, len(v.cols))
		}
		hitID := host.WidgetID(0)
		for id, row := range v.tt.Table.rows {
			if row.key == 1 {
				hitID = id
			}
		}
		if hitID == 0 || v.tt.Node(hitID) != 1 {
			t.Fatalf("Node(row) = %d id=%d", v.tt.Node(hitID), hitID)
		}
		toggleID := host.WidgetID(0)
		for id, key := range v.tt.nodeHits {
			if key == 1 {
				toggleID = id
			}
		}
		if toggleID == 0 || v.tt.Node(toggleID) != 1 {
			t.Fatal("Node(toggle) missing")
		}
		// Clicking a toggle hotspot must reach Activate and collapse the node.
		sc := int32(w.DPI())
		pt := uintptr(v.tt.columns[0].box.Left+(14*sc+48)/96) |
			uintptr(v.tt.columns[0].box.Top+(32*sc+48)/96+v.tt.line/2)<<16
		win32.Send(h, 0x201, 0, pt)
		win32.Send(h, 0x202, 0, pt)
		w.Snapshot()
		if v.tt.Count() != 2 {
			t.Fatalf("toggle click count=%d got=%v", v.tt.Count(), v.got)
		}
		v.tt.Toggle(1)
		w.Invalidate()
		w.Snapshot()

		c0 := v.tt.columns[0]
		v.tt.drag.dpi = int32(w.DPI())
		v.tt.columns[0].box = rect(0, 0, int32(100*int(w.DPI())/96), 10)
		v.cols[0].Width = 100
		if c0.grip == 0 || !v.tt.Resize(v.cols, c0.grip, 0, true) ||
			!v.tt.Resize(v.cols, c0.grip, int32(30*int(w.DPI())/96), false) || v.cols[0].Width != 130 {
			t.Fatalf("resize width=%d", v.cols[0].Width)
		}
		w.Invalidate()
		w.Snapshot()
		v.tt.Selection = &RowSelection{}
		if !v.tt.Table.SelectRow(hitID, v.tt.Rows(), v.tt.Count(), false, false) || !v.tt.Selection.Contains(1) {
			t.Fatal("row selection")
		}
		for i := range v.cols {
			v.cols[i].Width = 500
		}
		v.tt.Horizontal = true
		w.Invalidate()
		w.Snapshot()
		if v.tt.MaxScrollX <= 0 {
			t.Fatal("horizontal overflow absent")
		}

		big := make([]TreeTableNode, 1000000)
		for i := range big {
			big[i] = TreeTableNode{Key: uint64(i + 1)}
		}
		if err := v.tt.Reset(big); err != nil {
			t.Fatal(err)
		}
		v.tt.Offset = 500000
		src.calls = 0
		w.Invalidate()
		w.Snapshot()
		if src.calls == 0 || src.calls > v.tt.Visible*len(v.cols) || src.calls > 1000 {
			t.Fatalf("million source calls=%d visible=%d", src.calls, v.tt.Visible)
		}
		for _, dark := range []bool{false, true} {
			w.SetTheme(gfx.DefaultTheme(dark))
			w.Invalidate()
			if w.Snapshot() == nil {
				t.Fatal("theme frame")
			}
		}
		for range 10 {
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
			t.Fatalf("tree table handles GDI %d->%d USER %d->%d", g0, g1, u0, u1)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
