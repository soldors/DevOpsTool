package host

import (
	"bytes"
	"fmt"
	"reflect"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/uitest"
)

func p14ScratchBytes(w *Window) int {
	v := reflect.ValueOf(&w.raster).Elem().FieldByName("scratch")
	if v.IsNil() {
		return 0
	}
	return v.Elem().FieldByName("pixels").Len() * 4
}

func p14MakeLargeScratch(w *Window) {
	w.raster.FillArea(w.buffer.DC(), gfx.Rect{Right: 3840, Bottom: 2160}, gfx.DefaultTheme(false).Accent,
		0.2, make([]float32, 3840))
}

func TestP14WindowIdleReclaimDelayed(t *testing.T) {
	var w *Window
	var before []byte
	start := time.Now()
	err := Run(func(a *App) error {
		var err error
		w, err = a.Open(Options{Title: "p14-idle", Width: 800, Height: 450}, &testView{cmd: 1})
		if err != nil {
			return err
		}
		win32.Place(w.hwnd, win32.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080})
		w.Invalidate()
		win32.Update(w.hwnd)
		if w.buffer == nil || w.buffer.Width() != 1920 || w.buffer.Height() != 1080 {
			return fmt.Errorf("main DIB not 1920x1080: %+v", w.buffer)
		}
		p14MakeLargeScratch(w)
		if got := p14ScratchBytes(w); got < 30_000_000 {
			return fmt.Errorf("scratch not primed: %d", got)
		}
		w.Invalidate()
		shot := w.Snapshot()
		if shot == nil {
			return fmt.Errorf("missing initial snapshot")
		}
		before = append([]byte(nil), shot.Pix...)
		start = time.Now()
		w.Hide()
		if w.reclaimAt.IsZero() {
			return fmt.Errorf("hide did not arm idle reclaim")
		}
		time.AfterFunc(2300*time.Millisecond, func() {
			if !w.Post(func() {
				defer w.Close()
				if time.Since(start) < idleReclaimDelay {
					t.Errorf("reclaim fired before delay: %v", time.Since(start))
				}
				if w.buffer != nil || p14ScratchBytes(w) != 0 || !w.idleReclaimed {
					t.Errorf("hidden reclaim missed resources: buffer=%v scratch=%d reclaimed=%v", w.buffer != nil, p14ScratchBytes(w), w.idleReclaimed)
				}
				snap := w.Snapshot()
				if snap == nil {
					t.Errorf("hidden Snapshot missing after reclaim")
				} else if !bytes.Equal(snap.Pix, before) {
					t.Errorf("hidden Snapshot changed after reclaim")
				}
				if w.buffer != nil {
					t.Errorf("Snapshot retained another full frame while hidden")
				}
				w.Show()
				win32.Update(w.hwnd)
				if w.buffer == nil || w.idleReclaimed || !win32.IsWindowVisible(w.hwnd) {
					t.Errorf("restore did not rebuild first frame: buffer=%v reclaimed=%v visible=%v", w.buffer != nil, w.idleReclaimed, win32.IsWindowVisible(w.hwnd))
				}
				after := w.Snapshot()
				if after == nil {
					t.Errorf("restored Snapshot missing")
				} else if !bytes.Equal(after.Pix, before) {
					t.Errorf("restored first frame differs from pre-hide frame")
				}
			}) {
				t.Errorf("could not post idle reclaim check")
			}
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if w.hwnd != 0 {
		t.Fatal("window survived Run")
	}
}

func TestP14WindowReclaimCancelAndGuards(t *testing.T) {
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "p14-cancel", Width: 400, Height: 250}, &testView{cmd: 1})
		if err != nil {
			return err
		}
		defer w.Close()
		w.Invalidate()
		win32.Update(w.hwnd)
		if w.buffer == nil {
			return fmt.Errorf("missing initial buffer")
		}
		w.Hide()
		if w.reclaimAt.IsZero() {
			return fmt.Errorf("hide did not arm reclaim")
		}
		gen := w.reclaimGen
		win32.Send(w.hwnd, 0x113, uintptr(win32.ReclaimID), 0)
		if w.buffer == nil || w.reclaimGen != gen {
			return fmt.Errorf("early reclaim message changed state")
		}
		wake := time.Now().Add(time.Hour)
		w.wake = wake
		w.Show()
		if !w.reclaimAt.IsZero() || w.idleReclaimed {
			return fmt.Errorf("Show did not cancel idle reclaim")
		}
		win32.Send(w.hwnd, 0x113, uintptr(win32.ReclaimID), 0)
		if w.buffer == nil {
			return fmt.Errorf("stale reclaim after Show took frame")
		}
		w.Hide()
		w.drawing = true
		w.reclaimAt = time.Now().Add(-time.Second)
		w.handleReclaimTimer()
		if w.buffer == nil || w.reclaimAt.IsZero() {
			return fmt.Errorf("reclaim ran while drawing")
		}
		w.drawing = false
		w.reclaimAt = time.Now().Add(-time.Second)
		w.handleReclaimTimer()
		if w.buffer != nil || p14ScratchBytes(w) != 0 || !w.idleReclaimed {
			return fmt.Errorf("due reclaim did not release hidden graphics")
		}
		if w.wake != wake {
			return fmt.Errorf("idle reclaim clobbered WakeAt deadline: %v want %v", w.wake, wake)
		}
		w.wake = time.Time{}
		w.Show()
		win32.Update(w.hwnd)
		if w.buffer == nil {
			return fmt.Errorf("restore after guarded reclaim failed")
		}
		win32.Show(w.hwnd, 6) // SW_MINIMIZE
		if !win32.IsIconic(w.hwnd) || w.reclaimAt.IsZero() {
			return fmt.Errorf("minimize did not arm reclaim")
		}
		w.reclaimAt = time.Now().Add(-time.Second)
		w.handleReclaimTimer()
		if w.buffer != nil || !w.idleReclaimed {
			return fmt.Errorf("minimized reclaim missed resources")
		}
		w.Show()
		win32.Update(w.hwnd)
		if win32.IsIconic(w.hwnd) || !win32.IsWindowVisible(w.hwnd) || w.buffer == nil {
			return fmt.Errorf("minimized window did not restore first frame")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestP14WindowReclaimDualWindowIsolation(t *testing.T) {
	err := Run(func(a *App) error {
		v1, v2 := &testView{cmd: 1}, &testView{cmd: 1}
		w1, err := a.Open(Options{Title: "p14-a", Width: 360, Height: 230}, v1)
		if err != nil {
			return err
		}
		defer w1.Close()
		w2, err := a.Open(Options{Title: "p14-b", Width: 420, Height: 270}, v2)
		if err != nil {
			return err
		}
		defer w2.Close()
		w2.Invalidate()
		win32.Update(w2.hwnd)
		w1.Invalidate()
		win32.Update(w1.hwnd)
		if w1.buffer == nil || w2.buffer == nil || w1.buffer == w2.buffer {
			return fmt.Errorf("dual windows did not get independent frames")
		}
		w2buf := w2.buffer
		w2.Invalidate()
		win32.Update(w2.hwnd)
		p14MakeLargeScratch(w2)
		w2scratch := p14ScratchBytes(w2)
		if w2scratch == 0 {
			return fmt.Errorf("second window scratch missing")
		}
		w1.Hide()
		w1.reclaimAt = time.Now().Add(-time.Second)
		w1.handleReclaimTimer()
		if w1.buffer != nil || p14ScratchBytes(w1) != 0 {
			return fmt.Errorf("first window not reclaimed")
		}
		if w2.buffer != w2buf || p14ScratchBytes(w2) != w2scratch {
			return fmt.Errorf("reclaim in window 1 affected window 2")
		}
		w1.Show()
		win32.Update(w1.hwnd)
		if w1.buffer == nil || !win32.IsWindowVisible(w1.hwnd) || w2.buffer != w2buf {
			return fmt.Errorf("dual window restore isolation failed")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestP14WindowReclaimKeepsNativeEdit(t *testing.T) {
	withEdit(t, func(w *Window, v *editPage, h uintptr) {
		v.e.Value = "未提交草稿"
		v.e.RequestFocus()
		v.redraw(t, w)
		if win32.Focus() != h || win32.ControlText(h) != "未提交草稿" {
			t.Fatal("edit setup lost draft or focus")
		}
		p14MakeLargeScratch(w)
		if p14ScratchBytes(w) == 0 {
			t.Fatal("scratch not present before hide")
		}
		w.Hide()
		w.reclaimAt = time.Now().Add(-time.Second)
		w.handleReclaimTimer()
		if w.buffer != nil || p14ScratchBytes(w) != 0 || w.children[v.id] == nil || w.children[v.id].hwnd != h {
			t.Fatal("reclaim dropped main frame or native edit")
		}
		if win32.ControlText(h) != "未提交草稿" {
			t.Fatal("reclaim lost native edit draft")
		}
		w.Show()
		v.redraw(t, w)
		if w.buffer == nil || win32.ControlText(h) != "未提交草稿" {
			t.Fatal("restore did not keep native edit draft")
		}
		v.e.RequestFocus()
		v.redraw(t, w)
		if win32.Focus() != h {
			t.Fatal("restore did not keep edit focus")
		}
		for _, n := range []int32{144, 96} {
			r := gfx.Rect{Left: 20, Top: 20, Right: 20 + scale(400, n), Bottom: 20 + scale(250, n)}
			user32.NewProc("SendMessageW").Call(w.hwnd, wmDPI, uintptr(n)*65537, uintptr(unsafe.Pointer(&r)))
			v.redraw(t, w)
			if win32.ControlText(h) != "未提交草稿" || w.children[v.id] == nil || w.children[v.id].hwnd != h {
				t.Fatalf("dpi %d after restore lost edit state", n)
			}
		}
	})
}

func TestP14WindowIdleReclaimThirtyCycles(t *testing.T) {
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "p14-cycles", Width: 400, Height: 250}, &testView{cmd: 1})
		if err != nil {
			return err
		}
		defer w.Close()
		w.Invalidate()
		win32.Update(w.hwnd)
		cycle := func() error {
			w.Hide()
			if w.reclaimAt.IsZero() {
				return fmt.Errorf("cycle did not arm reclaim")
			}
			w.reclaimAt = time.Now().Add(-time.Second)
			w.handleReclaimTimer()
			if w.buffer != nil || p14ScratchBytes(w) != 0 || !w.idleReclaimed {
				return fmt.Errorf("cycle did not reclaim")
			}
			// Exercise the real WM_SHOWWINDOW restore without requesting
			// foreground on a non-input desktop. SetForegroundWindow can
			// add a USER object independently of graphics reclamation.
			// TestDropViewAndShowHideLifecycle covers public Show.
			win32.Show(w.hwnd, 5) // SW_SHOW
			win32.Update(w.hwnd)
			if w.buffer == nil || !win32.IsWindowVisible(w.hwnd) || w.idleReclaimed || !w.reclaimAt.IsZero() {
				return fmt.Errorf("cycle did not restore")
			}
			return nil
		}
		for i := 0; i < 3; i++ {
			if err := cycle(); err != nil {
				return err
			}
		}
		baseG, baseU, err := uitest.StableHandleBaseline(func() (int, int) {
			g, u := childHandles()
			return int(g), int(u)
		})
		if err != nil {
			return err
		}
		t.Logf("P14 reclaim 30-cycle baseline GDI %d USER %d", baseG, baseU)
		for i := 3; i < 33; i++ {
			if err := cycle(); err != nil {
				return fmt.Errorf("round %d: %w", i, err)
			}
			g, u := childHandles()
			if int(g) > baseG || int(u) > baseU {
				return fmt.Errorf("round %d handles GDI %d->%d USER %d->%d", i, baseG, g, baseU, u)
			}
		}
		finalG, finalU := childHandles()
		t.Logf("P14 reclaim 30-cycle final GDI %d USER %d", finalG, finalU)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestP14IdleResizeAndMinimizedSnapshot(t *testing.T) {
	if err := Run(func(a *App) error {
		w, err := a.Open(Options{Width: 540, Height: 340}, &testView{cmd: 1})
		if err != nil {
			return err
		}
		defer w.Close()
		w.Hide()
		win32.Place(w.hwnd, win32.Rect{Right: 640, Bottom: 420})
		if w.reclaimAt.IsZero() {
			t.Fatal("hidden resize cancelled reclaim")
		}
		if img := w.Snapshot(); img == nil || img.Bounds().Dx() != 640 {
			t.Fatal("stale hidden frame")
		}
		w.Show()
		win32.Update(w.hwnd)
		before := w.Snapshot()
		win32.Show(w.hwnd, 6)
		w.reclaimAt = time.Now().Add(-time.Second)
		w.handleReclaimTimer()
		if img := w.Snapshot(); img == nil || img.Bounds() != before.Bounds() || w.buffer != nil {
			t.Fatal("minimized snapshot changed layout or retained temporary DIB")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
