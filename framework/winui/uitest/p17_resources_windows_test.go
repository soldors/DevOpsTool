package uitest

import (
	"bytes"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/internal/win32"
	"golang.org/x/sys/windows"
)

// P17 keeps stress coverage in the public API layer. The host tests already
// inspect private buffers; these tests instead open real public windows,
// mount native edits, switch themes, cycle DPIs, open/close modals and
// hide/restore. They only depend on the framework itself.

var (
	p17GetWindow          = user.NewProc("GetWindow")
	p17GetProcessMemoryEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")
)

const (
	p17GWChild   = 5
	p17SampleMax = 100
)

type p17StressView struct {
	t         *testing.T
	tag       string
	mountEdit bool
	edit      host.Edit
	frames    int
}

func (v *p17StressView) Draw(f *host.Frame) {
	v.frames++
	r := f.Bounds
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	th := f.Theme
	f.Fill(r, th.PageCanvas)
	f.Text(gfx.Rect{Left: r.Left + 16, Top: r.Top + 10, Right: r.Right - 16, Bottom: r.Top + 36},
		gfx.FontBody, th.Text, "P17 "+v.tag, gfx.AlignLeft)
	f.Raster.Line(f.DC,
		gfx.Point{X: r.Left + 16, Y: r.Top + 44},
		gfx.Point{X: r.Right - 16, Y: r.Top + 44}, th.Accent, 2)
	f.Raster.Circle(f.DC, gfx.Point{X: r.Left + 28, Y: r.Top + 68}, f.Px(6), th.Success, 0)
	if v.mountEdit {
		box := gfx.Rect{Left: r.Left + 16, Top: r.Top + 88, Right: r.Right - 16, Bottom: r.Top + 120}
		if _, err := f.Edit(f.ID(1), &v.edit, box, r); err != nil {
			v.t.Errorf("P17 view %s edit: %v", v.tag, err)
		}
	}
}

func (v *p17StressView) Activate(*host.Window, host.WidgetID, host.CommandID) {}

type p17MemoryCounters struct {
	size, faults             uint32
	peakWorkingSet           uintptr
	workingSet               uintptr
	quotaPeakPagedPoolUsage  uintptr
	quotaPagedPoolUsage      uintptr
	quotaPeakNonPagedPoolUse uintptr
	quotaNonPagedPoolUsage   uintptr
	pagefileUsage            uintptr
	peakPagefileUsage        uintptr
	privateUsage             uintptr
}

func p17PrivateBytes() uint64 {
	var c p17MemoryCounters
	c.size = uint32(unsafe.Sizeof(c))
	ok, _, _ := p17GetProcessMemoryEx.Call(^uintptr(0), uintptr(unsafe.Pointer(&c)), uintptr(c.size))
	if ok == 0 {
		return 0
	}
	return uint64(c.privateUsage)
}

type p17Counters struct {
	gdi, user     int
	heap, private uint64
	dib           int64
	goroutines    int
}

func p17CountersNow(t *testing.T, dib int64) p17Counters {
	t.Helper()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	g, u := handles(t)
	return p17Counters{
		gdi: g, user: u, heap: ms.HeapAlloc, private: p17PrivateBytes(),
		dib: dib, goroutines: runtime.NumGoroutine(),
	}
}

func p17WindowTitle(tag string) string {
	return fmt.Sprintf("WinUI P17 %d %s", os.Getpid(), tag)
}

func p17ChildHWND(parent uintptr) uintptr {
	h, _, _ := p17GetWindow.Call(parent, p17GWChild)
	return h
}

func p17SnapshotDIB(t *testing.T, w *host.Window, tag string) int64 {
	t.Helper()
	img := w.Snapshot()
	if img == nil {
		t.Errorf("P17 snapshot %s is nil", tag)
		return 0
	}
	if img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
		t.Errorf("P17 snapshot %s empty: %v", tag, img.Bounds())
		return 0
	}
	return int64(len(img.Pix))
}

func p17LogSample(t *testing.T, arch, stage string, round int, c p17Counters, baseG, baseU int) {
	t.Helper()
	t.Logf("P17 sample arch=%s stage=%s round=%d gdi=%d user=%d delta_gdi=%d delta_user=%d base_gdi=%d base_user=%d heap_alloc=%d dib_est=%d private_bytes=%d goroutines=%d",
		arch, stage, round, c.gdi, c.user, c.gdi-baseG, c.user-baseU, baseG, baseU,
		c.heap, c.dib, c.private, c.goroutines)
}

