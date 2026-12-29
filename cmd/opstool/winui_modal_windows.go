package main

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
	"github.com/twgh/xcgui/wapi"
)

func modalTheme(t themeState) gfx.Theme {
	return gfx.NewTheme(t.dark, uiAccent(t.accent))
}

func (d *nativeWindow) hasModalOwner() bool {
	return d != nil && d.hwnd != 0 && wapi.IsWindow(d.hwnd)
}

// OpenOwnedModal uses the existing OpsTool pump. Its synchronous destruction
// callback is the single exit for Esc, chrome, programmatic and owner closes.
func (d *nativeWindow) openWinUIModal(kind modalKind, title string, widthDip, heightDip int32, view host.View, onCleanup func()) bool {
	if !d.hasModalOwner() || d.app == nil || view == nil {
		return false
	}
	d.ensureMainWindowVisibleForModal()
	d.closeToolPopup()
	d.closeModal()
	if d.settingsDlg.open {
		d.closeSettings()
	}
	if d.confirm.open {
		d.closeConfirm()
	}
	if d.snippetMgr.open {
		d.closeSnippetManager()
	}
	d.hideSidebarFilterEdits()
	d.clearToast()
	d.modal = modalDialog{open: true, kind: kind, title: title, width: d.px(widthDip), height: d.px(heightDip), hover: -1, pressed: -1}
	w, err := host.OpenOwnedModal(d.hwnd, host.Options{Title: title, Width: widthDip, Height: heightDip, Theme: modalTheme(d.app.theme)}, view, func() {
		d.modal = modalDialog{}
		if onCleanup != nil {
			onCleanup()
		}
		d.invalidate()
	})
	if err != nil {
		d.modal = modalDialog{}
		d.invalidate()
		return false
	}
	d.modal.winuiWin = w
	return true
}

func dialogBox(x, y, width, height int32) gfx.Rect {
	return gfx.Rect{Left: x, Top: y, Right: x + width, Bottom: y + height}
}

func dialogButton(f *host.Frame, cmd host.CommandID, r gfx.Rect, label string, style widget.Style) {
	widget.Button(f, f.ID(uint64(cmd)), cmd, r, label, style)
}

const dialogScrollCommand host.CommandID = 90

// All offsets are logical line indexes, including across DPI changes.
type modalScroll struct {
	bar                                   widget.ScrollBar
	scroll, maxScroll, visible, remainder int
}

func (s *modalScroll) move(pos int) {
	s.scroll = min(s.maxScroll, max(0, pos))
}

func (s *modalScroll) Wheel(_ gfx.Point, delta int) {
	s.remainder += delta
	s.move(s.scroll - s.remainder/120*3)
	s.remainder %= 120
}

func (s *modalScroll) Drag(_ host.WidgetID, cmd host.CommandID, p gfx.Point, start bool) bool {
	if cmd != dialogScrollCommand {
		return false
	}
	s.move(s.bar.Drag(p.Y, start))
	return true
}

func (s *modalScroll) KeyDown(_ *host.Window, key uint32) bool {
	switch key {
	case vkUp:
		s.move(s.scroll - 1)
	case vkDown:
		s.move(s.scroll + 1)
	case 33:
		s.move(s.scroll - s.visible)
	case 34:
		s.move(s.scroll + s.visible)
	case 36:
		s.move(0)
	case 35:
		s.move(s.maxScroll)
	default:
		return false
	}
	return true
}

func (s *modalScroll) layout(f *host.Frame, view gfx.Rect, total int, lineH int32) {
	s.visible = max(1, int((view.Bottom-view.Top)/lineH))
	s.maxScroll = max(0, total-s.visible)
	s.move(s.scroll)
	track := view
	track.Left = track.Right - f.Px(10)
	s.bar.Draw(f, f.ID(uint64(dialogScrollCommand)), dialogScrollCommand, track, total, s.visible, s.scroll)
}

// Text is immutable over the life of a detail view. Reflow only when the
// viewport or font metrics change, not for every hover or wheel message.
type modalText struct {
	modalScroll
	lines      []string
	width, dpi int32
}

func (t *modalText) draw(f *host.Frame, view gfx.Rect, role gfx.FontRole, text string) {
	t.drawWrapped(f, view, role, func(width int32, measure func(string) int32) []string {
		return wrapTextByMeasure(text, width, true, measure)
	})
}

func (t *modalText) drawWrapped(f *host.Frame, view gfx.Rect, role gfx.FontRole, wrap func(int32, func(string) int32) []string) {
	font := f.Fonts.Font(role)
	width := max(1, view.Right-view.Left-f.Px(16))
	if t.lines == nil || t.width != width || t.dpi != f.DPI {
		t.width, t.dpi = width, f.DPI
		t.lines = wrap(width, func(s string) int32 {
			n, _ := font.MeasureText(f.DC, s)
			return n
		})
	}
	lineH := f.Px(22)
	t.layout(f, view, len(t.lines), lineH)
	for i, line := range t.lines[t.scroll:min(len(t.lines), t.scroll+t.visible)] {
		f.Text(dialogBox(view.Left, view.Top+int32(i)*lineH, width+f.Px(2), lineH), role, f.Theme.Text, line, gfx.AlignLeft)
	}
}

func dialogFooter(f *host.Frame, first, second int32) (gfx.Rect, gfx.Rect, gfx.Rect) {
	b, px := f.Bounds, f.Px
	x, y, h := b.Left+px(20), b.Bottom-px(44), px(30)
	room := b.Right - x - px(36)
	closeW := min(px(74), room/4)
	if available := room - closeW; available < first+second {
		first = available * first / (first + second)
		second = available - first
	}
	return dialogBox(x, y, first, h), dialogBox(x+first+px(8), y, second, h), dialogBox(b.Right-px(20)-closeW, y, closeW, h)
}
