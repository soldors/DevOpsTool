package widget

import (
	"errors"
	"fmt"
	"hash/fnv"
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// TagChip describes one removable chip shown by a multi-value field.
type TagChip struct {
	Label   string
	Text    string // legacy-friendly alias for Label
	Command host.CommandID
}

func (c TagChip) label() string {
	if c.Label != "" {
		return c.Label
	}
	return c.Text
}

func tagHash(text string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(text))
	v := h.Sum64()
	if v == 0 {
		return 1
	}
	return v
}

func tagCommand(scope host.WidgetID, text string) host.CommandID {
	v := uint32(host.HashID(scope, tagHash(text)))
	if v == 0 {
		v = 1
	}
	return host.CommandID(v)
}

func tagChipWidth(f *host.Frame, label string) int32 {
	w, _ := f.Fonts.Font(gfx.FontSub).MeasureText(f.DC, label)
	return w + f.Px(7) + f.Px(14) + f.Px(7)
}

func paintTagChip(f *host.Frame, r gfx.Rect, label string, st host.State) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	c, px := f.Theme, f.Px
	fill, edge, ink := c.AccentSoft, c.Accent, c.AccentText
	if st.Hovered || st.Focused {
		edge = c.AccentHover
	}
	if st.Pressed {
		fill, edge = c.Pressed, c.AccentPressed
	}
	Panel(f, r, (r.Bottom-r.Top)/2, edge, fill)
	f.Text(rect(r.Left+px(7), r.Top, r.Right-px(14), r.Bottom), gfx.FontSub, ink, label, gfx.AlignLeft)
	x, y := r.Right-px(10), (r.Top+r.Bottom)/2
	d := min(px(4), max(2, (r.Bottom-r.Top)/4))
	f.Raster.Glyph(f.DC, rect(x-d, y-d, x+d, y+d), gfx.GlyphClose, ink)
}

func fitTagChips(f *host.Frame, widths []int32, gap, avail int32) int {
	n := len(widths)
	prefix := make([]int32, n+1)
	for i, w := range widths {
		prefix[i+1] = prefix[i] + w + gap
	}
	for k := n; k >= 0; k-- {
		need := prefix[k]
		if k > 0 {
			need -= gap
		}
		if k < n {
			ow, _ := f.Fonts.Font(gfx.FontSub).MeasureText(f.DC, fmt.Sprintf("+%d", n-k))
			need += ow
			if k > 0 {
				need += gap
			}
		}
		if need <= avail {
			return k
		}
	}
	return 0
}

// MultiSelect keeps selectable menu items and paints checked entries as
// removable chips. Use Draw in the view, Open from Activate for the trigger
// command, and Toggle for a menu item or chip command.
type MultiSelect struct {
	Items       []MenuItem
	Placeholder string
	Disabled    bool
	anchor      host.WidgetID
}

// Selected returns checked command ids in item order.
func (m *MultiSelect) Selected() []host.CommandID {
	if m == nil {
		return nil
	}
	var out []host.CommandID
	for _, item := range m.Items {
		if item.Checked {
			out = append(out, item.Command)
		}
	}
	return out
}

// Toggle flips one enabled item and reports whether it changed.
func (m *MultiSelect) Toggle(cmd host.CommandID) bool {
	if m == nil || m.Disabled || cmd == 0 {
		return false
	}
	for i := range m.Items {
		if m.Items[i].Command == cmd && !m.Items[i].Disabled {
			m.Items[i].Checked = !m.Items[i].Checked
			return true
		}
	}
	return false
}

// Open opens the checked menu for the last drawn trigger.
func (m *MultiSelect) Open(w *host.Window) bool {
	if m == nil || w == nil || m.Disabled || m.anchor == 0 {
		return false
	}
	items := append([]MenuItem(nil), m.Items...)
	any := false
	for _, it := range items {
		if it.Command != 0 && !it.Disabled {
			any = true
			break
		}
	}
	if !any {
		return false
	}
	return OpenMenu(w, m.anchor, items)
}

func (m *MultiSelect) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect) host.State {
	if m == nil || f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return host.State{}
	}
	c, px := f.Theme, f.Px
	m.anchor = 0
	var st host.State
	if !m.Disabled && cmd != 0 {
		st = f.Hit(id, cmd, r)
		f.Cursor(r, host.CursorHand)
		m.anchor = id
	}
	edge := c.Border
	if st.Hovered || st.Focused {
		edge = c.Accent
	}
	if st.Pressed {
		edge = c.AccentPressed
	}
	Panel(f, r, px(7), edge, c.Search)

	// Trailing dropdown chevron and the chip area before it.
	chevron := px(22)
	x0 := r.Left + px(6)
	avail := max(0, r.Right-chevron-x0)
	var selected []MenuItem
	for _, it := range m.Items {
		if it.Checked {
			selected = append(selected, it)
		}
	}
	if len(selected) == 0 {
		placeholder := m.Placeholder
		if placeholder == "" {
			placeholder = "请选择"
		}
		f.Text(rect(x0, r.Top, r.Right-chevron, r.Bottom), gfx.FontSub, c.Muted, placeholder, gfx.AlignLeft)
	} else {
		widths := make([]int32, len(selected))
		for i, it := range selected {
			widths[i] = tagChipWidth(f, it.Label)
		}
		gap := px(4)
		k := fitTagChips(f, widths, gap, avail)
		chipTop := r.Top + px(4)
		chipBottom := r.Bottom - px(4)
		if chipBottom <= chipTop {
			chipBottom = r.Bottom
			chipTop = r.Top
		}
		x := x0
		for i := 0; i < k; i++ {
			it := selected[i]
			cr := rect(x, chipTop, x+widths[i], chipBottom)
			var chipState host.State
			if it.Command != 0 && !m.Disabled && !it.Disabled {
				chipState = f.Hit(host.HashID(id, uint64(it.Command)), it.Command, cr)
				f.Cursor(cr, host.CursorHand)
			}
			paintTagChip(f, cr, it.Label, chipState)
			x += widths[i] + gap
		}
		if k < len(selected) {
			label := fmt.Sprintf("+%d", len(selected)-k)
			w, _ := f.Fonts.Font(gfx.FontSub).MeasureText(f.DC, label)
			if x+w <= r.Right-chevron {
				f.Text(rect(x, r.Top, x+w, r.Bottom), gfx.FontSub, c.Muted, label, gfx.AlignLeft)
			}
		}
	}
	x, mid := r.Right-px(14), (r.Top+r.Bottom)/2
	d := min(px(6), max(2, (r.Bottom-r.Top)/4))
	f.Raster.Glyph(f.DC, rect(x-d, mid-d, x+d, mid+d), gfx.GlyphChevronDown, c.Muted)
	return st
}

