package main

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

func TestMain(m *testing.M) { os.Exit(host.RunChecks(0, m.Run)) }

func TestGallery(t *testing.T) {
	if len(catalog) != int(pages-buttons) {
		t.Fatal("missing preview")
	}
	for i, p := range catalog {
		if p.cmd != buttons+host.CommandID(i) || p.label == "" || p.hint == "" || p.code == "" {
			t.Fatal("incomplete preview", p.label)
		}
		if _, err := parser.ParseFile(token.NewFileSet(), "snippet.go", "package demo\nfunc draw(){\n"+p.code+"\n}", 0); err != nil {
			t.Fatal(p.label, err)
		}
	}
	if err := run(true); err != nil {
		t.Fatal(err)
	}
	if err := host.Run(func(a *host.App) error {
		g := newGallery()
		w, err := a.Open(host.Options{Title: "WinUI  ·  控件展示", Width: 540, Height: 542}, g)
		if err != nil {
			return err
		}
		defer w.Close()
		cmd := func(c host.CommandID) {
			g.Activate(w, 0, c)
			w.Invalidate()
		}
		cmd(advance)
		cmd(toggle)
		cmd(advance)
		if g.progress != 3 {
			return fmt.Errorf("disabled button advanced")
		}
		cmd(form)
		cmd(submit)
		if g.fields[0].Err == nil {
			return fmt.Errorf("missing name accepted")
		}
		g.user.Value = "张三"
		g.number.Edit.Value = "11"
		cmd(submit)
		if g.fields[0].Err != nil || g.fields[1].Err == nil {
			return fmt.Errorf("invalid range handled incorrectly")
		}
		g.number.Edit.Value = "7"
		cmd(more)
		if g.number.Edit.Value != "8" {
			return fmt.Errorf("number step")
		}
		cmd(submit)
		if g.fields[1].Err != nil {
			return fmt.Errorf("valid input rejected")
		}
		cmd(descending)
		cmd(cityD)
		if g.city.Query.Value != "深圳" || g.cities()[0].Command != cityD {
			return fmt.Errorf("city selection")
		}
		cmd(navigation)
		cmd(inbox)
		cmd(closeInbox)
		if len(g.tabs.Pages) != 2 || g.tabs.Active != archive {
			return fmt.Errorf("close tab")
		}
		cmd(resetTabs)
		cmd(green)
		cmd(theme)
		if g.accent != gfx.Green || !g.dark {
			return fmt.Errorf("theme")
		}
		cmd(palette)
		for _, c := range []host.CommandID{backdropMica, backdropAcrylic, backdropSolid} {
			want := host.BackdropMica
			if c == backdropAcrylic {
				want = host.BackdropAcrylic
			} else if c == backdropSolid {
				want = host.BackdropNone
			}
			cmd(c)
			if w.Backdrop() != want || g.backdropEffective != w.EffectiveBackdrop() || w.Snapshot() == nil {
				return fmt.Errorf("backdrop command %d: requested=%d effective=%d", c, w.Backdrop(), w.EffectiveBackdrop())
			}
		}
		g.toast.Toast(w, "", false)
		for _, p := range catalog {
			cmd(p.cmd)
			img := w.Snapshot()
			if img == nil || g.editErr != nil {
				return fmt.Errorf("narrow preview %s failed (%v)", p.label, g.editErr)
			}
			if p.cmd == textViews {
				if g.log.SelectedText(previewLog{}) != "" || g.diff.SelectedText() != "" {
					t.Fatal("unexpected selection before first click")
				}
				cmd(showDiff)
				if w.Snapshot() == nil || g.diff.HunkCount() == 0 {
					t.Fatal("missing differences")
				}
				cmd(showLog)
			}
			if p.cmd == table {
				cell, ok := g.table.CellRect(1, 2)
				if !ok {
					return fmt.Errorf("missing first city")
				}
				point := gfx.Point{X: cell.Left + 1, Y: cell.Top + 1}
				g.beginCell(point)
				w.Invalidate()
				if w.Snapshot() == nil || g.editErr != nil || g.cell.Value != "北京" {
					return fmt.Errorf("inline edit failed")
				}
				g.cell.Value = "苏州"
				cmd(cancelCell)
				if g.CellText(0, 2) != "北京" {
					return fmt.Errorf("cancelled cell changed")
				}
				g.beginCell(point)
				g.cell.Value = "杭州"
				cmd(applyCell)
				g.reverse = true
				if g.CellText(total-1, 2) != "杭州" {
					return fmt.Errorf("edit lost after sort")
				}
				g.Wheel(gfx.Point{}, -120)
				if g.table.Offset != 3 || g.table.Visible < 1 {
					return fmt.Errorf("table wheel")
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestGalleryPaletteFormAndFeedback(t *testing.T) {
	for _, size := range [][2]int32{{540, 542}, {980, 686}, {980, 800}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			err := host.Run(func(a *host.App) error {
				g := newGallery()
				g.page = palette
				w, err := a.Open(host.Options{Width: size[0], Height: size[1]}, g)
				if err != nil {
					return err
				}
				defer w.Close()
				g.window = w
				for _, dark := range []bool{false, true} {
					if dark {
						g.Activate(w, 0, theme)
					}
					img := w.Snapshot()
					if img == nil {
						t.Fatal("missing palette frame")
					}
					c := gfx.DefaultTheme(dark)
					// All five tiles must share a row of solid interior pixels.
					found := false
					for y := 0; y < img.Bounds().Dy() && !found; y++ {
						x := 0
						for _, ink := range []gfx.Color{c.Accent, c.Success, c.Warning, c.Danger, c.Text} {
							run := 0
							for x < img.Bounds().Dx() {
								p := img.RGBAAt(x, y)
								x++
								if gfx.RGB(p.R, p.G, p.B) != ink {
									run = 0
									continue
								}
								run++
								if run >= 20 {
									break
								}
							}
							if run < 20 {
								break
							}
							if ink == c.Text {
								found = true
							}
						}
					}
					if !found {
						t.Fatalf("missing swatch strip (dark=%v)", dark)
					}
				}
				g.Drag(0, opacitySliderCmd, gfx.Point{}, true)
				if g.opacitySlider.Min != 128 || w.Opacity() < 128 {
					t.Fatal("unsafe opacity")
				}
				g.Drag(0, opacitySliderCmd, gfx.Point{X: 30000}, true)
				if w.Opacity() != 255 {
					t.Fatal("cannot restore opacity")
				}
				show := func(cmd host.CommandID) {
					g.Activate(w, 0, cmd)
					w.Invalidate()
					if w.Snapshot() == nil || g.editErr != nil {
						t.Fatal("gallery frame", cmd, g.editErr)
					}
				}
				show(choice)
				g.city.Query.Value = "231"
				show(search)
				if g.toast == (widget.Feedback{}) {
					t.Fatal("no feedback")
				}
				show(table)
				if g.toast != (widget.Feedback{}) {
					t.Fatal("toast persisted across pages")
				}
				show(form)
				for i := range 2 {
					if i == 1 {
						g.user.Value = "测试"
						g.number.Edit.Value = "11"
					}
					g.Wheel(gfx.Point{X: g.formView.Left + 1, Y: g.formView.Top + 1}, -12000)
					w.Invalidate()
					w.Snapshot()
					if g.formScroll.Offset <= 0 {
						t.Fatal("failed to scroll form")
					}
					show(submit)
					if g.fields[i].Err == nil || g.formScroll.Offset != 0 || g.validationBottom <= 0 || g.validationBottom > g.formView.Bottom-g.formView.Top {
						t.Fatalf("field %d not revealed: %v offset=%d", i, g.fields[i].Err, g.formScroll.Offset)
					}
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}
