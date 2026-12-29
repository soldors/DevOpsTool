package widget

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// DateRange is an inclusive range of local calendar dates. Both fields are
// local midnight and End is never before Start.
type DateRange struct {
	Start, End time.Time
}

func dateDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func normalizeDateRange(v DateRange) DateRange {
	if v.Start.IsZero() && v.End.IsZero() {
		return v
	}
	if v.Start.IsZero() {
		v.Start = v.End
	}
	if v.End.IsZero() {
		v.End = v.Start
	}
	v.Start, v.End = dateDay(v.Start), dateDay(v.End)
	if v.End.Before(v.Start) {
		v.Start, v.End = v.End, v.Start
	}
	return v
}

func dateRangePreset(kind int, now time.Time) DateRange {
	d := dateDay(now)
	switch kind {
	case 1:
		return DateRange{Start: d.AddDate(0, 0, -6), End: d}
	case 2:
		return DateRange{Start: d.AddDate(0, 0, -29), End: d}
	case 3:
		first := time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, d.Location())
		return DateRange{Start: first, End: d}
	default:
		return DateRange{Start: d, End: d}
	}
}

func sameDate(a, b time.Time) bool {
	y1, m1, d1 := a.Date()
	y2, m2, d2 := b.Date()
	return y1 == y2 && m1 == m2 && d1 == d2
}

func sameDateRange(a, b DateRange) bool {
	return sameDate(a.Start, b.Start) && sameDate(a.End, b.End)
}

type dateRangeView struct {
	start, end time.Time
	month      time.Time
	now        time.Time
	pending    time.Time
	awaiting   bool
	closed     bool
	choose     func(DateRange)
}

func (v *dateRangeView) shift(delta int) {
	next := time.Date(v.month.Year(), v.month.Month()+time.Month(delta), 1, 0, 0, 0, 0, v.month.Location())
	if next.Year() < 1 || next.Year() > 9999 {
		return
	}
	v.month = next
}

func (v *dateRangeView) setRange(r DateRange) {
	r = normalizeDateRange(r)
	v.start, v.end = r.Start, r.End
	v.month = time.Date(r.Start.Year(), r.Start.Month(), 1, 0, 0, 0, 0, r.Start.Location())
	v.awaiting = false
	v.pending = time.Time{}
}

func (v *dateRangeView) clickDay(day int) {
	d := time.Date(v.month.Year(), v.month.Month(), day, 0, 0, 0, 0, v.month.Location())
	if !v.awaiting {
		v.start, v.end = d, d
		v.pending = d
		v.awaiting = true
		return
	}
	if d.Before(v.pending) {
		v.start, v.end = d, v.pending
	} else {
		v.start, v.end = v.pending, d
	}
	v.awaiting = false
	v.pending = time.Time{}
}

