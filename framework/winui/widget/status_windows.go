package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

type Tone uint8

const (
	ToneNeutral Tone = iota
	ToneAccent
	ToneSuccess
	ToneWarning
	ToneDanger
)

func toneColors(c gfx.Theme, tone Tone) (edge, fill, ink gfx.Color) {
	switch tone {
	case ToneAccent:
		return c.Accent, c.AccentSoft, c.AccentText
	case ToneSuccess:
		return c.Success, c.SuccessBg, c.Success
	case ToneWarning:
		return c.Warning, c.WarningBg, c.Warning
	case ToneDanger:
		return c.Danger, c.DangerBg, c.Danger
	default:
		return c.BorderStrong, c.NeutralBadge, c.Text
	}
}

func toneDotColor(c gfx.Theme, tone Tone) gfx.Color {
	switch tone {
	case ToneAccent:
		return c.Accent
	case ToneSuccess:
		return c.Success
	case ToneWarning:
		return c.Warning
	case ToneDanger:
		return c.Danger
	default:
		return c.Muted
	}
}

// Badge paints a rounded pill and returns its actual occupied physical width.
// It fits within r's width and keeps its natural height at the top of r.
func Badge(f *host.Frame, r gfx.Rect, label string, tone Tone, dot bool) int32 {
	if f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return 0
	}
	c := f.Theme
	_, fill, ink := toneColors(c, tone)
	font := f.Fonts.Font(gfx.FontSub)
	tw, line := font.MeasureText(f.DC, label)
	if line <= 0 {
		line = f.Px(gfx.RoleSpec(gfx.FontSub).LineHeight)
	}
	h := min(r.Bottom-r.Top, max(f.Px(18), line+f.Px(6)))
	pad, dotD, gap := f.Px(8), f.Px(6), f.Px(4)
	content := tw
	if dot {
		content += dotD + gap
	}
	w := min(r.Right-r.Left, pad*2+content)
	if h <= 0 || w <= 0 {
		return 0
	}
	box := rect(r.Left, r.Top, r.Left+w, r.Top+h)
	rounded(f, box, min(h/2, f.Px(10)), fill)
	x := box.Left + pad
	if dot {
		f.Raster.Circle(f.DC, gfx.Point{X: x + dotD/2, Y: (box.Top + box.Bottom) / 2}, dotD/2, toneDotColor(c, tone), 0)
		x += dotD + gap
	}
	if x < box.Right-pad {
		top := box.Top + max(0, (h-line)/2)
		f.Text(rect(x, top, box.Right-pad, top+line), gfx.FontSub, ink, label, gfx.AlignLeft)
	}
	return w
}

// Alert paints an inline banner with a tone rail, tinted surface, title,
// wrapped body and an optional top-right close button.
func Alert(f *host.Frame, id host.WidgetID, closeCmd host.CommandID, r gfx.Rect, title, body string, tone Tone) {
	if f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	c := f.Theme
	edge, fill, ink := toneColors(c, tone)
	f.WithClip(r, func() {
		rounded(f, r, f.Px(6), fill)
		bar := max(1, min(f.Px(4), r.Right-r.Left))
		f.Fill(rect(r.Left, r.Top, r.Left+bar, r.Bottom), edge)
		left, right := r.Left+bar+f.Px(12), r.Right-f.Px(12)
		top := r.Top + f.Px(9)
		if closeCmd != 0 && id != 0 {
			size := min(f.Px(24), max(f.Px(18), r.Bottom-r.Top))
			box := rect(r.Right-size, r.Top, r.Right, r.Top+size)
			st := f.Hit(id, closeCmd, box)
			color := c.Muted
			if st.Hovered || st.Focused {
				color = c.Danger
			}
			f.Text(box, gfx.FontBody, color, "×", gfx.AlignCenter)
			right = min(right, box.Left-f.Px(4))
		}
		if title != "" && top < r.Bottom {
			line := f.Px(gfx.RoleSpec(gfx.FontBodyBold).LineHeight)
			if top+line > r.Bottom {
				line = r.Bottom - top
			}
			f.Text(rect(left, top, right, top+line), gfx.FontBodyBold, ink, title, gfx.AlignLeft)
			top += line + f.Px(2)
		}
		if body != "" && top < r.Bottom-f.Px(6) {
			f.Fonts.Font(gfx.FontBody).DrawWrapped(f.DC, rect(left, top, right, r.Bottom-f.Px(6)), c.Text, body)
		}
	})
}

