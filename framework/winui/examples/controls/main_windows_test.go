package main

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"image/png"
	"os"
	"path/filepath"
	"testing"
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
			for _, name := range []string{"light", "dark"} {
				f, err := os.Create(filepath.Join(dir, "controls-"+name+".png"))
				if err != nil {
					return err
				}
				err = png.Encode(f, w.Snapshot())
				f.Close()
				if err != nil {
					return err
				}
				d.Activate(w, 0, theme)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}
