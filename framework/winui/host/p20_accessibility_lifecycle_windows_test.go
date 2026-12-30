package host

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/uitest"
)

type p20SemOverlay struct{ top, bottom, left, right int32 }

func (o *p20SemOverlay) DrawOverlay(f *Frame, anchor gfx.Rect) gfx.Rect {
	return gfx.Rect{Left: o.left, Top: o.top, Right: o.right, Bottom: o.bottom}
}

// TestP20SemanticsGeometryDPIMoveOverlayModalAndHide verifies clipped screen rect
// conversion, move/DPI changes, overlay occlusion, modal disable and hide/show.
func TestP20SemanticsGeometryDPIMoveOverlayModalAndHide(t *testing.T) {
	v := newSemP20View("几何生命周期根")
	baseLive := win32.LiveSimpleProviderCount()
	baseStates, baseRoutes := semanticWindowStateCount(), semanticRouteCount()
	var capturedW *Window
	var prov *win32.SimpleProvider

	steps := []func(*p20AsyncFlow){
		func(f *p20AsyncFlow) {
			w := f.w
			capturedW = w
			w.changeDPI(96)
			p20DrawNow(w)

			s, ok := w.AccessibilitySnapshot()
			if !ok {
				t.Fatal("snapshot missing at 96 DPI")
			}
			na, _ := findSemNode(s, p20NodeAID)
			ex, ey := p20ClientToScreen(w.hwnd, v.rA.Left, v.rA.Top)
			if na.ScreenRect.Left != ex || na.ScreenRect.Top != ey || na.ScreenRect.Right-na.ScreenRect.Left != v.rA.Right-v.rA.Left {
				t.Fatalf("screen rect mismatch: got %+v want origin (%d,%d)", na.ScreenRect, ex, ey)
			}

			clipTopClient := int32(38) * int32(w.dpi) / 96
			v.customOverride = []AccessibilityNode{
				{ID: p20NodeAID, Role: AccessibilityRoleButton, Name: "被裁剪顶部", Enabled: true,
					Rect: gfx.Rect{Left: v.rA.Left, Top: clipTopClient - w.px(10), Right: v.rA.Right, Bottom: clipTopClient + w.px(20)}},
			}
			p20DrawNow(w)
			sClip, _ := w.AccessibilitySnapshot()
			naC, _ := findSemNode(sClip, p20NodeAID)
			_, oy := p20ClientToScreen(w.hwnd, 0, 0)
			if len(sClip.Nodes) != 1 || naC.ScreenRect.Top != oy+clipTopClient {
				t.Fatalf("clipped screen top wrong: got %+v want top %d (nodes=%d)", naC.ScreenRect, oy+clipTopClient, len(sClip.Nodes))
			}
			v.customOverride = nil
			p20DrawNow(w)

			b0 := win32.Bounds(w.hwnd)
			sNow, _ := w.AccessibilitySnapshot()
			nBefore, _ := findSemNode(sNow, p20NodeAID)
			oldL, oldT := nBefore.ScreenRect.Left, nBefore.ScreenRect.Top
			win32.Place(w.hwnd, gfx.Rect{Left: b0.Left + 31, Top: b0.Top + 19, Right: b0.Right + 31, Bottom: b0.Bottom + 19})
			p20DrawNow(w)
			sMove, _ := w.AccessibilitySnapshot()
			nm, _ := findSemNode(sMove, p20NodeAID)
			if nm.ScreenRect.Left != oldL+31 || nm.ScreenRect.Top != oldT+19 {
				t.Fatalf("move delta wrong: got (%d,%d) want (%d,%d)", nm.ScreenRect.Left, nm.ScreenRect.Top, oldL+31, oldT+19)
			}

			for _, dpi := range []int32{144, 192} {
				w.changeDPI(dpi)
				p20DrawNow(w)
				sD, ok := w.AccessibilitySnapshot()
				if !ok {
					t.Fatalf("snapshot missing at %d DPI", dpi)
				}
				nd, _ := findSemNode(sD, p20NodeAID)
				wantL, wantT := p20ClientToScreen(w.hwnd, v.rA.Left, v.rA.Top)
				if nd.ScreenRect.Left != wantL || nd.ScreenRect.Top != wantT || nd.ScreenRect.Right-nd.ScreenRect.Left != v.rA.Right-v.rA.Left {
					t.Fatalf("DPI %d screen rect wrong: got %+v want (%d,%d) width %d", dpi, nd.ScreenRect, wantL, wantT, v.rA.Right-v.rA.Left)
				}
			}
			w.changeDPI(96)
			p20DrawNow(w)

			w.OpenOverlay(p20NodeAID, &p20SemOverlay{top: v.rA.Top - w.px(2), bottom: v.rA.Bottom + w.px(2), left: v.rA.Left - w.px(4), right: v.rA.Right + w.px(4)})
			p20DrawNow(w)
			sOv, _ := w.AccessibilitySnapshot()
			if _, found := findSemNode(sOv, p20NodeAID); found {
				t.Fatal("overlay-occluded node A still in visible snapshot")
			}
			if len(sOv.Nodes) != 2 {
				t.Fatalf("expected 2 remaining nodes behind single-node overlay, got %d", len(sOv.Nodes))
			}
			for _, n := range sOv.Nodes {
				if n.Focused {
					t.Fatal("node under open overlay must not report keyboard focus")
				}
			}
			w.CloseOverlay()
			p20DrawNow(w)
			sBack, _ := w.AccessibilitySnapshot()
			if len(sBack.Nodes) != 3 {
				t.Fatalf("nodes did not restore after overlay close: %d", len(sBack.Nodes))
			}

			prov = w.ensureA11yRootProvider()
			if prov == nil {
				t.Fatal("ensureA11yRootProvider returned nil")
			}
			f.next()
		},
		func(f *p20AsyncFlow) {
			modalWin, err := f.w.OpenModal(Options{Title: "p20 modal", Width: 220, Height: 160}, &plainP20View{})
			if err != nil {
				t.Fatalf("OpenModal failed: %v", err)
			}
			p20DrawNow(f.w)
			s, ok := f.w.AccessibilitySnapshot()
			if !ok || s.Enabled {
				t.Fatalf("modal-disabled owner snapshot must report Enabled=false: ok=%v enabled=%v", ok, s.Enabled)
			}
			en, hr := propEnabledOfProvider(prov)
			if hr != uint32(win32.HRESuccess) || en {
				t.Fatalf("provider IsEnabled during modal disable = %v hr=%x", en, hr)
			}
			modalWin.Close()
			f.waitFor("modal closed", func() bool {
				select {
				case <-modalWin.Done():
					return true
				default:
					return false
				}
			}, func() {
				p20DrawNow(f.w)
				s2, ok2 := f.w.AccessibilitySnapshot()
				en2, _ := propEnabledOfProvider(prov)
				if !ok2 || !s2.Enabled || !en2 {
					t.Fatalf("snapshot/provider not re-enabled after modal close: ok=%v en=%v prov=%v", ok2, s2.Enabled, en2)
				}
				f.next()
			})
		},
		func(f *p20AsyncFlow) {
			f.w.Hide()
			if _, ok := f.w.AccessibilitySnapshot(); ok {
				t.Fatal("hidden window still exposes snapshot")
			}
			if _, handled := f.w.handleA11yGetObject(f.w.hwnd, 0, p20RootLpSign()); handled {
				t.Fatal("hidden window must not handle WM_GETOBJECT via custom provider")
			}
			vDead, hrDead := providerGetProp(prov, win32.UIAPropertyName)
			win32.VariantClearValue(&vDead)
			if hrDead != u32hr(win32.HRElementNotAvailable) {
				t.Fatalf("hidden provider property should return E_ELEMENTNOTAVAILABLE, got %x", hrDead)
			}
			f.w.Show()
			p20DrawNow(f.w)
			if s, ok := f.w.AccessibilitySnapshot(); !ok || s.WindowName != "几何生命周期根" {
				t.Fatalf("snapshot did not recover after show: ok=%v %+v", ok, s)
			}
			f.next()
		},
	}

	p20RunAsyncFlow(t, v, "sem lifecycle", steps...)
	if capturedW == nil || capturedW.a11y != nil {
		t.Fatal("window state not cleaned on destroy")
	}
	if win32.LiveSimpleProviderCount() != baseLive || semanticWindowStateCount() != baseStates || semanticRouteCount() != baseRoutes {
		t.Fatalf("baselines after lifecycle test: providers=%d(want %d) states=%d(want %d) routes=%d(want %d)",
			win32.LiveSimpleProviderCount(), baseLive, semanticWindowStateCount(), baseStates, semanticRouteCount(), baseRoutes)
	}
}

