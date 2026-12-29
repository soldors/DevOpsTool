package host

import (
	"errors"
	"os"

	"github.com/soldors/winui/internal/win32"
)

type TrayEvent uint8

const (
	TrayClick TrayEvent = iota + 1
	TrayDoubleClick
	TrayContextMenu
)

type TrayOptions struct {
	Tooltip string
	IconICO []byte
	OnEvent func(w *Window, ev TrayEvent)
}

// Tray owns one notification-area icon tied to its Window. The Window closes
// all unclosed trays during detach, deleting the icon and destroying owned
// HICONs.
type Tray struct {
	w           *Window
	id          uint32
	opts        TrayOptions
	icon        uintptr
	ownsIcon    bool
	tooltip     string
	attached    bool
	shell       func(uint32, *win32.NotifyIconDataW) bool
	skipRelease bool
	closed      bool
}

func trayIsolatedDesktop() bool {
	_, isolated := os.LookupEnv(marker)
	return isolated
}

func (w *Window) NewTray(o TrayOptions) (*Tray, error) {
	shell := win32.ShellNotifyIcon
	if trayIsolatedDesktop() {
		shell = func(uint32, *win32.NotifyIconDataW) bool { return true }
	}
	return w.newTray(o, shell)
}

func (w *Window) newTray(o TrayOptions, shell func(uint32, *win32.NotifyIconDataW) bool) (*Tray, error) {
	if w == nil || w.hwnd == 0 {
		return nil, errors.New("winui: tray target window unavailable")
	}
	var icon uintptr
	owns := false
	if len(o.IconICO) > 0 {
		h, err := win32.LoadIconICO(o.IconICO)
		if err != nil {
			return nil, err
		}
		icon, owns = h, true
	} else if w.iconLarge != 0 {
		icon, owns = win32.CopyIcon(w.iconLarge), true
	} else {
		icon = win32.DefaultApplicationIcon()
	}
	if icon == 0 {
		return nil, errors.New("winui: tray icon unavailable")
	}
	w.traySeq++
	t := &Tray{w: w, id: w.traySeq, opts: o, icon: icon, ownsIcon: owns, tooltip: o.Tooltip, shell: shell}
	if !t.add() {
		t.Close()
		return nil, errors.New("winui: shell tray registration failed")
	}
	t.attached = true
	w.trays = append(w.trays, t)
	return t, nil
}

func (t *Tray) data() win32.NotifyIconDataW {
	return win32.NewNotifyIconData(t.w.hwnd, t.id, wmTray, t.icon, t.tooltip)
}

func (t *Tray) add() bool {
	d := t.data()
	return t.shell(win32.NimAdd, &d)
}

func (t *Tray) SetTooltip(s string) error {
	if t == nil || t.closed || t.w == nil || t.w.hwnd == 0 {
		return errors.New("winui: tray closed")
	}
	d := t.data()
	win32.SetNotifyIconTip(&d, s)
	if !t.attached || !t.shell(win32.NimModify, &d) {
		return errors.New("winui: shell tray update failed")
	}
	t.tooltip = s
	return nil
}

func (t *Tray) SetIconICO(data []byte) error {
	if t == nil || t.closed || t.w == nil || t.w.hwnd == 0 {
		return errors.New("winui: tray closed")
	}
	h, err := win32.LoadIconICO(data)
	if err != nil {
		return err
	}
	d := t.data()
	d.HIcon = h
	if !t.attached || !t.shell(win32.NimModify, &d) {
		win32.DestroyIcon(h)
		return errors.New("winui: shell tray icon update failed")
	}
	if t.ownsIcon {
		win32.DestroyIcon(t.icon)
	}
	t.icon, t.ownsIcon = h, true
	return nil
}

func (t *Tray) Notify(title, body string) error {
	if t == nil || t.closed || t.w == nil || t.w.hwnd == 0 {
		return errors.New("winui: tray closed")
	}
	if !t.attached {
		return errors.New("winui: tray not attached")
	}
	d := t.data()
	d.UFlags |= win32.NifInfo
	d.DwInfoFlags = win32.NiifInfo
	win32.SetNotifyIconInfo(&d, title, body)
	if !t.shell(win32.NimModify, &d) {
		return errors.New("winui: shell tray notify failed")
	}
	return nil
}

func (t *Tray) Close() {
	if t == nil || t.closed {
		return
	}
	if t.attached {
		d := t.data()
		t.shell(win32.NimDelete, &d)
	}
	if t.ownsIcon && t.icon != 0 {
		win32.DestroyIcon(t.icon)
		t.icon = 0
	}
	t.closed, t.attached = true, false
	if t.w != nil {
		t.w.removeTray(t)
	}
}

func (w *Window) removeTray(t *Tray) {
	for i, x := range w.trays {
		if x == t {
			copy(w.trays[i:], w.trays[i+1:])
			w.trays[len(w.trays)-1] = nil
			w.trays = w.trays[:len(w.trays)-1]
			return
		}
	}
}

func (t *Tray) reAdd() {
	if t == nil || t.closed || t.w == nil || t.w.hwnd == 0 {
		return
	}
	t.attached = t.add()
}

func (w *Window) readdTrays() {
	attached := false
	for _, t := range w.trays {
		t.reAdd()
		attached = attached || t.attached
	}
	// Explorer restarted. Keep a hidden window reachable if all icons failed.
	if len(w.trays) != 0 && !attached && !win32.IsWindowVisible(w.hwnd) {
		w.Show()
	}
}

func (w *Window) handleTrayMessage(uID uint32, lp uintptr) {
	var ev TrayEvent
	switch lp {
	case 0x202: // WM_LBUTTONUP
		ev = TrayClick
	case 0x203: // WM_LBUTTONDBLCLK
		ev = TrayDoubleClick
	case 0x205, 0x7b: // WM_RBUTTONUP / WM_CONTEXTMENU
		ev = TrayContextMenu
	default:
		return
	}
	for _, t := range w.trays {
		if t == nil || t.closed || !t.attached || t.id != uID {
			continue
		}
		// A double-click is followed by a final button-up, not another click.
		skip := ev == TrayClick && t.skipRelease
		t.skipRelease = ev == TrayDoubleClick
		if skip {
			return
		}
		if t.opts.OnEvent != nil {
			t.opts.OnEvent(w, ev)
		}
		w.Invalidate()
		return
	}
}
