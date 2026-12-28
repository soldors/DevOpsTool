package host

import (
	"errors"
	"os"
	"runtime"
	"time"

	"github.com/soldors/winui/internal/win32"
)

type textClipboard interface {
	Open(uintptr) bool
	Read() (string, error)
	Write(string) error
	Close()
}

var (
	ErrClipboardBusy    = errors.New("winui: clipboard is busy")
	ErrClipboardTimeout = errors.New("winui: clipboard response timed out, result unknown")
)

// CopyText schedules a Unicode text write. A non-nil return error means
// no operation was started. A successful submission calls done on the UI
// thread unless this window closes first.
func (w *Window) CopyText(text string, done func(error)) error {
	if done == nil {
		return errors.New("winui: missing clipboard callback")
	}
	return w.clipJob(&text, func(_ string, err error) { done(err) }, 3*time.Second)
}

// ReadText schedules a Unicode clipboard read with the same lifetime as
// CopyText. At most one operation can be outstanding per window.
func (w *Window) ReadText(done func(string, error)) error {
	return w.clipJob(nil, done, 3*time.Second)
}

type clipResult struct {
	text string
	err  error
}

func (w *Window) clipJob(text *string, done func(string, error), timeout time.Duration) error {
	if w.hwnd == 0 || done == nil {
		return errors.New("winui: clipboard owner or callback unavailable")
	}
	if w.clipPending {
		return ErrClipboardBusy
	}
	c := w.clip
	if c == nil {
		if _, isolated := os.LookupEnv(marker); isolated && CheckDesktop(true) != nil {
			return errors.New("winui: native clipboard disabled on shared test station")
		}
		c = win32.Clipboard{}
	}
	owner := w.hwnd
	w.clipPending = true
	result := make(chan clipResult, 1)
	closed := w.Done()
	go func() { result <- useClipboard(c, owner, text, closed) }()
	// A delayed renderer can block in Windows even after OpenClipboard
	// succeeds. Report the deadline but never retry a destructive operation
	// or pile up more blocked workers on the same window.
	go func() {
		select {
		case <-w.Done():
			return
		case r := <-result:
			w.postClip(func() { w.clipPending = false; done(r.text, r.err) })
		case <-time.After(timeout):
			w.postClip(func() { done("", ErrClipboardTimeout) })
			select {
			case <-w.Done():
			case <-result:
				w.postClip(func() { w.clipPending = false })
			}
		}
	}()
	return nil
}

// Do not silently lose completion if unrelated UI tasks fill the queue.
func (w *Window) postClip(fn func()) {
	for !w.Post(fn) {
		select {
		case <-w.Done():
			return
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func useClipboard(c textClipboard, owner uintptr, text *string, closed <-chan struct{}) clipResult {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for delay := 8 * time.Millisecond; ; delay *= 2 {
		select {
		case <-closed:
			return clipResult{}
		default:
		}
		if c.Open(owner) {
			break
		}
		if delay > 128*time.Millisecond {
			return clipResult{err: ErrClipboardBusy}
		}
		select {
		case <-closed:
			return clipResult{}
		case <-time.After(delay):
		}
	}
	defer c.Close()
	select {
	case <-closed:
		return clipResult{}
	default:
	}
	if text != nil {
		return clipResult{err: c.Write(*text)}
	}
	value, err := c.Read()
	return clipResult{value, err}
}
