package widget

import (
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

type CommandItem struct {
	Command  host.CommandID
	Title    string
	Category string
	Shortcut string
}

type CommandPalette struct {
	Open      bool
	Search    host.Edit
	selected  int
	scroll    ScrollView
	filtered  []CommandItem
	lastQuery string
	rowH      int32
}

func isSubsequence(needle, hay string) bool {
	if needle == "" {
		return true
	}
	i := 0
	for j := 0; j < len(hay) && i < len(needle); j++ {
		if hay[j] == needle[i] {
			i++
		}
	}
	return i == len(needle)
}

func commandMatches(it CommandItem, query string) bool {
	if query == "" {
		return true
	}
	title, category := strings.ToLower(it.Title), strings.ToLower(it.Category)
	if strings.Contains(title, query) || strings.Contains(category, query) {
		return true
	}
	return isSubsequence(query, title) || isSubsequence(query, category)
}

func filterCommands(items []CommandItem, query string) []CommandItem {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]CommandItem, 0, len(items))
	for _, it := range items {
		if commandMatches(it, q) {
			out = append(out, it)
		}
	}
	return out
}

func (p *CommandPalette) ScrollCommand(id host.WidgetID) host.CommandID {
	return host.CommandID(host.HashID(id, 7101))
}

func (p *CommandPalette) Wheel(pt gfx.Point, delta int) bool {
	return p != nil && p.scroll.Wheel(pt, delta, 0)
}

func (p *CommandPalette) Drag(y int32, start bool) bool {
	return p != nil && p.scroll.Drag(y, start)
}

// Show opens the palette with a clean search and requests native edit focus.
func (p *CommandPalette) Show() {
	if p == nil {
		return
	}
	p.Open = true
	p.Search.Value = ""
	p.selected = 0
	p.scroll.Offset = 0
	p.filtered = nil
	p.lastQuery = ""
	p.Search.RequestFocus()
}

func (p *CommandPalette) Close() {
	if p == nil {
		return
	}
	p.Open = false
	p.selected = 0
	p.scroll.Offset = 0
}

// SelectedItem returns the currently highlighted filtered command.
func (p *CommandPalette) SelectedItem() (CommandItem, bool) {
	if p == nil || p.selected < 0 || p.selected >= len(p.filtered) {
		return CommandItem{}, false
	}
	return p.filtered[p.selected], true
}

// Submit returns the highlighted item and closes the palette. Call it from
// Activate for the command bound to Search.Submit.
func (p *CommandPalette) Submit() (CommandItem, bool) {
	it, ok := p.SelectedItem()
	p.Close()
	return it, ok
}

func (p *CommandPalette) Move(delta int) bool {
	if p == nil || len(p.filtered) == 0 {
		return false
	}
	n := len(p.filtered)
	p.selected = ((p.selected+delta)%n + n) % n
	p.scroll.EnsureVisible(int32(p.selected)*p.rowH, int32(p.selected+1)*p.rowH)
	return true
}

// HandleKey handles KeyView arrow movement plus Escape/Enter fallback. The
// returned command is nonzero when Enter chose an item; the palette closes.
// A focused native Edit also delivers Enter via Search.Submit (call Submit).
func (p *CommandPalette) HandleKey(ev host.KeyEvent) (host.CommandID, bool) {
	if p == nil || !p.Open {
		return 0, false
	}
	switch ev.Key {
	case 38:
		p.Move(-1)
		return 0, true
	case 40:
		p.Move(1)
		return 0, true
	case 27:
		p.Close()
		return 0, true
	case 13:
		it, ok := p.Submit()
		if ok {
			return it.Command, true
		}
		return 0, true
	}
	return 0, false
}

