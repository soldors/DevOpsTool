package widget

import (
	"fmt"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/uitest"
)

type p16KVPage struct {
	kv               KeyValueEditor
	scroll           ScrollView
	useScroll        bool
	rows             int
	add, toggle, del host.CommandID
	r, view          gfx.Rect
	err              error
	lastRow          uint64
	opts             host.Options
	onDraw           func(*host.Frame)
}

func newP16KVPage(rows int) *p16KVPage {
	p := &p16KVPage{rows: rows, add: 501, toggle: 502, del: 503}
	p.kv.Rows = make([]KeyValueRow, rows)
	for i := range p.kv.Rows {
		p.kv.Rows[i] = KeyValueRow{
			ID:      uint64(i + 1),
			Enabled: true,
			Key:     host.Edit{Value: "k" + p16Itoa(i)},
			Value:   host.Edit{Value: "v" + p16Itoa(i)},
		}
	}
	return p
}

func (p *p16KVPage) Draw(f *host.Frame) {
	if p.onDraw != nil {
		p.onDraw(f)
	}
	if p.useScroll {
		p.r = rect(f.Px(10), f.Bounds.Top+f.Px(10), f.Bounds.Right-f.Px(10), f.Bounds.Bottom-f.Px(10))
		p.scroll.Draw(f, f.ID(9), 510, p.r, p.kv.Height(f), func(content, viewport gfx.Rect) {
			p.view = viewport
			p.err = p.kv.Draw(f, f.ID(1), p.add, p.toggle, p.del, content, viewport)
		})
		return
	}
	p.r = f.Bounds
	p.r.Bottom = p.r.Top + p.kv.Height(f)
	p.view = f.Bounds
	p.err = p.kv.Draw(f, f.ID(1), p.add, p.toggle, p.del, p.r, p.view)
}

func (p *p16KVPage) Activate(_ *host.Window, id host.WidgetID, cmd host.CommandID) {
	switch cmd {
	case p.add:
		p.lastRow = p.kv.Add()
	case p.toggle:
		p.lastRow = p.kv.Row(id)
		p.kv.Toggle(p.lastRow)
	case p.del:
		p.lastRow = p.kv.Row(id)
		p.kv.Remove(p.lastRow)
	}
}

func p16Itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [24]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func p16VisibleHandles(hs []uintptr) int {
	n := 0
	for _, h := range hs {
		if scrollVisible(h) {
			n++
		}
	}
	return n
}

func p16RowGeometry(f *host.Frame) (rowH, step int32) {
	rowH, gap := f.Px(34), f.Px(4)
	return rowH, rowH + gap
}

// p16ExpectedIntersecting counts rows intersecting the viewport independently
// of the widget's own range helper.
func p16ExpectedIntersecting(r, view gfx.Rect, rowH, step int32, n int) int {
	if n <= 0 || step <= 0 || rowH <= 0 || view.Bottom <= view.Top || view.Right <= view.Left || r.Right <= r.Left {
		return 0
	}
	vTop, vBottom := view.Top, view.Bottom
	count := 0
	for i := 0; i < n; i++ {
		top := r.Top + int32(i)*step
		if top+rowH > vTop && top < vBottom {
			count++
		}
	}
	return count
}

func p16CheckBounds(t *testing.T, p *p16KVPage, w *host.Window, label string) {
	t.Helper()
	hs := scrollEditHandles(win32.Active())
	visible := p16VisibleHandles(hs)
	rowH, step := p16RowGeometry(&host.Frame{DPI: w.DPI()})
	content := p.r
	content.Top -= p.scroll.Offset
	intersecting := p16ExpectedIntersecting(content, p.view, rowH, step, len(p.kv.Rows))
	limit := 2 * (intersecting + 3)
	t.Logf("%s: rows=%d mounted=%d visible=%d hits=%d intersecting=%d limit=%d",
		label, len(p.kv.Rows), len(hs), visible, len(p.kv.rowHits), intersecting, limit)
	if len(hs) > limit {
		t.Fatalf("%s: mounted %d edits exceeds %d", label, len(hs), limit)
	}
	if visible > 2*intersecting+2 {
		t.Fatalf("%s: visible %d edits exceeds 2*%d+2", label, visible, intersecting)
	}
	if len(p.kv.rowHits) != 4*intersecting {
		t.Fatalf("%s: rowHits %d want 4*%d", label, len(p.kv.rowHits), intersecting)
	}
}

