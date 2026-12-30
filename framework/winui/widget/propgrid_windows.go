package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

type PropKind uint8

const (
	PropReadOnly PropKind = iota
	PropText
	PropNumber
	PropBool
	PropSelect
)

type Property struct {
	Key       uint64
	Group     string
	Label     string
	Kind      PropKind
	TextValue string
	Edit      *host.Edit
	Number    *NumberEdit
	Checked   bool
	Items     []MenuItem
	Disabled  bool
}

type PropertyGrid struct {
	Properties    []Property
	Split         Split
	SplitCommand  host.CommandID
	ScrollCommand host.CommandID
	NumberDec     host.CommandID
	NumberInc     host.CommandID
	scroll        ScrollView
	collapsed     map[string]bool
	keys          map[host.WidgetID]uint64
	groups        map[host.WidgetID]string
	liveGroups    map[string]bool
	liveHint      int
	activeKey     uint64
	activeID      host.WidgetID
	keyHint       int
	groupHint     int
	splitID       host.WidgetID
}

// Key resolves a hit WidgetID to its stable Property.Key.
func (p *PropertyGrid) Key(id host.WidgetID) uint64 {
	if p == nil {
		return 0
	}
	return p.keys[id]
}

// Group resolves a hit WidgetID inside a group header to its group name.
func (p *PropertyGrid) Group(id host.WidgetID) string {
	if p == nil {
		return ""
	}
	return p.groups[id]
}

func (p *PropertyGrid) ToggleGroup(group string) bool {
	if p == nil || group == "" {
		return false
	}
	if p.collapsed == nil {
		p.collapsed = make(map[string]bool)
	}
	if p.collapsed[group] {
		// Expanded groups carry no collapsed state; delete instead of
		// accumulating false entries across long-lived dynamic property sets.
		delete(p.collapsed, group)
		return false
	}
	p.collapsed[group] = true
	return true
}

// pruneCollapsed keeps only the collapsed state of groups still present in
// Properties, so dynamic grouping cannot grow the map without bound.
func (p *PropertyGrid) pruneCollapsed() {
	if len(p.collapsed) == 0 {
		p.liveGroups = nil
		p.liveHint = 0
		p.collapsed = nil
		return
	}
	p.liveGroups = p16ResetMap(p.liveGroups, &p.liveHint, min(len(p.Properties), len(p.collapsed)))
	for _, prop := range p.Properties {
		if p.collapsed[prop.Group] {
			p.liveGroups[prop.Group] = true
		}
	}
	for group, collapsed := range p.collapsed {
		if !collapsed || !p.liveGroups[group] {
			delete(p.collapsed, group)
		}
	}
}

func (p *PropertyGrid) Wheel(pt gfx.Point, delta int) bool {
	return p != nil && p.scroll.Wheel(pt, delta, 0)
}

func (p *PropertyGrid) ScrollDrag(y int32, start bool) bool {
	return p != nil && p.scroll.Drag(y, start)
}

// SplitDrag forwards a label/value divider drag when id and cmd match the
// divider that the last Draw registered.
func (p *PropertyGrid) SplitDrag(id host.WidgetID, cmd host.CommandID, pt gfx.Point, start bool) bool {
	if p == nil || p.splitID == 0 || id != p.splitID || cmd != p.SplitCommand {
		return false
	}
	return p.Split.Drag(pt, start)
}

// OpenSelect opens the menu for a PropSelect row after its button was hit.
func (p *PropertyGrid) OpenSelect(w *host.Window, id host.WidgetID) bool {
	if p == nil || w == nil {
		return false
	}
	for i := range p.Properties {
		if p.Properties[i].Kind == PropSelect && p.keys[id] == p.Properties[i].Key {
			return OpenMenu(w, id, p.Properties[i].Items)
		}
	}
	return false
}

