package main

import (
	"encoding/json"
	"fmt"
	"github.com/twgh/xcgui/wapi"
	"sort"
	"strings"
	"unicode/utf8"
)

type apiBodyEditor struct {
	doc             string
	view            uint64
	pos, top, limit int // byte offset, visual rows
	reveal          bool
	index           apiLineIndex
	area            wapi.RECT
	rows            []apiCodeRow
	diagnostic      string
}

func (a *apiState) editor() *apiBodyEditor {
	e := &a.bodyEditor
	if e.doc != a.body || e.view != a.viewID {
		*e = apiBodyEditor{doc: a.body, view: a.viewID, pos: len(a.body)}
	}
	return e
}

func (a *apiState) replaceBody(start, end int, text string) {
	e := a.editor()
	a.inputEdit = apiInputEdit{target: composeTarget{module: moduleAPI, field: act("api-body", "", 0), apiView: a.viewID}, before: a.body, caret: int32(e.pos), undo: true}
	a.body = a.body[:start] + text + a.body[end:]
	a.inputEdit.after = a.body
	e.rows = nil
	e.doc = a.body
	e.pos = start + len(text)
	e.reveal = true
	e.diagnostic = ""
	a.editField = "body"
}

func (a *apiState) editBody(text string, back, replace bool) {
	e := a.editor()
	lo, hi := e.pos, e.pos
	if replace {
		lo, hi = 0, len(a.body)
	} else if back {
		if lo == 0 {
			return
		}
		_, n := utf8.DecodeLastRuneInString(a.body[:lo])
		lo -= n
	} else if text == "\n" {
		line := a.body[strings.LastIndexByte(a.body[:lo], '\n')+1 : lo]
		text += line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		trimmed := strings.TrimRight(line, " \t")
		if strings.HasSuffix(trimmed, "{") || strings.HasSuffix(trimmed, "[") ||
			(strings.HasSuffix(trimmed, ">") && !strings.HasPrefix(trimmed, "</") &&
				!strings.HasSuffix(trimmed, "/>") && !strings.HasSuffix(trimmed, "?>") &&
				!strings.HasPrefix(trimmed, "<![CDATA[") && !strings.HasPrefix(trimmed, "<!--")) {
			text += "  "
		}
	}
	a.replaceBody(lo, hi, text)
}

func (d *nativeWindow) bodyKey(key uintptr) bool {
	if d.inputTarget().field.kind != "api-body" || d.ime.active {
		return false
	}
	a := &d.app.api
	e := a.editor()
	s, pos := a.body, e.pos
	switch key {
	case vkLeft:
		_, n := utf8.DecodeLastRuneInString(s[:pos])
		pos -= n
	case vkRight:
		_, n := utf8.DecodeRuneInString(s[pos:])
		pos += n
	case vkDelete:
		_, n := utf8.DecodeRuneInString(s[pos:])
		if n > 0 {
			a.replaceBody(pos, pos+n, "")
		}
	case vkHome, vkEnd, vkUp, vkDown:
		starts := e.index.starts
		if len(starts) == 0 || e.index.text != s {
			starts = []int{0}
			for i, r := range s {
				if r == '\n' {
					starts = append(starts, i+1)
				}
			}
		}
		row := sort.SearchInts(starts, pos+1) - 1
		col := utf8.RuneCountInString(s[starts[row]:pos])
		if key == vkUp {
			row = max(0, row-1)
		} else if key == vkDown {
			row = min(len(starts)-1, row+1)
		}
		pos = starts[row]
		end := len(s)
		if row+1 < len(starts) {
			end = starts[row+1]
			if s[end-1] == '\n' {
				end--
			}
		}
		if key == vkEnd {
			pos = end
		} else if key != vkHome {
			for ; col > 0 && pos < end; col-- {
				_, n := utf8.DecodeRuneInString(s[pos:end])
				pos += n
			}
		}
	default:
		return false
	}
	e.pos = pos
	e.reveal = true
	d.invalidate()
	return true
}

func (d *nativeWindow) bodyClick(x, y int32) {
	a := &d.app.api
	e := a.editor()
	a.editField = "body"
	i := int((y - e.area.Top) / d.px(18))
	if i >= 0 && i < len(e.rows) {
		r := e.rows[i]
		dc, _, _ := procGetDC.Call(d.hwnd)
		if dc != 0 {
			defer procReleaseDC.Call(d.hwnd, dc)
			runes := []rune(r.text)
			// Search only visible glyphs, even for very long unwrapped JSON strings.
			rel := x - e.area.Left
			width := func(i int) int32 { return textWidth(dc, d.painter.code, string(runes[:i])) }
			n := sort.Search(len(runes), func(i int) bool { return width(i) >= rel })
			if n > 0 && rel-width(n-1) < width(n)-rel {
				n--
			}
			e.pos = r.start + len(string(runes[:n]))
		}
	} else {
		e.pos = len(a.body)
	}
	e.reveal = true
	d.invalidate()
}

