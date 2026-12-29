package widget

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// OpenMessage presents one to three actions. Only a button invokes choose,
// with its zero-based index on the UI thread before the modal closes.
func OpenMessage(owner *host.Window, title, text string, buttons []string, choose func(int)) (*host.Window, error) {
	if owner == nil || owner.DPI() <= 0 {
		return nil, errors.New("winui: expected a message owner")
	}
	if len(buttons) < 1 || len(buttons) > 3 || strings.ContainsRune(text, 0) {
		return nil, errors.New("winui: expected message text and one to three actions")
	}
	for _, b := range buttons {
		if strings.TrimSpace(b) == "" || strings.ContainsRune(b, 0) {
			return nil, errors.New("winui: invalid message action")
		}
	}
	v := &messageView{text: host.Edit{Value: text, Multiline: true, ReadOnly: true}, buttons: slices.Clone(buttons), choose: choose}
	// Measure before creating the HWND to avoid a resize on first paint.
	const width = 420
	dpi := owner.DPI()
	fonts := gfx.NewFontSet(dpi, gfx.QualityStandard)
	bodyW := (width - 32) * dpi / 96
	tw, th := fonts.Font(gfx.FontBody).WrappedSize(0, text, bodyW)
	fonts.Close()
	// Caption, margins, actions and a little breathing room for the text.
	height := int32(min(320, max(160, 38+32+44+12+(int64(th)*96+int64(dpi)-1)/int64(dpi))))
	if tw > bodyW {
		height = 240
	}
	return owner.OpenModal(host.Options{Title: title, Width: width, Height: height}, v)
}

type messageView struct {
	text                       host.Edit
	buttons                    []string
	choose                     func(int)
	closed                     bool
	measuredDPI, measuredWidth int32
	textW, textH               int32
}

func (v *messageView) Draw(f *host.Frame) {
	b, px := f.Bounds, f.Px
	f.Fill(b, f.Theme.CardSurface)
	b = inset(b, px(16))
	msg := b
	msg.Bottom -= px(44)
	// Recheck the real client area after work-area clamping or a DPI change.
	available := msg.Right - msg.Left
	if v.measuredDPI != f.DPI || v.measuredWidth != available {
		v.measuredDPI, v.measuredWidth = f.DPI, available
		v.textW, v.textH = f.Fonts.Font(gfx.FontBody).WrappedSize(f.DC, v.text.Value, available)
	}
	if v.textW <= available && v.textH <= msg.Bottom-msg.Top && v.textH > 0 {
		msg.Top += (msg.Bottom - msg.Top - v.textH) / 2
		f.TextWrapped(msg, gfx.FontBody, f.Theme.Text, v.text.Value)
	} else if v.text.Value != "" {
		if _, err := TextField(f, f.ID(1), &v.text, msg); err != nil {
			f.TextWrapped(msg, gfx.FontBody, f.Theme.Text, v.text.Value)
		}
	}
	gap := px(8)
	width := min(px(116), (b.Right-b.Left+gap)/int32(len(v.buttons))-gap)
	for i, label := range v.buttons {
		right := b.Right - int32(len(v.buttons)-1-i)*(width+gap)
		style := Style(0)
		if i == len(v.buttons)-1 {
			style = Primary
		}
		Button(f, f.ID(uint64(i+2)), host.CommandID(i+1), rect(right-width, b.Bottom-px(32), right, b.Bottom), label, style)
	}
}
func (v *messageView) Activate(w *host.Window, _ host.WidgetID, c host.CommandID) {
	if v.closed || c < 1 || c > host.CommandID(len(v.buttons)) {
		return
	}
	v.closed = true
	w.Close()
	if v.choose != nil {
		v.choose(int(c) - 1)
	}
}

// OpenDatePicker edits a local calendar value in the initial time zone.
// With clock enabled the result has minute precision, otherwise local midnight.
// Only Apply invokes choose. A zero initial value starts at the current time.
func OpenDatePicker(owner *host.Window, initial time.Time, clock bool, choose func(time.Time)) (*host.Window, error) {
	if initial.IsZero() {
		initial = time.Now()
	}
	if initial.Year() < 1 || initial.Year() > 9999 {
		return nil, errors.New("winui: date out of range")
	}
	v := &dateView{date: initial, clock: clock, choose: choose}
	height := int32(394)
	if clock {
		height += 42
	}
	return owner.OpenModal(host.Options{Title: "选择日期", Width: 354, Height: height}, v)
}

type dateView struct {
	date          time.Time
	clock, closed bool
	choose        func(time.Time)
}

