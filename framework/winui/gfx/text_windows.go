package gfx

import (
	"unicode/utf8"

	"github.com/soldors/winui/internal/win32"
)

// Font borrows a primary HFONT and an optional CJK fallback on one UI thread.
// A Font is valid only while both of its source fonts are alive.
type Font struct{ Primary, Fallback uintptr }

type Alignment uintptr

const (
	AlignLeft Alignment = iota
	AlignCenter
	AlignRight
)

// IsCJKRune classifies CJK ideographs and Chinese/full-width punctuation that
// cannot be rendered by the monospaced Latin stacks.  Common typography
// symbols (· — … → ×) deliberately stay on the original monospaced path.
func IsCJKRune(r rune) bool {
	return (r >= 0x2E80 && r <= 0x9FFF) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE30 && r <= 0xFE4F) ||
		(r >= 0xFF00 && r <= 0xFFEF)
}

// ContainsCJK does a byte-level ASCII fast scan first: pure ASCII returns
// false without allocating.
func ContainsCJK(s string) bool {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return false
	}
	for _, r := range s {
		if IsCJKRune(r) {
			return true
		}
	}
	return false
}

// forEachCJKRun splits s into consecutive non-CJK / CJK substrings without
// allocating slices.  Returning false from fn stops iteration.
func forEachCJKRun(s string, fn func(seg string, cjk bool) bool) {
	if s == "" || fn == nil {
		return
	}
	first, size := utf8.DecodeRuneInString(s)
	cur := IsCJKRune(first)
	start := 0
	for i := size; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		next := IsCJKRune(r)
		if next != cur {
			if !fn(s[start:i], cur) {
				return
			}
			start, cur = i, next
		}
		i += n
	}
	fn(s[start:], cur)
}

func (f Font) runs(text string, visit func(string, uintptr) bool) {
	if f.Fallback == 0 || !ContainsCJK(text) {
		visit(text, f.Primary)
		return
	}
	forEachCJKRun(text, func(run string, cjk bool) bool {
		if cjk {
			return visit(run, f.Fallback)
		}
		return visit(run, f.Primary)
	})
}

// MeasureText measures a single line in pixels. A zero DC borrows a
// screen DC for this call, so layout also works outside WM_PAINT.
func (f Font) MeasureText(dc uintptr, text string) (width, height int32) {
	if text == "" || f.Primary == 0 {
		return 0, 0
	}
	keyDC := dc
	if dc == 0 {
		dc = win32.ScreenDC()
		if dc == 0 {
			return 0, 0
		}
		defer win32.ReleaseScreenDC(dc)
	}
	owner := measureOwner(f)
	var key measureKey
	cacheable := owner != nil && len(text) <= measureTextLimit
	if cacheable {
		key = owner.measureKey(f, keyDC, text, false, 0)
		if v, ok := owner.measures.lookup(key); ok {
			win32.RecordMeasure(false)
			return v.width, v.height
		}
	}
	win32.RecordMeasure(true)
	f.runs(text, func(s string, h uintptr) bool {
		w, line := win32.Extent(dc, h, s)
		width += w
		height = max(height, line)
		return true
	})
	if cacheable && (width != 0 || height != 0) {
		owner.measures.store(key, measureSize{width, height})
	}
	return
}

// DrawText uses the same run boundaries as MeasureText. The last visible
// run and its ellipsis are clipped to the supplied rectangle.
func (f Font) DrawText(dc uintptr, rect Rect, color Color, text string, align Alignment) {
	avail := rect.Right - rect.Left
	if dc == 0 || f.Primary == 0 || avail <= 0 || rect.Bottom <= rect.Top || text == "" {
		return
	}
	if align != AlignCenter && align != AlignRight {
		align = AlignLeft
	}
	ink := color.ColorRef()
	if f.Fallback == 0 || !ContainsCJK(text) {
		win32.Text(dc, f.Primary, rect, ink, text, win32.SingleLine|win32.Ellipsis|uintptr(align))
		return
	}
	total, _ := f.MeasureText(dc, text)
	x := rect.Left
	budget := avail
	if total > avail {
		ell, _ := win32.Extent(dc, f.Fallback, "…")
		budget = max(0, avail-ell)
	} else if align == AlignRight {
		x = rect.Right - total
	} else if align == AlignCenter {
		x += (avail - total) / 2
	}
	f.runs(text, func(seg string, h uintptr) bool {
		w, _ := win32.Extent(dc, h, seg)
		fits := w <= budget
		if !fits {
			seg, w = fitRun(dc, h, seg, budget)
		}
		if seg != "" && x < rect.Right {
			r := Rect{Left: x, Top: rect.Top, Right: min(rect.Right, x+max(1, w)), Bottom: rect.Bottom}
			win32.Text(dc, h, r, ink, seg, win32.SingleLine)
			x += w
			budget -= w
		}
		return fits
	})
	if total > avail && x < rect.Right {
		rect.Left = x
		win32.Text(dc, f.Fallback, rect, ink, "…", win32.SingleLine)
	}
}

// A byte search rounds each midpoint up to a UTF-8 boundary. Never split a
// surrogate pair or allocate a rune slice proportional to a long line.
func fitRun(dc, h uintptr, s string, budget int32) (string, int32) {
	lo, hi := 0, len(s)
	var width int32
	for lo < hi {
		mid := lo + (hi-lo+1)/2
		for mid < hi && !utf8.RuneStart(s[mid]) {
			mid++
		}
		w, _ := win32.Extent(dc, h, s[:mid])
		if w <= budget {
			lo, width = mid, w
		} else {
			_, n := utf8.DecodeLastRuneInString(s[:mid])
			hi = mid - n
		}
	}
	return s[:lo], width
}

// Wrapped text uses one font for the whole paragraph so GDI's line
// breaking and DT_CALCRECT always agree, even for mixed scripts.
func (f Font) paragraph(text string) uintptr {
	if f.Fallback != 0 && ContainsCJK(text) {
		return f.Fallback
	}
	return f.Primary
}

func (f Font) WrappedHeight(dc uintptr, text string, width int32) int32 {
	_, h := f.WrappedSize(dc, text, width)
	return h
}

// WrappedSize measures a paragraph using DrawWrapped's line breaking.
// Unbreakable spans can produce a width larger than the available space.
func (f Font) WrappedSize(dc uintptr, text string, width int32) (int32, int32) {
	if width <= 0 || text == "" || f.Primary == 0 {
		return 0, 0
	}
	keyDC := dc
	if dc == 0 {
		dc = win32.ScreenDC()
		if dc == 0 {
			return 0, 0
		}
		defer win32.ReleaseScreenDC(dc)
	}
	owner := measureOwner(f)
	var key measureKey
	cacheable := owner != nil && len(text) <= measureTextLimit
	if cacheable {
		key = owner.measureKey(f, keyDC, text, true, width)
		if v, ok := owner.measures.lookup(key); ok {
			win32.RecordMeasure(false)
			return v.width, v.height
		}
	}
	win32.RecordMeasure(true)
	w, h := win32.TextSize(dc, f.paragraph(text), Rect{Right: width}, 0, text, win32.Wrap|win32.CalcRect)
	if cacheable && (w != 0 || h != 0) {
		owner.measures.store(key, measureSize{w, h})
	}
	return w, h
}

func (f Font) DrawWrapped(dc uintptr, rect Rect, color Color, text string) {
	if f.Primary != 0 && rect.Right > rect.Left && rect.Bottom > rect.Top {
		win32.Text(dc, f.paragraph(text), rect, color.ColorRef(), text, win32.Wrap)
	}
}