func (p *PropertyGrid) contentHeight(f *host.Frame) int32 {
	var h int32
	last := ""
	for _, prop := range p.Properties {
		if prop.Group != "" && prop.Group != last {
			h += f.Px(28)
			last = prop.Group
		}
		if prop.Group != "" && p.collapsed[prop.Group] {
			continue
		}
		h += f.Px(30)
	}
	return h
}

// Wrap in the non-zero command space, keeping the two actions distinct.
func numberCommands(base host.CommandID) (dec, inc host.CommandID) {
	dec = max(1, base+1)
	return dec, max(1, dec+1)
}

func (p *PropertyGrid) drawValue(f *host.Frame, prop Property, row, value gfx.Rect, cmd host.CommandID, viewport gfx.Rect) {
	v := rect(value.Left+f.Px(2), row.Top+f.Px(2), value.Right-f.Px(2), row.Bottom-f.Px(2))
	if v.Right <= v.Left || v.Bottom <= v.Top {
		return
	}
	if prop.Disabled {
		switch prop.Kind {
		case PropText:
			text := prop.TextValue
			if prop.Edit != nil {
				text = prop.Edit.Value
				if prop.Edit.Password {
					text = ""
				}
			}
			f.Text(v, gfx.FontBody, f.Theme.DisabledText, text, gfx.AlignLeft)
			return
		case PropNumber:
			if prop.Number != nil {
				f.Text(v, gfx.FontBody, f.Theme.DisabledText, prop.Number.Edit.Value, gfx.AlignLeft)
			}
			return
		}
	}
	switch prop.Kind {
	case PropReadOnly:
		f.Text(v, gfx.FontBody, f.Theme.Muted, prop.TextValue, gfx.AlignLeft)
	case PropText:
		if prop.Edit == nil {
			f.Text(v, gfx.FontBody, f.Theme.Muted, prop.TextValue, gfx.AlignLeft)
			return
		}
		id := f.ID(2)
		p.keys[id] = prop.Key
		_, _ = TextFieldIn(f, id, prop.Edit, v, viewport)
	case PropNumber:
		if prop.Number == nil {
			return
		}
		id := f.ID(3)
		p.keys[id] = prop.Key
		p.keys[host.HashID(id, 1)] = prop.Key
		p.keys[host.HashID(id, 2)] = prop.Key
		dec, inc := p.NumberDec, p.NumberInc
		if dec == 0 || inc == 0 || dec == inc {
			dec, inc = numberCommands(cmd)
		}
		_ = prop.Number.Draw(f, id, dec, inc, v)
	case PropBool:
		id := f.ID(4)
		p.keys[id] = prop.Key
		Switch(f, id, cmd, v, "", prop.Checked, prop.Disabled)
	case PropSelect:
		id := f.ID(5)
		p.keys[id] = prop.Key
		Select(f, id, cmd, v, prop.Items, "", prop.Disabled)
	}
}

