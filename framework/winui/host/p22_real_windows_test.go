package host

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/uitest"
)

type p22Flow struct {
	t      *testing.T
	app    *App
	anchor *Window
	steps  []func(*p22Flow)
	idx    int
}

func (f *p22Flow) next() {
	f.idx++
	_ = f.anchor.Post(f.run)
}

func (f *p22Flow) run() {
	if f.idx >= len(f.steps) {
		if f.anchor != nil && f.anchor.hwnd != 0 {
			f.anchor.Close()
		}
		return
	}
	f.steps[f.idx](f)
}

func (f *p22Flow) waitFor(desc string, cond func() bool, done func()) {
	f.poll(desc, cond, done, time.Now().Add(8*time.Second))
}

func (f *p22Flow) poll(desc string, cond func() bool, done func(), deadline time.Time) {
	if cond() {
		done()
		return
	}
	if time.Now().After(deadline) {
		f.t.Errorf("timed out waiting for: %s", desc)
		if f.anchor != nil && f.anchor.hwnd != 0 {
			f.anchor.Close()
		}
		return
	}
	time.AfterFunc(10*time.Millisecond, func() { _ = f.anchor.Post(func() { f.poll(desc, cond, done, deadline) }) })
}

func p22WindowClosed(w *Window) func() bool {
	return func() bool {
		select {
		case <-w.Done():
			return true
		default:
			return false
		}
	}
}

func p22Win32RectToPlacement(r win32.Rect) Placement {
	return Placement{Left: r.Left, Top: r.Top, Width: int32(int64(r.Right) - int64(r.Left)), Height: int32(int64(r.Bottom) - int64(r.Top))}
}