func (v *dateRangeView) Draw(f *host.Frame) {
	b, px, c := f.Bounds, f.Px, f.Theme
	f.Fill(b, c.CardSurface)
	b = inset(b, px(12))
	top := b.Top
	labels := []string{"今天", "近 7 天", "近 30 天", "本月"}
	gap := px(6)
	w := (b.Right - b.Left - 3*gap) / 4
	for i, label := range labels {
		x := b.Left + int32(i)*(w+gap)
		style := Style(0)
		if sameDateRange(DateRange{Start: v.start, End: v.end}, dateRangePreset(i, v.now)) {
			style = Selected
		}
		Button(f, f.ID(uint64(i+1)), host.CommandID(i+1), rect(x, top, x+w, top+px(30)), label, style)
	}
	top += px(38)
	for i, label := range []string{"«", "‹", "›", "»"} {
		x := b.Left + int32(i)*px(34)
		if i >= 2 {
			x = b.Right - int32(4-i)*px(34)
		}
		Button(f, f.ID(uint64(i+5)), host.CommandID(i+5), rect(x, top, x+px(32), top+px(30)), label, 0)
	}
	f.Text(rect(b.Left+px(68), top, b.Right-px(68), top+px(30)), gfx.FontBodyBold, c.Text,
		fmt.Sprintf("%d 年 %d 月", v.month.Year(), v.month.Month()), gfx.AlignCenter)
	top += px(34)
	col := func(i int) int32 { return b.Left + (b.Right-b.Left)*int32(i)/7 }
	for i, label := range []string{"一", "二", "三", "四", "五", "六", "日"} {
		f.Text(rect(col(i), top, col(i+1), top+px(25)), gfx.FontSub, c.Muted, label, gfx.AlignCenter)
	}
	top += px(26)
	y, m, _ := v.month.Date()
	first := (int(time.Date(y, m, 1, 0, 0, 0, 0, time.UTC).Weekday()) + 6) % 7
	rowHeight := (b.Bottom - px(44) - top) / 6
	for day := 1; day <= days(y, m); day++ {
		index := day - 1 + first
		x, r := index%7, top+int32(index/7)*rowHeight
		d := time.Date(y, m, day, 0, 0, 0, 0, v.month.Location())
		style := Style(0)
		if sameDate(d, v.start) || sameDate(d, v.end) {
			style = Primary
		} else if d.After(v.start) && d.Before(v.end) {
			style = Selected
		}
		Button(f, f.ID(uint64(100+day)), host.CommandID(100+day),
			inset(rect(col(x), r, col(x+1), r+rowHeight), px(1)), strconv.Itoa(day), style)
	}
	f.Text(rect(b.Left, b.Bottom-px(32), b.Right-px(176), b.Bottom), gfx.FontSub, c.Muted,
		fmt.Sprintf("%s 至 %s", v.start.Format("2006-01-02"), v.end.Format("2006-01-02")), gfx.AlignLeft)
	Button(f, f.ID(9), 9, rect(b.Right-px(168), b.Bottom-px(32), b.Right-px(88), b.Bottom), "取消", 0)
	Button(f, f.ID(10), 10, rect(b.Right-px(80), b.Bottom-px(32), b.Right, b.Bottom), "应用", Primary)
}

func (v *dateRangeView) Activate(w *host.Window, _ host.WidgetID, c host.CommandID) {
	if v.closed {
		return
	}
	switch {
	case c >= 1 && c <= 4:
		v.setRange(dateRangePreset(int(c)-1, v.now))
	case c >= 5 && c <= 8:
		v.shift([...]int{-12, -1, 1, 12}[c-5])
	case c == 9 || c == 10:
		v.closed = true
		out := DateRange{Start: v.start, End: v.end}
		w.Close()
		if c == 10 && v.choose != nil {
			v.choose(out)
		}
	case c >= 101 && c <= 131:
		day := int(c) - 100
		y, m, _ := v.month.Date()
		if day <= days(y, m) {
			v.clickDay(day)
		}
	}
}

// OpenDateRangePicker opens a modal two-click range calendar with four
// presets. Only Apply invokes choose; selecting a range then applying returns
// local-midnight Start/End with End on or after Start.
func OpenDateRangePicker(owner *host.Window, initial DateRange, choose func(DateRange)) (*host.Window, error) {
	if owner == nil {
		return nil, errors.New("winui: date range picker needs an owner")
	}
	initial = normalizeDateRange(initial)
	if initial.Start.IsZero() {
		now := time.Now()
		initial = DateRange{Start: dateDay(now), End: dateDay(now)}
	}
	if initial.Start.Year() < 1 || initial.Start.Year() > 9999 || initial.End.Year() < 1 || initial.End.Year() > 9999 {
		return nil, errors.New("winui: date range out of bounds")
	}
	now := time.Now().In(initial.Start.Location())
	v := &dateRangeView{
		start: initial.Start, end: initial.End,
		month: time.Date(initial.Start.Year(), initial.Start.Month(), 1, 0, 0, 0, 0, initial.Start.Location()),
		now:   now, choose: choose,
	}
	return owner.OpenModal(host.Options{Title: "选择日期范围", Width: 520, Height: 430}, v)
}

// DateRangeField paints a form trigger showing the range or placeholder.
func DateRangeField(f *host.Frame, id host.WidgetID, cmd host.CommandID, r gfx.Rect, v DateRange, placeholder string, disabled bool) host.State {
	label := placeholder
	n := normalizeDateRange(v)
	if !n.Start.IsZero() && !n.End.IsZero() {
		if sameDate(n.Start, n.End) {
			label = n.Start.Format("2006-01-02")
		} else {
			label = fmt.Sprintf("%s – %s", n.Start.Format("2006-01-02"), n.End.Format("2006-01-02"))
		}
	}
	style := Dropdown
	if disabled {
		style |= Disabled
	}
	return Button(f, id, cmd, r, label, style)
}
