package host

import (
	"errors"

	"github.com/soldors/winui/gfx"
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
	work := win32.WorkAreaForRect(gfx.Rect{Left: p.Left, Top: p.Top, Right: p.Left + p.Width, Bottom: p.Top + p.Height})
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

// Placement reads the actual window rectangle. While maximized it reports the
// restore rectangle from GetWindowPlacement with Maximized set.
func (w *Window) Placement() Placement {
	if w == nil || w.hwnd == 0 {
		return Placement{}
	}
	if wp, ok := win32.GetWindowPlacement(w.hwnd); ok {
		r := wp.NormalPosition
		return Placement{Left: r.Left, Top: r.Top, Width: r.Right - r.Left, Height: r.Bottom - r.Top,
			Maximized: wp.ShowCmd == 3 || win32.Zoomed(w.hwnd)}
	}
	r := win32.Bounds(w.hwnd)
	return Placement{Left: r.Left, Top: r.Top, Width: r.Right - r.Left, Height: r.Bottom - r.Top}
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