// Draw is the top-layer client palette. Call it last in View.Draw; the
// backdrop blocks and cancels underneath. submitCmd/cancelCmd are assigned
// to Search.Submit/Search.Cancel for the native edit.
func (p *CommandPalette) Draw(f *host.Frame, id host.WidgetID, submitCmd, cancelCmd host.CommandID, r gfx.Rect, items []CommandItem) {
	if p == nil || f == nil || !p.Open || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	c, px := f.Theme, f.Px
	mask := c.Text
	if c.IsDark() {
		mask = c.WorkspaceSurface
	}
	f.FillAlpha(r, mask, 96)
	if cancelCmd != 0 {
		f.Hit(host.HashID(id, 2001), cancelCmd, r)
	}
	cw := min(px(640), max(px(260), r.Right-r.Left-px(32)))
	ch := min(px(440), max(px(180), r.Bottom-r.Top-px(64)))
	card := rect((r.Left+r.Right)/2-cw/2, r.Top+px(42), (r.Left+r.Right)/2+cw/2, r.Top+px(42)+ch)
	if card.Bottom > r.Bottom {
		card.Top = max(r.Top, r.Bottom-ch)
		card.Bottom = card.Top + ch
	}
	blockCmd := host.CommandID(host.HashID(id, 2002))
	if blockCmd == 0 {
		blockCmd = 1
	}
	f.Hit(host.HashID(id, 2002), blockCmd, card)
	Panel(f, card, px(10), c.BorderStrong, c.Panel)
	if p.Search.Placeholder == "" {
		p.Search.Placeholder = "搜索命令…"
	}
	p.Search.Submit, p.Search.Cancel = submitCmd, cancelCmd
	p.Search.Navigate = true
	sr := rect(card.Left+px(16), card.Top+px(14), card.Right-px(16), card.Top+px(48))
	TextFieldIn(f, host.HashID(id, 2003), &p.Search, sr, r)

	q := p.Search.Value
	if q != p.lastQuery {
		p.lastQuery = q
		p.selected = 0
		p.scroll.Offset = 0
	}
	p.filtered = filterCommands(items, q)
	if len(p.filtered) == 0 {
		p.selected = 0
	} else if p.selected >= len(p.filtered) || p.selected < 0 {
		p.selected = 0
	}
	p.rowH = px(38)
	list := rect(card.Left+px(8), sr.Bottom+px(10), card.Right-px(8), card.Bottom-px(30))
	if list.Bottom <= list.Top {
		return
	}
	p.scroll.Draw(f, host.HashID(id, 2004), p.ScrollCommand(id), list, int32(len(p.filtered))*p.rowH, func(content, viewport gfx.Rect) {
		if len(p.filtered) == 0 {
			f.Text(content, gfx.FontBody, c.Muted, "无匹配命令", gfx.AlignCenter)
			return
		}
		first := int((viewport.Top - content.Top) / p.rowH)
		if first < 0 {
			first = 0
		}
		last := first + int((viewport.Bottom-viewport.Top)/p.rowH) + 1
		last = min(last, len(p.filtered))
		for i := first; i < last; i++ {
			it := p.filtered[i]
			y := content.Top + int32(i)*p.rowH
			row := rect(content.Left, y, content.Right, y+p.rowH)
			var st host.State
			if it.Command != 0 {
				st = f.Hit(host.HashID(id, 2100+uint64(it.Command)), it.Command, row)
			}
			selected := i == p.selected
			if selected {
				rounded(f, row, px(6), c.AccentSoft)
			} else if st.Hovered || st.Focused {
				rounded(f, row, px(6), c.Hover)
			}
			right := row.Right - px(12)
			if it.Shortcut != "" {
				sw, _ := f.Fonts.Font(gfx.FontSub).MeasureText(f.DC, it.Shortcut)
				f.Text(rect(right-sw, row.Top, right, row.Bottom), gfx.FontSub, c.Subtle, it.Shortcut, gfx.AlignRight)
				right -= sw + px(12)
			}
			role, ink := gfx.FontBody, c.Text
			if selected {
				role, ink = gfx.FontBodyBold, c.AccentText
			}
			tw, _ := f.Fonts.Font(role).MeasureText(f.DC, it.Title)
			f.Text(rect(row.Left+px(12), row.Top, min(right, row.Left+px(12)+tw), row.Bottom), role, ink, it.Title, gfx.AlignLeft)
			if it.Category != "" {
				x := row.Left + px(12) + tw + px(10)
				if x < right {
					f.Text(rect(x, row.Top, right, row.Bottom), gfx.FontSub, c.Muted, it.Category, gfx.AlignLeft)
				}
			}
		}
	})
	if len(p.filtered) > 0 {
		f.Text(rect(card.Left+px(16), card.Bottom-px(22), card.Right-px(16), card.Bottom-px(4)), gfx.FontSub, c.Subtle,
			"↑↓ 选择   Enter 执行   Esc 取消", gfx.AlignLeft)
	}
}
