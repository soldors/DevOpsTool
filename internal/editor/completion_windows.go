package editor

import (
	"runtime"
	"strings"
	"unicode"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	sciAutoCCancel           = 2101
	sciAutoCActive           = 2102
	sciAutoCComplete         = 2104
	sciAutoCSetSeparator     = 2106
	sciAutoCSelect           = 2108
	sciAutoCSetAutoHide      = 2118
	sciUserListShow          = 2117
	sciAutoCSetTypeSeparator = 2286
	sciAutoCSetMaxWidth      = 2208
	sciAutoCSetMaxHeight     = 2210
	sciAutoCSetOrder         = 2660
	sciAutoCGetCurrentText   = 2610
	sciSetElementColour      = 2753
	sciSetTargetRange        = 2686
	sciReplaceTarget         = 2194

	scnCharAdded         = 2001
	scnUpdateUI          = 2007
	scnModified          = 2008
	scnUserListSelection = 2014
	scnAutoCCancelled    = 2025
	scnFocusOut          = 2029

	scModInsertDelete = 0x3
	completionListID  = 1
	completionListSep = '\x1f'
)

type CompletionEvent uint8

const (
	CompletionTyped CompletionEvent = iota + 1
	CompletionManual
	CompletionDismiss
	CompletionChosen
)

func (p *Pane) OnCompletion(callback func(CompletionEvent, string)) {
	p.completion = callback
}

func (p *Pane) Revision() uint64 { return p.revision }

func (p *Pane) CompletionActive() bool {
	return p.send(sciAutoCActive, 0, 0) != 0
}

func (p *Pane) HideCompletion() {
	p.updatingList = true
	p.send(sciAutoCCancel, 0, 0)
	p.updatingList = false
}

func (p *Pane) ShowCompletion(labels []string, preserveSelection bool) {
	if len(labels) == 0 {
		p.HideCompletion()
		return
	}
	var selected string
	if preserveSelection && p.CompletionActive() {
		if size := p.send(sciAutoCGetCurrentText, 0, 0); size > 0 && size < 4096 {
			buf := make([]byte, size+1)
			p.send(sciAutoCGetCurrentText, 0, uintptr(unsafe.Pointer(&buf[0])))
			runtime.KeepAlive(buf)
			selected = string(buf[:size])
		}
	}
	p.updatingList = true
	defer func() { p.updatingList = false }()
	p.send(sciAutoCSetSeparator, completionListSep, 0)
	p.send(sciAutoCSetTypeSeparator, '\x1e', 0)
	p.send(sciAutoCSetAutoHide, 0, 0)
	p.send(sciAutoCSetOrder, 2, 0) // SC_ORDER_CUSTOM
	p.send(sciAutoCSetMaxHeight, 8, 0)
	p.send(sciAutoCSetMaxWidth, 65, 0)
	p.sendString(sciUserListShow, completionListID, strings.Join(labels, string(completionListSep)))
	if selected != "" {
		for _, label := range labels {
			if label == selected {
				p.sendString(sciAutoCSelect, 0, selected)
				break
			}
		}
	}
}

func (p *Pane) ReplaceCompletion(start, end int, text string, cursor int) {
	p.send(sciSetTargetRange, uintptr(start), uintptr(end))
	p.sendString(sciReplaceTarget, uintptr(len(text)), text)
	p.SetCaret(cursor)
}

func (p *Pane) CompletionCaret() (int, bool) {
	const sciGetSelections = 2570
	start, end := p.Selection()
	return end, start == end && p.send(sciGetSelections, 0, 0) == 1
}

func (p *Pane) completionEvent(event CompletionEvent, value string) {
	if p.completion != nil {
		p.completion(event, value)
	}
}

type scintillaNotifyHeader struct {
	hwnd, id uintptr
	code     uint32
}

// The prefix of SCNotification uses pointer-sized Sci_Position and trailing
// alignment after NMHDR on windows/amd64.
type scintillaNotification struct {
	header                          scintillaNotifyHeader
	position                        int
	ch, modifiers, modificationType int32
	text                            *byte
}

// HandleCompletionNotification consumes child notifications while their C data is live.
func HandleCompletionNotification(address unsafe.Pointer) {
	if address == nil {
		return
	}
	head := (*scintillaNotifyHeader)(address)
	p := panes[head.hwnd]
	if p == nil || p.completion == nil {
		return
	}
	switch head.code {
	case scnModified:
		note := (*scintillaNotification)(address)
		if note.modificationType&scModInsertDelete != 0 {
			p.revision++
			// 行号栏随行数增长，万行文件不裁切。
			p.UpdateGutterWidth()
		}
	case scnCharAdded:
		note := (*scintillaNotification)(address)
		if !p.noAutoIndent && !p.composing && (note.ch == '\n' || note.ch == '\r' && p.EOLMode() == 1) {
			p.indentNewLine()
		}
		if !p.composing && (unicode.IsPrint(rune(note.ch)) || note.ch == '\n' || note.ch == '\r') {
			p.completionEvent(CompletionTyped, "")
		}
	case scnUpdateUI:
		if !p.composing {
			p.highlightBraces()
		}
	case scnUserListSelection:
		note := (*scintillaNotification)(address)
		if note.text != nil {
			p.completionEvent(CompletionChosen, windows.BytePtrToString(note.text))
		}
	case scnAutoCCancelled:
		if !p.updatingList {
			p.completionEvent(CompletionDismiss, "")
		}
	case scnFocusOut:
		p.completionEvent(CompletionDismiss, "")
	}
}
