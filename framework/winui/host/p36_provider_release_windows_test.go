package host

import (
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"github.com/soldors/winui/uitest"
)

type p36ReleaseView struct {
	name  string
	rect  gfx.Rect
	rA    gfx.Rect
	nodes []AccessibilityTreeNode
}

func (v *p36ReleaseView) Draw(f *Frame) {
	b := f.Bounds
	f.Fill(b, f.Theme.PageCanvas)
	v.rA = gfx.Rect{Left: b.Left + 24, Top: b.Top + 24, Right: b.Left + 200, Bottom: b.Top + 64}
	f.Hit(8201, 1, v.rA)
	f.Text(v.rA, gfx.FontBody, f.Theme.Text, "按钮", gfx.AlignCenter)
	v.nodes = []AccessibilityTreeNode{
		{ID: 8201, ParentID: 0, Role: AccessibilityRoleButton, Name: v.name + "-动作", Enabled: true, Focusable: true, Rect: v.rA},
		{ID: 8202, ParentID: 0, Role: AccessibilityRoleText, Name: v.name + "-说明", Enabled: true, Rect: v.rect},
	}
}

func (v *p36ReleaseView) Activate(*Window, WidgetID, CommandID) {}
func (v *p36ReleaseView) AccessibilityContent() AccessibilityContent {
	return AccessibilityContent{WindowName: v.name, Enabled: true}
}
func (v *p36ReleaseView) AccessibilityTree() AccessibilityTreeContent {
	return AccessibilityTreeContent{Enabled: true, Nodes: v.nodes}
}

type p36HeldRefs struct {
	frag, simple, fr uintptr
}

func p36HRCall(fn uintptr, args ...uintptr) int32 {
	r, _, _ := syscall.SyscallN(fn, args...)
	return int32(uint32(r))
}

func p36AddRefP(ptr uintptr) uintptr {
	r, _, _ := syscall.SyscallN(win32.ComVTableMethod(ptr, 1), ptr)
	return uintptr(uint32(r))
}

func p36NavRaw(fragPtr uintptr, dir int32) (uintptr, int32) {
	var out uintptr
	hr := p36HRCall(win32.ComVTableMethod(fragPtr, 3), fragPtr, uintptr(int64(dir)), uintptr(unsafe.Pointer(&out)))
	return out, hr
}

func releaseHeldP36(held []p36HeldRefs) {
	for _, h := range held {
		p36Rel(h.frag)
		p36Rel(h.simple)
		p36Rel(h.fr)
	}
}