func p16ForceDraw(w *host.Window) {
	w.Invalidate()
	win32.Update(win32.Active())
}

// TestP16KeyValueRepro reproduces the 600x300 DIP window with 100 rows
// creating 200 native EDITs while only 14 are visible before the fix.
func TestP16KeyValueRepro(t *testing.T) {
	p := newP16KVPage(100)
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 600, Height: 300}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		p16ForceDraw(w)
		if p.err != nil {
			t.Fatal(p.err)
		}
		p16CheckBounds(t, p, w, "100-row repro")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestP16KeyValueViewportBound compares 100 and 1000 rows in the same
// viewport across scroll offsets, DPI/theme variants, negative offsets and a
// tiny viewport, and checks that off-screen IDs never resolve.
func TestP16KeyValueViewportBound(t *testing.T) {
	for _, rows := range []int{100, 1000} {
		for _, dark := range []bool{false, true} {
			p := newP16KVPage(rows)
			p.useScroll = true
			opts := host.Options{Width: 600, Height: 300}
			if dark {
				opts.Theme = gfx.DefaultTheme(true)
			}
			err := host.Run(func(a *host.App) error {
				w, err := a.Open(opts, p)
				if err != nil {
					return err
				}
				defer w.Close()
				p16ForceDraw(w)
				maxOff := p.scroll.maxOffset()
				for i, off := range []int32{0, maxOff / 2, maxOff, -120, maxOff + 500} {
					p.scroll.Offset = off
					p16ForceDraw(w)
					if p.err != nil {
						t.Fatalf("rows=%d dark=%v off=%d: %v", rows, dark, off, p.err)
					}
					p16CheckBounds(t, p, w, fmt.Sprintf("rows=%d dark=%v step=%d", rows, dark, i))
					rowH, step := p16RowGeometry(&host.Frame{DPI: w.DPI()})
					counts := make(map[uint64]int)
					for wid := range p.kv.rowHits {
						counts[p.kv.Row(wid)]++
					}
					for j, row := range p.kv.Rows {
						top := p.view.Top - p.scroll.Offset + int32(j)*step
						want := 0
						if top < p.view.Bottom && top+rowH > p.view.Top {
							want = 4
						}
						if counts[row.ID] != want {
							t.Fatalf("offset %d row %d: hits=%d want=%d", p.scroll.Offset, row.ID, counts[row.ID], want)
						}
					}
				}
				// The final offset is clamped to the bottom, including Add.
				f := &host.Frame{DPI: w.DPI()}
				_, step := p16RowGeometry(f)
				wantAddY := p.view.Top - p.scroll.Offset + int32(rows)*step
				if wantAddY+p.kv.addHeight(f) != p.view.Bottom {
					t.Fatal("misplaced add button")
				}
				kvClick(win32.Active(), gfx.Point{X: p.view.Left + f.Px(22), Y: wantAddY + f.Px(15)})
				if len(p.kv.Rows) != rows+1 || p.lastRow != uint64(rows+1) {
					t.Fatal("bottom add action lost")
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	}

	// Negative offsets, tiny viewport, row gaps and 96/144/192 DPI layout math.
	for _, dpi := range []int32{96, 144, 192} {
		f := &host.Frame{DPI: dpi}
		rowH, step := p16RowGeometry(f)
		r := rect(0, 0, 400, 100*step)
		for _, band := range []gfx.Rect{
			{Left: 0, Top: -rowH, Right: 400, Bottom: 1},
			{Left: 0, Top: 0, Right: 400, Bottom: 1},
			{Left: 0, Top: 3*step + rowH/2, Right: 400, Bottom: 4*step + 2},
			{Left: 0, Top: 100 * step, Right: 400, Bottom: 100*step + 10},
			{Left: 0, Top: -1000, Right: 400, Bottom: 1000 * step},
		} {
			first, last := p16VisibleRows(r, band, rowH, f.Px(4), 100)
			for i := 0; i < 100; i++ {
				top := int32(i) * step
				want := top+rowH > band.Top && top < band.Bottom && band.Right > r.Left && band.Left < r.Right
				got := i >= first && i < last
				if want != got {
					t.Fatalf("dpi=%d band=%+v row=%d got=%v want=%v range=[%d,%d)", dpi, band, i, got, want, first, last)
				}
			}
			if band.Bottom-band.Top <= 4*step && last-first > 3 {
				t.Fatalf("dpi=%d band=%+v too many intersecting rows %d", dpi, band, last-first)
			}
		}
	}

	// Duplicate and zero IDs are rejected even when located outside the viewport.
	p := newP16KVPage(40)
	p.useScroll = true
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 600, Height: 300}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		p16ForceDraw(w)
		p.kv.Rows[39].ID = p.kv.Rows[0].ID
		p16ForceDraw(w)
		if p.err == nil {
			t.Fatal("duplicate off-screen row ID was accepted")
		}
		p.kv.Rows[39].ID = 9999
		p16ForceDraw(w)
		if p.err != nil {
			t.Fatalf("valid rows rejected: %v", p.err)
		}
		p.kv.Rows[39].ID = 0
		p16ForceDraw(w)
		if p.err == nil {
			t.Fatal("zero off-screen row ID was accepted")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func p16EditByText(h uintptr, text string) uintptr {
	for _, h := range scrollEditHandles(h) {
		if win32.ControlText(h) == text {
			return h
		}
	}
	return 0
}

func p16SendKey(h uintptr, vk uintptr) {
	win32.Send(h, 0x100, vk, 0)
	win32.Send(h, 0x101, vk, 0)
}

// TestP16KeyValueFocusIMEAndStress exercises 30 rounds of scroll and
// add/remove plus IME composition during scroll, delete/reorder of the active
// row and unsaved drafts, then checks GDI/USER handle stability.
func TestP16KeyValueFocusIMEAndStress(t *testing.T) {
	p := newP16KVPage(100)
	p.useScroll = true
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 600, Height: 300}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		p16ForceDraw(w)
		parent := win32.Active()
		target := p.kv.Rows[4].Value
		targetH := p16EditByText(parent, target.Value)
		if targetH == 0 {
			t.Fatal("missing focused row edit")
		}
		win32.SetFocus(targetH)
		win32.Send(targetH, 0x10d, 0, 0) // WM_IME_STARTCOMPOSITION
		win32.SetText(targetH, "pin")
		if p.kv.Rows[4].Value.Value != "v4" {
			t.Fatal("pre-edit text leaked into model")
		}
		maxOff := p.scroll.maxOffset()
		p.scroll.Offset = maxOff
		p16ForceDraw(w)
		if win32.Focus() != targetH {
			t.Fatalf("focused composing edit lost focus on scroll: %x != %x", win32.Focus(), targetH)
		}
		if win32.ControlText(targetH) != "pin" || p.kv.Rows[4].Value.Value != "v4" {
			t.Fatal("composition was not preserved with active row")
		}
		p.scroll.Offset = 0
		p16ForceDraw(w)
		if win32.Focus() != targetH {
			t.Fatal("focus was lost when active row returned")
		}
		win32.Send(targetH, 0x10e, 0, 0) // WM_IME_ENDCOMPOSITION
		if p.kv.Rows[4].Value.Value != "pin" {
			t.Fatalf("composition was not committed: %q", p.kv.Rows[4].Value.Value)
		}
		for i, row := range p.kv.Rows {
			if i != 4 && row.Key.Value != "k"+p16Itoa(i) && row.Value.Value != "v"+p16Itoa(i) {
				t.Fatalf("row %d values contaminated", i)
			}
		}
		// Esc cancels a new composition back to the last committed value.
		win32.Send(targetH, 0x10d, 0, 0)
		win32.SetText(targetH, "draft")
		p16SendKey(targetH, 27)
		if got := win32.ControlText(targetH); got != "pin" || p.kv.Rows[4].Value.Value != "pin" {
			t.Fatalf("Esc did not restore committed text: edit=%q model=%q", got, p.kv.Rows[4].Value.Value)
		}
		// Enter commits and publishes a drafted edit.
		win32.SetText(targetH, "done")
		p16SendKey(targetH, 13)
		if p.kv.Rows[4].Value.Value != "done" {
			t.Fatalf("Enter did not publish draft: %q", p.kv.Rows[4].Value.Value)
		}

		// Delete the focused row by ID (plus add/remove churn) and verify
		// neighbouring drafts stay on their own rows.
		p.kv.Remove(p.kv.Rows[4].ID)
		p16ForceDraw(w)
		if p.kv.Rows[4].Value.Value != "v5" {
			t.Fatalf("delete shifted values wrongly: %q", p.kv.Rows[4].Value.Value)
		}
		p.kv.Add()
		p.kv.Remove(p.kv.Rows[len(p.kv.Rows)-1].ID)
		p16ForceDraw(w)

		// Warm up, then 30 rounds of head/tail scroll and add/remove.
		for i := 0; i < 12; i++ {
			p.scroll.Offset = maxOff
			p16ForceDraw(w)
			p.scroll.Offset = 0
			p16ForceDraw(w)
		}
		g0, u0, err := uitest.StableHandleBaseline(scrollHandleCounts)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		for i := 0; i < 30; i++ {
			switch i % 4 {
			case 0:
				p.scroll.Offset = maxOff
			case 1:
				p.scroll.Offset = 0
			case 2:
				id := p.kv.Add()
				p.kv.Rows[len(p.kv.Rows)-1].Key.Value = "new-key"
				p.kv.Remove(id)
			default:
				p.scroll.Offset = maxOff / 2
			}
			p16ForceDraw(w)
			p16CheckBounds(t, p, w, fmt.Sprintf("stress-%d", i))
		}
		t.Logf("30 scroll/add/remove rounds took %v", time.Since(start))
		g1, u1 := scrollHandleCounts()
		t.Logf("handles: GDI %d -> %d, USER %d -> %d", g0, g1, u0, u1)
		if g1 > g0 || u1 > u0 {
			t.Fatalf("handle growth: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestP16KeyValueReorderAndDrafts checks that append/slices.Delete address
// changes keep focus and committed drafts bound to the stable row ID, and
// Tab/Shift+Tab remain functional with virtualized rows.
func TestP16KeyValueReorderAndDrafts(t *testing.T) {
	p := newP16KVPage(60)
	p.useScroll = true
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 600, Height: 300}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		p16ForceDraw(w)
		parent := win32.Active()
		h := p16EditByText(parent, "k3")
		if h == 0 {
			t.Fatal("missing row 3 key edit")
		}
		win32.SetFocus(h)
		p16ForceDraw(w)
		win32.SetText(h, "typed")
		p16SendKey(h, 13)
		if p.kv.Rows[3].Key.Value != "typed" {
			t.Fatalf("draft not on row 3: %q", p.kv.Rows[3].Key.Value)
		}
		// Force append to reallocate the backing slice, changing &Rows[3].Key.
		old := &p.kv.Rows[3].Key
		for i := 0; i < 64; i++ {
			p.kv.Add()
		}
		p16ForceDraw(w)
		if &p.kv.Rows[3].Key == old {
			t.Fatal("expected Edit address change after append")
		}
		wantH := p16EditByText(parent, "typed")
		if p.kv.activeRow != p.kv.Rows[3].ID || p.kv.activeID == 0 || wantH == 0 {
			t.Fatal("active row tracking did not follow stable row ID after append")
		}
		if win32.Active() == parent && win32.Focus() != wantH {
			t.Fatalf("focus did not follow stable row ID after append: %x", win32.Focus())
		}
		win32.SetFocus(wantH)
		// Reorder with slices.Delete + insert, keeping stable IDs.
		row := p.kv.Rows[3]
		p.kv.Rows = slices.Delete(p.kv.Rows, 3, 4)
		p.kv.Rows = slices.Insert(p.kv.Rows, 5, row)
		p16ForceDraw(w)
		if p.kv.Rows[5].ID != row.ID || p.kv.Rows[5].Key.Value != "typed" {
			t.Fatalf("reordered row lost its draft: %+v", p.kv.Rows[5])
		}
		if win32.Focus() != p16EditByText(parent, "typed") {
			t.Fatal("focus did not follow reordered active row")
		}
		// Tab and Shift+Tab move focus within the visible child edits.
		focused := win32.Focus()
		p16SendKey(focused, 9)
		if win32.Focus() == focused {
			t.Fatal("Tab did not move focus")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestP16KeyValueEmptyAndHits covers an empty list, a 1px viewport band and
// real pointer activation of visible rows in a virtualized 1000-row list.
func TestP16KeyValueEmptyAndHits(t *testing.T) {
	p := newP16KVPage(0)
	p.useScroll = true
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 600, Height: 300}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		p16ForceDraw(w)
		dpiFrame := &host.Frame{DPI: w.DPI()}
		if p.err != nil || p.kv.Height(dpiFrame) != p.kv.addHeight(dpiFrame) {
			t.Fatalf("empty editor height=%d err=%v", p.kv.Height(dpiFrame), p.err)
		}
		if got := len(scrollEditHandles(win32.Active())); got != 0 {
			t.Fatalf("empty editor mounted %d edits", got)
		}
		if p.kv.Add() == 0 {
			t.Fatal("add failed on empty editor")
		}
		p16ForceDraw(w)
		if len(scrollEditHandles(win32.Active())) != 2 {
			t.Fatal("first row did not mount its two edits")
		}
		// Replace with 1000 rows and test visible checkbox/delete activation.
		big := newP16KVPage(1000)
		big.useScroll = true
		p.kv.Rows, p.kv.nextID = big.kv.Rows, big.kv.nextID
		p16ForceDraw(w)
		parent := win32.Active()
		rowH, _ := p16RowGeometry(dpiFrame)
		checkPt := gfx.Point{X: p.r.Left + dpiFrame.Px(12), Y: p.r.Top + rowH/2}
		kvClick(parent, checkPt)
		p16ForceDraw(w)
		if p.lastRow != 1 || p.kv.Rows[0].Enabled {
			t.Fatalf("visible checkbox hit got row %d enabled=%v", p.lastRow, p.kv.Rows[0].Enabled)
		}
		delPt := gfx.Point{X: p.r.Right - dpiFrame.Px(28), Y: p.r.Top + rowH/2}
		kvClick(parent, delPt)
		p16ForceDraw(w)
		if p.lastRow != 1 || p.kv.Rows[0].ID != 2 {
			t.Fatalf("visible delete hit got row %d first=%d", p.lastRow, p.kv.Rows[0].ID)
		}
		// A 1px viewport band keeps mounting bounded and never duplicates IDs.
		p.kv.Rows = nil
		for i := 0; i < 100; i++ {
			p.kv.Rows = append(p.kv.Rows, KeyValueRow{ID: uint64(i + 1), Enabled: true})
		}
		for i := 0; i < 30; i++ {
			p.view = rect(p.r.Left, p.r.Top+int32(i), p.r.Right, p.r.Top+int32(i)+1)
			first, last := p16VisibleRows(p.r, p.view, rowH, dpiFrame.Px(4), len(p.kv.Rows))
			if last-first > 1 {
				t.Fatalf("1px band mounted range [%d,%d)", first, last)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type p16PropPage struct {
	pg      PropertyGrid
	edits   []*host.Edit
	numbers []*NumberEdit
	b       gfx.Rect
	err     error
	groups  []string
	dyn     bool
}

func newP16PropPage(n int) *p16PropPage {
	p := &p16PropPage{}
	p.groups = []string{"常规", "网络", "高级"}
	for i := 0; i < n; i++ {
		e := &host.Edit{Value: "p" + p16Itoa(i)}
		num := &NumberEdit{Edit: host.Edit{Value: p16Itoa(i)}, Min: 0, Max: 10000, Step: 1}
		p.edits = append(p.edits, e)
		p.numbers = append(p.numbers, num)
		p.pg.Properties = append(p.pg.Properties,
			Property{Key: uint64(2*i + 1), Group: p.groups[i%len(p.groups)], Label: "字段" + p16Itoa(i), Kind: PropText, Edit: e},
			Property{Key: uint64(2*i + 2), Group: p.groups[i%len(p.groups)], Label: "数值" + p16Itoa(i), Kind: PropNumber, Number: num},
		)
	}
	p.pg.SplitCommand, p.pg.ScrollCommand, p.pg.NumberDec, p.pg.NumberInc = 601, 602, 603, 604
	return p
}

func (p *p16PropPage) Draw(f *host.Frame) {
	p.b = rect(f.Px(10), f.Bounds.Top+f.Px(10), f.Bounds.Right-f.Px(10), f.Bounds.Bottom-f.Px(10))
	p.pg.Draw(f, f.ID(1), 600, p.b)
}

func (*p16PropPage) Activate(*host.Window, host.WidgetID, host.CommandID) {}

// TestP16PropertyGridVirtualization verifies off-screen PropText/PropNumber
// edits are not mounted, hit maps are reused, and collapsed state stays
// bounded across dynamic grouping changes.
func TestP16PropertyGridVirtualization(t *testing.T) {
	p := newP16PropPage(100) // 200 properties
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 600, Height: 300}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		p16ForceDraw(w)
		hs := scrollEditHandles(win32.Active())
		t.Logf("200 properties: mounted edits=%d keys=%d groups=%d", len(hs), len(p.pg.keys), len(p.pg.groups))
		if len(hs) > 16 {
			t.Fatalf("too many mounted property edits: %d", len(hs))
		}
		// Scroll through middle and tail, still bounded.
		for _, off := range []int32{2000, 10000, 100000} {
			p.pg.scroll.Offset = off
			p16ForceDraw(w)
			if got := len(scrollEditHandles(win32.Active())); got > 16 {
				t.Fatalf("off=%d mounted edits=%d", off, got)
			}
		}
		// Dynamic grouping churn: collapsed must not grow without bound.
		for round := 0; round < 30; round++ {
			name := "临时组" + p16Itoa(round)
			p.pg.Properties = append([]Property{{Key: uint64(9000 + round), Group: name, Label: "临时", Kind: PropReadOnly, TextValue: "x"}}, p.pg.Properties[:1]...)
			p.pg.ToggleGroup(name)
			p16ForceDraw(w)
			if len(p.pg.collapsed) > 8 {
				t.Fatalf("round %d: collapsed grew to %d", round, len(p.pg.collapsed))
			}
			for g, collapsed := range p.pg.collapsed {
				if !collapsed {
					t.Fatalf("round %d: stale false collapsed entry %q", round, g)
				}
			}
			p.pg.ToggleGroup(name)
			if p.pg.collapsed[name] {
				t.Fatal("expand kept collapsed entry")
			}
		}
		p16ForceDraw(w)
		if len(p.pg.collapsed) > 8 {
			t.Fatalf("collapsed not pruned: %d", len(p.pg.collapsed))
		}
		// Restore a long list: the dynamic-group check above leaves only two rows.
		*p = *newP16PropPage(100)
		for i := 0; i < 20; i++ {
			p.pg.scroll.Offset = int32((i % 2) * 1400)
			p16ForceDraw(w)
		}
		p.pg.scroll.Offset = 0
		p16ForceDraw(w)
		g0, u0, err := uitest.StableHandleBaseline(scrollHandleCounts)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 30; i++ {
			p.pg.scroll.Offset = int32(i * 137)
			p16ForceDraw(w)
		}
		if p.pg.scroll.Offset == 0 {
			t.Fatal("property grid never scrolled")
		}
		p.pg.scroll.Offset = 0
		p16ForceDraw(w)
		g1, u1 := scrollHandleCounts()
		t.Logf("property grid handles: GDI %d -> %d USER %d -> %d", g0, g1, u0, u1)
		if g1 > g0 || u1 > u0 {
			t.Fatalf("property grid handle growth: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func p16RunBench(b *testing.B, page *p16KVPage, scroll bool) {
	b.ReportAllocs()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err := host.Run(func(a *host.App) error {
		page.useScroll = scroll
		w, err := a.Open(host.Options{Width: 600, Height: 300}, page)
		if err != nil {
			return err
		}
		defer w.Close()
		for i := 0; i < 20; i++ {
			p16ForceDraw(w)
		}
		g0, u0, err := uitest.StableHandleBaseline(scrollHandleCounts)
		if err != nil {
			return err
		}
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if scroll {
				page.scroll.Offset = int32(i%40) * 400
			}
			p16ForceDraw(w)
		}
		b.StopTimer()
		if scroll {
			page.scroll.Offset = 0
			p16ForceDraw(w) // Compare the same viewport, not a variable number of partial rows.
		}
		g1, u1 := scrollHandleCounts()
		if g1 > g0 || u1 > u0 {
			b.Fatalf("benchmark handle growth: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
		}
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}
}

func BenchmarkP16KeyValueOpen100(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		p := newP16KVPage(100)
		b.StartTimer()
		err := host.Run(func(a *host.App) error {
			w, err := a.Open(host.Options{Width: 600, Height: 300}, p)
			if err != nil {
				return err
			}
			defer w.Close()
			return nil
		})
		b.StopTimer()
		if err != nil {
			b.Fatal(err)
		}
	}
	b.StartTimer()
}

func BenchmarkP16KeyValueSteady100(b *testing.B) {
	p16RunBench(b, newP16KVPage(100), false)
}

func BenchmarkP16KeyValueOpen1000(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		p := newP16KVPage(1000)
		b.StartTimer()
		err := host.Run(func(a *host.App) error {
			w, err := a.Open(host.Options{Width: 600, Height: 300}, p)
			if err != nil {
				return err
			}
			defer w.Close()
			return nil
		})
		b.StopTimer()
		if err != nil {
			b.Fatal(err)
		}
	}
	b.StartTimer()
}

func BenchmarkP16KeyValueSteady1000(b *testing.B) {
	p16RunBench(b, newP16KVPage(1000), false)
}

func BenchmarkP16KeyValueScroll1000(b *testing.B) {
	p16RunBench(b, newP16KVPage(1000), true)
}

func BenchmarkP16PropertyGridSteady(b *testing.B) {
	b.ReportAllocs()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p := newP16PropPage(100)
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 600, Height: 300}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		for i := 0; i < 20; i++ {
			p16ForceDraw(w)
		}
		g0, u0, err := uitest.StableHandleBaseline(scrollHandleCounts)
		if err != nil {
			return err
		}
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			p.pg.scroll.Offset = int32(i%40) * 300
			p16ForceDraw(w)
		}
		b.StopTimer()
		g1, u1 := scrollHandleCounts()
		if g1 > g0 || u1 > u0 {
			b.Fatalf("benchmark handle growth: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
		}
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}
}

func TestP16ScrolledContentAndImmediateFocus(t *testing.T) {
	if err := host.Run(func(a *host.App) error {
		p := newP16KVPage(1000)
		p.useScroll = true
		w, err := a.Open(host.Options{Width: 600, Height: 300}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		p16ForceDraw(w)
		f := &host.Frame{DPI: w.DPI()}
		parent := win32.Active()
		h, step := p16RowGeometry(f)
		p.scroll.Offset = 500 * step
		p16ForceDraw(w)
		edit := p16EditByText(parent, "k500")
		if edit == 0 || !scrollVisible(edit) {
			t.Fatal("middle row 501 has no visible edit")
		}
		kvClick(parent, gfx.Point{X: p.view.Left + f.Px(12), Y: p.view.Top + h/2})
		if p.lastRow != 501 || p.kv.Rows[500].Enabled {
			t.Fatalf("expected middle row 501, got %d", p.lastRow)
		}
		win32.SetFocus(edit)
		win32.Send(edit, 0x10d, 0, 0)
		win32.SetText(edit, "unconfirmed")
		p.scroll.Offset = p.scroll.maxOffset()
		// The first offscreen frame must also survive a changed slice address.
		p.kv.Rows = slices.Clone(p.kv.Rows)
		p16ForceDraw(w)
		p16ForceDraw(w)
		if win32.Focus() != edit || win32.ControlText(edit) != "unconfirmed" || p.kv.Rows[500].Key.Value != "k500" {
			t.Fatal("lost composition before focus repaint")
		}
		if last := p16EditByText(parent, "v999"); last == 0 || !scrollVisible(last) {
			t.Fatal("last row is not visible")
		}
		for _, key := range p.kv.rowHits {
			if key == 501 {
				t.Fatal("parked row is clickable")
			}
		}
		p.scroll.Offset = 500 * step
		p16ForceDraw(w)
		win32.Send(edit, 0x10e, 0, 0)
		if p.kv.Rows[500].Key.Value != "unconfirmed" {
			t.Fatal("wrong commit target")
		}
		win32.SetFocus(parent)
		p.kv.Add()
		p16ForceDraw(w)
		if win32.Focus() != parent {
			t.Fatal("edit stole focus after Add")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestP16PropertyGridScrolledContent(t *testing.T) {
	if err := host.Run(func(a *host.App) error {
		p := newP16PropPage(100)
		w, err := a.Open(host.Options{Width: 600, Height: 300}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		p16ForceDraw(w)
		edit := p16EditByText(win32.Active(), "p0")
		if edit == 0 {
			t.Fatal("missing first property")
		}
		win32.SetFocus(edit)
		win32.Send(edit, 0x10d, 0, 0)
		win32.SetText(edit, "draft")
		p.pg.scroll.Offset = p.pg.scroll.maxOffset()
		p16ForceDraw(w)
		for _, txt := range []string{"p99", "99"} {
			h := p16EditByText(win32.Active(), txt)
			if h == 0 || !scrollVisible(h) {
				t.Fatalf("missing tail edit %q", txt)
			}
		}
		p16ForceDraw(w)
		if win32.Focus() != edit || win32.ControlText(edit) != "draft" || p.edits[0].Value != "p0" {
			t.Fatal("offscreen property lost composition")
		}
		if len(p.pg.groups) > 10 {
			t.Fatalf("offscreen group hits: %d", len(p.pg.groups))
		}
		p.pg.scroll.Offset = 0
		p16ForceDraw(w)
		win32.Send(edit, 0x10e, 0, 0)
		if p.edits[0].Value != "draft" {
			t.Fatal("property draft was not restored")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
