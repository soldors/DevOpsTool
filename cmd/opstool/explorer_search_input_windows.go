package main

import (
	"sort"

	"github.com/twgh/xcgui/wapi"
)

type objectSearchField struct {
	field, caret wapi.RECT
	nativeCaret  wapi.RECT
}

var (
	objectSearchCreateCaret = user32.NewProc("CreateCaret")
	objectSearchSetCaret    = user32.NewProc("SetCaretPos")
	objectSearchShowCaret   = user32.NewProc("ShowCaret")
	objectSearchFreeCaret   = user32.NewProc("DestroyCaret")
)

func (d *nativeWindow) paintObjectSearch(dc uintptr, field wapi.RECT, font uintptr, placeholder string,
	fill, border, textColor, muted uint32) {
	if field.Right <= field.Left || field.Bottom <= field.Top {
		return
	}
	p, px := d.painter, d.px
	aaFillRoundRect(dc, p, field, px(7), fill)
	aaStrokeRoundRect(dc, p, field, px(7), border, px(1))
	searchButton := box(field.Left+px(4), field.Top+(field.Bottom-field.Top-px(23))/2, px(23), px(23))
	s := d.explorerSearchSession()
	canSubmit := s != nil && s.explorer.tab == v4TabObjects && d.hasSQLExplorer()
	iconColor := muted
	if canSubmit && d.hoverIn(searchButton) {
		aaFillRoundRect(dc, p, searchButton, px(4), p.col().Hover)
		iconColor = p.col().Accent
	}
	v4SearchIcon(dc, centeredSquare(searchButton, px(13)), iconColor)

	filter := d.app.sidebarFilter
	text := filter + d.compositionText("sql-obj-search")
	textLeft := field.Left + px(28)
	textRight := field.Right - px(9)
	clear := box(field.Right-px(26), field.Top+(field.Bottom-field.Top-px(18))/2, px(18), px(18))
	if filter != "" {
		textRight = clear.Left - px(3)
	}

	// The filter edits at its end. Keep the latest characters and caret visible in a narrow panel.
	caretWidth := px(1)
	if textRight > textLeft+caretWidth {
		textBox := box(textLeft, field.Top, textRight-textLeft-caretWidth, field.Bottom-field.Top)
		if text == "" {
			p.textLeft(dc, textBox, font, muted, placeholder)
		} else {
			text = objectSearchVisibleTail(dc, font, text, textBox.Right-textBox.Left)
			p.textLeft(dc, textBox, font, textColor, text)
		}
		x := min(textBox.Right, textLeft+textWidth(dc, font, text))
		height := px(16)
		d.objectSearch.caret = box(x, field.Top+(field.Bottom-field.Top-height)/2, caretWidth, height)
	} else {
		d.objectSearch.caret = wapi.RECT{}
	}
	d.objectSearch.field = field
	d.hits.addFocus(field, act("sql-obj-search", "", 0), "搜索连接或对象")
	if canSubmit {
		d.hits.addFocus(searchButton, act("sql-obj-search-submit", "", 0), "搜索已打开的连接")
	}
	if filter != "" {
		if d.hoverIn(clear) {
			aaFillRoundRect(dc, p, clear, px(4), d.painter.col().Hover)
		}
		aaLine(dc, clear.Left+px(5), clear.Top+px(5), clear.Right-px(5), clear.Bottom-px(5), muted, 1.3)
		aaLine(dc, clear.Left+px(5), clear.Bottom-px(5), clear.Right-px(5), clear.Top+px(5), muted, 1.3)
		// Register after the field so the clear button receives clicks ahead of the field.
		d.hits.addFocus(clear, act("sql-obj-search-clear", "", 0), "清除搜索")
	}
}

func objectSearchVisibleTail(dc uintptr, font uintptr, text string, width int32) string {
	if textWidth(dc, font, text) <= width {
		return text
	}
	runes := []rune(text)
	start := sort.Search(len(runes), func(start int) bool {
		return textWidth(dc, font, string(runes[start:])) <= width
	})
	return string(runes[start:])
}

// Let Windows blink the caret using the user's system settings.
func (d *nativeWindow) syncObjectSearchCaret() {
	focused, _, _ := uiaNativeFocus.Call()
	hit, ok := d.hits.focusRect(d.focusIndex)
	next := d.objectSearch.caret
	if focused != d.hwnd || d.hwnd == 0 || !d.keyboardFocus || !ok ||
		hit.action.kind != "sql-obj-search" || hit.rect != d.objectSearch.field || next == (wapi.RECT{}) {
		d.destroyObjectSearchCaret()
		return
	}
	current := d.objectSearch.nativeCaret
	if current == next {
		return
	}
	width, height := next.Right-next.Left, next.Bottom-next.Top
	if current != (wapi.RECT{}) && width == current.Right-current.Left && height == current.Bottom-current.Top {
		if moved, _, _ := objectSearchSetCaret.Call(uintptr(next.Left), uintptr(next.Top)); moved != 0 {
			d.objectSearch.nativeCaret = next
		}
		return
	}
	d.destroyObjectSearchCaret()
	if created, _, _ := objectSearchCreateCaret.Call(d.hwnd, 0, uintptr(width), uintptr(height)); created == 0 {
		return
	}
	d.objectSearch.nativeCaret = next
	if moved, _, _ := objectSearchSetCaret.Call(uintptr(next.Left), uintptr(next.Top)); moved == 0 {
		d.destroyObjectSearchCaret()
		return
	}
	if shown, _, _ := objectSearchShowCaret.Call(d.hwnd); shown == 0 {
		d.destroyObjectSearchCaret()
	}
}

func (d *nativeWindow) destroyObjectSearchCaret() {
	if d.objectSearch.nativeCaret != (wapi.RECT{}) {
		objectSearchFreeCaret.Call()
		d.objectSearch.nativeCaret = wapi.RECT{}
	}
}
