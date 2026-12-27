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
	undoStack       []apiBodyUndoState
	redoStack       []apiBodyUndoState
	selStart        int
	selEnd          int
	selAnchor       int
	dragging        bool
}

type apiBodyUndoState struct {
	body string
	pos  int
}

func (a *apiState) editor() *apiBodyEditor {
	e := &a.bodyEditor
	if e.view != a.viewID || e.doc != a.body {
		// 外部切换请求/重置正文时清空编辑器状态（含撤销、重做与选区）。
		pos := len(a.body)
		*e = apiBodyEditor{doc: a.body, view: a.viewID, pos: pos, selStart: pos, selEnd: pos, selAnchor: pos}
	}
	return e
}

func (a *apiState) bodySelection() (int, int, bool) {
	e := a.editor()
	lo, hi := e.selStart, e.selEnd
	if lo > hi {
		lo, hi = hi, lo
	}
	lo = max(0, min(lo, len(a.body)))
	hi = max(0, min(hi, len(a.body)))
	return lo, hi, hi > lo
}

func (a *apiState) setBodyCaret(e *apiBodyEditor, pos int, extend bool) {
	pos = max(0, min(pos, len(a.body)))
	if extend {
		if e.selStart == e.selEnd {
			e.selAnchor = e.pos
		}
		if e.selAnchor <= pos {
			e.selStart, e.selEnd = e.selAnchor, pos
		} else {
			e.selStart, e.selEnd = pos, e.selAnchor
		}
	} else {
		e.selStart, e.selEnd, e.selAnchor = pos, pos, pos
	}
	e.pos = pos
}

func appendBodyUndo(stack []apiBodyUndoState, s apiBodyUndoState) []apiBodyUndoState {
	if len(stack) >= 64 {
		copy(stack, stack[1:])
		stack[len(stack)-1] = s
		return stack
	}
	return append(stack, s)
}

func (d *nativeWindow) apiBodyUndo() bool {
	a := &d.app.api
	e := a.editor()
	if len(e.undoStack) == 0 {
		return true
	}
	e.redoStack = appendBodyUndo(e.redoStack, apiBodyUndoState{body: a.body, pos: e.pos})
	st := e.undoStack[len(e.undoStack)-1]
	e.undoStack = e.undoStack[:len(e.undoStack)-1]
	a.body = st.body
	e.doc = a.body
	e.pos = max(0, min(st.pos, len(a.body)))
	e.selStart, e.selEnd, e.selAnchor = e.pos, e.pos, e.pos
	e.reveal, e.rows = true, nil
	a.inputEdit = apiInputEdit{}
	d.invalidate()
	return true
}

func (d *nativeWindow) apiBodyRedo() bool {
	a := &d.app.api
	e := a.editor()
	if len(e.redoStack) == 0 {
		return true
	}
	e.undoStack = appendBodyUndo(e.undoStack, apiBodyUndoState{body: a.body, pos: e.pos})
	st := e.redoStack[len(e.redoStack)-1]
	e.redoStack = e.redoStack[:len(e.redoStack)-1]
	a.body = st.body
	e.doc = a.body
	e.pos = max(0, min(st.pos, len(a.body)))
	e.selStart, e.selEnd, e.selAnchor = e.pos, e.pos, e.pos
	e.reveal, e.rows = true, nil
	a.inputEdit = apiInputEdit{}
	d.invalidate()
	return true
}

func (a *apiState) replaceBody(start, end int, text string) {
	e := a.editor()
	next := a.body[:start] + text + a.body[end:]
	if next != a.body {
		e.undoStack = appendBodyUndo(e.undoStack, apiBodyUndoState{body: a.body, pos: e.pos})
		e.redoStack = nil
	}
	a.inputEdit = apiInputEdit{target: composeTarget{module: moduleAPI, field: act("api-body", "", 0), apiView: a.viewID}, before: a.body, caret: int32(e.pos), undo: true}
	a.body = next
	a.inputEdit.after = a.body
	e.rows = nil
	e.doc = a.body
	e.pos = start + len(text)
	e.selStart, e.selEnd, e.selAnchor = e.pos, e.pos, e.pos
	e.dragging = false
	e.reveal = true
	e.diagnostic = ""
	a.editField = "body"
}