// TestP20ProviderCrossThreadCloseRaceAndReentry exercises external COM vtable
// reads on other threads concurrently with UI hide/show updates and window destroy.
func TestP20ProviderCrossThreadCloseRaceAndReentry(t *testing.T) {
	v := newSemP20View("初始并发根名称")
	baseLive := win32.LiveSimpleProviderCount()
	baseStates, baseRoutes := semanticWindowStateCount(), semanticRouteCount()

	var rawPtr, propMethod, relMethod uintptr
	var stopReaders chan struct{}
	var wg sync.WaitGroup
	var wgDone chan struct{}
	var readsDone, badHr atomic.Int64
	var keeper, target *Window

	var steps []func(*p20AsyncFlow)
	steps = append(steps, func(f *p20AsyncFlow) {
		target = f.w
		p20DrawNow(target)
		// Reentrant ensureA11yRootProvider inside Activate triggered by real click on node A.
		clickClientAt(target, (v.rA.Left+v.rA.Right)/2, (v.rA.Top+v.rA.Bottom)/2)
		p20DrawNow(target)
		prov := target.ensureA11yRootProvider()
		if prov == nil {
			t.Fatal("ensureA11yRootProvider nil")
		}
		rawPtr = prov.Ptr()
		propMethod = prov.MethodEntry(5)
		relMethod = prov.MethodEntry(2)
		prov.AddRef() // external reference held past window close (now refs=2)

		var err error
		keeper, err = target.app.Open(Options{Title: "keeper", Width: 320, Height: 220}, &plainP20View{})
		if err != nil {
			t.Fatalf("open keeper window failed: %v", err)
		}

		stopReaders = make(chan struct{})
		for r := 0; r < 4; r++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					select {
					case <-stopReaders:
						return
					default:
					}
					for _, prop := range []int32{win32.UIAPropertyName, win32.UIAPropertyIsEnabled, win32.UIAPropertyHasKeyboardFocus} {
						var vr win32.UIAVariant
						hr, _, _ := syscall.SyscallN(propMethod, rawPtr, uintptr(uint32(prop)), uintptr(unsafe.Pointer(&vr)))
						code := uint32(hr)
						if code == uint32(win32.HRESuccess) {
							if vr.VT == win32.VariantBSTR {
								_ = p20BSTRStringCopy(vr.Val[0])
							}
							win32.VariantClearValue(&vr)
							readsDone.Add(1)
						} else if code == u32hr(win32.HRElementNotAvailable) {
							readsDone.Add(1)
						} else {
							win32.VariantClearValue(&vr)
							badHr.Add(1)
						}
					}
				}
			}()
		}
		f.w = keeper // anchor pump steps on keeper so pump survives target destruction
		f.next()
	})

	for i := 1; i <= 8; i++ {
		idxLocal := i
		steps = append(steps, func(f *p20AsyncFlow) {
			v.winName = fmt.Sprintf("并发更新根名称-%d", idxLocal)
			p20DrawNow(target)
			if idxLocal%2 == 0 {
				target.Hide()
			} else {
				target.Show()
				p20DrawNow(target)
			}
			f.next()
		})
	}

	steps = append(steps, func(f *p20AsyncFlow) {
		target.Close() // close while external reader threads still hammering provider
		f.waitFor("target closed during cross-thread reads", func() bool {
			select {
			case <-target.Done():
				return true
			default:
				return false
			}
		}, func() {
			close(stopReaders)
			wgDone = make(chan struct{})
			go func() { wg.Wait(); close(wgDone) }()
			f.waitFor("reader goroutines join", func() bool {
				select {
				case <-wgDone:
					return true
				default:
					return false
				}
			}, func() {
				if readsDone.Load() < 500 {
					t.Errorf("insufficient cross-thread read overlap: reads=%d", readsDone.Load())
				}
				if badHr.Load() != 0 {
					t.Errorf("unexpected HRESULTs during cross-thread close race: %d", badHr.Load())
				}
				// Final external COM Release on raw pointer; never deref object afterwards.
				if refs := syscallN1(relMethod, rawPtr); refs != 0 {
					t.Errorf("final Release returned %d refs, want 0", refs)
				}
				f.next() // closes keeper at flow end -> host.Run exits cleanly
			})
		})
	})

	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "race target", Width: 420, Height: 300}, v)
		if err != nil {
			return err
		}
		f := &p20AsyncFlow{t: t, w: w, steps: steps}
		_ = w.Post(f.run)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if win32.LiveSimpleProviderCount() != baseLive || semanticWindowStateCount() != baseStates || semanticRouteCount() != baseRoutes {
		t.Fatalf("cross-thread race leak: providers=%d(want %d) states=%d(want %d) routes=%d(want %d)",
			win32.LiveSimpleProviderCount(), baseLive, semanticWindowStateCount(), baseStates, semanticRouteCount(), baseRoutes)
	}
	t.Logf("cross-thread close race completed: reads=%d badHr=%d providers=%d states=%d routes=%d",
		readsDone.Load(), badHr.Load(), win32.LiveSimpleProviderCount(), semanticWindowStateCount(), semanticRouteCount())
}

