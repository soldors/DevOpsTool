package widget

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// Field describes one entry in a view-owned form. Validate receives the
// original committed value, without trimming. Err is replaced on every pass.
type Field struct {
	Edit     *host.Edit
	Required bool
	Validate func(string) error
	Err      error
}

// ValidateForm checks every field in order and requests focus for the first
// failing edit on its next frame. Optional blank values skip custom checks.
func ValidateForm(fields []Field) bool {
	ok := true
	for i := range fields {
		f := &fields[i]
		f.Err = nil
		switch {
		case f.Edit == nil:
			f.Err = errors.New("winui: missing form edit")
		case strings.TrimSpace(f.Edit.Value) == "":
			if f.Required {
				f.Err = errors.New("此项必填")
			}
		case f.Validate != nil:
			f.Err = f.Validate(f.Edit.Value)
		}
		if f.Err != nil && ok {
			if f.Edit != nil {
				f.Edit.RequestFocus()
			}
			ok = false
		}
	}
	return ok
}

// NumberRange checks a finite decimal number against inclusive bounds.
func NumberRange(min, max float64) func(string) error {
	return func(value string) error {
		s := strings.TrimSpace(value)
		n, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || strings.ContainsAny(s, "_xX") {
			return errors.New("请输入有效数字")
		}
		if !(min <= n && n <= max) {
			return fmt.Errorf("请输入 %g 至 %g 之间的数字", min, max)
		}
		return nil
	}
}

// NumberEdit is a signed integer input with bounded step buttons. The
// native EDIT may hold incomplete text while composing. Use Validate on
// submission. A zero Step means one.
type NumberEdit struct {
	Edit           host.Edit
	Min, Max, Step int64
}

func (n *NumberEdit) Validate(value string) error {
	x, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || x < n.Min || x > n.Max {
		return fmt.Errorf("请输入 %d 至 %d 之间的整数", n.Min, n.Max)
	}
	return nil
}

// Adjust changes a valid value by one step, saturating at the bounds.
func (n *NumberEdit) Adjust(increase bool) bool {
	if n.Edit.ReadOnly || n.Step < 0 || n.Validate(n.Edit.Value) != nil {
		return false
	}
	x, _ := strconv.ParseInt(strings.TrimSpace(n.Edit.Value), 10, 64)
	step := max(int64(1), n.Step)
	// Unsigned distances also cover ranges spanning MinInt64 to MaxInt64.
	if increase {
		x += int64(min(uint64(step), uint64(n.Max)-uint64(x)))
	} else {
		x -= int64(min(uint64(step), uint64(x)-uint64(n.Min)))
	}
	next := strconv.FormatInt(x, 10)
	if n.Edit.Value == next {
		return false
	}
	n.Edit.Value = next
	return true
}

// Draw binds the two buttons to distinct commands. Call Adjust in Activate.
func (n *NumberEdit) Draw(f *host.Frame, id host.WidgetID, dec, inc host.CommandID, b gfx.Rect) error {
	if n.Min > n.Max || n.Step < 0 || n.Edit.Multiline || n.Edit.Password || inc == 0 || dec == 0 || inc == dec {
		return errors.New("winui: invalid number field")
	}
	edit := b
	width, gap := f.Px(28), f.Px(4)
	if b.Right-b.Left >= 2*(width+gap)+f.Px(52) {
		edit.Right -= 2 * (width + gap)
	}
	if _, err := TextField(f, id, &n.Edit, edit); err != nil {
		return err
	}
	if b.Right == edit.Right {
		return nil
	}
	x, err := strconv.ParseInt(strings.TrimSpace(n.Edit.Value), 10, 64)
	for i, label := range []string{"−", "+"} {
		style := Style(0)
		cmd := dec
		if i == 1 {
			cmd = inc
		}
		if n.Edit.ReadOnly || err != nil || x < n.Min || x > n.Max || i == 0 && x == n.Min || i == 1 && x == n.Max {
			style = Disabled
		}
		l := edit.Right + gap + int32(i)*(width+gap)
		Button(f, host.HashID(id, uint64(i+1)), cmd, rect(l, b.Top, l+width, b.Bottom), label, style)
	}
	return nil
}

func intersectField(a, b gfx.Rect) gfx.Rect {
	return rect(max(a.Left, b.Left), max(a.Top, b.Top), min(a.Right, b.Right), min(a.Bottom, b.Bottom))
}

// ComboBox combines a single-line query with an explicit dropdown. Keep
// one instance per widget. Selection commands belong to the caller.
type ComboBox struct {
	Query  host.Edit
	anchor host.WidgetID
	chosen host.CommandID
}

// Draw binds both Enter and the dropdown button to cmd. Call Open from
// Activate for this command and Choose for a menu selection.
func (b *ComboBox) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, box, viewport gfx.Rect) error {
	b.anchor = 0
	if b.Query.Multiline || b.Query.Password {
		return errors.New("winui: combo box requires unmasked single-line text")
	}
	b.Query.Submit = cmd
	button := box
	button.Left = max(box.Left, box.Right-f.Px(34))
	box.Right = button.Left - f.Px(4)
	if _, err := textField(f, host.HashID(id, 1), &b.Query, box, viewport); err != nil {
		return err
	}
	button = intersectField(button, viewport)
	if button.Right <= button.Left || button.Bottom <= button.Top {
		return nil
	}
	b.anchor = id
	style := Style(0)
	if button.Bottom-button.Top >= f.Px(14) {
		style = Dropdown
	}
	Button(f, id, cmd, button, "", style)
	return nil
}

func (b *ComboBox) matches(items []MenuItem) []MenuItem {
	q := strings.ToLower(strings.TrimSpace(b.Query.Value))
	if q == "" || b.Query.ReadOnly {
		return items
	}
	var matches []MenuItem
	for _, item := range items {
		if b.chosen != 0 && item.Command == b.chosen && item.Label == b.Query.Value {
			return items
		}
		if strings.Contains(strings.ToLower(item.Label), q) {
			matches = append(matches, item)
		}
	}
	return matches
}

// Open snapshots matching labels (case-insensitive substring). A blank,
// read-only or unchanged chosen value shows every item. Returns false if
// no enabled match exists or the menu cannot be opened.
func (b *ComboBox) Open(w *host.Window, items []MenuItem) bool {
	results := b.matches(items)
	for _, item := range results {
		if !item.Disabled && item.Command != 0 {
			return OpenMenu(w, b.anchor, results)
		}
	}
	return false
}

// Choose copies an enabled item's label to Query and requests edit focus.
func (b *ComboBox) Choose(items []MenuItem, cmd host.CommandID) bool {
	for _, item := range items {
		if cmd != 0 && item.Command == cmd && !item.Disabled {
			b.Query.Value = item.Label
			b.chosen = cmd
			b.Query.RequestFocus()
			return true
		}
	}
	return false
}