// Draw paints the grouped two-column property sheet. It embeds ScrollView and
// Split; every row runs under f.PushID(prop.Key) so child Edit/Select IDs and
// popup anchors stay stable across scrolling and group collapse.
func (p *PropertyGrid) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, b gfx.Rect) {
	if p == nil {
		return
	}
	focus := f.FocusedEditID()
	if focus == 0 || focus != p.activeID {
		p.activeKey, p.activeID = p.keys[focus], focus
	}
	if f == nil || b.Right <= b.Left || b.Bottom <= b.Top {
		clear(p.keys)
		clear(p.groups)
		return
	}
	p.pruneCollapsed()
	if p.SplitCommand == 0 {
		p.SplitCommand = hashCommand(id, 4)
	}
	if p.ScrollCommand == 0 {
		p.ScrollCommand = hashCommand(id, 5)
	}
	p.splitID = host.HashID(id, 6)
	rows := min(len(p.Properties), int((b.Bottom-b.Top)/max(1, f.Px(28)))+2)
	wantKeys := rows * 3
	p.keys = p16ResetMap(p.keys, &p.keyHint, wantKeys)
	p.groups = p16ResetMap(p.groups, &p.groupHint, rows)
	if p.Split.Fraction <= 0 || p.Split.Fraction >= 1 {
		p.Split.Fraction = 0.32
	}
	if p.Split.MinFirst == 0 {
		p.Split.MinFirst = 120
	}
	if p.Split.MinSecond == 0 {
		p.Split.MinSecond = 140
	}
	p.scroll.Draw(f, host.HashID(id, 1), p.ScrollCommand, b, p.contentHeight(f), func(content, viewport gfx.Rect) {
		f.PushID(uint64(id))
		defer f.PopID()
		left, right := p.Split.Draw(f, p.splitID, p.SplitCommand, content, Horizontal)
		clip := intersectField(viewport, f.ClipBounds())
		visible := intersectField(clip, content)
		if visible.Right <= visible.Left || visible.Bottom <= visible.Top {
			visible = gfx.Rect{}
		}
		y := content.Top
		last := ""
		for _, prop := range p.Properties {
			if prop.Group != "" && prop.Group != last {
				gr := rect(content.Left, y, content.Right, y+f.Px(28))
				if gr.Bottom > visible.Top && gr.Top < visible.Bottom && visible.Right > visible.Left {
					gid := host.HashID(host.HashID(host.HashID(id, 7), tagHash(prop.Group)), prop.Key)
					p.groups[gid] = prop.Group
					st := f.Hit(gid, cmd, gr)
					f.Cursor(gr, host.CursorHand)
					glyph := gfx.GlyphChevronRight
					if !p.collapsed[prop.Group] {
						glyph = gfx.GlyphChevronDown
					}
					f.Raster.Glyph(f.DC, rect(gr.Left+f.Px(6), gr.Top, gr.Left+f.Px(24), gr.Bottom), glyph, f.Theme.Muted)
					ink := f.Theme.Text
					if st.Hovered || st.Focused {
						ink = f.Theme.AccentText
					}
					f.Text(rect(gr.Left+f.Px(26), gr.Top, gr.Right-f.Px(8), gr.Bottom), gfx.FontBodyBold, ink, prop.Group, gfx.AlignLeft)
				}
				y += f.Px(28)
				last = prop.Group
			}
			if prop.Group != "" && p.collapsed[prop.Group] {
				continue
			}
			row := rect(content.Left, y, content.Right, y+f.Px(30))
			if visible.Right > visible.Left && row.Bottom > visible.Top && row.Top < visible.Bottom &&
				row.Right > visible.Left && row.Left < visible.Right {
				f.Fill(row, f.Theme.CardSurface)
				f.Fill(rect(row.Left, row.Bottom-1, row.Right, row.Bottom), f.Theme.SoftBorder)
				labelInk := f.Theme.Text
				if prop.Disabled {
					labelInk = f.Theme.DisabledText
				}
				f.Text(rect(left.Left+f.Px(8), row.Top, left.Right-f.Px(4), row.Bottom), gfx.FontBody, labelInk, prop.Label, gfx.AlignLeft)
				f.PushID(prop.Key)
				p.drawValue(f, prop, row, right, cmd, viewport)
				f.PopID()
			} else if p.activeKey != 0 && prop.Key == p.activeKey && !prop.Disabled {
				// Keep the focused editor alive for IME without creating row hits.
				f.PushID(prop.Key)
				if prop.Kind == PropText && prop.Edit != nil && f.ID(2) == focus {
					_, _ = f.Edit(focus, prop.Edit, row, gfx.Rect{})
				} else if prop.Kind == PropNumber && prop.Number != nil && f.ID(3) == focus {
					_, _ = f.Edit(focus, &prop.Number.Edit, row, gfx.Rect{})
				}
				f.PopID()
			}
			y += f.Px(30)
		}
	})
}
