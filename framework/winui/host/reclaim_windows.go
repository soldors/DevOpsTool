package host

import (
	"time"

	"github.com/soldors/winui/internal/win32"
)

const idleReclaimDelay = 2 * time.Second

// idleReclaimEligible reports whether the window is hidden or minimized and
// therefore does not need its full frame buffer, raster scratch or icon cache.
func (w *Window) idleReclaimEligible() bool {
	if w == nil || w.hwnd == 0 || w.app == nil || w.app.exiting {
		return false
	}
	return !win32.IsWindowVisible(w.hwnd) || win32.IsIconic(w.hwnd)
}

// armIdleReclaim starts (or restarts) the private reclaim timer. Every arm
// advances the generation so an old timer message can never reclaim a newer
// frame. It uses ReclaimID, separate from the view WakeAt timer.
func (w *Window) armIdleReclaim() {
	if w == nil || w.hwnd == 0 || !w.idleReclaimEligible() {
		return
	}
	w.reclaimGen++
	w.reclaimAt = time.Now().Add(idleReclaimDelay)
	if !win32.StartReclaim(w.hwnd, uintptr(idleReclaimDelay/time.Millisecond)) {
		w.reclaimAt = time.Time{}
	}
}

func (w *Window) cancelIdleReclaim() {
	if w == nil {
		return
	}
	w.reclaimGen++
	w.reclaimAt = time.Time{}
	if w.hwnd != 0 {
		win32.StopReclaim(w.hwnd)
	}
	if !w.idleReclaimEligible() {
		w.idleReclaimed = false
	}
}

func (w *Window) handleReclaimTimer() {
	if w == nil || w.hwnd == 0 {
		return
	}
	if w.reclaimAt.IsZero() {
		win32.StopReclaim(w.hwnd)
		return
	}
	if remaining := time.Until(w.reclaimAt); remaining > 0 {
		// SetTimer can ring a millisecond before the deadline; retry only
		// for the remainder without resetting the generation or deadline.
		ms := remaining.Milliseconds() + 1
		if ms < 1 {
			ms = 1
		}
		win32.StartReclaim(w.hwnd, uintptr(ms))
		return
	}
	if !w.idleReclaimEligible() {
		w.cancelIdleReclaim()
		return
	}
	win32.StopReclaim(w.hwnd)
	w.reclaimAt = time.Time{}
	w.reclaimGen++
	if w.drawing {
		// Never destroy a frame while Draw is using its DC. Retry later.
		w.armIdleReclaim()
		return
	}
	w.reclaimIdleGraphics()
}

// reclaimIdleGraphics drops only window-owned drawing caches. Fonts and the
// EDIT brush stay alive because native child windows may still reference them;
// closeGraphics is deliberately not called here.
func (w *Window) reclaimIdleGraphics() bool {
	if w == nil || w.hwnd == 0 || w.drawing || !w.idleReclaimEligible() {
		return false
	}
	if w.buffer != nil {
		w.buffer.Close()
		w.buffer = nil
	}
	w.raster.Close()
	w.icons.Close()
	w.frame = Frame{}
	w.idleReclaimed = true
	return true
}
