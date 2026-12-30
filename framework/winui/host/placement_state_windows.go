package host

import (
	"errors"
	"fmt"
	"math"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"golang.org/x/sys/windows"
)

// WindowStateVersion is the version of the P22 WindowState record format.
const WindowStateVersion = 1

// MonitorArea describes one connected monitor's geometry in physical pixels.
// Bounds is the monitor rectangle; WorkArea excludes taskbars and docked toolbars.
// DPI is the monitor DPI; DeviceName is an optional OS monitor device identifier
// (for example \\.\DISPLAY1). Pure geometry functions never query Win32 themselves
// and operate solely on caller-supplied MonitorArea slices.
type MonitorArea struct {
	Bounds     gfx.Rect `json:"bounds"`
	WorkArea   gfx.Rect `json:"workArea"`
	DPI        int32    `json:"dpi"`
	DeviceName string   `json:"deviceName,omitempty"`
	Primary    bool     `json:"primary,omitempty"`
}

// WindowState is an explicit, optional snapshot of one window's normal restore
// geometry and maximize flag. Key is a caller-supplied stable logical identity
// (never an HWND, window title or slice index). Normal is always the normal
// restore rectangle in physical screen pixels (Normal.Maximized is false);
// RefWorkArea is the reference work area in physical pixels at save time, DPI is
// the save-time window DPI, Maximized marks restore-to-maximized intent, and
// MonitorID is an optional monitor device identifier.
//
// WindowState contains only geometry and flags — no credentials, edit text or
// business data — and is plain JSON-serializable for application-owned storage.
type WindowState struct {
	Version     int       `json:"version"`
	Key         string    `json:"key"`
	Normal      Placement `json:"normal"`
	RefWorkArea gfx.Rect  `json:"refWorkArea"`
	DPI         int32     `json:"dpi"`
	Maximized   bool      `json:"maximized"`
	MonitorID   string    `json:"monitorId,omitempty"`
}

// Validate reports whether the record has supported version, non-empty logical
// key, positive normal rect and reference work area, and valid DPI for geometry.
func (s WindowState) Validate() error {
	if s.Version != WindowStateVersion {
		return fmt.Errorf("winui: unsupported window state version %d", s.Version)
	}
	if s.Key == "" || len(s.Key) > maxLogicalKeyLen {
		return errors.New("winui: window state requires non-empty key of at most 128 bytes")
	}
	if s.Normal.Width < 1 || s.Normal.Height < 1 {
		return errors.New("winui: window state normal size must be positive")
	}
	if int64(s.Normal.Left)+int64(s.Normal.Width) > math.MaxInt32 || int64(s.Normal.Top)+int64(s.Normal.Height) > math.MaxInt32 {
		return errors.New("winui: window state normal rect exceeds int32 edge range")
	}
	if s.RefWorkArea.Right <= s.RefWorkArea.Left || s.RefWorkArea.Bottom <= s.RefWorkArea.Top {
		return errors.New("winui: window state reference work area is empty")
	}
	if !validPlacementDPI(s.DPI) {
		return fmt.Errorf("winui: window state invalid DPI %d", s.DPI)
	}
	return nil
}

// RestorePlacement collects currently connected monitors (physical pixels,
// Win7-safe Find() fallbacks, never changes global DPI) and resolves this state
// into a Placement value for Options.Placement. Returns ok=false when there is
// no reliable target work area or the record is invalid; callers should then
// leave Options.Placement nil to use WinUI's original default positioning.
func (s WindowState) RestorePlacement(minWidthPx, minHeightPx int32) (Placement, bool) {
	if s.Validate() != nil {
		return Placement{}, false
	}
	return ResolveWindowStatePlacement(s, liveMonitorAreas(), minWidthPx, minHeightPx)
}

func liveMonitorAreas() []MonitorArea {
	raw := win32.CollectMonitors()
	out := make([]MonitorArea, 0, len(raw))
	for _, m := range raw {
		out = append(out, MonitorArea{
			Bounds:     m.Monitor,
			WorkArea:   m.WorkArea,
			DPI:        m.DPI,
			DeviceName: m.DeviceName,
			Primary:    m.Primary,
		})
	}
	return out
}

