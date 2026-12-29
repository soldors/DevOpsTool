package widget

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

type LogLevel uint8

const (
	LogInfo LogLevel = iota
	LogDebug
	LogWarn
	LogError
)

type LogEntry struct {
	Time  string
	Level LogLevel
	Text  string
}

type LogSource interface {
	Len() int
	At(index int) LogEntry
}

type LogView struct {
	Follow     bool
	ShowLineNo bool
	Highlight  string
	Offset     int
	OffsetX    int32
	Anchor     int
	Active     int
	bar        ScrollBar
	view       gfx.Rect
	visible    int
	wheel      int
	count      int
	hits       map[host.WidgetID]int
	barID      host.WidgetID
	selected   bool
}

func logLevelText(level LogLevel) string {
	switch level {
	case LogDebug:
		return "DBG"
	case LogWarn:
		return "WRN"
	case LogError:
		return "ERR"
	default:
		return "INF"
	}
}

func logLevelColor(c gfx.Theme, level LogLevel) gfx.Color {
	switch level {
	case LogDebug:
		return c.Muted
	case LogWarn:
		return c.Warning
	case LogError:
		return c.Danger
	default:
		return c.AccentText
	}
}

func logHighlightSpans(text, highlight string) [][2]int {
	if highlight == "" || text == "" {
		return nil
	}
	low, h := strings.ToLower(text), strings.ToLower(highlight)
	// Unicode case conversion can change UTF-8 byte lengths. Translate
	// match boundaries back to the original text in one forward pass.
	src, folded := 0, 0
	original := func(end int) int {
		if low == text {
			return end
		}
		for folded < end {
			_, n := utf8.DecodeRuneInString(low[folded:])
			folded += n
			_, n = utf8.DecodeRuneInString(text[src:])
			src += n
		}
		return src
	}
	var out [][2]int
	for start := 0; start <= len(low)-len(h); {
		i := strings.Index(low[start:], h)
		if i < 0 {
			break
		}
		a := start + i
		out = append(out, [2]int{original(a), original(a + len(h))})
		start = a + len(h)
	}
	return out
}

func (v *LogView) clampOffset() {
	maxOff := max(0, v.count-v.visible)
	v.Offset = max(0, min(v.Offset, maxOff))
}

// ScrollToBottom re-enables Follow and jumps to the last screen.
func (v *LogView) ScrollToBottom() {
	if v == nil {
		return
	}
	v.Follow = true
	v.Offset = max(0, v.count-v.visible)
}

// SetSelection sets a zero-based range, including (0,0) for the first row.
// A negative endpoint clears the selection.
func (v *LogView) SetSelection(anchor, active int) {
	v.Anchor, v.Active = anchor, active
	v.selected = anchor >= 0 && active >= 0
}

func (v *LogView) hasSelection() bool {
	// Honor explicit nonzero Anchor/Active pairs from existing callers.
	return v.Anchor >= 0 && v.Active >= 0 && (v.selected || v.Anchor != 0 || v.Active != 0)
}

// Click selects the hit row; shift extends the range from Anchor.
func (v *LogView) Click(id host.WidgetID, shift bool) bool {
	if v == nil {
		return false
	}
	i, ok := v.hits[id]
	if !ok {
		return false
	}
	if shift && v.hasSelection() {
		v.SetSelection(v.Anchor, i)
	} else {
		v.SetSelection(i, i)
	}
	return true
}

// SelectedText returns the selected rows' entry.Text joined with newlines.
func (v *LogView) SelectedText(src LogSource) string {
	if v == nil || src == nil || !v.hasSelection() {
		return ""
	}
	lo, hi := min(v.Anchor, v.Active), max(v.Anchor, v.Active)
	n := src.Len()
	lo, hi = max(0, lo), min(n-1, hi)
	if lo > hi {
		return ""
	}
	var b strings.Builder
	for i := lo; i <= hi; i++ {
		if i > lo {
			b.WriteByte('\n')
		}
		b.WriteString(src.At(i).Text)
	}
	return b.String()
}

func (v *LogView) Wheel(pt gfx.Point, delta int) bool {
	if v == nil || delta == 0 || !pointIn(v.view, pt) || v.visible <= 0 {
		return false
	}
	v.wheel += delta
	steps := v.wheel / 120
	if steps == 0 {
		return false
	}
	v.wheel -= steps * 120
	old := v.Offset
	v.Offset -= steps * 3
	v.clampOffset()
	if v.Offset != old {
		v.Follow = v.Offset >= max(0, v.count-v.visible)
	}
	return v.Offset != old
}

// IsScrollBar identifies the interactive track in the last frame.
// In DragView.Drag check this before forwarding the pointer to Drag.
func (v *LogView) IsScrollBar(id host.WidgetID) bool {
	return v != nil && id != 0 && id == v.barID && v.bar.travel > 0
}

// Drag claims the initial thumb press even if the offset has not changed.
func (v *LogView) Drag(y int32, start bool) bool {
	if v == nil || !v.IsScrollBar(v.barID) {
		return false
	}
	old := v.Offset
	v.Offset = v.bar.Drag(y, start)
	v.clampOffset()
	if v.Offset != old {
		v.Follow = v.Offset >= max(0, v.count-v.visible)
	}
	return start || v.Offset != old
}

