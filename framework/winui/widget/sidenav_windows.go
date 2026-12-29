package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

type NavItem struct {
	Command  host.CommandID
	Group    string
	Label    string
	Icon     gfx.Glyph
	DrawIcon func(f *host.Frame, r gfx.Rect, ink gfx.Color)
	Badge    string
	Disabled bool
}

type SideNav struct {
	Collapsed bool
	scroll    ScrollView
}

// NavRail is an alias for the same navigation state.
type NavRail = SideNav

// Width returns the recommended logical width at the frame's DPI.
func (s *SideNav) Width(f *host.Frame) int32 {
	if s == nil || f == nil {
		return 0
	}
	if s.Collapsed {
		return f.Px(56)
	}
	return f.Px(200)
}

func (s *SideNav) Toggle() bool {
	if s == nil {
		return false
	}
	s.Collapsed = !s.Collapsed
	return s.Collapsed
}

func (s *SideNav) Handle(cmd, toggleCmd host.CommandID) bool {
	if s == nil || cmd == 0 || cmd != toggleCmd {
		return false
	}
	s.Toggle()
	return true
}

func (s *SideNav) Wheel(pt gfx.Point, delta int) bool {
	return s != nil && s.scroll.Wheel(pt, delta, 0)
}

func (s *SideNav) Drag(y int32, start bool) bool {
	return s != nil && s.scroll.Drag(y, start)
}

func sideNavContentHeight(f *host.Frame, items []NavItem, collapsed bool) int32 {
	var h int32
	lastGroup := ""
	for _, it := range items {
		if !collapsed && it.Group != "" && it.Group != lastGroup {
			h += f.Px(22)
			lastGroup = it.Group
		}
		h += f.Px(34)
	}
	return h
}

// Draw paints the vertical navigation shell. toggleCmd is shared by the top
// and bottom collapse buttons; the caller toggles Collapsed in Activate (or
// calls Handle). feedback, when non-nil, registers collapsed icon tooltips
// and the caller must call its Draw at frame end.
func (s *SideNav) Draw(f *host.Frame, id host.WidgetID, toggleCmd, scrollCmd host.CommandID, r gfx.Rect, items []NavItem, active host.CommandID, feedback *Feedback) {
	if s == nil || f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	c, px := f.Theme, f.Px
	f.Fill(r, c.SidebarSurface)
	f.Fill(rect(r.Right-1, r.Top, r.Right, r.Bottom), c.Border)
	headerH, footerH := px(46), px(42)
	if !s.Collapsed {
		f.Text(rect(r.Left+px(16), r.Top+px(10), r.Right-px(48), r.Top+px(36)), gfx.FontBodyBold, c.Text, "导航", gfx.AlignLeft)
	}
	if toggleCmd != 0 {
		top := rect(r.Right-px(40), r.Top+px(8), r.Right-px(8), r.Top+px(38))
		label := "«"
		if s.Collapsed {
			label = "»"
		}
		Button(f, host.HashID(id, 9001), toggleCmd, top, label, 0)
		label = "« 收起"
		if s.Collapsed {
			label = "展开 »"
		}
		Button(f, host.HashID(id, 9002), toggleCmd, rect(r.Left+px(8), r.Bottom-px(36), r.Right-px(8), r.Bottom-px(6)), label, 0)
	}
	list := rect(r.Left, r.Top+headerH, r.Right, max(r.Top+headerH, r.Bottom-footerH))
	if list.Bottom <= list.Top {
		return
	}
	h := sideNavContentHeight(f, items, s.Collapsed)
	if scrollCmd == 0 {
		scrollCmd = hashCommand(id, 9003)
	}
	s.scroll.Draw(f, host.HashID(id, 9004), scrollCmd, list, h, func(content, viewport gfx.Rect) {
		y := content.Top
		lastGroup := ""
		for i := range items {
			item := items[i]
			if !s.Collapsed && item.Group != "" && item.Group != lastGroup {
				f.Text(rect(content.Left+px(16), y, content.Right-px(8), y+px(22)), gfx.FontSub, c.Muted, item.Group, gfx.AlignLeft)
				y += px(22)
				lastGroup = item.Group
			}
			rowL := content.Left + px(6)
			rowR := content.Right - px(6)
			if s.Collapsed {
				rowL, rowR = content.Left+px(4), content.Right-px(4)
			}
			row := rect(rowL, y, rowR, y+px(34))
			wid := host.HashID(id, uint64(item.Command))
			var st host.State
			if !item.Disabled && item.Command != 0 {
				st = f.Hit(wid, item.Command, row)
				f.Cursor(row, host.CursorHand)
			}
			selected := active != 0 && item.Command == active
			if selected {
				rounded(f, row, px(6), c.AccentSoft)
			} else if !item.Disabled && (st.Hovered || st.Focused) {
				rounded(f, row, px(6), c.Hover)
			}
			if st.Pressed {
				rounded(f, row, px(6), c.Pressed)
			}
			if selected {
				bar := rect(row.Left+px(2), row.Top+px(8), row.Left+px(5), row.Bottom-px(8))
				rounded(f, bar, px(1), c.Accent)
			}
			ink := c.Text
			if item.Disabled {
				ink = c.DisabledText
			} else if selected {
				ink = c.AccentText
			}
			icon, label, badge := navItemLayout(f, row, s.Collapsed, item.Badge)
			if icon.Right > icon.Left {
				if item.DrawIcon != nil {
					item.DrawIcon(f, icon, ink)
				} else {
					f.Raster.Glyph(f.DC, icon, item.Icon, ink)
				}
			}
			if s.Collapsed {
				if feedback != nil {
					feedback.Tooltip(f, wid, row, item.Label)
				}
			} else {
				if label.Right > label.Left {
					f.Text(label, gfx.FontBody, ink, item.Label, gfx.AlignLeft)
				}
				if badge.Right > badge.Left {
					Badge(f, badge, item.Badge, ToneAccent, false)
				}
			}
			y += px(34)
		}
	})
}

func navItemLayout(f *host.Frame, row gfx.Rect, collapsed bool, text string) (icon, label, badge gfx.Rect) {
	px := f.Px
	d := min(px(9), (row.Bottom-row.Top)/3, (row.Right-row.Left)/2)
	if d <= 0 {
		return
	}
	cx, cy := (row.Left+row.Right)/2, (row.Top+row.Bottom)/2
	if !collapsed {
		cx = min(row.Left+px(10)+d, row.Right-d)
		left, right := row.Left+px(38), row.Right-px(8)
		if text != "" && right-left > 2*px(8) {
			width, _ := f.Fonts.Font(gfx.FontSub).MeasureText(f.DC, text)
			badge = rect(max(left, right-width-2*px(8)), row.Top+px(7), right, row.Bottom-px(7))
			right = badge.Left - px(6)
		}
		if right > left {
			label = rect(left, row.Top, right, row.Bottom)
		}
	}
	icon = rect(cx-d, cy-d, cx+d, cy+d)
	return
}
