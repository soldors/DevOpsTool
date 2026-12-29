package widget

import (
	"slices"
	"strings"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

type multiSelectPage struct {
	m        *MultiSelect
	dropdown host.CommandID
	opened   bool
	width    int32
	r        gfx.Rect
	blank    gfx.Point
	got      []host.CommandID
}

func (v *multiSelectPage) Draw(f *host.Frame) {
	right := f.Px(430)
	if v.width > 0 {
		right = v.width
	}
	v.r = rect(f.Px(10), f.Px(40), right, f.Px(74))
	v.blank = gfx.Point{X: v.r.Right - f.Px(38), Y: (v.r.Top + v.r.Bottom) / 2}
	v.m.Draw(f, f.ID(1), v.dropdown, v.r)
}

func (v *multiSelectPage) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	v.got = append(v.got, cmd)
	if cmd == v.dropdown {
		v.opened = v.m.Open(w)
	} else {
		v.m.Toggle(cmd)
	}
}

type tagInputPage struct {
	ti        TagInput
	submit    host.CommandID
	r         gfx.Rect
	firstChip gfx.Point
	wantLeft  int32
	got       []host.CommandID
	err       error
}

func (v *tagInputPage) Draw(f *host.Frame) {
	v.r = rect(f.Px(10), f.Px(40), f.Px(430), f.Px(74))
	v.firstChip = gfx.Point{X: v.r.Left + f.Px(18), Y: (v.r.Top + v.r.Bottom) / 2}
	v.err = v.ti.Draw(f, f.ID(1), v.submit, v.r, f.Bounds)
	v.wantLeft = v.r.Left + f.Px(6)
	if len(v.ti.Tags) > 0 {
		v.wantLeft += tagChipWidth(f, v.ti.Tags[0]) + f.Px(4)
	}
	if len(v.ti.Tags) == 2 {
		countWidth, _ := f.Fonts.Font(gfx.FontSub).MeasureText(f.DC, "+1")
		v.wantLeft += countWidth + f.Px(4)
	}
}

func (v *tagInputPage) Activate(_ *host.Window, _ host.WidgetID, cmd host.CommandID) {
	v.got = append(v.got, cmd)
	if cmd == v.submit {
		v.ti.Commit()
	} else {
		v.ti.Remove(cmd)
	}
}

