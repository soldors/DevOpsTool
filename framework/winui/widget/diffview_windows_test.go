package widget

import (
	"slices"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

func diffHas(lines []DiffLine, op DiffOp, text string) bool {
	for _, l := range lines {
		if l.Op == op && (l.LeftText == text || l.RightText == text) {
			return true
		}
	}
	return false
}

type diffViewPage struct {
	dv *DiffView
	b  gfx.Rect
}

func (v *diffViewPage) Draw(f *host.Frame) {
	v.b = rect(f.Px(10), f.Px(40), f.Bounds.Right-f.Px(10), f.Bounds.Bottom-f.Px(10))
	v.dv.Draw(f, f.ID(1), 1, v.b)
}
func (*diffViewPage) Activate(*host.Window, host.WidgetID, host.CommandID) {}

func TestComputeDiffAndDiffViewModes(t *testing.T) {
	if got := ComputeDiff("a\nb\n", "a\nx\nb\n"); !diffHas(got, DiffInsert, "x") {
		t.Fatal("pure insert")
	}
	if got := ComputeDiff("a\nb\n", "a\n"); !diffHas(got, DiffDelete, "b") {
		t.Fatal("pure delete")
	}
	lines := ComputeDiff("a\nold\nc\nd\ne\n", "a\nnew\nc\nD\ne\n")
	if !diffHas(lines, DiffModify, "old") {
		t.Fatalf("modify pairing %+v", lines)
	}
	if len(ComputeDiff("", "")) != 0 {
		t.Fatal("empty diff")
	}
	if got := ComputeDiff("", "x\n"); len(got) != 1 || got[0].Op != DiffInsert {
		t.Fatal("empty left")
	}
	big := ComputeDiff(strings.Repeat("a\n", 3000), strings.Repeat("b\n", 3000))
	if len(big) == 0 || len(big) > 6000 {
		t.Fatalf("big diff protection len=%d", len(big))
	}

	dv := &DiffView{Lines: lines}
	if dv.HunkCount() != 2 {
		t.Fatalf("hunks=%d", dv.HunkCount())
	}
	if !dv.NextHunk() || dv.Offset != 1 || !dv.hunkValid || dv.hunk != 0 {
		t.Fatalf("next1 offset=%d hunk=%d", dv.Offset, dv.hunk)
	}
	if !dv.NextHunk() || dv.Offset != 3 || dv.hunk != 1 {
		t.Fatal("next2")
	}
	if !dv.NextHunk() || dv.Offset != 1 || dv.hunk != 0 {
		t.Fatal("next wrap")
	}
	if !dv.PrevHunk() || dv.Offset != 3 || dv.hunk != 1 {
		t.Fatal("prev wrap")
	}
	dv.Anchor, dv.Active = 1, 1
	if s := dv.SelectedText(); !strings.Contains(s, "old") || !strings.Contains(s, "new") {
		t.Fatalf("selected=%q", s)
	}

	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{false, true} {
			f, s := feedbackFrame(t, dpi, dark)
			f.Fill(f.Bounds, f.Theme.PageCanvas)
			gfx.Flush()
			before := slices.Clone(s.Pixels())
			r := f.Bounds
			(&DiffView{Lines: lines, Mode: DiffSideBySide}).Draw(f, 1, 0, r)
			(&DiffView{Lines: lines, Mode: DiffUnified}).Draw(f, 1, 0, r)
			gfx.Flush()
			if slices.Equal(before, s.Pixels()) {
				t.Fatalf("dpi%d dark%v did not draw", dpi, dark)
			}
		}
	}

	wide := make([]DiffLine, 200)
	for i := range wide {
		wide[i] = DiffLine{Op: DiffEqual, LeftNo: i + 1, RightNo: i + 1, LeftText: strings.Repeat("x", 200), RightText: strings.Repeat("x", 200)}
		if i%7 == 3 {
			wide[i] = DiffLine{Op: DiffModify, LeftNo: i + 1, RightNo: i + 1, LeftText: "old", RightText: "new"}
		}
	}
	v := &diffViewPage{dv: &DiffView{Lines: wide, Mode: DiffUnified}}
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 520, Height: 260}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		w.Invalidate()
		if w.Snapshot() == nil || v.dv.visible <= 0 {
			t.Fatal("diff frame")
		}
		pt := gfx.Point{X: v.b.Left + 20, Y: v.b.Top + 20}
		if !v.dv.Wheel(pt, -120) || v.dv.Offset == 0 {
			t.Fatal("diff wheel")
		}
		if !v.dv.NextHunk() || v.dv.Offset < 0 {
			t.Fatal("hunk scroll")
		}
		w.Invalidate()
		w.Snapshot()
		for range 20 {
			w.Invalidate()
			w.Snapshot()
		}
		g0, u0 := scrollHandleCounts()
		for range 30 {
			w.Invalidate()
			w.Snapshot()
		}
		g1, u1 := scrollHandleCounts()
		if g1 > g0 || u1 > u0 {
			t.Fatalf("diff handles GDI %d->%d USER %d->%d", g0, g1, u0, u1)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