func sameI32SliceP36(a, b []int32) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestP36ProviderRelease: 5 warm-up cycles then >=30 measured cycles of two windows,
// Fragment navigation, hide/restore, holding old proxies across destroy + late queries + release.
// Checks routes, states, live providers/proxies and GDI/USER baselines without runtime.GC().
func TestP36ProviderRelease(t *testing.T) {
	rtidOfFrag := func(fragPtr uintptr) []int32 {
		var sa uintptr
		hr := p36HRCall(win32.ComVTableMethod(fragPtr, 4), fragPtr, uintptr(unsafe.Pointer(&sa)))
		if hr < 0 || sa == 0 {
			return nil
		}
		vals, _, _ := win32.SafeArrayI4Values(sa)
		win32.SafeArrayDestroyHandle(sa)
		return vals
	}

	runOneCycle := func(idx int, holdLate bool) ([]p36HeldRefs, error) {
		var held []p36HeldRefs
		titleA := fmt.Sprintf("P36-rel-A-%d-%d", idx, time.Now().UnixNano())
		titleB := fmt.Sprintf("P36-rel-B-%d-%d", idx, time.Now().UnixNano())
		vA := &p36ReleaseView{name: "甲窗"}
		vB := &p36ReleaseView{name: "乙窗"}
		err := Run(func(a *App) error {
			w1, err := a.Open(Options{Title: titleA, Width: 420, Height: 260, Theme: gfx.DefaultTheme(false)}, vA)
			if err != nil {
				return err
			}
			w2, err := a.Open(Options{Title: titleB, Width: 420, Height: 260, Theme: gfx.DefaultTheme(true)}, vB)
			if err != nil {
				w1.Close()
				return err
			}
			p20DrawNow(w1)
			p20DrawNow(w2)
			w1.changeDPI(144)
			p20DrawNow(w1)

			p1 := w1.ensureA11yRootProvider()
			p2 := w2.ensureA11yRootProvider()
			if p1 == nil || p2 == nil {
				w1.Close()
				w2.Close()
				return fmt.Errorf("nil root providers")
			}
			// Cross-window RuntimeId isolation: only children append IDs to distinct HWNDs.
			rt1Root := rtidOfFrag(p1.FragmentPtr())
			rt2Root := rtidOfFrag(p2.FragmentPtr())
			c1, hrC1 := p36NavRaw(p1.FragmentPtr(), win32.UiaNavigateFirstChild)
			c2, hrC2 := p36NavRaw(p2.FragmentPtr(), win32.UiaNavigateFirstChild)
			if hrC1 < 0 || hrC2 < 0 || c1 == 0 || c2 == 0 {
				p36Rel(c1)
				p36Rel(c2)
				w1.Close()
				w2.Close()
				return fmt.Errorf("root child navigation failed hr=%x/%x", uint32(hrC1), uint32(hrC2))
			}
			rt1Child := rtidOfFrag(c1)
			rt2Child := rtidOfFrag(c2)
			p36Rel(c2)
			// Stable runtime ID within same window across redraw.
			p20DrawNow(w1)
			c1b, _ := p36NavRaw(p1.FragmentPtr(), win32.UiaNavigateFirstChild)
			rt1ChildB := rtidOfFrag(c1b)
			p36Rel(c1b)
			if w1.hwnd == w2.hwnd || rt1Root != nil || rt2Root != nil {
				p36Rel(c1)
				w1.Close()
				w2.Close()
				return fmt.Errorf("unexpected HWND root RuntimeId: %v vs %v", rt1Root, rt2Root)
			}
			if len(rt1Child) != 5 || len(rt2Child) != 5 || sameI32SliceP36(rt1Child, rt2Child) || !sameI32SliceP36(rt1Child, rt1ChildB) {
				p36Rel(c1)
				w1.Close()
				w2.Close()
				return fmt.Errorf("child RuntimeId cross-window collision or within-window instability")
			}

			// Hide window 1 -> queries still safe; restore -> fresh child navigation works.
			w1.Hide()
			p20DrawNow(w1)
			var ur win32.UIARect
			_ = p36HRCall(win32.ComVTableMethod(c1, 5), c1, uintptr(unsafe.Pointer(&ur)))
			w1.Show()
			p20DrawNow(w1)
			c1After, _ := p36NavRaw(p1.FragmentPtr(), win32.UiaNavigateFirstChild)
			if c1After == 0 {
				p36Rel(c1)
				w1.Close()
				w2.Close()
				return fmt.Errorf("navigation after hide/restore returned no child")
			}
			p36Rel(c1After)

			// Focus query via root FragmentRoot (slot 4 GetFocus).
			var focFrag uintptr
			_ = p36HRCall(win32.ComVTableMethod(p1.FragmentRootPtr(), 4), p1.FragmentRootPtr(), uintptr(unsafe.Pointer(&focFrag)))
			p36Rel(focFrag)

			// Acquire Simple view on c1; hold or release per scenario.
			iidSimple := win32.UIAIIDSimple()
			var c1Simple uintptr
			hrQ := p36HRCall(win32.ComVTableMethod(c1, 0), c1, uintptr(unsafe.Pointer(&iidSimple)), uintptr(unsafe.Pointer(&c1Simple)))
			if hrQ < 0 || c1Simple == 0 {
				p36Rel(c1)
				w1.Close()
				w2.Close()
				return fmt.Errorf("child QI Simple failed hr=%x", uint32(hrQ))
			}
			if holdLate {
				// Hold one ref each on child frag (c1), child simple (c1Simple), root FR (AddRef'd).
				p36AddRefP(p1.FragmentRootPtr())
				held = append(held, p36HeldRefs{frag: c1, simple: c1Simple, fr: p1.FragmentRootPtr()})
			} else {
				p36Rel(c1)
				p36Rel(c1Simple)
			}
			w1.Close()
			w2.Close()
			return nil
		})
		if err != nil {
			releaseHeldP36(held)
			return nil, err
		}
		return held, nil
	}

	for i := 0; i < 5; i++ {
		held, err := runOneCycle(i, i%2 == 1)
		if err != nil {
			t.Fatalf("warm-up cycle %d: %v", i, err)
		}
		releaseHeldP36(held)
	}
	g0, u0, err := uitest.StableHandleBaseline(p16GuiResources)
	if err != nil {
		t.Fatalf("handle baseline not settled: %v", err)
	}
	baseLive := win32.LiveSimpleProviderCount()
	baseProxies := win32.LiveUIAProxyCount()
	baseStates, baseRoutes := semanticWindowStateCount(), semanticRouteCount()

	var maxPeakLive atomic.Int32
	maxPeakLive.Store(int32(baseLive))
	var lateChecked, lateClean atomic.Int32
	heldCycles := 0

	for i := 0; i < 32; i++ {
		hold := i%3 == 2 // 10 of 32 cycles hold proxies across destroy
		if hold {
			heldCycles++
		}
		held, err := runOneCycle(100+i, hold)
		if err != nil {
			releaseHeldP36(held)
			t.Fatalf("measured cycle %d: %v", i, err)
		}
		if len(held) > 0 {
			var wg sync.WaitGroup
			for g := 0; g < 2; g++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for _, h := range held {
						for k := 0; k < 20; k++ {
							var v win32.UIAVariant
							hrP := p36HRCall(win32.ComVTableMethod(h.simple, 5), h.simple, uintptr(win32.UIAPropertyName), uintptr(unsafe.Pointer(&v)))
							win32.VariantClearValue(&v)
							lateChecked.Add(1)
							if hrP == win32.HRElementNotAvailable {
								lateClean.Add(1)
							}
							var nxt uintptr
							hrN := p36HRCall(win32.ComVTableMethod(h.frag, 3), h.frag, uintptr(int64(win32.UiaNavigateNextSibling)), uintptr(unsafe.Pointer(&nxt)))
							p36Rel(nxt)
							if hrN == win32.HRElementNotAvailable {
								lateClean.Add(1)
							}
						}
					}
				}()
			}
			wg.Wait()
		}
		releaseHeldP36(held)

		lv, px := win32.LiveSimpleProviderCount(), win32.LiveUIAProxyCount()
		for {
			cur := maxPeakLive.Load()
			if int32(lv) <= cur || maxPeakLive.CompareAndSwap(cur, int32(lv)) {
				break
			}
		}
		if lv != baseLive || px != baseProxies || semanticWindowStateCount() != baseStates || semanticRouteCount() != baseRoutes {
			t.Fatalf("cycle %d baseline drift: live=%d(want %d) proxies=%d(want %d) states=%d(want %d) routes=%d(want %d)",
				i, lv, baseLive, px, baseProxies, semanticWindowStateCount(), baseStates, semanticRouteCount(), baseRoutes)
		}
	}
	g1, u1 := p16GuiResources()
	t.Logf("P36ProviderRelease summary: 32 measured dual-window cycles (%d held-proxy cycles); GDI %d->%d (delta=%d) USER %d->%d (delta=%d); providers base/maxPostCycle/final=%d/%d/%d proxies=%d/%d states=%d routes=%d; late checks E_ELEMENTNOTAVAILABLE=%d/%d",
		heldCycles, g0, g1, g1-g0, u0, u1, u1-u0, baseLive, maxPeakLive.Load(), win32.LiveSimpleProviderCount(),
		baseProxies, win32.LiveUIAProxyCount(), baseStates, baseRoutes, lateClean.Load(), lateChecked.Load()*2)
	if g1 > g0 || u1 > u0 {
		t.Fatalf("GDI/USER net growth > 0 after 32 cycles: GDI %d->%d USER %d->%d", g0, g1, u0, u1)
	}
}