// TestP22RealTwoWindowLayoutRoundtripAndStateStates verifies on real isolated HWNDs
// independent normal/maximized/minimized/hidden restore rects, focus independence,
// P14 reclaim after Hide then Show, single window close/reopen and JSON roundtrip.
func TestP22RealTwoWindowLayoutRoundtripAndStateStates(t *testing.T) {
	for _, tc := range []struct {
		name  string
		theme gfx.Theme
	}{{"light theme", gfx.DefaultTheme(false)}, {"dark theme", gfx.DefaultTheme(true)}} {
		t.Run(tc.name, func(t *testing.T) {
			err := Run(func(a *App) error {
				_, work := win32.WorkArea(0)
				p1 := p22Pl(work.Left+60, work.Top+50, 620, 430, false)
				p2 := p22Pl(work.Left+760, work.Top+180, 540, 380, false)
				w1, err := a.Open(Options{Title: "标题甲-not-a-key", Width: 620, Height: 430, Theme: tc.theme, Placement: &p1}, &testView{cmd: 1})
				if err != nil {
					return err
				}
				w2, err := a.Open(Options{Title: "Title B distinct from key", Width: 540, Height: 380, Theme: tc.theme, Placement: &p2}, &testView{cmd: 1})
				if err != nil {
					w1.Close()
					return err
				}

				r1 := p22Pl(work.Left+95, work.Top+77, 620, 430, false)
				r2 := p22Pl(work.Left+810, work.Top+210, 540, 380, false)
				win32.Place(w1.hwnd, win32.Rect{Left: r1.Left, Top: r1.Top, Right: r1.Left + r1.Width, Bottom: r1.Top + r1.Height})
				win32.Place(w2.hwnd, win32.Rect{Left: r2.Left, Top: r2.Top, Right: r2.Left + r2.Width, Bottom: r2.Top + r2.Height})
				win32.Update(w1.hwnd)
				win32.Update(w2.hwnd)

				s1, ok1 := w1.CaptureWindowState("main")
				s2, ok2 := w2.CaptureWindowState("secondary")
				if !ok1 || !ok2 {
					t.Fatalf("CaptureWindowState failed: ok1=%v ok2=%v", ok1, ok2)
				}
				_, work1 := win32.WorkArea(w1.hwnd)
				if s1.Key != "main" || s2.Key != "secondary" || s1.Version != WindowStateVersion {
					t.Fatalf("logical key/version wrong: %+v %+v", s1.Key, s2.Key)
				}
				if s1.Normal != r1 || s2.Normal != r2 {
					t.Fatalf("captured Normal rect mismatch: s1=%+v want %+v; s2=%+v want %+v", s1.Normal, r1, s2.Normal, r2)
				}
				if s1.RefWorkArea != work1 {
					t.Fatalf("RefWorkArea = %+v, want physical work area %+v", s1.RefWorkArea, work1)
				}
				if s1.DPI <= 0 || s1.DPI != w1.DPI() || s1.Maximized || s1.MonitorID == "" {
					t.Fatalf("captured DPI/Maximized/MonitorID wrong: %+v", s1)
				}

				// JSON roundtrip of layout map keyed by stable logical keys (not HWND, title or index).
				rawJSON, mErr := json.Marshal(map[string]WindowState{"main": s1, "secondary": s2})
				if mErr != nil {
					return mErr
				}
				var layoutRT map[string]WindowState
				if uErr := json.Unmarshal(rawJSON, &layoutRT); uErr != nil {
					return uErr
				}
				if layoutRT["main"] != s1 || layoutRT["secondary"] != s2 {
					t.Fatalf("JSON roundtrip changed WindowState: got %+v want main=%+v secondary=%+v", layoutRT, s1, s2)
				}
				s2Roundtrip := layoutRT["secondary"]

				// Independent focus: set focus on w1, maximize w2, w1 state unchanged.
				win32.SetFocus(w1.hwnd)
				win32.Show(w2.hwnd, 3) // SW_MAXIMIZE
				s2Max, okMax := w2.CaptureWindowState("secondary")
				s1WhileW2Max, _ := w1.CaptureWindowState("main")
				if !okMax || !s2Max.Maximized || s2Max.Normal != s2.Normal {
					t.Fatalf("maximized capture wrong: %+v want Maximized=true Normal=%+v", s2Max, s2.Normal)
				}
				if s1WhileW2Max != s1 {
					t.Fatalf("w2 maximize changed w1 capture: %+v vs %+v", s1WhileW2Max, s1)
				}
				win32.Show(w2.hwnd, 9) // SW_RESTORE back to normal
				if win32.Zoomed(w2.hwnd) {
					t.Fatal("w2 did not restore from maximize")
				}

				// Minimize normal w1: saved Normal is restore rect not minimized icon rect.
				win32.Show(w1.hwnd, 6)
				bMinIcon := win32.Bounds(w1.hwnd)
				s1Min, _ := w1.CaptureWindowState("main")
				if s1Min.Maximized || s1Min.Normal != s1.Normal {
					t.Fatalf("minimized normal capture wrong: %+v want Normal=%+v Maximized=false", s1Min, s1.Normal)
				}
				if int32(int64(bMinIcon.Right)-int64(bMinIcon.Left)) == s1Min.Normal.Width && bMinIcon.Top == s1Min.Normal.Top {
					t.Fatal("captured minimized placeholder coordinates instead of restore rect")
				}
				w1.Show()

				// Hidden (tray) + P14 idle reclaim -> Show preserves normal rect.
				win32.Place(w1.hwnd, win32.Rect{Left: r1.Left, Top: r1.Top, Right: r1.Left + r1.Width, Bottom: r1.Top + r1.Height})
				w1.Hide()
				if win32.IsWindowVisible(w1.hwnd) {
					t.Fatal("Hide did not hide window")
				}
				s1Hidden, okHid := w1.CaptureWindowState("main")
				if !okHid || s1Hidden.Normal != r1 || s1Hidden.Maximized {
					t.Fatalf("hidden normal capture wrong: %+v", s1Hidden)
				}
				w1.reclaimAt = time.Now().Add(-time.Second)
				w1.handleReclaimTimer()
				if !w1.idleReclaimed || w1.buffer != nil {
					t.Fatalf("hidden window idle reclaim did not run: idleReclaimed=%v bufferNil=%v", w1.idleReclaimed, w1.buffer == nil)
				}
				w1.Show()
				if !win32.IsWindowVisible(w1.hwnd) || win32.IsIconic(w1.hwnd) || w1.idleReclaimed {
					t.Fatal("Show after reclaim did not restore window cleanly")
				}
				if got := w1.Placement(); got != r1 {
					t.Fatalf("Placement after Hide/reclaim/Show = %+v want %+v", got, r1)
				}

				// Async flow: close w2 -> reopen from s2Roundtrip with different title; open maximized restore window; close all.
				flow := &p22Flow{t: t, app: a, anchor: w1}
				flow.steps = []func(*p22Flow){
					func(f *p22Flow) {
						win32.SetFocus(w1.hwnd)
						w2.Close()
						f.waitFor("w2 closed", p22WindowClosed(w2), func() {
							f.next()
						})
					},
					func(f *p22Flow) {
						p2r, okR := s2Roundtrip.RestorePlacement(0, 0)
						if !okR {
							t.Fatalf("s2 RestorePlacement returned ok=false on unchanged topology")
						}
						if p2r != r2 {
							t.Fatalf("restored Placement for Options.Placement = %+v, want %+v", p2r, r2)
						}
						// Reopen with a completely different window title -> identity/position comes from state, not title.
						reopened, err := f.app.Open(Options{Title: "reopened title totally different", Width: 300, Height: 200, Theme: tc.theme, Placement: &p2r}, &testView{cmd: 1})
						if err != nil {
							t.Fatalf("reopen failed: %v", err)
						}
						if got := reopened.Placement(); got != p2r {
							t.Fatalf("reopened Placement = %+v want %+v", got, p2r)
						}
						if reopened == w2 || reopened.hwnd == 0 {
							t.Fatal("reopened window invalid")
						}

						// Also restore maximized from saved maximized state via Options.Placement:
						pMax, okM := s2Max.RestorePlacement(0, 0)
						if !okM || !pMax.Maximized || pMax.Width != s2Max.Normal.Width || pMax.Height != s2Max.Normal.Height {
							t.Fatalf("maximized RestorePlacement wrong: %+v ok=%v", pMax, okM)
						}
						wMax, err := f.app.Open(Options{Title: "restored maximized", Theme: tc.theme, Placement: &pMax}, &testView{cmd: 1})
						if err != nil {
							t.Fatalf("open maximized restore failed: %v", err)
						}
						if !win32.Zoomed(wMax.hwnd) || !wMax.Placement().Maximized {
							t.Fatal("reopened maximized window is not maximized")
						}
						// Focus on w1 still controllable independently:
						win32.SetFocus(w1.hwnd)
						if win32.Focus() != w1.hwnd {
							t.Fatalf("w1 focus expected after reopen, got hwnd=%x", win32.Focus())
						}
						win32.Destroy(wMax.hwnd)
						win32.Destroy(reopened.hwnd)
						f.next() // finish -> closes anchor w1
					},
				}
				_ = w2 // closed inside flow
				_ = w1.Post(flow.run)
				return nil
			})
			if err != nil {
				t.Fatalf("host.Run error: %v", err)
			}
		})
	}
}

