package editor

// Scintilla handles clipboard messages itself, outside the application's
// clipboard helpers. Install these callbacks only at automated startup,
// before creating panes or starting any GUI workers.
type clipboardCallbacks struct {
	read  func() string
	write func(string) bool
}

var checkClipboard *clipboardCallbacks

func UseCheckClipboard(read func() string, write func(string) bool) {
	checkClipboard = &clipboardCallbacks{read: read, write: write}
}

func (p *Pane) checkClipboardMessage(msg, key uintptr) bool {
	const (
		cut      = 2177
		copyText = 2178
		paste    = 2179
	)
	if msg == wmKeyDown {
		ctrl, shift := keyDown(vkControl), keyDown(vkShift)
		switch {
		case ctrl && key == 'X', shift && key == 0x2e: // Shift+Delete
			msg = cut
		case ctrl && (key == 'C' || key == 0x2d): // Ctrl+Insert
			msg = copyText
		case ctrl && key == 'V', shift && key == 0x2d:
			msg = paste
		}
	}
	switch msg {
	case 0x0300, 0x0301, cut, copyText: // WM_CUT, WM_COPY
		start, end := p.Selection()
		if end > start && checkClipboard.write(p.SelectedOrAllText()) && (msg == cut || msg == 0x0300) {
			p.ReplaceRange(start, end, "")
		}
	case 0x0302, paste: // WM_PASTE
		if text := checkClipboard.read(); text != "" {
			start, end := p.Selection()
			p.ReplaceRange(start, end, text)
		}
	case 2337, 2419, 2420, 2455, 2519, 2810:
		// No current command uses Scintilla's line/range clipboard operations.
		// A mistaken numeric style message must never copy the user's SQL.
		panic("unexpected Scintilla clipboard operation during isolated checks")
	default:
		return false
	}
	return true
}
