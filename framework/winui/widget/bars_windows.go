package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"slices"
)

// PageTab has distinct selection and close commands. Zero Close pins a page.
type PageTab struct {
	Command, Close host.CommandID
	Label          string
}

// TabBar owns its Pages slice. Use unique, stable commands for all actions,
// including the back/forward pair. Active is the selected page command.
type TabBar struct {
	Pages                      []PageTab
	Active                     host.CommandID
	first, visible             int
	previous, next, lastActive host.CommandID
}

func (b *TabBar) viewport(width, unit, arrow int32) (int, int) {
	n := len(b.Pages)
	if n == 0 || width <= 0 {
		b.first, b.visible = 0, 0
		return 0, 0
	}
	at := 0
	for i, p := range b.Pages {
		if p.Command == b.Active {
			at = i
			break
		}
	}
	b.Active = b.Pages[at].Command
	count := min(n, max(1, int(width/max(1, unit))))
	if count < n {
		count = max(1, int((width-2*arrow)/max(1, unit)))
	}
	if b.lastActive != b.Active || b.visible != count {
		b.first = max(at-count+1, min(at, b.first))
	}
	b.first = max(0, min(b.first, n-count))
	b.lastActive, b.visible = b.Active, count
	return b.first, b.first + count
}

// Handle performs an action after the host matches a press to its release.
// On closing the active page prefer its right neighbor, then the left.
func (b *TabBar) Handle(cmd host.CommandID) bool {
	if cmd == 0 {
		return false
	}
	switch cmd {
	case b.previous:
		b.first = max(0, b.first-1)
		return true
	case b.next:
		b.first = max(0, min(len(b.Pages)-b.visible, b.first+1))
		return true
	}
	for i, p := range b.Pages {
		if cmd == p.Command {
			b.Active = cmd
			return true
		}
		if cmd != p.Close {
			continue
		}
		b.Pages = slices.Delete(b.Pages, i, i+1)
		if i < b.first {
			b.first--
		}
		if b.Active == p.Command {
			b.Active = 0
			if n := len(b.Pages); n > 0 {
				b.Active = b.Pages[min(i, n-1)].Command
			}
		}
		return true
	}
	return false
}

func (b *TabBar) Draw(f *host.Frame, id host.WidgetID, r gfx.Rect, previous, next host.CommandID) {
	b.previous, b.next = previous, next
	width := r.Right - r.Left
	if len(b.Pages) == 0 {
		b.Active, b.lastActive, b.first, b.visible = 0, 0, 0, 0
		return
	}
	if width <= 0 || r.Bottom <= r.Top {
		return
	}
	arrow := min(f.Px(30), width/4)
	start, end := b.viewport(width, f.Px(116), arrow)
	button := func(c host.CommandID) host.WidgetID { return host.HashID(id, uint64(c)) }
	if end-start < len(b.Pages) {
		style := func(block bool) Style {
			if block {
				return Disabled
			}
			return 0
		}
		Button(f, button(previous), previous, rect(r.Left, r.Top, r.Left+arrow, r.Bottom), "‹", style(start == 0))
		Button(f, button(next), next, rect(r.Right-arrow, r.Top, r.Right, r.Bottom), "›", style(end == len(b.Pages)))
		r.Left += arrow
		r.Right -= arrow
	}
	cell := min(f.Px(190), (r.Right-r.Left)/int32(end-start))
	gap := min(cell/6, f.Px(5))
	for _, p := range b.Pages[start:end] {
		tab := rect(r.Left+gap/2, r.Top, r.Left+cell-gap/2, r.Bottom)
		r.Left += cell
		if tab.Right <= tab.Left {
			continue
		}
		body := tab
		if p.Close != 0 {
			body.Right -= min(f.Px(30), (tab.Right-tab.Left)/3)
		}
		st := f.Hit(button(p.Command), p.Command, body)
		c := f.Theme
		edge, fill, ink := c.Border, c.CardSurface, c.Text
		if b.Active == p.Command || st.Hovered || st.Focused {
			fill, edge, ink = c.AccentSoft, c.CardHoverBorder, c.AccentText
		}
		if st.Focused {
			edge = c.Accent
		}
		if st.Pressed {
			fill = c.Pressed
		}
		Panel(f, tab, f.Px(6), edge, fill)
		label := body
		label.Left += f.Px(7)
		label.Right -= f.Px(4)
		if label.Right > label.Left {
			f.Text(label, gfx.FontBody, ink, p.Label, gfx.AlignCenter)
		}
		if p.Close != 0 && body.Right < tab.Right {
			closeBox := rect(body.Right, r.Top, tab.Right, r.Bottom)
			closeState := f.Hit(button(p.Close), p.Close, closeBox)
			color := c.Muted
			if closeState.Hovered || closeState.Focused || closeState.Pressed {
				color = c.Danger
				rounded(f, inset(closeBox, f.Px(3)), f.Px(4), c.DangerBg)
			}
			f.Text(closeBox, gfx.FontBody, color, "×", gfx.AlignCenter)
		}
	}
}

// Tool represents a simple command. Width is logical; zero measures Label.
type Tool struct {
	Command host.CommandID
	Label   string
	Width   int32
	Style   Style
}

// Toolbar keeps a snapshot of the hidden commands from its latest frame.
type Toolbar struct {
	more   host.WidgetID
	hidden []MenuItem
	widths []int32
}

func (b *Toolbar) Draw(f *host.Frame, id host.WidgetID, r gfx.Rect, more host.CommandID, items []Tool) {
	clear(b.hidden)
	b.hidden = b.hidden[:0]
	b.widths = b.widths[:0]
	b.more = 0
	if len(items) == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	gap := f.Px(6)
	var total int64
	for i, item := range items {
		width := measure(f, item.Width)
		if width == 0 {
			role := gfx.FontBody
			if item.Style&Primary != 0 {
				role = gfx.FontBodyBold
			}
			width, _ = f.Fonts.Font(role).MeasureText(f.DC, item.Label)
			width += f.Px(26)
		}
		b.widths = append(b.widths, width)
		if i > 0 {
			total += int64(gap)
		}
		total += int64(width)
	}
	end := r.Right
	overflow := total > int64(end-r.Left)
	if overflow {
		end -= min(r.Right-r.Left, f.Px(80)+gap)
	}
	for i, item := range items {
		if len(b.hidden) > 0 || b.widths[i] > end-r.Left {
			b.hidden = append(b.hidden, MenuItem{Command: item.Command, Label: item.Label, Checked: item.Style&Selected != 0, Disabled: item.Style&Disabled != 0})
			continue
		}
		box := rect(r.Left, r.Top, r.Left+b.widths[i], r.Bottom)
		Button(f, host.HashID(id, uint64(item.Command)), item.Command, box, item.Label, item.Style)
		r.Left = box.Right + gap
	}
	if overflow {
		b.more = host.HashID(id, uint64(more))
		r.Left = max(r.Left, r.Right-f.Px(80))
		Button(f, b.more, more, r, "更多", Dropdown)
	}
}

// OpenMore displays the overflow list after the more command is activated.
func (b *Toolbar) OpenMore(w *host.Window) bool { return b.more != 0 && OpenMenu(w, b.more, b.hidden) }
