package main

import (
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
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