// CaptureWindowState reads a window's current normal restore state for key.
// Works for normal, maximized, minimized and tray-hidden (SW_HIDE) windows:
// Normal is always the valid physical restore rectangle (never minimized icon
// coordinates or maximized cover rectangle), and Maximized preserves maximized
// and restore-to-maximized-minimized intent. Must be called on the window's UI
// thread with a stable non-empty logical key. ok is false on invalid window,
// wrong thread, invalid key or missing reliable work area.
func (w *Window) CaptureWindowState(key string) (WindowState, bool) {
	if w == nil || w.hwnd == 0 || w.app == nil || w.app.thread != windows.GetCurrentThreadId() {
		return WindowState{}, false
	}
	probeKey := WindowState{Version: WindowStateVersion, Key: key, Normal: Placement{Width: 1, Height: 1}, RefWorkArea: gfx.Rect{Right: 1, Bottom: 1}, DPI: 96}
	if probeKey.Validate() != nil {
		return WindowState{}, false
	}
	p := w.Placement()
	if p.Width < 1 || p.Height < 1 {
		return WindowState{}, false
	}
	right := int32(minInt64(int64(p.Left)+int64(p.Width), math.MaxInt32))
	bottom := int32(minInt64(int64(p.Top)+int64(p.Height), math.MaxInt32))
	mi, ok := win32.MonitorInfoForRect(win32.Rect{Left: p.Left, Top: p.Top, Right: right, Bottom: bottom})
	if !ok || mi.WorkArea.Right <= mi.WorkArea.Left || mi.WorkArea.Bottom <= mi.WorkArea.Top {
		return WindowState{}, false
	}
	// Use window's current effective DPI (w.dpi, updated by WM_DPICHANGED and
	// changeDPI) so recorded DPI matches Window.DPI() and layout scaling base.
	dpi := w.DPI()
	if dpi <= 0 {
		dpi = win32.DPI(w.hwnd)
	}
	if dpi <= 0 {
		dpi = mi.DPI
	}
	if dpi <= 0 {
		dpi = 96
	}
	return WindowState{
		Version:     WindowStateVersion,
		Key:         key,
		Normal:      Placement{Left: p.Left, Top: p.Top, Width: p.Width, Height: p.Height, Maximized: false},
		RefWorkArea: mi.WorkArea,
		DPI:         dpi,
		Maximized:   p.Maximized,
		MonitorID:   mi.DeviceName,
	}, true
}

// RecheckPlacement explicitly re-checks an already open normal window against
// current monitor work areas (secondary monitor removal, work area changes,
// RDP resolution shrink). Windows still in a reasonable position are not moved.
// It never steals focus, never activates, shows or unminimizes hidden/minimized
// windows, never changes Z order or maximized state, never touches DPI or calls
// changeDPI (no repeated scaling), and skips modal windows/modal owners, file
// dialogs, hidden windows and P14 idle-reclaim-eligible windows. minWidthPx and
// minHeightPx are target physical pixel minimums (0 means only fit work area).
// Returns true only when a position/size correction was actually applied.
func (w *Window) RecheckPlacement(minWidthPx, minHeightPx int32) bool {
	if w == nil || w.hwnd == 0 || w.app == nil || w.app.thread != windows.GetCurrentThreadId() {
		return false
	}
	if w.modal() || w.dialog != nil || w.choosingFile {
		return false
	}
	if !win32.IsWindowVisible(w.hwnd) || win32.IsIconic(w.hwnd) || win32.Zoomed(w.hwnd) {
		return false
	}
	if w.idleReclaimEligible() {
		return false
	}
	b := win32.Bounds(w.hwnd)
	curW := maxInt64(int64(b.Right)-int64(b.Left), 1)
	curH := maxInt64(int64(b.Bottom)-int64(b.Top), 1)
	curW = minInt64(curW, math.MaxInt32)
	curH = minInt64(curH, math.MaxInt32)
	current := Placement{Left: b.Left, Top: b.Top, Width: int32(curW), Height: int32(curH), Maximized: false}
	target, need := RecheckWindowPlacement(current, liveMonitorAreas(), minWidthPx, minHeightPx)
	if !need {
		return false
	}
	tr := win32.Rect{
		Left:   target.Left,
		Top:    target.Top,
		Right:  int32(int64(target.Left) + int64(target.Width)),
		Bottom: int32(int64(target.Top) + int64(target.Height)),
	}
	return win32.MoveResizeWindowNoActivate(w.hwnd, tr)
}
