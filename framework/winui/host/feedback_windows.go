package host

import (
	"errors"
	"os"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

// FileFilter pairs a display label with semicolon-separated patterns such as "*.sql;*.txt".
type FileFilter struct {
	Name, Pattern string
}

// FileDialog selects a single path. Save enables overwrite confirmation.
// ChooseFile never reads or writes the contents of the chosen file.
type FileDialog struct {
	Title, Directory, Name string
	DefaultExt             string
	Filters                []FileFilter
	Save                   bool
}

// ChooseFile runs the native dialog on the owning UI thread. Cancellation
// returns ("", false, nil). Call from Activate, never during painting.
func (w *Window) ChooseFile(o FileDialog) (string, bool, error) {
	if err := w.beginFileDialog(); err != nil {
		return "", false, err
	}
	defer w.finishFileDialog()
	filters := make([]win32.FileFilter, len(o.Filters))
	for i, item := range o.Filters {
		filters[i] = win32.FileFilter(item)
	}
	return win32.ChooseFile(w.hwnd, o.Title, o.Directory, o.Name, o.DefaultExt, filters, o.Save)
}

// ChooseFolder selects one filesystem directory using the owner's shell dialog.
// As with ChooseFile, cancellation returns ("", false, nil).
func (w *Window) ChooseFolder(title string) (string, bool, error) {
	if err := w.beginFileDialog(); err != nil {
		return "", false, err
	}
	defer w.finishFileDialog()
	return win32.ChooseFolder(w.hwnd, title)
}

func (w *Window) beginFileDialog() error {
	if _, isolated := os.LookupEnv(marker); isolated {
		return errors.New("winui: interactive file dialog disabled during checks")
	}
	if w.hwnd == 0 || w.dialog != nil || w.choosingFile {
		return errors.New("winui: file dialog owner unavailable")
	}
	w.CloseOverlay()
	w.cancelPress()
	w.choosingFile = true
	return nil
}

// A native common dialog runs a nested message loop. Keep its owner alive
// until the API returns, even when a posted task requests shutdown.
func (w *Window) finishFileDialog() {
	w.choosingFile = false
	if w.closeAfterFile {
		w.closeAfterFile = false
		w.Close()
	} else if w.hwnd != 0 {
		w.Invalidate()
	}
}

// ContextView handles a right click or the keyboard menu key on a command.
// Point is in physical client pixels. Native controls keep their own menus.
type ContextView interface {
	Context(*Window, WidgetID, CommandID, gfx.Point)
}

func (w *Window) contextMenu(lp uintptr) bool {
	v, ok := w.view.(ContextView)
	if !ok || w.dialog != nil || w.choosingFile || w.overlay.view != nil {
		return false
	}
	win32.Update(w.hwnd)
	s := &w.input
	var t target
	var point gfx.Point
	if uint32(lp) == ^uint32(0) {
		t = s.focus
		i := s.index(t)
		if i < 0 {
			return false
		}
		b := s.regions[i].rect
		point = gfx.Point{X: b.Left, Y: b.Bottom - 1}
	} else {
		point = win32.ClientPoint(w.hwnd, mousePoint(lp))
		t = s.at(point)
	}
	if t.command == 0 {
		return false
	}
	w.cancelPress()
	s.focus = t
	v.Context(w, t.id, t.command, point)
	w.Invalidate()
	return true
}

// CanNotify is false while a modal or interactive overlay owns the window.
func (f *Frame) CanNotify() bool {
	w := f.window
	return w != nil && w.dialog == nil && !w.choosingFile && w.overlay.view == nil && w.input.pressed == (target{})
}

// Notice records the single noninteractive decoration painted last in a
// frame. Mounted children clip to its bounds without changing keyboard focus.
func (f *Frame) Notice(b gfx.Rect) { f.notice = intersect(b, f.Bounds) }

// WakeAt requests a future frame. The earliest pending deadline wins.
// The private HWND timer dies with the owner and never runs a worker.
func (f *Frame) WakeAt(at time.Time) {
	w := f.window
	if w == nil || (!w.wake.IsZero() && !at.Before(w.wake)) {
		return
	}
	ms := max(int64(1), min(int64(2147483647), time.Until(at).Milliseconds()+1))
	if win32.StartWake(w.hwnd, uintptr(ms)) {
		w.wake = at
	}
}