// TagInput is a one-line tag editor with a native inline edit at its end.
type TagInput struct {
	Tags    []string
	Edit    host.Edit
	MaxTags int
	lastID  host.WidgetID
}

// Add trims and appends a unique tag subject to MaxTags.
func (t *TagInput) Add(text string) bool {
	if t == nil {
		return false
	}
	s := strings.TrimSpace(text)
	if s == "" || (t.MaxTags > 0 && len(t.Tags) >= t.MaxTags) {
		return false
	}
	for _, existing := range t.Tags {
		if strings.TrimSpace(existing) == s {
			return false
		}
	}
	t.Tags = append(t.Tags, s)
	return true
}

// Commit consumes the inline edit on Enter. Invalid or duplicate text stays
// in the edit so the user can correct it.
func (t *TagInput) Commit() bool {
	if t == nil || !t.Add(t.Edit.Value) {
		return false
	}
	t.Edit.Value = ""
	return true
}

// Remove removes the tag identified by a chip command. It returns whether a
// tag was removed.
func (t *TagInput) Remove(cmd host.CommandID) bool {
	if t == nil || cmd == 0 || t.lastID == 0 {
		return false
	}
	for i, tag := range t.Tags {
		if tagCommand(t.lastID, tag) == cmd {
			t.Tags = append(t.Tags[:i], t.Tags[i+1:]...)
			return true
		}
	}
	return false
}

// Draw paints the tag chips, inline edit and removal hits. submitCmd is
// assigned to Edit.Submit; in Activate call Commit when it is received.
func (t *TagInput) Draw(f *host.Frame, id host.WidgetID, submitCmd host.CommandID, r, viewport gfx.Rect) error {
	if t == nil {
		return errors.New("winui: missing tag input")
	}
	if f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return nil
	}
	if id == 0 {
		return errors.New("winui: tag input requires a widget id")
	}
	t.lastID = id
	c, px := f.Theme, f.Px
	t.Edit.Submit = submitCmd
	x0 := r.Left + px(6)
	y0, y1 := r.Top+px(4), r.Bottom-px(4)
	if y1 <= y0 {
		y0, y1 = r.Top, r.Bottom
	}
	gap := px(4)
	widths := make([]int32, len(t.Tags))
	for i, tag := range t.Tags {
		widths[i] = tagChipWidth(f, tag)
	}
	editW := min(px(140), max(px(70), (r.Right-r.Left)/3))
	avail := max(0, r.Right-px(8)-editW-gap-x0)
	k := fitTagChips(f, widths, gap, avail)
	x := x0
	for i := 0; i < k; i++ {
		x += widths[i] + gap
	}
	editLeft := max(x, r.Right-editW-px(4))
	if editLeft >= r.Right-px(8) {
		editLeft = max(x0, r.Right-px(8)-px(36))
	}
	_, line := f.Fonts.Font(gfx.FontBody).MeasureText(f.DC, "输入")
	top := (r.Top + r.Bottom - line) / 2
	editBox := rect(editLeft, top, r.Right-px(8), top+line)
	clip := intersectField(inset(r, 1), viewport)
	st, err := f.Edit(host.HashID(id, 1), &t.Edit, editBox, clip)
	edge := c.Border
	if st.Focused {
		edge = c.Accent
	}
	if err != nil {
		edge = c.Danger
	}
	Panel(f, intersectField(r, viewport), px(7), edge, c.Search)

	x = x0
	for i := 0; i < k; i++ {
		tag := t.Tags[i]
		cr := rect(x, y0, x+widths[i], y1)
		cmd := tagCommand(id, tag)
		st := f.Hit(host.HashID(id, tagHash(tag)), cmd, cr)
		f.Cursor(cr, host.CursorHand)
		paintTagChip(f, cr, tag, st)
		x += widths[i] + gap
	}
	if k < len(t.Tags) {
		label := fmt.Sprintf("+%d", len(t.Tags)-k)
		w, _ := f.Fonts.Font(gfx.FontSub).MeasureText(f.DC, label)
		if x+w <= r.Right-px(8)-editW {
			f.Text(rect(x, r.Top, x+w, r.Bottom), gfx.FontSub, c.Muted, label, gfx.AlignLeft)
		}
	}
	return err
}