// EmptyState centers a title, detail and optional action button in r.
func EmptyState(f *host.Frame, id host.WidgetID, actionCmd host.CommandID, r gfx.Rect, title, detail, actionLabel string) {
	if f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	c := f.Theme
	width := r.Right - r.Left
	const pad = 24
	textW := max(0, width-2*f.Px(pad))
	titleLine := f.Px(gfx.RoleSpec(gfx.FontPanelTitle).LineHeight)
	detailLine := f.Px(gfx.RoleSpec(gfx.FontBody).LineHeight)
	actionH, gap := f.Px(34), f.Px(10)
	total := int32(0)
	if title != "" {
		total += titleLine
	}
	if detail != "" {
		total += detailLine + f.Px(6)
	}
	action := actionCmd != 0 && actionLabel != "" && id != 0
	if action {
		total += actionH + gap
	}
	top := r.Top + max(0, (r.Bottom-r.Top-total)/2)
	if title != "" {
		f.Text(rect(r.Left+f.Px(pad), top, r.Right-f.Px(pad), top+titleLine), gfx.FontPanelTitle, c.Text, title, gfx.AlignCenter)
		top += titleLine
	}
	if detail != "" {
		top += f.Px(6)
		f.Text(rect(r.Left+f.Px(pad), top, r.Right-f.Px(pad), top+detailLine), gfx.FontBody, c.Muted, detail, gfx.AlignCenter)
		top += detailLine
	}
	if action {
		top += gap
		bw := min(max(f.Px(120), textW), max(1, width-2*f.Px(pad)))
		box := rect(r.Left+(width-bw)/2, top, r.Left+(width+bw)/2, top+actionH)
		Button(f, id, actionCmd, box, actionLabel, Primary)
	}
}

// StatusItem is one cell of a StatusBar. Dot shows a semantic status dot;
// Right aligns the item in the trailing partition; Width overrides measured
// width in physical pixels.
type StatusItem struct {
	Text  string
	Label string
	Tone  Tone
	Dot   bool
	Right bool
	Align gfx.Alignment
	Width int32
}

func statusItemText(it StatusItem) string {
	if it.Text != "" {
		return it.Text
	}
	return it.Label
}

func statusNaturalWidth(f *host.Frame, it StatusItem) int32 {
	if it.Width > 0 {
		return it.Width
	}
	w, _ := f.Fonts.Font(gfx.FontSub).MeasureText(f.DC, statusItemText(it))
	if it.Dot {
		w += f.Px(10)
	}
	return w
}

// StatusBar paints a dense bottom bar with a top divider and left/right
// aligned items. Text uses native ellipsis to stay inside r.
func StatusBar(f *host.Frame, r gfx.Rect, items []StatusItem) {
	if f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	c := f.Theme
	f.Fill(r, c.Bar)
	f.Fill(rect(r.Left, r.Top, r.Right, r.Top+1), c.Border)
	body := rect(r.Left+f.Px(8), r.Top+1, r.Right-f.Px(8), r.Bottom)
	if body.Right <= body.Left || body.Bottom <= body.Top || len(items) == 0 {
		return
	}
	width := body.Right - body.Left
	gap := f.Px(10)
	n := int32(len(items))
	natural := make([]int32, len(items))
	var sum int64
	for i, it := range items {
		natural[i] = statusNaturalWidth(f, it)
		sum += int64(natural[i])
	}
	avail := int64(width) - int64(gap)*int64(max(0, n-1))
	widths := append([]int32(nil), natural...)
	if sum > avail {
		if avail < 0 {
			gap = 0
			avail = int64(width)
		}
		if sum > 0 {
			var used int64
			for i := range widths {
				if i == len(widths)-1 {
					widths[i] = int32(max(0, avail-used))
				} else {
					widths[i] = int32(int64(avail) * int64(natural[i]) / sum)
					used += int64(widths[i])
				}
			}
		}
	}
	draw := func(it StatusItem, x, w int32) {
		if w <= 0 {
			return
		}
		box := rect(x, body.Top, x+w, body.Bottom)
		tx := box.Left
		if it.Dot {
			d := min(f.Px(6), max(1, w-1))
			f.Raster.Circle(f.DC, gfx.Point{X: box.Left + d/2, Y: (box.Top + box.Bottom) / 2}, d/2, toneDotColor(c, it.Tone), 0)
			tx += d + f.Px(4)
		}
		if tx < box.Right {
			align := gfx.AlignLeft
			if it.Right || it.Align == gfx.AlignRight {
				align = gfx.AlignRight
			} else if it.Align == gfx.AlignCenter {
				align = gfx.AlignCenter
			}
			f.Text(rect(tx, box.Top, box.Right, box.Bottom), gfx.FontSub, c.Text, statusItemText(it), align)
		}
	}
	leftX := body.Left
	for i, it := range items {
		if it.Right || it.Align == gfx.AlignRight {
			continue
		}
		draw(it, leftX, widths[i])
		leftX += widths[i] + gap
	}
	rightX := body.Right
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		if !(it.Right || it.Align == gfx.AlignRight) {
			continue
		}
		rightX -= widths[i]
		draw(it, rightX, widths[i])
		rightX -= gap
	}
}
