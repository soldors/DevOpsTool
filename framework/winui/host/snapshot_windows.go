package host

import (
	"image"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

// Snapshot copies this window's latest client frame, including its custom
// title bar. Call on the UI thread outside Draw. No screen pixels are read.
// Returns nil for a closed window or when no DIB could be allocated.
func (w *Window) Snapshot() *image.RGBA {
	if w.hwnd == 0 {
		return nil
	}
	win32.Update(w.hwnd)
	s := w.buffer
	if s == nil {
		return nil
	}
	gfx.Flush()
	img := image.NewRGBA(image.Rect(0, 0, int(s.Width()), int(s.Height())))
	for i, p := range s.Pixels() {
		b := img.Pix[i*4:][:4]
		b[0], b[1], b[2], b[3] = byte(p>>16), byte(p>>8), byte(p), 255
	}
	return img
}