type p17StressState struct {
	t              *testing.T
	app            *host.App
	baseA, baseB   *host.Window
	viewA, viewB   *p17StressView
	hwndA, hwndB   uintptr
	titleA, titleB string
	rounds, warmup int
	effective      int
	modalEvery     int
	hideEvery      int
	sampleEvery    int
	completed      int
	baseG, baseU   int
	peakG, peakU   int
	final          p17Counters
	haveBase       bool
	lastStage      string
	scenes         int
	modals         int
	hides          int
	samples        int
}

func (s *p17StressState) fail(stage string, format string, args ...any) {
	s.t.Helper()
	s.lastStage = stage
	s.t.Errorf("P17 stress stage=%s round=%d: "+format, append([]any{stage, s.completed}, args...)...)
}

func (s *p17StressState) sample(stage string, round int) p17Counters {
	s.t.Helper()
	s.lastStage = stage
	dib := p17SnapshotDIB(s.t, s.baseA, "baseA") + p17SnapshotDIB(s.t, s.baseB, "baseB")
	c := p17CountersNow(s.t, dib)
	if c.gdi > s.peakG {
		s.peakG = c.gdi
	}
	if c.user > s.peakU {
		s.peakU = c.user
	}
	bg, bu := s.baseG, s.baseU
	if stage == "baseline" {
		bg, bu = c.gdi, c.user
	}
	s.samples++
	p17LogSample(s.t, runtime.GOARCH, stage, round, c, bg, bu)
	return c
}

func (s *p17StressState) finishRound(round int) {
	s.completed = round + 1
	// Boundary samples are taken only after the temporary window and any
	// modal have been destroyed and the base batch is back in its steady
	// theme/DPI/focus/child configuration.
	if !s.haveBase && s.completed >= s.warmup {
		s.sampleFocus()
		base := s.sample("baseline", s.completed)
		s.baseG, s.baseU = base.gdi, base.user
		s.peakG, s.peakU = base.gdi, base.user
		s.haveBase = true
	} else if s.haveBase {
		c := p17CountersNow(s.t, 0)
		if c.gdi > s.peakG {
			s.peakG = c.gdi
		}
		if c.user > s.peakU {
			s.peakU = c.user
		}
		if s.completed%s.sampleEvery == 0 && s.completed < s.effective {
			s.sample("steady", s.completed)
		}
	}
	s.final = p17CountersNow(s.t, 0)
	if s.completed >= s.effective {
		s.lastStage = "final"
		if !s.haveBase {
			s.fail("final", "missing post-warmup baseline")
		} else {
			s.sampleFocus()
			dib := p17SnapshotDIB(s.t, s.baseA, "finalA") + p17SnapshotDIB(s.t, s.baseB, "finalB")
			s.final = p17CountersNow(s.t, dib)
			s.samples++
			p17LogSample(s.t, runtime.GOARCH, "final", s.completed, s.final, s.baseG, s.baseU)
			if s.final.gdi > s.baseG || s.final.user > s.baseU {
				s.fail("final", "post-warmup handle growth gdi=%d->%d user=%d->%d peak_gdi=%d peak_user=%d",
					s.baseG, s.final.gdi, s.baseU, s.final.user, s.peakG, s.peakU)
			}
			s.t.Logf("P17 stress completed arch=%s rounds=%d warmup=%d effective=%d base_gdi=%d final_gdi=%d peak_gdi=%d base_user=%d final_user=%d peak_user=%d sampled=%d",
				runtime.GOARCH, s.effective, s.warmup, s.effective, s.baseG, s.final.gdi, s.peakG,
				s.baseU, s.final.user, s.peakU, s.samples)
		}
		if s.hwndA != 0 {
			s.baseA.Close()
		}
		if s.hwndB != 0 {
			s.baseB.Close()
		}
		return
	}
	s.step(round + 1)
}

func (s *p17StressState) focusBaseA() {
	if child := p17ChildHWND(s.hwndA); child != 0 {
		win32.SetFocus(child)
	}
}

// Steady-state samples use the owner window as the focus anchor so no child
// edit caret/blink state can add a transient USER object between baseline and
// final. Modal cycles still use focusBaseA to verify close-focus restore.
func (s *p17StressState) sampleFocus() {
	win32.SetFocus(s.hwndA)
}

