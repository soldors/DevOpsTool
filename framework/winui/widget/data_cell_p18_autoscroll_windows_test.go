package widget

import (
	"testing"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

type p18DragPage struct {
	t      Table
	src    TableRows
	cols   []Column
	cmd    host.CommandID
	total  int
	frames int
}

func (p *p18DragPage) Draw(f *host.Frame) {
	p.frames++
	b := gfx.Rect{Left: f.Px(10), Top: f.Bounds.Top + f.Px(8), Right: f.Bounds.Right - f.Px(10), Bottom: f.Bounds.Bottom - f.Px(10)}
	p.t.Draw(f, f.ID(1), p.cmd, b, p.cols, p.total, p.src)
}
func (p *p18DragPage) Activate(*host.Window, host.WidgetID, host.CommandID) {}
func (p *p18DragPage) DragPress(w *host.Window, id host.WidgetID, c host.CommandID, pt gfx.Point, start bool) bool {
	if c != p.cmd {
		return false
	}
	if p.t.Resize(p.cols, id, pt.X, start) {
		return true
	}
	return p.t.DragCellsWithPress(p.src, p.total, pt, start, w.PressInfo())
}

func centerRect(r gfx.Rect) gfx.Point {
	return gfx.Point{X: (r.Left + r.Right) / 2, Y: (r.Top + r.Bottom) / 2}
}

func TestP18CellDragAutoScrollAndStop(t *testing.T) {
	m := &millionRows{vals: []string{"甲", "乙"}}
	cols := []Column{{Key: 1, Label: "一", Width: 100}, {Key: 2, Label: "二", Width: 100}, {Key: 3, Label: "显", Width: 100, Hidden: true}, {Key: 4, Label: "四", Width: 100}}
	p := &p18DragPage{src: m, total: 1000, cols: cols, cmd: 91}
	var sel CellSelection
	p.t.CellSelection = &sel
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 460, Height: 320}, p)
		if err != nil {
			return err
		}
		h := win32.Active()
		w.Invalidate()
		win32.Update(h)
		start, ok := p.t.CellRect(m.RowKey(0), 1)
		if !ok {
			w.Close()
			return nil
		}
		win32.Send(h, 0x201, 1, lparamPt(centerRect(start)))
		outside := gfx.Point{X: p.t.body.Left + 20, Y: p.t.body.Bottom + 40}
		win32.Send(h, 0x200, 1, lparamPt(outside))
		baseOffset := p.t.Offset
		baseAnchor := m.RowKey(0)
		time.AfterFunc(280*time.Millisecond, func() {
			if !w.Post(func() {
				if p.t.Offset <= baseOffset {
					t.Errorf("vertical auto-scroll did not advance: offset=%d base=%d", p.t.Offset, baseOffset)
				}
				if ar, _ := sel.Anchor(); ar != baseAnchor {
					t.Errorf("auto-scroll moved anchor: %d want %d", ar, baseAnchor)
				}
				if er, _ := sel.Endpoint(); er == baseAnchor {
					t.Errorf("auto-scroll endpoint did not advance: %d", er)
				}
				// Returning inside the body stops time-driven scrolling while the drag stays live.
				inside := gfx.Point{X: p.t.body.Left + 20, Y: p.t.body.Top + 8}
				win32.Send(h, 0x200, 1, lparamPt(inside))
				stable := p.t.Offset
				time.AfterFunc(180*time.Millisecond, func() {
					if !w.Post(func() {
						if p.t.Offset != stable {
							t.Errorf("auto-scroll continued after returning inside: %d -> %d", stable, p.t.Offset)
						}
						// Capture loss stops the drag owner and any pending auto-scroll.
						win32.Send(h, 0x215, 0, 0) // WM_CAPTURECHANGED
						captured := p.t.Offset
						if owner, cmd, ok := w.DragOwner(); ok {
							t.Errorf("capture loss kept drag owner %x/%d", owner, cmd)
						}
						time.AfterFunc(180*time.Millisecond, func() {
							if !w.Post(func() {
								if p.t.Offset != captured {
									t.Errorf("auto-scroll continued after capture loss: %d -> %d", captured, p.t.Offset)
								}
								if p.t.cellDrag || p.t.auto {
									t.Errorf("table drag/auto not stopped after capture loss")
								}
								w.Close()
							}) {
								t.Errorf("post capture check failed")
							}
						})
					}) {
						t.Errorf("post inside check failed")
					}
				})
			}) {
				t.Errorf("post auto check failed")
			}
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestP18CellDragAutoScrollHorizontalFrozen(t *testing.T) {
	g := &selGrid{keys: make([]uint64, 100), text: map[uint64]map[uint64]string{}}
	for i := range g.keys {
		k := uint64(700 + i)
		g.keys[i] = k
		g.text[k] = map[uint64]string{1: "a", 2: "b", 3: "c", 4: "d", 5: "e", 6: "f", 7: "g", 8: "h"}
	}
	cols := []Column{
		{Key: 1, Label: "C1", Width: 110}, {Key: 2, Label: "C2", Width: 110},
		{Key: 3, Label: "C3", Width: 110}, {Key: 4, Label: "C4", Width: 110},
		{Key: 5, Label: "C5", Width: 110}, {Key: 6, Label: "C6", Width: 110},
		{Key: 7, Label: "C7", Width: 110}, {Key: 8, Label: "C8", Width: 110},
	}
	p := &p18DragPage{src: g, total: len(g.keys), cols: cols, cmd: 92}
	p.t.Horizontal = true
	p.t.Frozen = 1
	var sel CellSelection
	p.t.CellSelection = &sel
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 460, Height: 300}, p)
		if err != nil {
			return err
		}
		h := win32.Active()
		w.Invalidate()
		win32.Update(h)
		if p.t.MaxScrollX <= 0 || len(p.t.columns) == 0 {
			w.Close()
			return nil
		}
		frozenLeft := p.t.columns[0].box.Left
		start, ok := p.t.CellRect(g.keys[0], 1)
		if !ok {
			w.Close()
			return nil
		}
		win32.Send(h, 0x201, 1, lparamPt(centerRect(start)))
		right := gfx.Point{X: p.t.body.Right + 40, Y: p.t.body.Top + 8}
		win32.Send(h, 0x200, 1, lparamPt(right))
		time.AfterFunc(300*time.Millisecond, func() {
			if !w.Post(func() {
				if p.t.ScrollX <= 0 {
					t.Errorf("horizontal auto-scroll did not advance: %d", p.t.ScrollX)
				}
				if p.t.columns[0].key != 1 || p.t.columns[0].box.Left != frozenLeft {
					t.Errorf("frozen column moved during horizontal auto-scroll: %+v want %d", p.t.columns[0], frozenLeft)
				}
				if er, ec := sel.Endpoint(); er == 0 || ec == 1 {
					t.Errorf("horizontal auto-scroll endpoint did not move: %d/%d", er, ec)
				}
				win32.Send(h, 0x202, 0, lparamPt(right))
				time.AfterFunc(150*time.Millisecond, func() {
					if !w.Post(func() {
						if p.t.cellDrag || p.t.auto {
							t.Errorf("horizontal drag did not stop on release")
						}
						w.Close()
					}) {
						t.Errorf("post release check failed")
					}
				})
			}) {
				t.Errorf("post horizontal check failed")
			}
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
