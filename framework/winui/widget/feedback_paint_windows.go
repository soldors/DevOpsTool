package widget

import (
	"strings"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

const feedbackPaddingX = 10

func feedbackSize(f *host.Frame, bounds gfx.Rect, text string, limit int32) (int32, int32) {
	padding := 2 * f.Px(feedbackPaddingX)
	available := min(bounds.Right-bounds.Left, f.Px(limit)) - padding
	if available <= 0 || bounds.Bottom <= bounds.Top || text == "" {
		return 0, 0
	}
	font := f.Fonts.Font(gfx.FontBody)
	width, line := font.MeasureText(f.DC, text)
	height := max(line, f.Px(gfx.RoleSpec(gfx.FontBody).LineHeight)) + 2*f.Px(6)
	if width <= 0 || line <= 0 || height > bounds.Bottom-bounds.Top {
		return 0, 0
	}
	if width > available {
		// Frame.Text uses the native single-line end ellipsis.
		dots, _ := font.MeasureText(f.DC, "...")
		if available < dots {
			return 0, 0
		}
		width = available
	}
	return width + padding, height
}

func feedbackPanel(f *host.Frame, r gfx.Rect, text string, edge, fill, ink gfx.Color) gfx.Rect {
	Panel(f, r, f.Px(7), edge, fill)
	line := r
	line.Left += f.Px(feedbackPaddingX)
	line.Right -= f.Px(feedbackPaddingX)
	f.Text(line, gfx.FontBody, ink, text, gfx.AlignCenter)
	return r
}

func paintTooltip(f *host.Frame, anchor gfx.Rect, text string) gfx.Rect {
	b := f.Bounds
	anchor = rect(max(b.Left, anchor.Left), max(b.Top, anchor.Top), min(b.Right, anchor.Right), min(b.Bottom, anchor.Bottom))
	if anchor.Left >= anchor.Right || anchor.Top >= anchor.Bottom {
		return gfx.Rect{}
	}
	text = strings.TrimSpace(text)
	b = inset(b, f.Px(4))
	width, height := feedbackSize(f, b, text, 360)
	if width == 0 {
		return gfx.Rect{}
	}
	gap := f.Px(6)
	y := anchor.Bottom + gap
	if y+height > b.Bottom {
		y = anchor.Top - gap - height
		if y < b.Top {
			return gfx.Rect{}
		}
	}
	x := anchor.Left + (anchor.Right-anchor.Left-width)/2
	x = max(b.Left, min(x, b.Right-width))
	c := f.Theme
	return feedbackPanel(f, rect(x, y, x+width, y+height), text, c.BorderStrong, c.Raised, c.Text)
}

func paintToast(f *host.Frame, text string, danger bool) gfx.Rect {
	text = strings.TrimSpace(text)
	b := inset(f.Bounds, f.Px(4))
	b.Bottom = f.Bounds.Bottom - f.Px(16)
	width, height := feedbackSize(f, b, text, 440)
	if width == 0 {
		return gfx.Rect{}
	}
	x := b.Left + (b.Right-b.Left-width)/2
	edge, fill, ink := f.Theme.Accent, f.Theme.AccentSoft, f.Theme.AccentText
	if danger {
		edge, fill, ink = f.Theme.Danger, f.Theme.DangerBg, f.Theme.Danger
	}
	return feedbackPanel(f, rect(x, b.Bottom-height, x+width, b.Bottom), text, edge, fill, ink)
}
