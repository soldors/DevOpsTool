package host

import (
	"errors"
	"math"

	"github.com/soldors/winui/internal/win32"
)

// Placement is a window rectangle in physical screen pixels. Width and
// Height use the outer window rectangle; Maximized keeps the restore rect.
type Placement struct {
	Left, Top, Width, Height int32
	Maximized                bool
}

func clampPlacement(p Placement) Placement {
	if p.Width < 1 {
		p.Width = 1
	}
	if p.Height < 1 {
		p.Height = 1
	}
	// Compute Left+Width and Top+Height in int64 (saturated to int32, never
	// inverted) before querying MonitorFromRect, then clamp inside that work area
	// so returned Left+Width also fits int32 for initialBounds.
	probe := placementProbeRect(p)
	work := win32.WorkAreaForRect(probe)
	ww, wh := int64(work.Right)-int64(work.Left), int64(work.Bottom)-int64(work.Top)
	if ww <= 0 || wh <= 0 {
		return p
	}
	if int64(p.Width) > ww {
		p.Width = int32(ww)
	}
	if int64(p.Height) > wh {
		p.Height = int32(wh)
	}
	left, top := int64(p.Left), int64(p.Top)
	if left < int64(work.Left) {
		left = int64(work.Left)
	}
	if left+int64(p.Width) > int64(work.Right) {
		left = int64(work.Right) - int64(p.Width)
	}
	if top < int64(work.Top) {
		top = int64(work.Top)
	}
	if top+int64(p.Height) > int64(work.Bottom) {
		top = int64(work.Bottom) - int64(p.Height)
	}
	p.Left, p.Top = int32(left), int32(top)
	return p
}

// WPF_RESTORETOMAXIMIZED (0x0002) in WINDOWPLACEMENT.Flags.
const placementRestoreToMaximizedFlag uint32 = 2

// Placement reads the window rectangle in physical screen pixels. While normal
// (visible or hidden), it uses GetWindowRect directly (already physical screen
// coordinates). While maximized or minimized it uses GetWindowPlacement's
// rcNormalPosition converted from workspace coordinates to screen coordinates
// for ordinary top-level windows (WS_EX_TOOLWINDOW windows already return screen
// coordinates and receive zero offset), and sets Maximized for maximized windows
// and minimized windows flagged WPF_RESTORETOMAXIMIZED.
func (w *Window) Placement() Placement {
	if w == nil || w.hwnd == 0 {
		return Placement{}
	}
	b := win32.Bounds(w.hwnd)
	wp, ok := win32.GetWindowPlacement(w.hwnd)
	if ok {
		zoomed := win32.Zoomed(w.hwnd)
		iconic := win32.IsIconic(w.hwnd)
		maximized := wp.ShowCmd == 3 || zoomed
		if wp.ShowCmd == 2 || iconic {
			maximized = wp.Flags&placementRestoreToMaximizedFlag != 0
		}
		if maximized || wp.ShowCmd == 2 || iconic {
			r := wp.NormalPosition
			if sr, okSR := placementNormalFromWP(r, w.hwnd); okSR {
				r = sr
			}
			rw := int64(r.Right) - int64(r.Left)
			rh := int64(r.Bottom) - int64(r.Top)
			if rw >= 1 && rh >= 1 && rw <= math.MaxInt32 && rh <= math.MaxInt32 &&
				int64(r.Left)+rw <= math.MaxInt32 && int64(r.Top)+rh <= math.MaxInt32 {
				return Placement{Left: r.Left, Top: r.Top, Width: int32(rw), Height: int32(rh), Maximized: maximized}
			}
		}
	}
	width := minInt64(maxInt64(int64(b.Right)-int64(b.Left), 1), math.MaxInt32-int64(b.Left))
	height := minInt64(maxInt64(int64(b.Bottom)-int64(b.Top), 1), math.MaxInt32-int64(b.Top))
	return Placement{Left: b.Left, Top: b.Top, Width: int32(width), Height: int32(height), Maximized: false}
}

func placementNormalFromWP(r win32.Rect, hwnd uintptr) (win32.Rect, bool) {
	mi, ok := win32.MonitorInfoForRect(r)
	if !ok {
		return win32.Rect{}, false
	}
	sr, okSR := workspaceToScreenRect(r, mi.Monitor, mi.WorkArea, win32.IsToolWindow(hwnd))
	return sr, okSR
}

// SetTopMost switches the topmost band without moving or activating the window.
func (w *Window) SetTopMost(top bool) {
	if w == nil || w.hwnd == 0 {
		return
	}
	if win32.SetTopMost(w.hwnd, top) {
		w.options.TopMost = top
	}
}

// TopMost reports whether the native window currently has WS_EX_TOPMOST.
func (w *Window) TopMost() bool {
	if w == nil || w.hwnd == 0 {
		return false
	}
	return win32.IsTopMost(w.hwnd)
}

// Hide hides the window without destroying it; pair with Show from a tray or
// other command. Close still detaches normally while hidden.
func (w *Window) Hide() {
	if w == nil || w.hwnd == 0 {
		return
	}
	win32.Show(w.hwnd, 0) // SW_HIDE
	w.armIdleReclaim()
}

// Show restores a hidden or minimized window and brings it to
// the foreground without changing its normal/maximized placement.
func (w *Window) Show() {
	if w == nil || w.hwnd == 0 {
		return
	}
	if win32.IsIconic(w.hwnd) {
		win32.Show(w.hwnd, 9) // SW_RESTORE
	} else {
		win32.Show(w.hwnd, 5) // SW_SHOW preserves the current maximized state.
	}
	w.cancelIdleReclaim()
	win32.SetForegroundWindow(w.hwnd)
	w.Invalidate()
}

// SetIconICO replaces both window icons from ICO bytes. Invalid data returns
// an error without changing the current icon. Old owned HICONs are released
// only after the new pair is installed.
func (w *Window) SetIconICO(data []byte) error {
	if w == nil || w.hwnd == 0 {
		return errors.New("winui: icon target window unavailable")
	}
	large, small, err := win32.SetWindowIconICO(w.hwnd, data)
	if err != nil {
		return err
	}
	if w.iconLarge != 0 {
		win32.DestroyIcon(w.iconLarge)
	}
	if w.iconSmall != 0 {
		win32.DestroyIcon(w.iconSmall)
	}
	w.iconLarge, w.iconSmall = large, small
	return nil
}
