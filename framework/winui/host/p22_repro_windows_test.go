package host

import (
	"math"
	"testing"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"golang.org/x/sys/windows"
)

var p22ReproUser32 = windows.NewLazySystemDLL("user32.dll")

// p22RawMonitorWorkAreas enumerates real connected monitor work areas via raw
// GetMonitorInfoW after host Run has enabled per-monitor DPI awareness.
func p22RawMonitorWorkAreas() []gfx.Rect {
	enumMon := p22ReproUser32.NewProc("EnumDisplayMonitors")
	getInfo := p22ReproUser32.NewProc("GetMonitorInfoW")
	var out []gfx.Rect
	cb := windows.NewCallback(func(hmon, hdc, rect, lparam uintptr) uintptr {
		var mi struct {
			Size uint32
			Mon  gfx.Rect
			Work gfx.Rect
			Flag uint32
		}
		mi.Size = uint32(unsafe.Sizeof(mi))
		if r, _, _ := getInfo.Call(hmon, uintptr(unsafe.Pointer(&mi))); r != 0 {
			out = append(out, mi.Work)
		}
		return 1
	})
	enumMon.Call(0, 0, cb, 0)
	return out
}

func p22RectInAnyWorkArea(r gfx.Rect, works []gfx.Rect) bool {
	for _, w := range works {
		if r.Left >= w.Left && r.Top >= w.Top && int64(r.Left)+int64(r.Right-r.Left) <= int64(w.Right) &&
			int64(r.Top)+int64(r.Bottom-r.Top) <= int64(w.Bottom) && r.Right > r.Left && r.Bottom > r.Top {
			return true
		}
	}
	return false
}

