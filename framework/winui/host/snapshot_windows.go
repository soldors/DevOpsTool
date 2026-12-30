package host

import (
	"image"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

// Snapshot copies this window's latest client frame, including its custom
// title bar and mounted edits. Custom native children supply their own
// rendering. Call on the UI thread outside Draw. No screen pixels are read.
// Returns nil for a closed window or when no DIB could be allocated.
func (w *Window) Snapshot() *image.RGBA {
	if w == nil || w.hwnd == 0 || w.drawing {
		return nil
	}
	if w.idleReclaimEligible() {
		// A minimized client may only be the icon rectangle. Laying the
		// view out at that size can unmount editors and discard their drafts.
		b := win32.Client(w.hwnd)
		if win32.IsIconic(w.hwnd) && w.lastClient.Right > 0 {
			b = w.lastClient
		}
		if b.Right <= 0 || b.Bottom <= 0 {
			return nil
		}
		if w.idleReclaimed {
			defer w.reclaimIdleGraphics()
		}
		w.draw(0, b, b)
	} else {
		if w.buffer == nil {
			w.Invalidate()
		}
		win32.Update(w.hwnd)
	}
	s := w.buffer
	if s == nil {
		return nil
	}
	gfx.Flush()
	img := image.NewRGBA(image.Rect(0, 0, int(s.Width()), int(s.Height())))
	activeBackdrop := w.effectiveBackdrop != BackdropNone
	page := w.options.Theme.PageCanvas
	for i, p := range s.Pixels() {
		b := img.Pix[i*4:][:4]
		if !activeBackdrop {
			b[0], b[1], b[2], b[3] = byte(p>>16), byte(p>>8), byte(p), 255
			continue
		}
		alpha := uint32(p >> 24)
		b[0] = byte(((p >> 16) & 255) + ((uint32(page>>16) & 255) * (255 - alpha) / 255))
		b[1] = byte(((p >> 8) & 255) + ((uint32(page>>8) & 255) * (255 - alpha) / 255))
		b[2] = byte((p & 255) + ((uint32(page) & 255) * (255 - alpha) / 255))
		b[3] = 255
	}
	// WS_CLIPCHILDREN leaves the parent DIB without the edit. Ask the edit
	// itself to print, then copy only the portion inside its viewport.
	for _, c := range w.children {
		if !c.visible || c.parked || c.edit == nil {
			continue
		}
		b := c.box
		child := gfx.NewDIB(s.DC(), b.Right-b.Left, b.Bottom-b.Top)
		if child == nil {
			return nil
		}
		// WM_PRINTCLIENT does not cover the non-client scrollbar of a
		// multiline EDIT. Initialize the whole DIB, including that strip.
		win32.Fill(child.DC(), gfx.Rect{Right: child.Width(), Bottom: child.Height()}, w.options.Theme.Search.ColorRef())
		win32.Send(c.hwnd, 0x318, child.DC(), 4|8) // WM_PRINTCLIENT, PRF_CLIENT | PRF_ERASEBKGND
		gfx.Flush()
		cut := intersect(c.cut, gfx.Rect{Right: s.Width(), Bottom: s.Height()})
		for y := cut.Top; y < cut.Bottom; y++ {
			for x := cut.Left; x < cut.Right; x++ {
				if contains(c.hole, gfx.Point{X: x, Y: y}) {
					continue
				}
				p := child.Pixels()[(y-b.Top)*child.Width()+x-b.Left]
				i := img.PixOffset(int(x), int(y))
				img.Pix[i], img.Pix[i+1], img.Pix[i+2] = byte(p>>16), byte(p>>8), byte(p)
			}
		}
		child.Close()
	}
	return img
}
