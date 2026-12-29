package widget

import (
	"errors"
	"math"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
)

func TestNumberEdit(t *testing.T) {
	n := NumberEdit{Min: math.MinInt64, Max: math.MaxInt64, Step: 10}
	n.Edit.Value = "9223372036854775806"
	if !n.Adjust(true) || n.Edit.Value != "9223372036854775807" || n.Adjust(true) {
		t.Fatal(n.Edit.Value)
	}
	n.Edit.Value = "-9223372036854775807"
	if !n.Adjust(false) || n.Edit.Value != "-9223372036854775808" || n.Adjust(false) {
		t.Fatal(n.Edit.Value)
	}
	n.Min, n.Max, n.Step = 0, 5, 0
	for _, s := range []string{"", "-1", "6", "0.3", "1e0", "一"} {
		n.Edit.Value = s
		if n.Validate(s) == nil || n.Adjust(true) || n.Edit.Value != s {
			t.Fatal(s)
		}
	}
	n.Edit.Value = "1"
	if !n.Adjust(false) || n.Edit.Value != "0" {
		t.Fatal(n.Edit.Value)
	}
	n.Edit.ReadOnly = true
	if n.Adjust(true) {
		t.Fatal("changed read-only field")
	}
}

func TestFormValidation(t *testing.T) {
	check := NumberRange(-1, 2)
	for _, s := range []string{"NaN", "Inf", "-Inf", "3", "-1.01", "1_0", "0x1p0", "abc", ""} {
		if check(s) == nil {
			t.Fatalf("accepted %q", s)
		}
	}
	for _, s := range []string{"-1", "2", "1.5", " 1E-1 "} {
		if check(s) != nil {
			t.Fatalf("rejected %q", s)
		}
	}
	name := host.Edit{Value: " "}
	number := host.Edit{Value: "3"}
	customErr := errors.New("custom")
	fields := []Field{
		{Edit: &name, Required: true, Validate: func(v string) error {
			if v != " ok " {
				return customErr
			}
			return nil
		}},
		{Edit: &number, Validate: check},
	}
	if ValidateForm(fields) || fields[0].Err == nil || fields[1].Err == nil {
		t.Fatal(fields)
	}
	name.Value = "ok"
	number.Value = ""
	if ValidateForm(fields) || fields[0].Err != customErr || fields[1].Err != nil {
		t.Fatal(fields)
	}
	name.Value = " ok "
	if !ValidateForm(fields) || fields[0].Err != nil || ValidateForm([]Field{{}}) {
		t.Fatal(fields)
	}
}

type comboPage struct {
	combo          ComboBox
	memo           host.Edit
	menu           []MenuItem
	opened, chosen bool
	err            error
}

func (v *comboPage) Draw(f *host.Frame) {
	v.err = v.combo.Draw(f, f.ID(1), 1, rect(f.Px(10), f.Px(50), f.Px(250), f.Px(84)), f.Bounds)
	if v.err == nil {
		_, v.err = TextField(f, f.ID(2), &v.memo, rect(f.Px(10), f.Px(105), f.Px(250), f.Px(220)))
	}
}
func (v *comboPage) Activate(w *host.Window, id host.WidgetID, cmd host.CommandID) {
	if cmd == 1 {
		v.opened = v.combo.Open(w, v.menu)
	} else {
		v.chosen = v.combo.Choose(v.menu, cmd)
	}
}

func TestComboBox(t *testing.T) {
	err := host.Run(func(a *host.App) error {
		v := &comboPage{menu: []MenuItem{{Command: 2, Label: "Alpha"}, {Command: 3, Label: "中文ABC", Disabled: true}, {Command: 4, Label: "中文abc"}}, memo: host.Edit{Multiline: true}}
		w, err := a.Open(host.Options{Width: 360, Height: 280}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		if ValidateForm([]Field{{Edit: &v.combo.Query, Required: true}, {Edit: &v.memo, Required: true}}) {
			t.Fatal("empty form")
		}
		w.Invalidate()
		if w.Snapshot() == nil || v.err != nil {
			t.Fatal(v.err)
		}
		edit := win32.Focus()
		if edit == 0 || edit == h || win32.Send(edit, 0xba, 0, 0) != 1 {
			t.Fatal("missing focus")
		}
		win32.SetText(edit, " 中文Ab ")
		win32.Send(edit, 0x100, 13, 0)
		if w.Snapshot() == nil || !v.opened || v.err != nil {
			t.Fatal("menu", v.err)
		}
		win32.Send(h, 0x100, 13, 0)
		if w.Snapshot() == nil || !v.chosen || v.combo.Query.Value != "中文abc" || win32.Focus() != edit {
			t.Fatal("selection or focus", v.combo.Query.Value)
		}
		if v.combo.Choose(v.menu, 3) || v.combo.Choose(v.menu, 0) {
			t.Fatal("chose disabled item")
		}
		if len(v.combo.matches(v.menu)) != len(v.menu) {
			t.Fatal("reopened menu should allow a different choice")
		}
		v.combo.Query.Value = "absent"
		if v.combo.Open(w, v.menu) {
			t.Fatal("opened empty results")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type comboToastPage struct {
	combo    ComboBox
	feedback Feedback
	button   gfx.Point
	err      error
}

func (v *comboToastPage) Draw(f *host.Frame) {
	b := rect(f.Px(10), f.Px(50), f.Px(310), f.Px(86))
	v.button = gfx.Point{X: b.Right - f.Px(17), Y: (b.Top + b.Bottom) / 2}
	v.err = v.combo.Draw(f, f.ID(1), 1, b, f.Bounds)
	v.feedback.Draw(f)
}

func (v *comboToastPage) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	if cmd == 1 && !v.combo.Open(w, []MenuItem{{Command: 2, Label: "杭州"}}) {
		v.feedback.Toast(w, "未找到匹配项", true)
	}
}

func TestComboBoxFocusedEditToastFirstPaint(t *testing.T) {
	err := host.Run(func(a *host.App) error {
		v := &comboToastPage{}
		v.combo.Query.RequestFocus()
		w, err := a.Open(host.Options{Width: 380, Height: 260}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		h := win32.Active()
		edits := scrollEditHandles(h)
		if v.err != nil || len(edits) != 1 || win32.Focus() != edits[0] {
			t.Fatal("expected a focused native edit", v.err)
		}
		for _, r := range "231" {
			win32.Send(edits[0], 0x102, uintptr(r), 0)
		}
		win32.Update(h)
		if v.combo.Query.Value != "231" {
			t.Fatal(v.combo.Query.Value)
		}
		point := uintptr(v.button.X) | uintptr(v.button.Y)<<16
		win32.Send(h, 0x201, 1, point)
		win32.Update(h)
		win32.Send(h, 0x202, 0, point)
		// Snapshot only drains pending paint. No mouse move, page change or
		// additional invalidation should be required after release.
		img := w.Snapshot()
		if img == nil || v.feedback.message == "" {
			t.Fatal("absent no-match notification")
		}
		p := img.RGBAAt(img.Bounds().Dx()/2, img.Bounds().Dy()-int(19*w.DPI()/96))
		if got := gfx.RGB(p.R, p.G, p.B); got != gfx.DefaultTheme(false).DangerBg {
			t.Fatalf("missing first-frame toast: %x", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