func (v *LogView) Key(ev host.KeyEvent) bool {
	if v == nil || v.count == 0 {
		return false
	}
	switch ev.Key {
	case 33, 34, 35, 36, 38, 40:
	default:
		return false
	}
	if !v.hasSelection() && ev.Key == 40 {
		v.Active = -1 // The first Down selects row zero.
	} else {
		v.Active = max(0, min(v.Active, v.count-1))
	}
	switch ev.Key {
	case 38:
		v.Active = max(0, v.Active-1)
	case 40:
		v.Active = min(v.count-1, v.Active+1)
	case 33:
		v.Active = max(0, v.Active-max(1, v.visible))
	case 34:
		v.Active = min(v.count-1, v.Active+max(1, v.visible))
	case 36:
		v.Active = 0
	case 35:
		v.Active = v.count - 1
	}
	v.SetSelection(v.Active, v.Active)
	if v.Active < v.Offset {
		v.Offset = v.Active
	}
	if v.Active >= v.Offset+v.visible {
		v.Offset = v.Active - v.visible + 1
	}
	v.clampOffset()
	v.Follow = v.Offset >= max(0, v.count-v.visible)
	return true
}

// Draw reads only the visible source range and paints a monospaced virtual
// log list. Follow pins Offset to the tail before hit/selection handling.
func (v *LogView) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, b gfx.Rect, src LogSource) {
	if v == nil {
		return
	}
	v.barID = 0
	clear(v.hits)
	if f == nil || b.Right <= b.Left || b.Bottom <= b.Top || src == nil {
		return
	}
	c, px := f.Theme, f.Px
	v.count = max(0, src.Len())
	if v.Anchor >= v.count || v.Active >= v.count {
		v.SetSelection(-1, -1)
	}
	lineH := px(20)
	if lineH <= 0 {
		return
	}
	view := b
	if v.count > 0 {
		view.Right = max(b.Left, b.Right-px(12))
	}
	v.view = view
	v.visible = int((view.Bottom - view.Top) / lineH)
	if v.visible <= 0 {
		return
	}
	if v.Follow {
		v.Offset = max(0, v.count-v.visible)
	}
	v.clampOffset()
	if cmd != 0 {
		if v.hits == nil {
			v.hits = make(map[host.WidgetID]int)
		}
		v.barID = host.HashID(id, 2)
	}
	f.Fill(b, c.CardSurface)
	if v.count == 0 {
		f.Text(b, gfx.FontBody, c.Muted, "暂无日志", gfx.AlignCenter)
		v.bar = ScrollBar{}
		return
	}
	first, end := ListRange(v.count, v.Offset, view.Bottom-view.Top, lineH)
	v.Offset = first
	font := f.Fonts.Font(gfx.FontMono)
	gutter := int32(0)
	if v.ShowLineNo {
		gutter = px(50)
		f.Fill(rect(b.Left, b.Top, b.Left+gutter, b.Bottom), c.Bar)
	}
	timeW := px(68)
	levelW := px(30)
	textLeft := b.Left + gutter + px(6) + timeW + levelW
	if textLeft >= view.Right {
		textLeft = view.Right
	}
	for i := first; i < end; i++ {
		e := src.At(i)
		y := view.Top + int32(i-first)*lineH
		row := rect(view.Left, y, view.Right, y+lineH)
		selected := v.hasSelection() && i >= min(v.Anchor, v.Active) && i <= max(v.Anchor, v.Active)
		var st host.State
		rid := host.HashID(host.HashID(id, 1), uint64(i+1))
		if cmd != 0 {
			st = f.Hit(rid, cmd, row)
			v.hits[rid] = i
		}
		fill := c.CardSurface
		if i%2 != 0 {
			fill = c.Stripe
		}
		if st.Hovered {
			fill = c.Hover
		}
		if selected {
			fill = c.AccentSoft
		}
		f.Fill(row, fill)
		if v.ShowLineNo {
			f.Text(rect(b.Left, y, b.Left+gutter-px(4), y+lineH), gfx.FontMono, c.Muted, strconv.Itoa(i+1), gfx.AlignRight)
		}
		tx := b.Left + gutter + px(6)
		f.Text(rect(tx, y, tx+timeW-px(4), y+lineH), gfx.FontMono, c.Muted, e.Time, gfx.AlignLeft)
		lv := logLevelText(e.Level)
		f.Text(rect(tx+timeW, y, tx+timeW+levelW, y+lineH), gfx.FontMono, logLevelColor(c, e.Level), lv, gfx.AlignLeft)
		textRect := rect(textLeft, y, view.Right, y+lineH)
		if textRect.Right > textRect.Left {
			f.WithClip(textRect, func() {
				if v.Highlight != "" {
					for _, span := range logHighlightSpans(e.Text, v.Highlight) {
						pw, _ := font.MeasureText(f.DC, e.Text[:span[0]])
						if pw >= view.Right-textLeft+v.OffsetX {
							break
						}
						hw, _ := font.MeasureText(f.DC, e.Text[span[0]:span[1]])
						if hw > 0 {
							f.Fill(rect(textLeft-v.OffsetX+pw, y+px(2), textLeft-v.OffsetX+pw+hw, y+lineH-px(2)), c.WarningBg)
						}
					}
				}
				f.Text(rect(textLeft-v.OffsetX, y, view.Right, y+lineH), gfx.FontMono, c.Text, e.Text, gfx.AlignLeft)
			})
		}
	}
	track := rect(b.Right-px(12), b.Top, b.Right, b.Bottom)
	v.bar.Draw(f, v.barID, cmd, track, v.count, v.visible, v.Offset)
}