func days(y int, m time.Month) int { return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day() }
func (v *dateView) shift(delta int) {
	y, m, d := v.date.Date()
	next := time.Date(y, m+time.Month(delta), 1, 0, 0, 0, 0, time.UTC)
	if next.Year() < 1 || next.Year() > 9999 {
		return
	}
	y, m = next.Year(), next.Month()
	v.date = time.Date(y, m, min(d, days(y, m)), v.date.Hour(), v.date.Minute(), 0, 0, v.date.Location())
}
func (v *dateView) Draw(f *host.Frame) {
	b, px, c := f.Bounds, f.Px, f.Theme
	f.Fill(b, c.CardSurface)
	b = inset(b, px(12))
	y, m, d := v.date.Date()
	top := b.Top
	btn := func(k int, r gfx.Rect, label string, style Style) {
		Button(f, f.ID(uint64(k)), host.CommandID(k), r, label, style)
	}
	for i, label := range []string{"«", "‹", "›", "»"} {
		x := b.Left + int32(i)*px(34)
		if i >= 2 {
			x = b.Right - int32(4-i)*px(34)
		}
		btn(i+1, rect(x, top, x+px(32), top+px(30)), label, 0)
	}
	f.Text(rect(b.Left+px(68), top, b.Right-px(68), top+px(30)), gfx.FontBodyBold, c.Text, fmt.Sprintf("%d 年 %d 月", y, m), gfx.AlignCenter)
	top += px(34)
	col := func(i int) int32 { return b.Left + (b.Right-b.Left)*int32(i)/7 }
	for i, label := range []string{"一", "二", "三", "四", "五", "六", "日"} {
		f.Text(rect(col(i), top, col(i+1), top+px(25)), gfx.FontSub, c.Muted, label, gfx.AlignCenter)
	}
	top += px(26)
	first := (int(time.Date(y, m, 1, 0, 0, 0, 0, time.UTC).Weekday()) + 6) % 7
	rowHeight := (b.Bottom - px(44) - top) / 6
	if v.clock {
		rowHeight = (b.Bottom - px(86) - top) / 6
	}
	for day := 1; day <= days(y, m); day++ {
		index := day - 1 + first
		x, r := index%7, top+int32(index/7)*rowHeight
		style := Style(0)
		if day == d {
			style = Primary
		}
		btn(10+day, inset(rect(col(x), r, col(x+1), r+rowHeight), px(1)), strconv.Itoa(day), style)
	}
	if v.clock {
		t := b.Bottom - px(78)
		btn(5, rect(b.Left, t, col(3), t+px(32)), fmt.Sprintf("%02d 时", v.date.Hour()), Dropdown)
		btn(6, rect(col(4), t, b.Right, t+px(32)), fmt.Sprintf("%02d 分", v.date.Minute()), Dropdown)
	}
	btn(7, rect(b.Right-px(168), b.Bottom-px(32), b.Right-px(88), b.Bottom), "取消", 0)
	btn(8, rect(b.Right-px(80), b.Bottom-px(32), b.Right, b.Bottom), "应用", Primary)
}
func (v *dateView) Activate(w *host.Window, id host.WidgetID, c host.CommandID) {
	if v.closed {
		return
	}
	y, m, d := v.date.Date()
	h, n := v.date.Hour(), v.date.Minute()
	switch {
	case c >= 1 && c <= 4:
		v.shift([...]int{-12, -1, 1, 12}[c-1])
		return
	case (c == 5 || c == 6) && v.clock:
		count, start, selected := 24, 100, h
		if c == 6 {
			count, start, selected = 60, 200, n
		}
		items := make([]MenuItem, count)
		for i := range items {
			items[i] = MenuItem{Command: host.CommandID(start + i), Label: fmt.Sprintf("%02d", i), Checked: i == selected}
		}
		OpenMenu(w, id, items)
		return
	case c == 7 || c == 8:
		v.closed = true
		w.Close()
		if c == 8 && v.choose != nil {
			if !v.clock {
				h, n = 0, 0
			}
			v.choose(time.Date(y, m, d, h, n, 0, 0, v.date.Location()))
		}
		return
	case c >= 11 && c <= host.CommandID(10+days(y, m)):
		d = int(c) - 10
	case v.clock && c >= 100 && c < 124:
		h = int(c) - 100
	case v.clock && c >= 200 && c < 260:
		n = int(c) - 200
	default:
		return
	}
	v.date = time.Date(y, m, d, h, n, 0, 0, v.date.Location())
}
