package main

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

func TestMain(m *testing.M) { os.Exit(host.RunChecks(0, m.Run)) }
func TestControlsDesk(t *testing.T) {
	d := newDesk()
	for _, d.reverse = range []bool{true, false} {
		for _, d.onlyPending = range []bool{true, false} {
			for g := uint64(1); g <= 5; g++ {
				d.tree.Selected = g
				for _, i := range []int{0, 1, 4, 708, d.total() - 1} {
					if !d.find(d.CellText(i, 1)) || d.list.Offset != i || d.list.Selected != d.RowKey(i) {
						t.Fatal(i, g, d.list)
					}
				}
				if d.find("0") || d.find("test") || d.find("#1000001") {
					t.Fatal("invalid selection")
				}
			}
		}
	}
	if err := run(true); err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("WINUI_PREVIEW_DIR"); dir != "" {
		if err := host.Run(func(a *host.App) error {
			d = newDesk()
			d.list.Selected = 2
			w, err := a.Open(host.Options{Title: "WinUI  ·  离线示例", Width: 920, Height: 594, Theme: gfx.DefaultTheme(false)}, d)
			if err != nil {
				return err
			}
			defer w.Close()
			save := func(name string, v *host.Window) error {
				f, err := os.Create(filepath.Join(dir, "controls-"+name+".png"))
				if err != nil {
					return err
				}
				defer f.Close()
				return png.Encode(f, v.Snapshot())
			}
			if err := save("light", w); err != nil {
				return err
			}
			d.Activate(w, 0, theme)
			if err := save("dark", w); err != nil {
				return err
			}
			for k := uint64(1); k <= 11; k++ {
				d.tabs.Active = queue
				d.list.Selected = k
				d.detail()
			}
			w.Invalidate()
			if err := save("detail", w); err != nil {
				return err
			}
			modal, err := d.openNote(w)
			if err != nil {
				return err
			}
			defer modal.Close()
			if err := save("editor", modal); err != nil {
				return err
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}
func TestControlsNotes(t *testing.T) {
	d := newDesk()
	for i := 1; i <= 20; i++ {
		d.tabs.Active = queue
		d.list.Selected = uint64(i)
		d.detail()
		d.detail()
	}
	if len(d.tabs.Pages) != 21 || d.selected() != 20 {
		t.Fatal("duplicate page", d.selected())
	}
	note := &noteEditor{desk: d, key: d.selected()}
	note.edit.Value = strings.Repeat("界", 81)
	if note.apply() || len(d.notes) != 0 {
		t.Fatal("length guard")
	}
	note.edit.Value = "  示例中文  "
	if !note.apply() || d.notes[20] != "示例中文" {
		t.Fatal("unicode note")
	}
	d.tabs.Handle(d.tabs.Active + 1)
	if d.selected() != 19 || d.notes[d.selected()] != "" {
		t.Fatal("stale identity")
	}
	note.edit.Value = " "
	if !note.apply() || len(d.notes) > 0 {
		t.Fatal("clear note")
	}
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Title: "详情回归", Width: 740, Height: 400}, d)
		if err != nil {
			return err
		}
		defer w.Close()
		if w.Snapshot() == nil {
			t.Fatal("detail render")
		}
		m, err := d.openNote(w)
		if err != nil {
			return err
		}
		if duplicate, e := d.openNote(w); e == nil || duplicate != nil {
			t.Fatal("modal owner reentry")
		}
		if m.Snapshot() == nil {
			t.Fatal("edit render")
		}
		m.Close()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestControlsCellSelectionExample(t *testing.T) {
	d := newDesk()
	if d.cellMode || d.list.CellSelection != nil {
		t.Fatal("desk must default to row mode")
	}
	if _, _, _, err := d.cellCopyText(widget.ExportTSV); err == nil {
		t.Fatal("no selection must report an error")
	}
	if err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Title: "WinUI  ·  离线示例", Width: 920, Height: 594, Theme: gfx.DefaultTheme(false)}, d)
		if err != nil {
			return err
		}
		defer w.Close()
		draw := func() {
			w.Invalidate()
			if w.Snapshot() == nil {
				t.Fatal("render")
			}
		}
		draw()
		d.Activate(w, 0, cellMode)
		if !d.cellMode || d.list.CellSelection != &d.cells {
			t.Fatal("cell mode toggle did not attach CellSelection")
		}
		draw()
		center := func(r gfx.Rect) gfx.Point { return gfx.Point{X: (r.Left + r.Right) / 2, Y: (r.Top + r.Bottom) / 2} }
		r0, ok0 := d.list.CellRect(d.RowKey(0), 1)
		r2, ok2 := d.list.CellRect(d.RowKey(2), 2)
		if !ok0 || !ok2 || !d.list.SelectCellAt(d, d.total(), center(r0), false) || !d.list.SelectCellAt(d, d.total(), center(r2), true) {
			t.Fatal("physical point selection failed")
		}
		text, rows, ncols, err := d.cellCopyText(widget.ExportTSV)
		want := "工单编号\t所属团队\r\n#0000001\t设计组\r\n#0000002\t研发组\r\n#0000003\t测试组\r\n"
		if err != nil || rows != 3 || ncols != 2 || text != want {
			t.Fatalf("small TSV: rows=%d cols=%d err=%v\ngot  %q\nwant %q", rows, ncols, err, text, want)
		}
		csvText, _, _, err := d.cellCopyText(widget.ExportCSV)
		wantCSV := "工单编号,所属团队\r\n#0000001,设计组\r\n#0000002,研发组\r\n#0000003,测试组\r\n"
		if err != nil || csvText != wantCSV {
			t.Fatalf("small CSV: %v %q", err, csvText)
		}

		// Sort change revalidates endpoints by key and exports in new view order.
		d.Activate(w, 0, desc)
		text, _, _, err = d.cellCopyText(widget.ExportTSV)
		wantDesc := "工单编号\t所属团队\r\n#0000003\t测试组\r\n#0000002\t研发组\r\n#0000001\t设计组\r\n"
		if err != nil || text != wantDesc {
			t.Fatalf("sort relocate:\n%v\n%q\nwant:\n%q", err, text, wantDesc)
		}
		d.Activate(w, 0, asc)

		// Large range (> maxCopyCells) is rejected before CopyText is ever called.
		rA, okA := d.list.CellRect(d.RowKey(d.list.Offset), 1)
		if !okA || !d.list.SelectCellAt(d, d.total(), center(rA), false) {
			t.Fatal("large anchor")
		}
		d.list.Offset += 20000
		draw()
		rB, okB := d.list.CellRect(d.RowKey(d.list.Offset+5), 4)
		if !okB || !d.list.SelectCellAt(d, d.total(), center(rB), true) {
			t.Fatal("large endpoint")
		}
		if _, rCount, cCount, err := d.cellCopyText(widget.ExportCSV); err == nil || !strings.Contains(err.Error(), "选区过大") {
			t.Fatalf("large selection guard missing: rows=%d cols=%d err=%v", rCount, cCount, err)
		}
		// Guarded copy reports failure via toast without scheduling a clipboard write.
		d.copyCells(w, widget.ExportCSV)
		if !d.cells.Active() {
			t.Fatal("rejected copy should keep the user's selection")
		}

		// Switch back to row mode: pointer removed and row TSV still works.
		d.list.Selected = 1
		d.Activate(w, 0, rowMode)
		if d.cellMode || d.list.CellSelection != nil {
			t.Fatal("row mode toggle did not detach CellSelection")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// Example of a reusable, scoped mask for a custom gradient strip.
func Example_mask() {
	var raster gfx.Raster
	defer raster.Close()
	dst := gfx.NewDIB(0, 32, 1)
	if dst == nil {
		return
	}
	defer dst.Close()
	theme := gfx.DefaultTheme(false)
	raster.WithMask(32, 1, func(mask []byte) {
		for i := range mask {
			mask[i] = byte(255 * i / (len(mask) - 1))
		}
		raster.Composite(dst.DC(), gfx.Point{}, mask, 32, 1, theme.Accent, theme.Accent)
	})
}

// This page observes native focus using only the public host API.
type editFocusExample struct {
	edit    host.Edit
	focused bool
}

func (p *editFocusExample) Draw(f *host.Frame) {
	id := f.ID(1)
	p.focused = f.FocusedEditID() == id
	_, _ = widget.TextField(f, id, &p.edit, box(f.Px(10), f.Bounds.Top+f.Px(10), f.Px(200), f.Bounds.Top+f.Px(44)))
}
func (*editFocusExample) Activate(*host.Window, host.WidgetID, host.CommandID) {}

func TestControlsEditFocus(t *testing.T) {
	if err := host.Run(func(a *host.App) error {
		p := new(editFocusExample)
		p.edit.RequestFocus()
		w, err := a.Open(host.Options{Width: 320, Height: 180}, p)
		if err != nil {
			return err
		}
		defer w.Close()
		w.Invalidate()
		if w.Snapshot() == nil || !p.focused {
			t.Fatal("focus did not resolve to the edit in this frame")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
