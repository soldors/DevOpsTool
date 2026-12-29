package widget

import (
	"slices"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

type kvTestPage struct {
	e                 KeyValueEditor
	add, toggle, del  host.CommandID
	r                 gfx.Rect
	err               error
	lastRow           uint64
	checkPoint, delPt gfx.Point
	addPoint          gfx.Point
	height            int32
}

func (v *kvTestPage) Draw(f *host.Frame) {
	v.r = rect(f.Px(10), f.Px(40), f.Px(440), f.Px(260))
	v.err = v.e.Draw(f, f.ID(1), v.add, v.toggle, v.del, v.r, f.Bounds)
	v.height = v.e.Height(f)
	rowH, gap := f.Px(34), f.Px(4)
	v.checkPoint = gfx.Point{X: v.r.Left + f.Px(12), Y: v.r.Top + rowH/2}
	v.delPt = gfx.Point{X: v.r.Right - f.Px(28), Y: v.r.Top + rowH/2}
	v.addPoint = gfx.Point{X: v.r.Left + f.Px(40), Y: v.r.Top + int32(len(v.e.Rows))*(rowH+gap) + f.Px(15)}
}

func (v *kvTestPage) Activate(_ *host.Window, id host.WidgetID, cmd host.CommandID) {
	switch cmd {
	case v.add:
		v.lastRow = v.e.Add()
	case v.toggle:
		v.lastRow = v.e.Row(id)
		v.e.Toggle(v.lastRow)
	case v.del:
		v.lastRow = v.e.Row(id)
		v.e.Remove(v.lastRow)
	}
}

func kvClick(h uintptr, p gfx.Point) {
	pt := uintptr(p.X) | uintptr(p.Y)<<16
	win32.Send(h, 0x201, 0, pt)
	win32.Send(h, 0x202, 0, pt)
}

func TestKeyValueEditorStableRowIDs(t *testing.T) {
	external := KeyValueEditor{}
	external.Add()
	external.Rows = append(external.Rows, KeyValueRow{ID: 2})
	if id := external.Add(); id != 3 {
		t.Fatalf("ID after external insert: %d", id)
	}
	external.Rows = append(external.Rows, KeyValueRow{ID: ^uint64(0)})
	if id := external.Add(); id != 4 {
		t.Fatalf("ID after wrap: %d", id)
	}
	v := &kvTestPage{add: 51, toggle: 52, del: 53}
	v.e.Rows = []KeyValueRow{
		{ID: 101, Enabled: true, Key: host.Edit{Value: "host"}, Value: host.Edit{Value: "localhost"}},
		{ID: 202, Enabled: false, Key: host.Edit{Value: "port"}, Value: host.Edit{Value: "8080"}},
		{ID: 303, Enabled: true, Key: host.Edit{Value: "name"}, Value: host.Edit{Value: "demo"}},
	}
	if v.e.Row(0) != 0 || v.e.Toggle(999) || v.e.Remove(999) {
		t.Fatal("unknown id accepted")
	}
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 500, Height: 320}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		w.Invalidate()
		if h == 0 || w.Snapshot() == nil || v.err != nil {
			t.Fatalf("kv frame: %v", v.err)
		}
		if v.height <= 0 || len(v.e.rowHits) != 12 {
			t.Fatalf("height %d hits %d", v.height, len(v.e.rowHits))
		}
		for _, id := range v.e.rowHits {
			if id != 101 && id != 202 && id != 303 {
				t.Fatalf("hit mapped to bogus row id %d", id)
			}
		}
		kvClick(h, v.checkPoint)
		w.Snapshot()
		if v.lastRow != 101 || v.e.Rows[0].Enabled {
			t.Fatalf("toggle row got %d, enabled %v", v.lastRow, v.e.Rows[0].Enabled)
		}
		kvClick(h, v.delPt)
		w.Snapshot()
		if v.lastRow != 101 || len(v.e.Rows) != 2 || v.e.Rows[0].ID != 202 || v.e.Rows[1].ID != 303 {
			t.Fatalf("delete row got %d rows %+v", v.lastRow, v.e.Rows)
		}
		w.Invalidate()
		w.Snapshot()
		kvClick(h, v.checkPoint)
		w.Snapshot()
		if v.lastRow != 202 || !v.e.Rows[0].Enabled {
			t.Fatalf("first remaining row should be 202, got %d", v.lastRow)
		}
		w.Invalidate()
		w.Snapshot()
		kvClick(h, v.addPoint)
		w.Snapshot()
		if v.lastRow <= 303 || len(v.e.Rows) != 3 || v.e.Rows[2].ID != v.lastRow || !v.e.Rows[2].Enabled {
			t.Fatalf("add id %d rows %+v", v.lastRow, v.e.Rows)
		}
		for _, row := range v.e.Rows {
			if row.ID == 0 {
				t.Fatal("zero row id")
			}
		}
		if !slices.Equal([]uint64{v.e.Rows[0].ID, v.e.Rows[1].ID, v.e.Rows[2].ID}, []uint64{202, 303, v.lastRow}) {
			t.Fatal("row IDs changed after add")
		}

		// Repeated redraws must balance PushID/PopID and release GDI/USER handles.
		for range 30 {
			w.Invalidate()
			if w.Snapshot() == nil {
				t.Fatal("warmup frame failed")
			}
		}
		g0, u0 := scrollHandleCounts()
		for range 20 {
			w.Invalidate()
			if w.Snapshot() == nil {
				t.Fatal("repeat frame failed")
			}
		}
		g1, u1 := scrollHandleCounts()
		if g1 > g0 || u1 > u0 {
			t.Fatalf("kv handles grew GDI %d->%d USER %d->%d", g0, g1, u0, u1)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
