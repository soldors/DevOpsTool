package widget

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/uitest"
)

func TestP18CellEditRevalidateAndStaleTarget(t *testing.T) {
	p := newP18EditPage()
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 680, Height: 400}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		draw := func() { w.Invalidate(); win32.Update(h) }
		draw()
		if !p.t.BeginEdit(p.src, p.total, p.cols, 102, 2) {
			t.Fatal("BeginEdit failed")
		}
		draw()
		if !p.t.Editing() || p.editor.rowIndex != 1 {
			t.Fatalf("edit before sort editing=%v hint=%d", p.t.Editing(), p.editor.rowIndex)
		}
		p.editor.Edit.Value = "排序后值"
		p.src.keys = []uint64{105, 104, 103, 102, 101}
		if !p.t.RevalidateCells(p.src, p.total, p.cols) {
			t.Fatal("RevalidateCells failed")
		}
		if !p.t.Editing() || p.editor.rowIndex != 3 {
			t.Fatalf("edit not relocated by key: editing=%v hint=%d", p.t.Editing(), p.editor.rowIndex)
		}
		if row, col := p.t.EditTarget(); row != 102 || col != 2 {
			t.Fatalf("target changed on sort: %d/%d", row, col)
		}
		if !p.t.SubmitEdit(p.src, p.total, p.cols) || p.src.text[102][2] != "排序后值" {
			t.Fatalf("relocated submit: editing=%v text=%q err=%v", p.t.Editing(), p.src.text[102][2], p.t.EditError())
		}
		// Removing the target row cancels without Apply.
		draw()
		if !p.t.BeginEdit(p.src, p.total, p.cols, 103, 2) {
			t.Fatal("BeginEdit row103")
		}
		draw()
		applies := p.applies
		p.editor.Edit.Value = "不应写入"
		p.src.keys = []uint64{105, 104, 102, 101}
		p.t.RevalidateCells(p.src, p.total, p.cols)
		if p.t.Editing() || !errors.Is(p.t.EditError(), ErrCellEditTarget) || p.applies != applies {
			t.Fatalf("removed row target: editing=%v err=%v applies=%d/%d", p.t.Editing(), p.t.EditError(), p.applies, applies)
		}
		// Hiding the endpoint column also cancels safely.
		draw()
		if !p.t.BeginEdit(p.src, p.total, p.cols, 102, 2) {
			t.Fatal("BeginEdit col2")
		}
		draw()
		p.editor.Edit.Value = "不应写列"
		p.cols[1].Hidden = true // key 2
		p.t.RevalidateCells(p.src, p.total, p.cols)
		if p.t.Editing() || !errors.Is(p.t.EditError(), ErrCellEditTarget) || p.applies != applies {
			t.Fatalf("hidden col target: editing=%v err=%v applies=%d/%d", p.t.Editing(), p.t.EditError(), p.applies, applies)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestP18CellEditThemesDPIAndHandles(t *testing.T) {
	p := newP18EditPage()
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 700, Height: 420}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		draw := func() { w.Invalidate(); win32.Update(h) }
		round := func(i int) error {
			dpi := []int32{96, 144, 192}[i%3]
			win32.Send(h, 0x2e0, uintptr(dpi)|uintptr(dpi)<<16, 0)
			w.SetTheme(gfx.DefaultTheme(i%2 == 1))
			draw()
			if !p.t.BeginEdit(p.src, p.total, p.cols, 102, 2) {
				return errors.New("BeginEdit failed")
			}
			draw()
			p.editor.Edit.Value = "主题值"
			if !p.t.CancelEdit() {
				return errors.New("CancelEdit failed")
			}
			draw()
			// Keyboard navigation, Ctrl+A, cell selection and bounded export.
			p.t.Key(p.src, p.total, p.cols, host.KeyEvent{Key: 36, Ctrl: true})
			p.t.Key(p.src, p.total, p.cols, host.KeyEvent{Key: 40, Shift: true})
			p.t.Key(p.src, p.total, p.cols, host.KeyEvent{Key: 'A', Ctrl: true})
			if err := p.cells.Export(context.Background(), io.Discard, p.src, p.total, p.cols, ExportTSV, true, nil); err != nil {
				return err
			}
			if r, ok := p.t.CellRect(p.src.keys[0], 2); ok {
				p.t.SelectCellAt(p.src, p.total, centerRect(r), false)
			}
			draw()
			return nil
		}
		for i := 0; i < 6; i++ {
			if err := round(i); err != nil {
				return err
			}
		}
		g0, u0, err := uitest.StableHandleBaseline(scrollHandleCounts)
		if err != nil {
			return err
		}
		for i := 0; i < 30; i++ {
			if err := round(i); err != nil {
				return err
			}
		}
		g1, u1 := scrollHandleCounts()
		t.Logf("P18 handle gate: GDI %d -> %d, USER %d -> %d (30 rounds x 96/144/192 DPI x light/dark edit/nav/export)", g0, g1, u0, u1)
		if g1 > g0 || u1 > u0 {
			t.Fatalf("P18 handles grew: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestP18CellDragAutoScrollStopsOnExternalPageAndFocusLoss(t *testing.T) {
	m := &millionRows{vals: []string{"甲", "乙"}}
	p := &p18DragPage{src: m, total: 1000, cols: []Column{{Key: 1, Label: "一", Width: 100}, {Key: 2, Label: "二", Width: 100}}, cmd: 93}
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
		start, _ := p.t.CellRect(m.RowKey(0), 1)
		win32.Send(h, 0x201, 1, lparamPt(centerRect(start)))
		outside := gfx.Point{X: p.t.body.Left + 20, Y: p.t.body.Bottom + 40}
		win32.Send(h, 0x200, 1, lparamPt(outside))
		time.AfterFunc(180*time.Millisecond, func() {
			_ = w.Post(func() {
				// External page change (wheel/paging) stops automatic scrolling.
				p.t.Offset += 3
				w.Invalidate()
				_ = w.Snapshot()
				pageOffset := p.t.Offset
				if p.t.auto || !p.t.cellDrag {
					// beforeCellDraw stops auto on the Draw triggered above.
					t.Logf("P18 page stop state: auto=%v cellDrag=%v", p.t.auto, p.t.cellDrag)
				}
				time.AfterFunc(180*time.Millisecond, func() {
					_ = w.Post(func() {
						if p.t.Offset != pageOffset {
							t.Errorf("auto-scroll continued after external page change: %d -> %d", pageOffset, p.t.Offset)
						}
						// Focus loss stops both the drag owner and automatic scrolling.
						win32.Send(h, 0x202, 0, lparamPt(outside))
						start2, _ := p.t.CellRect(p.src.RowKey(p.t.Offset), 1)
						win32.Send(h, 0x201, 1, lparamPt(centerRect(start2)))
						win32.Send(h, 0x200, 1, lparamPt(outside))
						time.AfterFunc(120*time.Millisecond, func() {
							_ = w.Post(func() {
								win32.Send(h, 0x0008, 0, 0) // WM_KILLFOCUS
								win32.Update(h)
								lostOffset := p.t.Offset
								time.AfterFunc(180*time.Millisecond, func() {
									_ = w.Post(func() {
										if p.t.Offset != lostOffset || p.t.cellDrag || p.t.auto {
											t.Errorf("auto/drag not stopped on focus loss: offset %d->%d cellDrag=%v auto=%v",
												lostOffset, p.t.Offset, p.t.cellDrag, p.t.auto)
										}
										w.Close()
									})
								})
							})
						})
					})
				})
			})
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
