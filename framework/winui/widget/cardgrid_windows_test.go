package widget

import (
	"strconv"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

type cardGridPage struct {
	grid     CardGrid
	total    int
	narrow   bool
	b        gfx.Rect
	draws    int
	minIndex int
	maxIndex int
}

func (v *cardGridPage) Draw(f *host.Frame) {
	w := f.Bounds.Right - f.Px(20)
	if v.narrow {
		w = f.Px(250)
	}
	v.b = rect(f.Px(10), f.Px(40), f.Px(10)+w, f.Bounds.Bottom-f.Px(10))
	v.draws, v.minIndex, v.maxIndex = 0, -1, -1
	v.grid.Draw(f, f.ID(1), 60, v.b, v.total, func(index int, card gfx.Rect) {
		v.draws++
		if v.minIndex < 0 || index < v.minIndex {
			v.minIndex = index
		}
		if index > v.maxIndex {
			v.maxIndex = index
		}
		Panel(f, card, f.Px(5), f.Theme.CardBorder, f.Theme.CardSurface)
		f.Text(card, gfx.FontSub, f.Theme.Text, strconv.Itoa(index), gfx.AlignCenter)
	})
}

func (v *cardGridPage) Activate(*host.Window, host.WidgetID, host.CommandID) {}

func TestCardGridResponsiveColsAndVirtualRange(t *testing.T) {
	v := &cardGridPage{total: 1000, grid: CardGrid{MinCardWidth: 200, CardHeight: 100, Gap: 20}}
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 1000, Height: 500}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		w.Invalidate()
		if w.Snapshot() == nil {
			t.Fatal("missing card grid frame")
		}
		wideCols := v.grid.Cols()
		viewW := v.grid.view.Right - v.grid.view.Left
		scale := int64(w.DPI())
		minW := int32((int64(v.grid.MinCardWidth)*scale + 48) / 96)
		gap := int32((int64(v.grid.Gap)*scale + 48) / 96)
		if want := int((viewW + gap) / (minW + gap)); wideCols != want || wideCols < 2 {
			t.Fatalf("wide cols=%d want=%d", wideCols, want)
		}
		first, end := v.grid.VisibleRange(v.total)
		if first != 0 || v.draws != end-first || v.minIndex != first || v.maxIndex != end-1 {
			t.Fatalf("wide range %d..%d draws=%d index=%d..%d", first, end, v.draws, v.minIndex, v.maxIndex)
		}

		v.narrow = true
		w.Invalidate()
		w.Snapshot()
		if v.grid.Cols() != 1 || v.draws == 0 || v.draws > 30 {
			t.Fatalf("narrow cols=%d draws=%d", v.grid.Cols(), v.draws)
		}
		v.narrow = false
		v.total = 100000
		w.Invalidate()
		w.Snapshot()
		first, end = v.grid.VisibleRange(v.total)
		if v.draws == 0 || v.draws > 30 || v.draws != end-first {
			t.Fatalf("100k draws=%d range=%d..%d", v.draws, first, end)
		}

		v.total = 1000
		v.grid.Offset = 0
		w.Invalidate()
		w.Snapshot()
		if !v.grid.Wheel(gfx.Point{X: v.b.Left + 20, Y: v.b.Top + 20}, -120) || v.grid.Offset <= 0 {
			t.Fatalf("wheel offset=%d", v.grid.Offset)
		}
		w.Invalidate()
		w.Snapshot()
		first, end = v.grid.VisibleRange(v.total)
		if first == 0 || v.minIndex != first || v.maxIndex != end-1 {
			t.Fatalf("after wheel range %d..%d, drew %d..%d", first, end, v.minIndex, v.maxIndex)
		}
		before := v.grid.Offset
		thumb := v.grid.bar.thumb + 4
		v.grid.Drag(thumb, true)
		if !v.grid.Drag(thumb+60, false) || v.grid.Offset == before {
			t.Fatalf("scrollbar drag offset %d -> %d", before, v.grid.Offset)
		}
		w.Invalidate()
		w.Snapshot()
		v.grid.EnsureVisible(999)
		w.Invalidate()
		w.Snapshot()
		first, end = v.grid.VisibleRange(v.total)
		if !(first <= 999 && 999 < end) {
			t.Fatalf("EnsureVisible range %d..%d", first, end)
		}
		v.total = 0
		w.Invalidate()
		w.Snapshot()
		if v.grid.Offset != 0 || v.grid.Cols() != 0 || v.draws != 0 {
			t.Fatal("empty grid retained stale state")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func fpx(v int32) int32 {
	if v <= 0 {
		return 1
	}
	return v
}