func (d *nativeWindow) validateBody() {
	a := &d.app.api
	e := a.editor()
	kind := normalizeAPIBodyKind(a.bodyType)
	switch kind {
	case apiBodyXML:
		line, err := validateAPIXML(a.body)
		if err == nil {
			e.diagnostic = "XML 格式正确"
		} else {
			e.diagnostic = err.Error()
			if line > 0 {
				pos := 0
				for n := 1; n < line && pos < len(a.body); n++ {
					if i := strings.IndexByte(a.body[pos:], '\n'); i >= 0 {
						pos += i + 1
					} else {
						pos = len(a.body)
					}
				}
				e.pos = pos
				e.reveal = true
			}
			d.focusAfterPaint = act("api-body", "", 0)
			a.editField = "body"
		}
	case apiBodyJSON:
		var raw json.RawMessage
		err := json.Unmarshal([]byte(a.body), &raw)
		e.diagnostic = "JSON 格式正确"
		if se, ok := err.(*json.SyntaxError); ok {
			pos := max(0, min(len(a.body), int(se.Offset)-1))
			for pos > 0 && pos < len(a.body) && !utf8.RuneStart(a.body[pos]) {
				pos--
			}
			prefix := a.body[:pos]
			e.pos = pos
			e.reveal = true
			e.diagnostic = fmt.Sprintf("JSON 错误 · 第 %d 行，第 %d 列", strings.Count(prefix, "\n")+1, utf8.RuneCountInString(prefix[strings.LastIndexByte(prefix, '\n')+1:])+1)
			d.focusAfterPaint = act("api-body", "", 0)
			a.editField = "body"
		}
	default:
		e.diagnostic = apiBodyKindLabel(kind) + " 请求体按原文发送"
	}
	d.setToast(e.diagnostic)
	d.invalidate()
}

func (d *nativeWindow) paintBodyEditor(dc uintptr, r wapi.RECT) {
	a, p, px := &d.app.api, d.painter, d.px
	e := a.editor()
	if r.Bottom-r.Top < px(18) {
		return
	}
	e.index.prepare(d, dc, p, r, a.body, a.bodyWrap)
	visible := int((r.Bottom - r.Top) / px(18))
	row := sort.SearchInts(e.index.starts, e.pos+1) - 1
	e.limit = max(0, len(e.index.starts)-visible)
	if e.reveal {
		e.top = max(row-visible+1, min(row, e.top))
		e.reveal = false
	}
	e.top = max(0, min(e.limit, e.top))
	e.area = r
	if a.bodyLineNo {
		e.area.Left += px(44)
	}
	e.rows = e.index.window(e.top, visible)
	// Bound per-line GDI measurements, and keep the insertion point visible on unwrapped lines.
	for i := range e.rows {
		line := &e.rows[i]
		if i+e.top == row && a.editField == "body" {
			end := e.pos - line.start
			start := end
			for start > 0 {
				_, n := utf8.DecodeLastRuneInString(line.text[:start])
				if textWidth(dc, p.code, line.text[start-n:end]) > e.area.Right-e.area.Left-px(5) {
					break
				}
				start -= n
			}
			line.start += start
			line.text = line.text[start:]
		}
		if len(line.text) > 4096 {
			end := 4096
			for !utf8.RuneStart(line.text[end]) {
				end--
			}
			line.text = line.text[:end]
		}
	}
	sel := d.apiFieldAllSelected(act("api-body", "", 0)) && a.body != ""
	if sel {
		selBg := apiFieldSelectionBg(p.col())
		for idx, line := range e.rows {
			y := r.Top + int32(idx)*px(18)
			lineRect := box(e.area.Left, y, e.area.Right-e.area.Left, px(18))
			aaFillRoundRect(dc, p, apiFieldSelectionRect(lineRect, textWidth(dc, p.code, line.text), px(2), px), px(3), selBg)
		}
	}
	drawAPIJSONCodeRows(d, dc, p, p.col(), r, a.body, e.rows, 0, e.top, a.bodyLineNo, nil)
	if a.editField == "body" && !sel && row >= e.top && row-e.top < len(e.rows) {
		line := e.rows[row-e.top]
		x := e.area.Left + textWidth(dc, p.code, a.body[line.start:e.pos])
		p.fillRect(dc, box(x, r.Top+int32(row-e.top)*px(18), px(1), px(17)), p.col().Accent)
	}
}
