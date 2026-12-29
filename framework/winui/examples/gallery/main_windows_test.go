package main

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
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
