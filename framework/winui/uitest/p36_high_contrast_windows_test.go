package uitest

import (
	"strconv"
	"testing"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/widget"
)

type p36HCView struct {
	focused  bool
	selected bool
	hasError bool
	box      gfx.Rect
	lastPage gfx.Color
	lastCard gfx.Color
}

func (v *p36HCView) Draw(f *host.Frame) {
	b := f.Bounds
	f.Fill(b, f.Theme.PageCanvas)
	v.lastPage = f.Theme.PageCanvas
	v.lastCard = f.Theme.CardSurface
	px := f.Px
	v.box = gfx.Rect{Left: b.Left + px(30), Top: b.Top + px(30), Right: b.Left + px(250), Bottom: b.Top + px(110)}
	f.Fill(v.box, f.Theme.CardSurface)
	widget.HighContrastFocusFrame(f, v.box, v.focused, v.selected, v.hasError)
}

func (v *p36HCView) Activate(*host.Window, host.WidgetID, host.CommandID) {}

func TestP36HighContrast(t *testing.T) {
	// 1. WCAG contrast math and semantic palette mapping (light & dark bases).
	black, white := gfx.Color(0x000000), gfx.Color(0xffffff)
	if got := gfx.ContrastRatio(black, white); got < 20.9 || got > 21.1 {
		t.Fatalf("WCAG black/white contrast = %v want ~21", got)
	}
	if got := gfx.ContrastRatio(white, black); got != gfx.ContrastRatio(black, white) {
		t.Fatal("ContrastRatio not symmetric")
	}
	if got := gfx.ContrastRatio(black, black); got != 1.0 {
		t.Fatalf("self contrast must be 1.0, got %v", got)
	}
	pal := gfx.HighContrastPalette{
		Canvas:        0x101010,
		Text:          0xf4f4f4,
		Panel:         0x1e1e1e,
		Highlight:     0xffd000, // yellow accent on dark canvas
		HighlightText: 0x101010,
		ButtonText:    0xf4f4f4,
		GrayText:      0xb0b0b0,
		Danger:        0xff5a5a,
	}
	for _, dark := range []bool{false, true} {
		base := gfx.DefaultTheme(dark)
		th := gfx.HighContrastTheme(base, pal)
		if th.PageCanvas != pal.Canvas || th.Text != pal.Text || th.CardSurface != pal.Panel || th.Accent != pal.Highlight || th.Danger != pal.Danger {
			t.Fatalf("HighContrastTheme mapping mismatch: %+v", th)
		}
		if gfx.ContrastRatio(th.Text, th.PageCanvas) < 7.0 || gfx.ContrastRatio(th.Text, th.CardSurface) < 4.5 {
			t.Fatalf("mapped HC text contrast insufficient: page=%v card=%v",
				gfx.ContrastRatio(th.Text, th.PageCanvas), gfx.ContrastRatio(th.Text, th.CardSurface))
		}
		if gfx.ContrastRatio(th.Accent, th.PageCanvas) < 4.5 {
			t.Fatalf("mapped HC accent contrast too low for focus outline: %v", gfx.ContrastRatio(th.Accent, th.PageCanvas))
		}
	}
	// Zero Accent falls back to Highlight.
	if got := gfx.HighContrastTheme(gfx.DefaultTheme(false), gfx.HighContrastPalette{Canvas: pal.Canvas, Text: pal.Text, Highlight: pal.Highlight}); got.Accent != pal.Highlight {
		t.Fatalf("zero Accent fallback mismatch: %x", uint32(got.Accent))
	}
	// Palette from system BGR->RGB converted integers maps deterministically.
	sysPal := gfx.HighContrastPaletteFromSystemRGB(0x111111, 0xeeeeee, 0x0088ff, 0xffffff, 0x222222, 0xeeeeee, 0x999999)
	if sysPal.Canvas != 0x111111 || sysPal.Highlight != 0x0088ff {
		t.Fatalf("HighContrastPaletteFromSystemRGB wrong: %+v", sysPal)
	}
	_ = sysPal

	// 2. Live window with injected query (never touches real system settings).
	v := &p36HCView{}
	hcOn, hcFail := true, false
	queryCalls := 0
	qfn := func() (gfx.HighContrastPalette, bool, bool) {
		queryCalls++
		return pal, hcOn, !hcFail
	}
	title := p36UniqueTitle("P36HighContrast")
	baseLight := gfx.DefaultTheme(false)
	baseDark := gfx.DefaultTheme(true)

	err := host.Run(func(a *host.App) error {
		w, err := a.Open(host.Options{Title: title, Width: 420, Height: 260, Theme: baseLight}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		hwnd := p36FindMainHWND(w, title)
		if hwnd == 0 {
			return p36Err("HC main HWND not found")
		}

		// Untracked by default: no query per frame and WM_SETTINGCHANGE does nothing.
		p36DrawNow(w)
		q0 := queryCalls
		win32.Send(hwnd, 0x1a, 0, 0)
		win32.Send(hwnd, 0x15, 0, 0)
		p36DrawNow(w)
		if w.HighContrastStatus().Tracking || queryCalls != q0 {
			return p36Err("default untracked HC window queried or reacted to system messages")
		}

		w.SetHighContrastQueryFunc(qfn)
		if queryCalls != q0 {
			return p36Err("SetHighContrastQueryFunc while untracked queried immediately")
		}
		w.EnableHighContrast(baseLight)
		p36DrawNow(w)
		mapped := gfx.HighContrastTheme(baseLight, pal)
		st := w.HighContrastStatus()
		if !st.Tracking || !st.Enabled || st.QueryFailed {
			return p36Err("EnableHighContrast status wrong: %+v", st)
		}
		if v.lastPage != mapped.PageCanvas {
			return p36Err("frame PageCanvas not HC mapped: got %x want %x", uint32(v.lastPage), uint32(mapped.PageCanvas))
		}

		// Real system messages trigger re-query while tracking (injected state, no OS setting change).
		for _, msg := range []uintptr{0x1a, 0x15, 0x31a} { // WM_SETTINGCHANGE, WM_SYSCOLORCHANGE, WM_THEMECHANGED
			before := queryCalls
			win32.Send(hwnd, msg, 0, 0)
			if queryCalls <= before {
				return p36Err("window message 0x%x did not trigger HC refresh query", msg)
			}
			p36DrawNow(w)
		}

		// Query failure fallback restores base theme and flags QueryFailed; recovery restores HC.
		hcFail = true
		st = w.RefreshHighContrast()
		p36DrawNow(w)
		if !st.QueryFailed || st.Enabled || v.lastPage != baseLight.PageCanvas {
			return p36Err("query failure fallback wrong: status=%+v page=%x", st, uint32(v.lastPage))
		}
		// Even with HC flag on, failure wins; clear failure + HC off restores base via message.
		hcFail = false
		hcOn = false
		win32.Send(hwnd, 0x1a, 0, 0)
		p36DrawNow(w)
		if w.HighContrastStatus().Enabled || v.lastPage != baseLight.PageCanvas {
			return p36Err("HC-off system notification did not restore base theme")
		}

		// HC on across 96/144/192 DPI & light/dark base themes: verify focus/selected/error/non-color frame pixels.
		hcOn = true
		pixelEq := func(x, y int, want gfx.Color) bool {
			img := w.Snapshot()
			if img == nil {
				return false
			}
			c := img.RGBAAt(x, y)
			return gfx.RGB(c.R, c.G, c.B) == want
		}
		dpiFrameThicknessLog := []string{}
		for _, baseTheme := range []gfx.Theme{baseLight, baseDark} {
			w.EnableHighContrast(baseTheme)
			for _, dpi := range []int32{96, 144, 192} {
				win32.Send(hwnd, 0x2e0, uintptr(dpi)|uintptr(dpi)<<16, 0)
				if w.DPI() != dpi {
					return p36Err("WM_DPICHANGED did not set window DPI to %d (got %d)", dpi, w.DPI())
				}
				w.Invalidate()
				win32.Update(hwnd)
				m := gfx.HighContrastTheme(baseTheme, pal)

				// Normal 1px frame.
				v.focused, v.selected, v.hasError = false, false, false
				p36DrawNow(w)
				r := v.box
				midY := int((r.Top + r.Bottom) / 2)
				if !pixelEq(int(r.Left), midY, m.Border) {
					return p36Err("normal 1px border missing at dpi=%d", dpi)
				}
				if !pixelEq(int(r.Left)+1, midY, m.CardSurface) {
					return p36Err("normal border thicker than 1px at dpi=%d", dpi)
				}

				// Focused frame: thickness >= 2 physical px at left-middle, Accent color.
				v.focused = true
				p36DrawNow(w)
				if !pixelEq(int(r.Left), midY, m.Accent) || !pixelEq(int(r.Left)+1, midY, m.Accent) {
					return p36Err("focused frame <2px or wrong Accent color at dpi=%d", dpi)
				}
				// Find exact thickness along horizontal center line.
				thickness := 0
				img := w.Snapshot()
				for x := int(r.Left); x < int(r.Left)+40; x++ {
					c := img.RGBAAt(x, midY)
					if gfx.RGB(c.R, c.G, c.B) == m.Accent {
						thickness++
					} else {
						break
					}
				}
				wantT := max(2, int(dpi)*2/96)
				if thickness < wantT {
					return p36Err("focused frame thickness %d < %d at dpi=%d", thickness, wantT, dpi)
				}
				// Inner tick gives non-color corner pattern: pixel at corner-tick band inside frame.
				g := thickness + max(1, int(dpi)*2/96)
				if !pixelEq(int(r.Left)+g+2, int(r.Top)+g, m.Accent) {
					return p36Err("focused inner corner tick pixel missing at dpi=%d", dpi)
				}

				// Selected (not focused): thick leading bar (>1px) distinct from normal border geometry.
				v.focused, v.selected = false, true
				p36DrawNow(w)
				barPx := max(3, int(dpi)*4/96)
				if !pixelEq(int(r.Left)+2, midY, m.Accent) || !pixelEq(int(r.Left)+barPx, midY, m.Accent) {
					return p36Err("selected leading bar non-color cue missing at dpi=%d", dpi)
				}

				// Error state: Danger border + corner square badge (non-color geometric badge).
				v.focused, v.selected, v.hasError = false, false, true
				p36DrawNow(w)
				if !pixelEq(int(r.Left), midY, m.Danger) {
					return p36Err("error border Danger color missing at dpi=%d", dpi)
				}
				et := max(2, int(dpi)*2/96)
				badgePx := max(4, int(dpi)*6/96)
				if !pixelEq(int(r.Left)+et+1, int(r.Top)+et+1, m.Danger) || badgePx <= 0 {
					return p36Err("error corner badge missing at dpi=%d", dpi)
				}
				dpiFrameThicknessLog = append(dpiFrameThicknessLog, strconv.Itoa(int(dpi))+"@t"+strconv.Itoa(thickness))
			}
			// Verify HC off restores each respective base theme (light vs dark stay distinct).
			hcOn = false
			w.RefreshHighContrast()
			p36DrawNow(w)
			if v.lastPage != baseTheme.PageCanvas {
				return p36Err("HC off failed to restore base theme (dark=%v)", baseTheme == baseDark)
			}
			hcOn = true
		}

		// DisableHighContrast stops tracking and ignores subsequent system messages.
		w.EnableHighContrast(baseLight)
		w.DisableHighContrast()
		p36DrawNow(w)
		qEnd := queryCalls
		win32.Send(hwnd, 0x1a, 0, 0)
		win32.Send(hwnd, 0x15, 0, 0)
		win32.Send(hwnd, 0x31a, 0, 0)
		p36DrawNow(w)
		if w.HighContrastStatus().Tracking || queryCalls != qEnd || v.lastPage != baseLight.PageCanvas {
			return p36Err("DisableHighContrast did not stop tracking or restore base")
		}
		t.Logf("P36HighContrast verified (injected HC query, no system setting mutation): focus thickness per DPI %v, query calls total=%d", dpiFrameThicknessLog, queryCalls)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