// TestP22ReproClampInt32Overflow is dedicated reproduction #1:
// clampPlacement builds candidate rect with int32 Left+Width and Top+Height,
// which wraps to negative Right/Bottom and feeds an inverted rect to MonitorFromRect.
func TestP22ReproClampInt32Overflow(t *testing.T) {
	cases := []Placement{
		{Left: math.MaxInt32 - 100, Top: math.MaxInt32 - 100, Width: 400, Height: 400},
		{Left: math.MaxInt32 - 100000, Top: math.MaxInt32 - 100000, Width: 50000, Height: 50000},
		{Left: math.MaxInt32, Top: math.MaxInt32, Width: math.MaxInt32, Height: math.MaxInt32},
		{Left: math.MinInt32, Top: math.MinInt32, Width: math.MaxInt32, Height: math.MaxInt32},
		{Left: math.MaxInt32 - 10, Top: -300, Width: 20, Height: 50},
	}
	err := Run(func(a *App) error {
		works := p22RawMonitorWorkAreas()
		t.Logf("connected work areas (physical px inside Run): %+v", works)
		for _, p := range cases {
			probe := placementProbeRect(p)
			wantR := int32(minInt64(int64(p.Left)+maxInt64(int64(p.Width), 1), math.MaxInt32))
			wantB := int32(minInt64(int64(p.Top)+maxInt64(int64(p.Height), 1), math.MaxInt32))
			got := clampPlacement(p)
			outR64 := int64(got.Left) + int64(got.Width)
			outB64 := int64(got.Top) + int64(got.Height)
			t.Logf("input=%+v -> probe=(%d,%d)-(%d,%d) (want Right=%d Bottom=%d) -> clampPlacement=%+v out R64/B64=(%d,%d)",
				p, probe.Left, probe.Top, probe.Right, probe.Bottom, wantR, wantB, got, outR64, outB64)
			if probe.Right != wantR || probe.Bottom != wantB {
				t.Fatalf("probe rect not saturated int64 sum: got Right=%d Bottom=%d want (%d,%d)", probe.Right, probe.Bottom, wantR, wantB)
			}
			if probe.Right < probe.Left || probe.Bottom < probe.Top {
				t.Fatalf("inverted probe rect passed to WorkAreaForRect: %+v", probe)
			}
			if got.Width < 1 || got.Height < 1 || outR64 > math.MaxInt32 || outB64 > math.MaxInt32 {
				t.Fatalf("clampPlacement returned invalid/out-of-int32-sum rect: %+v (R64=%d B64=%d)", got, outR64, outB64)
			}
			if len(works) > 0 && !p22RectInAnyWorkArea(gfx.Rect{Left: got.Left, Top: got.Top, Right: int32(outR64), Bottom: int32(outB64)}, works) {
				t.Fatalf("clampPlacement output not inside any real work area: %+v (works=%+v)", got, works)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestP22ReproWindowPlacementRestoreState is dedicated reproduction #2 on real HWNDs:
// Placement() promises physical screen restore rect + Maximized restore flag, never
// minimized placeholder rect or maximized cover rect, for normal/max/min/hidden/tool windows.
func TestP22ReproWindowPlacementRestoreState(t *testing.T) {
	createWin := p22ReproUser32.NewProc("CreateWindowExW")
	cls, _ := windows.UTF16PtrFromString("STATIC")
	var toolHwnd uintptr

	err := Run(func(a *App) error {
		works := p22RawMonitorWorkAreas()
		t.Logf("inside Run connected work areas (physical): %+v", works)
		pl := Placement{Left: 180, Top: 120, Width: 620, Height: 410}
		w, err := a.Open(Options{Title: "p22-repro-main", Width: 620, Height: 410, Placement: &pl}, &testView{cmd: 1})
		if err != nil {
			return err
		}
		defer w.Close()

		if got := w.Placement(); got.Left != pl.Left || got.Top != pl.Top || got.Width != pl.Width || got.Height != pl.Height || got.Maximized {
			t.Errorf("normal Placement() = %+v, want %+v", got, pl)
		} else {
			t.Logf("normal visible: Placement()=%+v matches Bounds=%+v", got, win32.Bounds(w.hwnd))
		}

		// Maximize: Bounds is full cover; Placement must keep 620x410 restore rect and Maximized=true.
		win32.Show(w.hwnd, 3) // SW_MAXIMIZE
		bMax := win32.Bounds(w.hwnd)
		pMax := w.Placement()
		t.Logf("maximized: Bounds(cover)=%+v (w=%d h=%d) Placement()=%+v", bMax, bMax.Right-bMax.Left, bMax.Bottom-bMax.Top, pMax)
		if !pMax.Maximized || pMax.Width != 620 || pMax.Height != 410 {
			t.Errorf("maximized Placement() = %+v, want restore 620x410 Maximized=true", pMax)
		}

		// Maximize then Minimize: SW_RESTORE from this state returns to maximized.
		win32.Show(w.hwnd, 6) // SW_MINIMIZE
		bMin := win32.Bounds(w.hwnd)
		wpMin, _ := win32.GetWindowPlacement(w.hwnd)
		pMin := w.Placement()
		t.Logf("minimized-after-maximized: Bounds(minIcon)=%+v (w=%d h=%d) WP.ShowCmd=%d WP.Flags=%x Placement()=%+v IsIconic=%v",
			bMin, bMin.Right-bMin.Left, bMin.Bottom-bMin.Top, wpMin.ShowCmd, wpMin.Flags, pMin, win32.IsIconic(w.hwnd))
		if pMin.Width != 620 || pMin.Height != 410 {
			t.Errorf("minimized saved non-restore size (placeholder leaked): %+v", pMin)
		}
		if !pMin.Maximized {
			t.Errorf("minimized-after-maximized Placement().Maximized = false, want true (WPF_RESTORETOMAXIMIZED / restore returns to maximized)")
		}
		win32.Show(w.hwnd, 9) // SW_RESTORE
		t.Logf("after SW_RESTORE IsZoomed=%v Placement()=%+v", win32.Zoomed(w.hwnd), w.Placement())

		// Restore to normal and verify minimized normal also uses normal rect, Maximized=false.
		win32.Show(w.hwnd, 9)
		win32.Show(w.hwnd, 6)
		pMinNorm := w.Placement()
		bMinNorm := win32.Bounds(w.hwnd)
		t.Logf("minimized-from-normal: Bounds(minIcon)=%+v Placement()=%+v", bMinNorm, pMinNorm)
		if pMinNorm.Maximized || pMinNorm.Width != 620 || pMinNorm.Height != 410 {
			t.Errorf("minimized normal Placement() = %+v, want 620x410 Maximized=false", pMinNorm)
		}
		w.Show()

		// Hidden normal (tray-style hide) & moved while hidden: still save valid normal restore rect.
		w.Hide()
		win32.Place(w.hwnd, gfx.Rect{Left: 240, Top: 170, Right: 240 + 620, Bottom: 170 + 410})
		pHid := w.Placement()
		t.Logf("hidden normal: Placement()=%+v Bounds=%+v", pHid, win32.Bounds(w.hwnd))
		if pHid.Maximized || pHid.Width != 620 || pHid.Height != 410 || pHid.Left != 240 || pHid.Top != 170 {
			t.Errorf("hidden normal Placement() wrong: %+v", pHid)
		}
		w.Show()

		// Tool window (WS_EX_TOOLWINDOW): screen coords restore rect in all states.
		toolHwnd, _, _ = createWin.Call(0x80, uintptr(unsafe.Pointer(cls)), 0, uintptr(0x80040000),
			0, 0, 500, 360, 0, 0, 0, 0)
		if toolHwnd != 0 {
			defer p22ReproUser32.NewProc("DestroyWindow").Call(toolHwnd)
			win32.Place(toolHwnd, gfx.Rect{Left: 300, Top: 200, Right: 800, Bottom: 560})
			win32.Show(toolHwnd, 5)
			wpT, okT := win32.GetWindowPlacement(toolHwnd)
			bT := win32.Bounds(toolHwnd)
			t.Logf("tool window normal: Bounds=%+v WP.Normal=%+v ok=%v", bT, wpT.NormalPosition, okT)
			if okT && (wpT.NormalPosition.Left != bT.Left || wpT.NormalPosition.Top != bT.Top) {
				t.Errorf("tool window NormalPosition (%d,%d) != screen Bounds (%d,%d)", wpT.NormalPosition.Left, wpT.NormalPosition.Top, bT.Left, bT.Top)
			}
		}

		// WinUI modal window carries WS_EX_TOOLWINDOW (win32.Create owner!=0): Placement() tool-window path.
		mod, mErr := w.OpenModal(Options{Title: "p22-modal-tool", Width: 300, Height: 200}, &testView{cmd: 1})
		if mErr != nil {
			return mErr
		}
		modNormal := p22Pl(260, 190, 320, 220, false)
		win32.Place(mod.hwnd, gfx.Rect{Left: modNormal.Left, Top: modNormal.Top, Right: modNormal.Left + modNormal.Width, Bottom: modNormal.Top + modNormal.Height})
		win32.Show(mod.hwnd, 3) // maximize modal/tool window
		mp := mod.Placement()
		t.Logf("WinUI modal tool window maximized: Placement()=%+v (restore should be 320x220 at 260,190, Maximized=true) IsToolWindow=%v",
			mp, win32.IsToolWindow(mod.hwnd))
		if !mp.Maximized || mp.Width != 320 || mp.Height != 220 || mp.Left != 260 || mp.Top != 190 {
			t.Errorf("modal tool window maximized Placement wrong: %+v", mp)
		}
		win32.Destroy(mod.hwnd)
		return nil
	})
	if err != nil {
		t.Fatalf("host.Run: %v", err)
	}
}