func (s *p17StressState) afterModal(round int) {
	s.lastStage = "modal-close"
	if !win32.Enabled(s.hwndA) {
		s.fail("modal-close", "owner still disabled after modal close")
	}
	child := p17ChildHWND(s.hwndA)
	focus := win32.Focus()
	if child == 0 || focus != child {
		s.fail("modal-close", "owner focus not restored: focus=%#x child=%#x", focus, child)
	}
	s.finishRound(round)
}

func (s *p17StressState) afterTemp(round int) {
	if round%s.modalEvery == 0 {
		s.modals++
		s.lastStage = "modal-open"
		s.focusBaseA()
		title := fmt.Sprintf("WinUI P17 modal %d %d", os.Getpid(), round)
		mv := &p17StressView{t: s.t, tag: "modal", mountEdit: true}
		m, err := s.baseA.OpenModal(host.Options{Title: title, Width: 300, Height: 190,
			Theme: gfx.DefaultTheme(round%2 == 1)}, mv)
		if err != nil {
			s.fail("modal-open", "OpenModal: %v", err)
			s.finishRound(round)
			return
		}
		mh := win32.Active()
		if mh == 0 || mh == s.hwndA || mh == s.hwndB {
			s.fail("modal-open", "active HWND is not the modal: active=%#x owner=%#x second=%#x", mh, s.hwndA, s.hwndB)
		}
		if win32.Enabled(s.hwndA) {
			s.fail("modal-open", "owner remained enabled while modal is open")
		}
		mv.edit.RequestFocus()
		m.Invalidate()
		if mh != 0 {
			win32.Update(mh)
		}
		if mv.frames == 0 {
			s.fail("modal-draw", "modal frame was not drawn")
		}
		if p17SnapshotDIB(s.t, m, "modal") == 0 {
			s.fail("modal-draw", "modal snapshot missing")
		}
		if focus := win32.Focus(); mh != 0 && focus != 0 && !win32.Descendant(mh, focus) && focus != mh {
			s.fail("modal-draw", "focus did not move into modal: focus=%#x modal=%#x", focus, mh)
		}
		m.Close()
		go func() {
			<-m.Done()
			if !s.baseA.Post(func() { s.afterModal(round) }) {
				s.t.Errorf("P17 stress: post after modal round=%d failed", round)
			}
		}()
		return
	}
	s.finishRound(round)
}

func (s *p17StressState) step(round int) {
	if round >= s.effective {
		s.completed = s.effective
		s.finishRound(s.effective - 1)
		return
	}
	s.lastStage = fmt.Sprintf("round-%d", round)
	// Theme alternates on a base window and is restored at both boundaries.
	darkBase := round%2 == 1
	s.baseB.SetTheme(gfx.DefaultTheme(darkBase))
	s.baseB.Invalidate()
	win32.Update(s.hwndB)

	// Hide/restore without waiting 2 seconds here; the dedicated P17 reclaim
	// test below covers the real delayed deadline and restored first frame.
	if round%s.hideEvery == 0 {
		s.hides++
		s.baseB.Hide()
		s.baseB.Show()
		s.baseB.Invalidate()
		win32.Update(s.hwndB)
		if !win32.IsWindowVisible(s.hwndB) {
			s.fail("hide-restore", "base window not visible after restore")
		}
	}

	// One real offscreen HWND + DPI-specific DIB scene per round. Over ten
	// rounds all 96..192 DPI and both themes are covered.
	dpi := []int32{96, 120, 144, 168, 192}[round%5]
	darkScene := round%2 == 1
	withWindow(s.t, dpi, darkScene, func(dc uintptr) {
		drawScene(s.t, dc, dpi, darkScene)
		s.scenes++
	})

	// A temporary host window with a native EDIT child is created and fully
	// destroyed every round; this is the per-round window/child lifecycle.
	s.lastStage = fmt.Sprintf("temp-open-%d", round)
	title := fmt.Sprintf("WinUI P17 temp %d %d", os.Getpid(), round)
	tv := &p17StressView{t: s.t, tag: "temp", mountEdit: true}
	tmp, err := s.app.Open(host.Options{Title: title, Width: 320, Height: 190,
		Theme: gfx.DefaultTheme(round%2 == 1)}, tv)
	if err != nil {
		s.fail("temp-open", "Open temp: %v", err)
		s.finishRound(round)
		return
	}
	th := win32.Active()
	if th == 0 || th == s.hwndA || th == s.hwndB {
		s.fail("temp-open", "active HWND is not the temp window: active=%#x A=%#x B=%#x", th, s.hwndA, s.hwndB)
	}
	// Exercise real multi-window DPI variation: the persistent base windows
	// keep the baseline configuration while each temporary window is moved to
	// the round's DPI before its draw/focus/snapshot lifecycle.
	beforeFrames := tv.frames
	win32.Send(th, 0x2e0, uintptr(dpi)|uintptr(dpi)<<16, 0)
	if got := tmp.DPI(); got != dpi {
		s.fail("temp-dpi", "temporary window DPI=%d want %d", got, dpi)
	}
	tv.edit.RequestFocus()
	tmp.Invalidate()
	if th != 0 {
		win32.Update(th)
	}
	if tv.frames <= beforeFrames {
		s.fail("temp-draw", "temp window frame was not drawn after DPI/focus update")
	}
	if p17SnapshotDIB(s.t, tmp, "temp") == 0 {
		s.fail("temp-draw", "temp snapshot missing")
	}
	if child := p17ChildHWND(th); th != 0 && child == 0 {
		s.fail("temp-child", "native EDIT child missing")
	}
	tmp.Close()
	go func() {
		<-tmp.Done()
		if !s.baseA.Post(func() { s.afterTemp(round) }) {
			s.t.Errorf("P17 stress: post after temp round=%d failed", round)
		}
	}()
}

