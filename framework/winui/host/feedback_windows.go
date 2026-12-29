package host

import (
	"errors"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

// FileFilter pairs a display label with semicolon-separated patterns such as "*.sql;*.txt".
type FileFilter struct {
	Name, Pattern string
}

// FileDialog configures a native open or save dialog. Save enables overwrite
// confirmation unless NoOverwritePrompt is set. ChooseFiles only opens files.
// ChooseFile never reads or writes the contents of the chosen file.
type FileDialog struct {
	Title, Directory, Name string
	DefaultExt             string
	Filters                []FileFilter
	Save                   bool
	NoOverwritePrompt      bool
}

// ChooseFile runs the native dialog on the owning UI thread. Cancellation
// returns ("", false, nil). Call from Activate, never during painting.
func (w *Window) ChooseFile(o FileDialog) (string, bool, error) {
	if err := w.beginFileDialog(); err != nil {
		return "", false, err
	}
	defer w.finishFileDialog()
	return win32.ChooseFile(w.hwnd, o.options())
}

// ChooseFiles opens one or more existing files. Cancellation returns
// (nil, false, nil). Call on the owning UI thread, outside painting.
func (w *Window) ChooseFiles(o FileDialog) ([]string, bool, error) {
	if o.Save {
		return nil, false, errMultiSave
	}
	if err := w.beginFileDialog(); err != nil {
		return nil, false, err
	}
	defer w.finishFileDialog()
	return win32.ChooseFiles(w.hwnd, o.options())
}

var errMultiSave = errors.New("winui: ChooseFiles cannot save multiple files")

func (o FileDialog) options() win32.FileOptions {
	opts := win32.FileOptions{Title: o.Title, Directory: o.Directory, Name: o.Name, DefaultExt: o.DefaultExt,
		Save: o.Save, NoOverwritePrompt: o.NoOverwritePrompt}
	for _, item := range o.Filters {
		opts.Filters = append(opts.Filters, win32.FileFilter(item))
	}
	return opts
}

// ChooseFileForOwner selects one file for an external HWND. Call only on
// its UI thread and keep the owner alive throughout the nested message loop.
func ChooseFileForOwner(owner uintptr, o FileDialog) (string, bool, error) {
	if err := win32.CheckDialog(); err != nil {
		return "", false, err
	}
	return win32.ChooseFile(owner, o.options())
}

// ChooseFilesForOwner selects existing files on the external owner's UI
// thread. The caller must keep the HWND alive until the dialog returns.
func ChooseFilesForOwner(owner uintptr, o FileDialog) ([]string, bool, error) {
	if err := win32.CheckDialog(); err != nil {
		return nil, false, err
	}
	if o.Save {
		return nil, false, errMultiSave
	}
	return win32.ChooseFiles(owner, o.options())
}

// ChooseFolderForOwner selects a directory on the external owner's UI
// thread. The caller must keep the HWND alive until the dialog returns.
func ChooseFolderForOwner(owner uintptr, title string) (string, bool, error) {
	return win32.ChooseFolder(owner, title)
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
	if err := win32.CheckDialog(); err != nil {
		return err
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
