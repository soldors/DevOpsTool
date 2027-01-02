package host

// Optional system high-contrast detection, semantic theme mapping and failure
// fallback. Tracking is OFF by default so existing DefaultTheme(light/dark) windows
// never change appearance or query system settings per frame.
// Only read-only SPI_GETHIGHCONTRAST/GetSysColor are used by the default query.
// Tests and custom hosts may inject a HighContrastQueryFunc; no test ever changes
// the user's real system theme or high-contrast setting.

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

// HighContrastQueryFunc returns (palette, hcEnabled, ok). ok=false signals query
// failure so the window falls back to its configured fallback theme.
type HighContrastQueryFunc func() (palette gfx.HighContrastPalette, enabled bool, ok bool)

// HighContrastStatus reports the current tracking and applied state.
type HighContrastStatus struct {
	Tracking    bool
	Enabled     bool
	QueryFailed bool
}

type hcWindowState struct {
	track     bool
	base      gfx.Theme
	status    HighContrastStatus
	query     HighContrastQueryFunc
	appliedHC bool
}

func defaultHighContrastQuery() (gfx.HighContrastPalette, bool, bool) {
	info := win32.QuerySystemHighContrast()
	if !info.OK {
		return gfx.HighContrastPalette{}, false, false
	}
	p := gfx.HighContrastPaletteFromSystemRGB(info.Window, info.Text, info.Highlight, info.HighlightText, info.ButtonFace, info.ButtonText, info.GrayText)
	return p, info.Enabled, true
}

// EnableHighContrast starts optional high-contrast tracking using fallback as the
// base/default theme (restored when system HC is off or query fails) and applies
// an initial refresh immediately. Safe to call repeatedly with same base theme.
func (w *Window) EnableHighContrast(fallback gfx.Theme) {
	if w == nil {
		return
	}
	h := &w.input.hc
	wasTracking := h.track
	h.track = true
	h.base = fallback
	h.status.Tracking = true
	w.RefreshHighContrast()
	if wasTracking {
		w.Invalidate()
	}
}

// DisableHighContrast stops system tracking and restores the fallback base theme
// supplied to EnableHighContrast. Default (never-enabled) windows keep their theme.
func (w *Window) DisableHighContrast() {
	if w == nil {
		return
	}
	h := &w.input.hc
	restore := h.base
	wasOn := h.track || h.appliedHC
	h.track = false
	h.appliedHC = false
	h.status = HighContrastStatus{Tracking: false, Enabled: false, QueryFailed: false}
	if wasOn {
		w.SetTheme(restore)
	}
}

// SetHighContrastQueryFunc overrides the system query with an injectable function.
// Passing nil restores the default read-only system query. If tracking is active,
// the new query is applied immediately.
func (w *Window) SetHighContrastQueryFunc(fn HighContrastQueryFunc) {
	if w == nil {
		return
	}
	w.input.hc.query = fn
	if w.input.hc.track {
		w.RefreshHighContrast()
	}
}

// HighContrastStatus returns the last computed high-contrast status.
func (w *Window) HighContrastStatus() HighContrastStatus {
	if w == nil {
		return HighContrastStatus{}
	}
	return w.input.hc.status
}

// RefreshHighContrast re-queries (or uses override) and updates theme only when
// needed. Query failure restores fallback base theme and marks QueryFailed=true.
func (w *Window) RefreshHighContrast() HighContrastStatus {
	if w == nil {
		return HighContrastStatus{}
	}
	h := &w.input.hc
	if !h.track {
		return h.status
	}
	q := h.query
	if q == nil {
		q = defaultHighContrastQuery
	}
	p, enabled, ok := q()
	if !ok {
		h.status = HighContrastStatus{Tracking: true, Enabled: false, QueryFailed: true}
		h.appliedHC = false
		w.SetTheme(h.base)
		return h.status
	}
	if !enabled {
		h.status = HighContrastStatus{Tracking: true, Enabled: false, QueryFailed: false}
		h.appliedHC = false
		w.SetTheme(h.base)
		return h.status
	}
	next := gfx.HighContrastTheme(h.base, p)
	h.status = HighContrastStatus{Tracking: true, Enabled: true, QueryFailed: false}
	h.appliedHC = true
	w.SetTheme(next)
	return h.status
}