func p17EnvInt(name string, fallback int) int {
	raw := os.Getenv(name)
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return fallback
	}
	return n
}

// TestP17ResourceStress is the quick default. The delivery script sets
// WINUI_P17_STRESS_ROUNDS=1000 and checks the completed round line for both
// windows/amd64 and windows/386.
func TestP17ResourceStress(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	requested := p17EnvInt("WINUI_P17_STRESS_ROUNDS", 100)
	if requested < 10 {
		requested = 10
	}
	warmup := 10
	if requested >= 200 {
		warmup = 100
	} else if requested >= 100 {
		warmup = 50
	} else if requested >= 60 {
		warmup = 40
	}
	measured := ((requested - warmup + 9) / 10) * 10
	if measured < 10 {
		measured = 10
	}
	effective := warmup + measured
	sampleEvery := 10
	if effective >= 200 {
		sampleEvery = p17SampleMax
	} else if effective >= 100 {
		sampleEvery = 20
	}
	s := &p17StressState{
		t: t, rounds: requested, warmup: warmup, effective: effective,
		modalEvery: 5, hideEvery: 5, sampleEvery: sampleEvery,
	}
	s.titleA = p17WindowTitle("base-A")
	s.titleB = p17WindowTitle("base-B")
	err := host.Run(func(a *host.App) error {
		s.app = a
		var err error
		s.viewA = &p17StressView{t: t, tag: "base-A", mountEdit: true}
		s.viewB = &p17StressView{t: t, tag: "base-B", mountEdit: true}
		s.baseA, err = a.Open(host.Options{Title: s.titleA, Width: 440, Height: 280,
			Theme: gfx.DefaultTheme(false)}, s.viewA)
		if err != nil {
			return err
		}
		s.hwndA = win32.Active()
		s.baseB, err = a.Open(host.Options{Title: s.titleB, Width: 380, Height: 240,
			Theme: gfx.DefaultTheme(true)}, s.viewB)
		if err != nil {
			s.baseA.Close()
			return err
		}
		s.hwndB = win32.Active()
		if s.hwndA == 0 || s.hwndB == 0 || s.hwndA == s.hwndB ||
			!win32.IsWindowVisible(s.hwndA) || !win32.IsWindowVisible(s.hwndB) {
			return fmt.Errorf("P17 base HWND invalid: A=%#x B=%#x", s.hwndA, s.hwndB)
		}
		s.viewA.edit.RequestFocus()
		s.baseA.Invalidate()
		s.baseB.Invalidate()
		win32.Update(s.hwndA)
		win32.Update(s.hwndB)
		if s.viewA.frames == 0 || s.viewB.frames == 0 {
			return fmt.Errorf("P17 base frames not drawn: %d/%d", s.viewA.frames, s.viewB.frames)
		}
		if !s.baseA.Post(func() { s.step(0) }) {
			s.baseA.Close()
			s.baseB.Close()
			return fmt.Errorf("P17 could not post stress start")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("P17 stress host.Run: %v", err)
	}
	gPost, uPost := handles(t)
	t.Logf("P17 stress post_run arch=%s gdi=%d user=%d", runtime.GOARCH, gPost, uPost)
	if s.completed != s.effective {
		t.Errorf("P17 stress incomplete: completed=%d effective=%d", s.completed, s.effective)
	}
	if s.scenes != s.effective || s.modals != s.effective/s.modalEvery || s.hides != s.effective/s.hideEvery {
		t.Errorf("P17 stress coverage: scenes=%d modals=%d hides=%d effective=%d", s.scenes, s.modals, s.hides, s.effective)
	}
}

// TestP17IdleReclaimDeadlineAndRestore exercises one real ~2s reclaim deadline
// through the public API: the hidden window drops its GDI buffer, Snapshot
// still renders the same hidden frame, and restoring rebuilds an identical
// first frame.
func TestP17IdleReclaimDeadlineAndRestore(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	title := p17WindowTitle("reclaim")
	var before []byte
	start := time.Now()
	var gBefore, gHidden, gAfterHiddenSnap, gRestored int
	var hwnd uintptr
	var hiddenSnapOK, restoredOK bool
	err := host.Run(func(a *host.App) error {
		view := &p17StressView{t: t, tag: "reclaim", mountEdit: false}
		w, err := a.Open(host.Options{Title: title, Width: 360, Height: 230,
			Theme: gfx.DefaultTheme(false)}, view)
		if err != nil {
			return err
		}
		hwnd = win32.Active()
		if hwnd == 0 || !win32.IsWindowVisible(hwnd) {
			w.Close()
			return fmt.Errorf("P17 reclaim HWND not found")
		}
		w.Invalidate()
		win32.Update(hwnd)
		shot := w.Snapshot()
		if shot == nil || len(shot.Pix) == 0 {
			w.Close()
			return fmt.Errorf("P17 reclaim initial snapshot missing")
		}
		before = append([]byte(nil), shot.Pix...)
		gBefore, _ = handles(t)
		start = time.Now()
		w.Hide()
		gHide, _ := handles(t)
		t.Logf("P17 reclaim after Hide visible=%v iconic=%v gdi_before=%d gdi_hide=%d", win32.IsWindowVisible(hwnd), win32.IsIconic(hwnd), gBefore, gHide)
		time.AfterFunc(2300*time.Millisecond, func() {
			if !w.Post(func() {
				defer w.Close()
				if elapsed := time.Since(start); elapsed < 2000*time.Millisecond {
					t.Errorf("P17 reclaim fired before deadline: %v", elapsed)
				}
				gHidden, _ = handles(t)
				if gHidden >= gBefore {
					t.Errorf("P17 hidden reclaim did not drop GDI: before=%d hidden=%d", gBefore, gHidden)
				}
				hidden := w.Snapshot()
				if hidden == nil {
					t.Errorf("P17 hidden snapshot is nil after reclaim")
				} else {
					hiddenSnapOK = bytes.Equal(hidden.Pix, before)
					if !hiddenSnapOK {
						t.Errorf("P17 hidden snapshot changed after reclaim")
					}
				}
				gAfterHiddenSnap, _ = handles(t)
				if gAfterHiddenSnap > gHidden {
					t.Errorf("P17 hidden snapshot retained GDI: hidden=%d afterSnapshot=%d", gHidden, gAfterHiddenSnap)
				}
				w.Show()
				win32.Update(hwnd)
				if !win32.IsWindowVisible(hwnd) {
					t.Errorf("P17 window not visible after restore")
				}
				gRestored, _ = handles(t)
				restored := w.Snapshot()
				if restored == nil {
					t.Errorf("P17 restored snapshot is nil")
				} else {
					restoredOK = bytes.Equal(restored.Pix, before)
					if !restoredOK {
						t.Errorf("P17 restored first frame differs from pre-hide frame")
					}
				}
				if gRestored > gBefore {
					t.Errorf("P17 restore grew GDI: before=%d restored=%d", gBefore, gRestored)
				}
				t.Logf("P17 reclaim arch=%s delay_ms=%d gdi_before=%d gdi_hidden=%d gdi_after_hidden_snapshot=%d gdi_restored=%d hidden_frame_equal=%v restored_frame_equal=%v",
					runtime.GOARCH, time.Since(start).Milliseconds(), gBefore, gHidden, gAfterHiddenSnap, gRestored, hiddenSnapOK, restoredOK)
			}) {
				t.Errorf("P17 could not post reclaim check")
			}
		})
		return nil
	})
	if err != nil {
		t.Fatalf("P17 reclaim host.Run: %v", err)
	}
	if hwnd != 0 && win32.IsWindowVisible(hwnd) {
		t.Errorf("P17 reclaim window survived Run")
	}
}
