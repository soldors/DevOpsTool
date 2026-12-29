package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

type Crumb struct {
	Command host.CommandID
	Label   string
}

type Breadcrumb struct {
	overflow []MenuItem
	moreID   host.WidgetID
}

func (b *Breadcrumb) OpenMore(w *host.Window) bool {
	if b == nil || w == nil || b.moreID == 0 || len(b.overflow) == 0 {
		return false
	}
	return OpenMenu(w, b.moreID, append([]MenuItem(nil), b.overflow...))
}

type breadcrumbPart struct {
	crumb Crumb
	more  bool
	last  bool
	w     int32
}

func (b *Breadcrumb) Draw(f *host.Frame, id host.WidgetID, r gfx.Rect, crumbs []Crumb, moreCmd host.CommandID) {
	if b == nil || f == nil || r.Right <= r.Left || r.Bottom <= r.Top || len(crumbs) == 0 {
		return
	}
	b.overflow = nil
	b.moreID = 0
	c, px := f.Theme, f.Px
	gap := px(8)
	sepW, _ := f.Fonts.Font(gfx.FontSub).MeasureText(f.DC, ">")
	sepBlock := sepW + 2*gap
	measure := func(label string, bold bool) int32 {
		role := gfx.FontBody
		if bold {
			role = gfx.FontBodyBold
		}
		w, _ := f.Fonts.Font(role).MeasureText(f.DC, label)
		return w
	}
	partWidth := func(p breadcrumbPart) int32 {
		if p.more {
			return max(px(22), p.w+px(4))
		}
		return measure(p.crumb.Label, p.last)
	}
	total := func(parts []breadcrumbPart) int32 {
		var w int32
		for i, p := range parts {
			if i > 0 {
				w += sepBlock
			}
			w += partWidth(p)
		}
		return w
	}
	all := make([]breadcrumbPart, len(crumbs))
	for i, crumb := range crumbs {
		all[i] = breadcrumbPart{crumb: crumb, last: i == len(crumbs)-1}
	}
	width := r.Right - r.Left
	parts := all
	if total(all) > width && len(crumbs) > 2 {
		more := breadcrumbPart{more: true, w: measure("…", false)}
		maxTail := min(2, len(crumbs)-2)
		chosen := -1
		for tail := maxTail; tail >= 1; tail-- {
			cand := append([]breadcrumbPart{all[0], more}, all[len(crumbs)-tail:]...)
			if total(cand) <= width {
				chosen = tail
				parts = cand
				break
			}
		}
		if chosen < 0 {
			chosen = 1
			parts = append([]breadcrumbPart{all[0], more}, all[len(crumbs)-1:]...)
		}
		for i := 1; i < len(crumbs)-chosen; i++ {
			b.overflow = append(b.overflow, MenuItem{Command: crumbs[i].Command, Label: crumbs[i].Label})
		}
		b.moreID = host.HashID(id, 8001)
	}
	draw := func(parts []breadcrumbPart) {
		x := r.Left
		for i, p := range parts {
			if i > 0 {
				x += gap
				f.Text(rect(x, r.Top, x+sepW, r.Bottom), gfx.FontSub, c.Muted, ">", gfx.AlignCenter)
				x += sepW + gap
			}
			pw := partWidth(p)
			lr := rect(x, r.Top, x+pw, r.Bottom)
			var st host.State
			if p.more {
				if moreCmd != 0 {
					st = f.Hit(b.moreID, moreCmd, lr)
					f.Cursor(lr, host.CursorHand)
				}
				if st.Hovered || st.Focused {
					rounded(f, lr, px(4), c.Hover)
				}
				f.Text(lr, gfx.FontBody, c.AccentText, "…", gfx.AlignCenter)
			} else if p.last {
				f.Text(lr, gfx.FontBodyBold, c.Text, p.crumb.Label, gfx.AlignLeft)
			} else {
				if p.crumb.Command != 0 {
					st = f.Hit(host.HashID(id, uint64(p.crumb.Command)), p.crumb.Command, lr)
					f.Cursor(lr, host.CursorHand)
				}
				ink := c.AccentText
				if p.crumb.Command == 0 {
					ink = c.Muted
				}
				if st.Hovered || st.Focused {
					rounded(f, lr, px(4), c.Hover)
				}
				if st.Pressed {
					ink = c.AccentPressed
				}
				f.Text(lr, gfx.FontBody, ink, p.crumb.Label, gfx.AlignLeft)
			}
			x += pw
		}
	}
	if total(parts) > width {
		f.WithClip(r, func() { draw(parts) })
	} else {
		draw(parts)
	}
}