// TestP22RealRecheckPlacementGuardsFocusZOrderAndStates verifies explicit recheck on
// real HWNDs never steals focus, changes z-order/topmost, moves hidden/minimized/maximized
// or modal windows, or touches other windows, and corrects off-screen normal windows.
func TestP22RealRecheckPlacementGuardsFocusZOrderAndStates(t *testing.T) {
	err := Run(func(a *App) error {
		_, work := win32.WorkArea(0)
		w1, err := a.Open(Options{Title: "recheck main", Width: 600, Height: 400, Theme: gfx.DefaultTheme(false)}, &testView{cmd: 1})
		if err != nil {
			return err
		}
		defer w1.Close()
		w2, err := a.Open(Options{Title: "recheck neighbor", Width: 420, Height: 320, Theme: gfx.DefaultTheme(true), TopMost: true}, &testView{cmd: 1})
		if err != nil {
			return err
		}
		defer w2.Close()

		b1 := win32.Rect{Left: work.Left + 120, Top: work.Top + 90, Right: work.Left + 720, Bottom: work.Top + 490}
		b2 := win32.Rect{Left: work.Left + 900, Top: work.Top + 200, Right: work.Left + 1320, Bottom: work.Top + 520}
		win32.Place(w1.hwnd, b1)
		win32.Place(w2.hwnd, b2)
		win32.SetFocus(w2.hwnd)
		focusBefore := win32.Focus()
		w2BoundsBefore := win32.Bounds(w2.hwnd)
		if focusBefore != w2.hwnd || !w2.TopMost() {
			t.Fatalf("setup focus/topmost failed: focus=%x w2=%x topmost=%v", focusBefore, w2.hwnd, w2.TopMost())
		}

		// Reasonable window -> not moved, focus and neighbor Z/topmost untouched.
		if w1.RecheckPlacement(240, 120) {
			t.Fatal("well-placed window was moved by RecheckPlacement")
		}
		if win32.Bounds(w1.hwnd) != b1 || win32.Focus() != focusBefore || !w2.TopMost() || win32.Bounds(w2.hwnd) != w2BoundsBefore {
			t.Fatal("reasonable recheck changed bounds, focus, neighbor bounds or topmost")
		}

		// Off-screen normal window -> moved back into real work area without stealing focus or touching w2.
		offscreen := win32.Rect{Left: work.Right + 30000, Top: work.Bottom + 20000, Right: work.Right + 30600, Bottom: work.Bottom + 20400}
		win32.Place(w1.hwnd, offscreen)
		if !w1.RecheckPlacement(240, 120) {
			t.Fatal("off-screen normal window was not corrected")
		}
		gotB1 := win32.Bounds(w1.hwnd)
		_, workNow := win32.WorkArea(w1.hwnd)
		if gotB1.Left < workNow.Left || gotB1.Top < workNow.Top || gotB1.Right > workNow.Right || gotB1.Bottom > workNow.Bottom {
			t.Fatalf("rechecked window not inside real work area: bounds=%+v work=%+v", gotB1, workNow)
		}
		if win32.Focus() != focusBefore || !w2.TopMost() || win32.Bounds(w2.hwnd) != w2BoundsBefore {
			t.Fatal("off-screen recheck stole focus or changed neighbor z/topmost/bounds")
		}

		// Hidden window -> not shown and not moved.
		win32.Place(w1.hwnd, b1)
		w1.Hide()
		win32.Place(w1.hwnd, offscreen)
		if w1.RecheckPlacement(0, 0) {
			t.Fatal("RecheckPlacement acted on hidden window")
		}
		if win32.IsWindowVisible(w1.hwnd) || win32.Bounds(w1.hwnd) != offscreen {
			t.Fatal("hidden window was shown or moved by RecheckPlacement")
		}
		w1.Show()

		// Minimized window -> not restored/moved.
		win32.Place(w1.hwnd, b1)
		win32.Show(w1.hwnd, 6)
		if !win32.IsIconic(w1.hwnd) {
			t.Fatal("window did not minimize")
		}
		if w1.RecheckPlacement(0, 0) || !win32.IsIconic(w1.hwnd) {
			t.Fatal("RecheckPlacement restored or moved minimized window")
		}
		w1.Show()
		win32.Place(w1.hwnd, b1)

		// Maximized window -> stays maximized.
		win32.Show(w1.hwnd, 3)
		if w1.RecheckPlacement(0, 0) || !win32.Zoomed(w1.hwnd) {
			t.Fatal("RecheckPlacement changed maximized state")
		}
		win32.Show(w1.hwnd, 9)
		win32.Place(w1.hwnd, b1)

		// Modal window and modal-owning window are skipped (modal centering undisturbed).
		m, err := w1.OpenModal(Options{Title: "p22 modal", Width: 260, Height: 180}, &testView{cmd: 1})
		if err != nil {
			return err
		}
		modBounds := win32.Bounds(m.hwnd)
		if m.RecheckPlacement(0, 0) || w1.RecheckPlacement(0, 0) {
			t.Fatal("modal or modal owner moved during RecheckPlacement")
		}
		if win32.Bounds(m.hwnd) != modBounds || win32.Bounds(w1.hwnd) != b1 {
			t.Fatal("modal centering/owner bounds disturbed")
		}
		win32.Destroy(m.hwnd)
		if w1.dialog != nil {
			t.Fatal("modal close did not clear owner.dialog")
		}

		// Thread & key guards on CaptureWindowState.
		if _, ok := w1.CaptureWindowState(""); ok {
			t.Fatal("empty logical key accepted")
		}
		if _, ok := w1.CaptureWindowState(strings.Repeat("x", 200)); ok {
			t.Fatal("overlong logical key accepted")
		}
		type bgRes struct{ ok bool }
		resCh := make(chan bgRes, 1)
		go func() {
			_, okCap := w1.CaptureWindowState("from-bg")
			okRec := w1.RecheckPlacement(0, 0)
			resCh <- bgRes{ok: okCap || okRec}
		}()
		res := <-resCh
		if res.ok {
			t.Fatal("background thread CaptureWindowState/RecheckPlacement must return false")
		}

		// Invalid WindowState RestorePlacement never returns ok=true on live monitors.
		badSt := WindowState{Version: 999, Key: "bad", Normal: p22Pl(0, 0, 100, 100, false), RefWorkArea: w2BoundsBefore, DPI: 96}
		if _, ok := badSt.RestorePlacement(0, 0); ok {
			t.Fatal("unknown version WindowState.RestorePlacement returned ok=true")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestP22RealThirtyRoundLightDarkAndSyntheticDPI runs >=30 measured cycles per theme
// after warmup checking GDI/USER net growth <= 0, layout roundtrip per cycle, and
// synthetic WM_DPICHANGED handling without repeated DPI scaling.
func TestP22RealThirtyRoundLightDarkAndSyntheticDPI(t *testing.T) {
	for _, tc := range []struct {
		name string
		dark bool
	}{{"light", false}, {"dark", true}} {
		t.Run(tc.name, func(t *testing.T) {
			err := Run(func(a *App) error {
				theme := gfx.DefaultTheme(tc.dark)
				_, work := win32.WorkArea(0)
				baseNormal := p22Pl(work.Left+70, work.Top+40, 580, 390, false)

				runCycle := func(i int) error {
					// Alternate explicit placement roundtrip with fresh capture.
					pOpen := baseNormal
					pOpen.Left += int32(i%3) * 12 // small deterministic offset within work area
					pOpen.Top += int32(i%2) * 10
					w1, err := a.Open(Options{Title: "cycle main", Width: 580, Height: 390, Theme: theme, Placement: &pOpen}, &testView{cmd: 1})
					if err != nil {
						return err
					}
					w2, err := a.Open(Options{Title: "cycle secondary", Width: 460, Height: 300, Theme: theme}, &testView{cmd: 1})
					if err != nil {
						win32.Destroy(w1.hwnd)
						return err
					}
					p2 := p22Pl(work.Left+900, work.Top+300, 460, 300, false)
					win32.Place(w2.hwnd, win32.Rect{Left: p2.Left, Top: p2.Top, Right: p2.Left + p2.Width, Bottom: p2.Top + p2.Height})

					win32.SetFocus(w1.hwnd)
					s1, ok1 := w1.CaptureWindowState("cycle-main")
					s2, ok2 := w2.CaptureWindowState("cycle-secondary")
					if !ok1 || !ok2 {
						win32.Destroy(w2.hwnd)
						win32.Destroy(w1.hwnd)
						return errString("capture failed in cycle")
					}
					p1r, okR1 := s1.RestorePlacement(0, 0)
					p2r, okR2 := s2.RestorePlacement(0, 0)
					if !okR1 || !okR2 || p1r != pOpen || p2r != p2 {
						win32.Destroy(w2.hwnd)
						win32.Destroy(w1.hwnd)
						t.Logf("roundtrip detail: s1.Normal=%+v p1r=%+v pOpen=%+v s2.Normal=%+v p2r=%+v p2=%+v", s1.Normal, p1r, pOpen, s2.Normal, p2r, p2)
						return errString("restore roundtrip mismatch on unchanged topology")
					}
					// Recheck reasonable windows returns false (untouched).
					if w1.RecheckPlacement(0, 0) || w2.RecheckPlacement(0, 0) {
						win32.Destroy(w2.hwnd)
						win32.Destroy(w1.hwnd)
						return errString("recheck moved well-placed window in cycle")
					}
					// Hide + reclaim + show on w2 inside cycle:
					w2.Hide()
					w2.reclaimAt = time.Now().Add(-time.Second)
					w2.handleReclaimTimer()
					w2.Show()
					if !win32.IsWindowVisible(w2.hwnd) || w2.Placement() != p2 {
						win32.Destroy(w2.hwnd)
						win32.Destroy(w1.hwnd)
						return errString("hide/reclaim/show lost placement in cycle")
					}
					win32.Destroy(w2.hwnd)
					win32.Destroy(w1.hwnd)
					return nil
				}

				for i := 0; i < 5; i++ {
					if err := runCycle(i); err != nil {
						return err
					}
				}
				g0, u0, err := uitest.StableHandleBaseline(p16GuiResources)
				if err != nil {
					return err
				}
				for i := 0; i < 30; i++ {
					if err := runCycle(100 + i); err != nil {
						return err
					}
				}
				g1, u1 := p16GuiResources()
				t.Logf("theme=%s 30 cycles handles: GDI %d->%d (delta=%d) USER %d->%d (delta=%d)", tc.name, g0, g1, g1-g0, u0, u1, u1-u0)
				if g1 > g0 || u1 > u0 {
					t.Fatalf("theme %s GDI/USER net growth > 0: GDI %d->%d USER %d->%d", tc.name, g0, g1, u0, u1)
				}

				// Synthetic WM_DPICHANGED message (simulated DPI, not real display DPI change):
				wd, err := a.Open(Options{Title: "synthetic dpi", Width: 500, Height: 320, Theme: theme}, &testView{cmd: 1})
				if err != nil {
					return err
				}
				defer wd.Close()
				win32.Update(wd.hwnd)
				dpiBefore := wd.DPI()
				newRect := win32.Rect{Left: work.Left + 150, Top: work.Top + 120, Right: work.Left + 150 + 640, Bottom: work.Top + 120 + 420}
				win32.Send(wd.hwnd, wmDPI, 192, uintptr(unsafe.Pointer(&newRect)))
				if wd.DPI() != 192 {
					t.Fatalf("synthetic WM_DPICHANGED: DPI=%d want 192", wd.DPI())
				}
				bAfter := win32.Bounds(wd.hwnd)
				if bAfter != newRect {
					t.Fatalf("synthetic WM_DPICHANGED bounds = %+v want %+v", bAfter, newRect)
				}
				pAfter := wd.Placement()
				if pAfter.Left != newRect.Left || pAfter.Top != newRect.Top || pAfter.Width != 640 || pAfter.Height != 420 {
					t.Fatalf("Placement after synthetic DPI = %+v want 640x420 at (%d,%d)", pAfter, newRect.Left, newRect.Top)
				}
				sDPI, okDPI := wd.CaptureWindowState("dpi-win")
				if !okDPI || sDPI.DPI != 192 {
					t.Fatalf("CaptureWindowState DPI after synthetic change = %d want 192 (ok=%v)", sDPI.DPI, okDPI)
				}
				// Sending same DPI again must be idempotent (changeDPI no-op when equal).
				win32.Send(wd.hwnd, wmDPI, 192, uintptr(unsafe.Pointer(&newRect)))
				if wd.DPI() != 192 || wd.Placement() != pAfter {
					t.Fatal("repeated same-DPI message drifted placement")
				}
				t.Logf("synthetic DPI message test: %d -> 192 -> 192 bounds unchanged %+v", dpiBefore, bAfter)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func errString(s string) error { return errors.New(s) }