func (a *apiState) editBody(text string, back, replace bool) {
	e := a.editor()
	lo, hi := e.pos, e.pos
	if replace {
		lo, hi = 0, len(a.body)
	} else if sLo, sHi, has := a.bodySelection(); has {
		lo, hi = sLo, sHi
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
	extend := shiftDown()
	switch key {
	case vkLeft:
		if pos > 0 {
			_, n := utf8.DecodeLastRuneInString(s[:pos])
			pos -= n
		}
		a.setBodyCaret(e, pos, extend)
	case vkRight:
		_, n := utf8.DecodeRuneInString(s[pos:])
		pos += n
		a.setBodyCaret(e, pos, extend)
	case vkDelete:
		if lo, hi, has := a.bodySelection(); has {
			a.replaceBody(lo, hi, "")
			d.invalidate()
			return true
		}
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
		a.setBodyCaret(e, pos, extend)
	default:
		return false
	}
	e.pos = pos
	e.reveal = true
	d.invalidate()
	return true
}

func (d *nativeWindow) bodyOffsetAt(x, y int32) int {
	a := &d.app.api
	e := a.editor()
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
			return r.start + len(string(runes[:n]))
		}
	}
	return len(a.body)
}

func (d *nativeWindow) bodyClick(x, y int32) {
	a := &d.app.api
	e := a.editor()
	a.editField = "body"
	pos := d.bodyOffsetAt(x, y)
	e.pos = pos
	e.selStart, e.selEnd, e.selAnchor = pos, pos, pos
	e.dragging = false
	e.reveal = true
	d.invalidate()
}

func (d *nativeWindow) startBodyDrag(x, y int32) {
	a := &d.app.api
	e := a.editor()
	a.editField = "body"
	pos := d.bodyOffsetAt(x, y)
	e.pos = pos
	e.selStart, e.selEnd, e.selAnchor = pos, pos, pos
	e.dragging = true
	e.reveal = true
	if d.hwnd != 0 {
		procSetCapture.Call(d.hwnd)
	}
	d.invalidate()
}

func (d *nativeWindow) bodyDragTo(x, y int32) {
	a := &d.app.api
	e := a.editor()
	if !e.dragging {
		return
	}
	pos := d.bodyOffsetAt(x, y)
	a.setBodyCaret(e, pos, true)
	e.reveal = true
	d.invalidate()
}

func (d *nativeWindow) endBodyDrag() {
	e := &d.app.api.bodyEditor
	if !e.dragging {
		return
	}
	e.dragging = false
	procReleaseCapture.Call()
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
	bodySelLo, bodySelHi, hasBodySel := a.bodySelection()
	if !sel && hasBodySel {
		selBg := apiFieldSelectionBg(p.col())
		for idx, line := range e.rows {
			lo := max(bodySelLo, line.start)
			hi := min(bodySelHi, line.start+len(line.text))
			if lo >= hi {
				continue
			}
			x1 := e.area.Left + textWidth(dc, p.code, line.text[:lo-line.start])
			x2 := e.area.Left + textWidth(dc, p.code, line.text[:hi-line.start])
			y := r.Top + int32(idx)*px(18)
			aaFillRoundRect(dc, p, box(x1, y+px(2), max(px(2), x2-x1), px(14)), px(3), selBg)
		}
	}
	drawAPIJSONCodeRows(d, dc, p, p.col(), r, a.body, e.rows, 0, e.top, a.bodyLineNo, nil)
	if a.editField == "body" && !sel && !hasBodySel && row >= e.top && row-e.top < len(e.rows) {
		line := e.rows[row-e.top]
		x := e.area.Left + textWidth(dc, p.code, a.body[line.start:e.pos])
		if comp := d.compositionText("api-body"); comp != "" && x < r.Right {
			preview := box(x, r.Top+int32(row-e.top)*px(18), min(r.Right-x, textWidth(dc, p.code, comp)+px(2)), px(18))
			p.fillRect(dc, preview, p.col().Panel)
			p.textLeft(dc, preview, p.code, p.col().Accent, comp)
		}
		p.fillRect(dc, box(x, r.Top+int32(row-e.top)*px(18), px(1), px(17)), p.col().Accent)
	}
}