func syscallN1(fn, a uintptr) uintptr {
	r, _, _ := syscall.SyscallN(fn, a)
	return r
}

// TestP20ThirtyOpenCloseFocusCyclesGDIUSERAndProviderBaselines checks 30 cycles
// after warm-up: GDI and USER net growth <= 0 and live provider/state/route counts at baseline.
func TestP20ThirtyOpenCloseFocusCyclesGDIUSERAndProviderBaselines(t *testing.T) {
	baseLive := win32.LiveSimpleProviderCount()
	baseStates, baseRoutes := semanticWindowStateCount(), semanticRouteCount()

	runCycle := func(cycle int) error {
		v := newSemP20View("周期测试根")
		var rawPtr, relMethod uintptr
		err := Run(func(a *App) error {
			w, err := a.Open(Options{Title: fmt.Sprintf("churn %d", cycle), Width: 420, Height: 300,
				Theme: gfx.DefaultTheme(cycle%2 == 1)}, v)
			if err != nil {
				return err
			}
			w.changeDPI(96)
			p20DrawNow(w)
			w.changeDPI(144)
			p20DrawNow(w)
			clickClientAt(w, (v.rA.Left+v.rA.Right)/2, (v.rA.Top+v.rA.Bottom)/2)
			p20DrawNow(w)
			clickClientAt(w, (v.rB.Left+v.rB.Right)/2, (v.rB.Top+v.rB.Bottom)/2)
			p20DrawNow(w)

			p := w.ensureA11yRootProvider()
			if p == nil {
				return errors.New("ensureA11yRootProvider nil in churn")
			}
			rawPtr = p.Ptr()
			relMethod = p.MethodEntry(2)
			p.AddRef()
			w.Close()
			return nil
		})
		if err != nil {
			return err
		}
		if refsLeft := syscallN1(relMethod, rawPtr); refsLeft != 0 {
			return fmt.Errorf("external Release after window close left refs=%d", refsLeft)
		}
		if win32.LiveSimpleProviderCount() != baseLive ||
			semanticWindowStateCount() != baseStates || semanticRouteCount() != baseRoutes {
			return fmt.Errorf("baseline drift at cycle %d: providers=%d(want %d) states=%d(want %d) routes=%d(want %d)",
				cycle, win32.LiveSimpleProviderCount(), baseLive, semanticWindowStateCount(), baseStates, semanticRouteCount(), baseRoutes)
		}
		return nil
	}

	for i := 0; i < 5; i++ {
		if err := runCycle(i); err != nil {
			t.Fatalf("warm-up cycle %d: %v", i, err)
		}
	}
	g0, u0, err := uitest.StableHandleBaseline(p16GuiResources)
	if err != nil {
		t.Fatalf("baseline not settled: %v", err)
	}
	for i := 0; i < 30; i++ {
		if err := runCycle(10 + i); err != nil {
			t.Fatalf("measured cycle %d: %v", i, err)
		}
	}
	g1, u1 := p16GuiResources()
	t.Logf("30 open/close/focus cycles handles: GDI %d -> %d (delta=%d) USER %d -> %d (delta=%d); providers=%d states=%d routes=%d",
		g0, g1, g1-g0, u0, u1, u1-u0, win32.LiveSimpleProviderCount(), semanticWindowStateCount(), semanticRouteCount())
	if g1 > g0 || u1 > u0 {
		t.Fatalf("GDI/USER handle net growth > 0 after 30 cycles: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
	}

	// 5 lingering external refs after closing their windows: safe E_ELEMENTNOTAVAILABLE, then clean release.
	type held struct {
		ptr, relProp, relObj uintptr
	}
	var heldList []held
	for i := 0; i < 5; i++ {
		v := newSemP20View("外部持有根")
		var h held
		err := Run(func(a *App) error {
			w, err := a.Open(Options{Title: "ext hold", Width: 360, Height: 240}, v)
			if err != nil {
				return err
			}
			p20DrawNow(w)
			p := w.ensureA11yRootProvider()
			if p == nil {
				return errors.New("ext hold ensureA11yRootProvider nil")
			}
			p.AddRef()
			h = held{ptr: p.Ptr(), relProp: p.MethodEntry(5), relObj: p.MethodEntry(2)}
			w.Close()
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		heldList = append(heldList, h)
	}
	if win32.LiveSimpleProviderCount() != baseLive+5 {
		t.Fatalf("5 externally held refs should keep 5 providers pinned: live=%d want %d", win32.LiveSimpleProviderCount(), baseLive+5)
	}
	for i, h := range heldList {
		var v win32.UIAVariant
		hr, _, _ := syscall.SyscallN(h.relProp, h.ptr, uintptr(uint32(win32.UIAPropertyName)), uintptr(unsafe.Pointer(&v)))
		if uint32(hr) != u32hr(win32.HRElementNotAvailable) || v.VT != win32.VariantEmpty {
			t.Fatalf("held %d after window close should return E_ELEMENTNOTAVAILABLE, got hr=%x vt=%d", i, uint32(hr), v.VT)
		}
	}
	for _, h := range heldList {
		if refs := syscallN1(h.relObj, h.ptr); refs != 0 {
			t.Fatalf("held external release returned %d refs", refs)
		}
	}
	if win32.LiveSimpleProviderCount() != baseLive {
		t.Fatalf("after releasing all external refs provider count=%d want base=%d", win32.LiveSimpleProviderCount(), baseLive)
	}
}