func TestMultiSelectAndTagInput(t *testing.T) {
	m := &MultiSelect{Items: []MenuItem{
		{Command: 1, Label: "甲", Checked: true},
		{Command: 2, Label: "乙"},
		{Command: 3, Label: "丙", Checked: true},
		{Command: 4, Label: "禁用", Disabled: true},
	}}
	if got := m.Selected(); !slices.Equal(got, []host.CommandID{1, 3}) {
		t.Fatalf("initial selection %v", got)
	}
	if m.Toggle(4) || m.Toggle(99) || m.Toggle(0) {
		t.Fatal("toggled an invalid item")
	}
	if !m.Toggle(2) || !slices.Equal(m.Selected(), []host.CommandID{1, 2, 3}) {
		t.Fatal("Toggle did not add")
	}
	if !m.Toggle(2) || !slices.Equal(m.Selected(), []host.CommandID{1, 3}) {
		t.Fatal("Toggle did not remove")
	}
	if m.Open(nil) {
		t.Fatal("opened without a window")
	}

	v := &multiSelectPage{m: m, dropdown: 90}
	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 470, Height: 250}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		if h == 0 || w.Snapshot() == nil {
			t.Fatal("missing multi-select frame")
		}
		if m.anchor == 0 {
			t.Fatal("draw did not record the menu anchor")
		}
		pt := uintptr(v.blank.X) | uintptr(v.blank.Y)<<16
		win32.Send(h, 0x201, 0, pt)
		win32.Send(h, 0x202, 0, pt)
		if w.Snapshot() == nil || !v.opened {
			t.Fatal("trigger did not open menu")
		}
		win32.Send(h, 0x100, 40, 0)
		win32.Send(h, 0x100, 13, 0)
		if w.Snapshot() == nil || !slices.Equal(m.Selected(), []host.CommandID{1, 2, 3}) {
			t.Fatalf("menu toggle selection %v, commands %v", m.Selected(), v.got)
		}
		v.width = 120
		w.Invalidate()
		if w.Snapshot() == nil {
			t.Fatal("narrow overflow frame failed")
		}
		v.width = 0
		w.Invalidate()
		w.Snapshot()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	ti := &TagInput{Tags: []string{"alpha", "beta"}, MaxTags: 4}
	if ti.Add(" ") || ti.Add("alpha") {
		t.Fatal("accepted blank or duplicate tag")
	}
	if !ti.Add("  gamma  ") || ti.Tags[len(ti.Tags)-1] != "gamma" {
		t.Fatal("trim/add failed")
	}
	tiv := &tagInputPage{ti: *ti, submit: 77}
	err = host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Width: 470, Height: 250}, tiv)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		tiv.ti.Edit.RequestFocus()
		w.Invalidate()
		if h == 0 || w.Snapshot() == nil || tiv.err != nil {
			t.Fatalf("tag input frame: %v", tiv.err)
		}
		edit := win32.Focus()
		if edit == 0 || edit == h {
			t.Fatal("tag input edit did not receive focus")
		}
		saved := tiv.ti.Tags
		for _, tags := range [][]string{nil, {"A"}, {"A", strings.Repeat("标签", 100)}} {
			tiv.ti.Tags = tags
			w.Invalidate()
			if w.Snapshot() == nil || tiv.err != nil {
				t.Fatalf("tag layout: %v", tiv.err)
			}
			bounds := win32.Bounds(edit)
			left := win32.ClientPoint(h, gfx.Point{X: bounds.Left, Y: bounds.Top}).X
			if left != tiv.wantLeft || bounds.Right <= bounds.Left {
				t.Fatalf("%d tags: edit left=%d want=%d width=%d", len(tags), left, tiv.wantLeft, bounds.Right-bounds.Left)
			}
		}
		tiv.ti.Tags = saved
		w.Invalidate()
		w.Snapshot()
		win32.SetText(edit, "  delta  ")
		win32.Send(edit, 0x100, 13, 0)
		w.Snapshot()
		if !slices.Equal(tiv.ti.Tags, []string{"alpha", "beta", "gamma", "delta"}) || tiv.ti.Edit.Value != "" {
			t.Fatalf("Enter commit: %v value=%q", tiv.ti.Tags, tiv.ti.Edit.Value)
		}
		win32.SetText(edit, "delta")
		win32.Send(edit, 0x100, 13, 0)
		w.Snapshot()
		if !slices.Equal(tiv.ti.Tags, []string{"alpha", "beta", "gamma", "delta"}) || tiv.ti.Edit.Value != "delta" {
			t.Fatal("duplicate or over-limit tag was added")
		}
		win32.SetText(edit, "epsilon")
		win32.Send(edit, 0x100, 13, 0)
		w.Snapshot()
		if !slices.Equal(tiv.ti.Tags, []string{"alpha", "beta", "gamma", "delta"}) || tiv.ti.Edit.Value != "epsilon" {
			t.Fatal("over-limit tag was added")
		}
		win32.SetText(edit, "")
		w.Snapshot()
		pt := uintptr(tiv.firstChip.X) | uintptr(tiv.firstChip.Y)<<16
		win32.Send(h, 0x201, 0, pt)
		win32.Send(h, 0x202, 0, pt)
		w.Snapshot()
		if !slices.Equal(tiv.ti.Tags, []string{"beta", "gamma", "delta"}) {
			t.Fatalf("chip remove: %v", tiv.ti.Tags)
		}
		if len(tiv.got) == 0 || tiv.got[len(tiv.got)-1] != tagCommand(tiv.ti.lastID, "alpha") {
			t.Fatal("chip did not hit its stable command")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
