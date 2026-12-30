package host

import (
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"golang.org/x/sys/windows"
)

const (
	p20NodeAID        WidgetID = 0xA001
	p20NodeBID        WidgetID = 0xA002
	p20NodeCID        WidgetID = 0xA003
	p20SecretNativeID WidgetID = 0xA0EE

	p20NodeCmd         CommandID = 801
	p20SecretSubmitCmd CommandID = 802
)

var (
	p20User32             = windows.NewLazySystemDLL("user32.dll")
	p20ProcClientToScreen = p20User32.NewProc("ClientToScreen")
)

func u32hr(hr int32) uint32 { return uint32(hr) }

type plainP20View struct{}

func (p *plainP20View) Draw(f *Frame) {
	r := gfx.Rect{Left: f.Px(10), Top: f.Px(50), Right: f.Px(120), Bottom: f.Px(80)}
	f.Hit(WidgetID(0xB001), CommandID(901), r)
}

func (p *plainP20View) Activate(*Window, WidgetID, CommandID) {}

type semP20View struct {
	winName        string
	enabled        bool
	secret         Edit
	customOverride []AccessibilityNode

	rA, rB, rC gfx.Rect
	actCount   int
}

func newSemP20View(name string) *semP20View {
	return &semP20View{
		winName: name, enabled: true,
		secret: Edit{Value: "机密密码正文-secretBody", Password: true, Submit: p20SecretSubmitCmd},
	}
}

func (v *semP20View) Draw(f *Frame) {
	_, _ = f.Edit(p20SecretNativeID, &v.secret, gfx.Rect{Left: f.Px(16), Top: f.Px(16), Right: f.Px(240), Bottom: f.Px(42)}, f.Bounds)
	v.rA = gfx.Rect{Left: f.Px(16), Top: f.Px(60), Right: f.Px(180), Bottom: f.Px(88)}
	v.rB = gfx.Rect{Left: f.Px(16), Top: f.Px(98), Right: f.Px(180), Bottom: f.Px(126)}
	v.rC = gfx.Rect{Left: f.Px(16), Top: f.Px(136), Right: f.Px(180), Bottom: f.Px(164)}
	f.Hit(p20NodeAID, p20NodeCmd, v.rA)
	f.Hit(p20NodeBID, p20NodeCmd, v.rB)
	f.Fill(v.rA, f.Theme.AccentSoft)
	f.Fill(v.rB, f.Theme.CardSurface)
	f.Text(v.rA, gfx.FontBody, f.Theme.Text, "界面文字甲", gfx.AlignCenter)
	f.Text(v.rB, gfx.FontBody, f.Theme.Text, "界面文字乙", gfx.AlignCenter)
}

func (v *semP20View) AccessibilityContent() AccessibilityContent {
	if v.customOverride != nil {
		return AccessibilityContent{WindowName: v.winName, Enabled: v.enabled, Nodes: v.customOverride}
	}
	return AccessibilityContent{
		WindowName: v.winName,
		Enabled:    v.enabled,
		Nodes: []AccessibilityNode{
			{ID: p20NodeAID, Role: AccessibilityRoleButton, Name: "语义名称甲", Enabled: true, Rect: v.rA},
			{ID: p20NodeBID, Role: AccessibilityRoleButton, Name: "语义名称乙", Enabled: false, Rect: v.rB},
			{ID: p20NodeCID, Role: AccessibilityRoleLabel, Name: "语义标签丙", Enabled: true, Rect: v.rC},
		},
	}
}

func (v *semP20View) Activate(w *Window, _ WidgetID, c CommandID) {
	v.actCount++
	if c == p20NodeCmd && w != nil {
		_ = w.ensureA11yRootProvider() // reentrant provider access inside Activate
	}
}

func p20RootLpSign() uintptr {
	v := int32(-25)
	return uintptr(int64(v))
}
func p20RootLpZeroExt() uintptr {
	v := uint32(0xFFFFFFE7)
	return uintptr(v)
}
func p20NonUIALp(v int32) uintptr { return uintptr(int64(v)) }

func ptrAt[T any](addr uintptr) *T {
	return *(**T)(unsafe.Pointer(&addr))
}

func p20BSTRStringCopy(bstr uintptr) string {
	n := win32.SysStringLenOf(bstr)
	if bstr == 0 || n <= 0 {
		return ""
	}
	s := unsafe.Slice(ptrAt[uint16](bstr), n)
	cp := make([]uint16, n)
	copy(cp, s)
	return windows.UTF16ToString(cp)
}

func providerGetProp(p *win32.SimpleProvider, prop int32) (win32.UIAVariant, uint32) {
	var v win32.UIAVariant
	r, _, _ := syscall.SyscallN(p.MethodEntry(5), p.Ptr(), uintptr(uint32(prop)), uintptr(unsafe.Pointer(&v)))
	return v, uint32(r)
}

func propEnabledOfProvider(p *win32.SimpleProvider) (bool, uint32) {
	v, hr := providerGetProp(p, win32.UIAPropertyIsEnabled)
	enabled := v.Val[0]&0xffff != 0
	isBool := v.VT == win32.VariantBool
	win32.VariantClearValue(&v)
	if hr != uint32(win32.HRESuccess) || !isBool {
		return false, hr
	}
	return enabled, uint32(win32.HRESuccess)
}

func p20ClientToScreen(hwnd uintptr, x, y int32) (int32, int32) {
	pt := win32.Point{X: x, Y: y}
	r, _, _ := p20ProcClientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
	if r == 0 {
		return 0, 0
	}
	return pt.X, pt.Y
}

func clickClientAt(w *Window, x, y int32) {
	lp := uintptr((uint32(y)&0xffff)<<16 | (uint32(x) & 0xffff))
	win32.Send(w.hwnd, 0x201, 1, lp) // WM_LBUTTONDOWN
	win32.Send(w.hwnd, 0x202, 0, lp) // WM_LBUTTONUP
}

func findSemNode(s AccessibilitySnapshot, id WidgetID) (AccessibilityNodeSnapshot, bool) {
	for _, n := range s.Nodes {
		if n.ID == id {
			return n, true
		}
	}
	return AccessibilityNodeSnapshot{}, false
}

type p20AsyncFlow struct {
	t     *testing.T
	w     *Window
	steps []func(*p20AsyncFlow)
	idx   int
}

func (f *p20AsyncFlow) next() {
	f.idx++
	_ = f.w.Post(f.run)
}

func (f *p20AsyncFlow) run() {
	if f.idx >= len(f.steps) {
		f.w.Close()
		return
	}
	f.steps[f.idx](f)
}

func (f *p20AsyncFlow) waitFor(desc string, cond func() bool, done func()) {
	f.poll(desc, cond, done, time.Now().Add(10*time.Second))
}

func (f *p20AsyncFlow) poll(desc string, cond func() bool, done func(), deadline time.Time) {
	if cond() {
		done()
		return
	}
	if time.Now().After(deadline) {
		f.t.Errorf("timed out waiting for: %s", desc)
		f.w.Close()
		return
	}
	time.AfterFunc(10*time.Millisecond, func() { _ = f.w.Post(func() { f.poll(desc, cond, done, deadline) }) })
}

func p20RunAsyncFlow(t *testing.T, v View, title string, steps ...func(*p20AsyncFlow)) {
	t.Helper()
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: title, Width: 420, Height: 300, Theme: gfx.DefaultTheme(false)}, v)
		if err != nil {
			return err
		}
		f := &p20AsyncFlow{t: t, w: w, steps: steps}
		_ = w.Post(f.run)
		return nil
	})
	if err != nil {
		t.Fatalf("host.Run error: %v", err)
	}
}

// TestP20AccessibilityDefaultOffAndZeroFrameAlloc verifies non-implementing View
// never allocates semantic state per frame and WM_GETOBJECT follows default handling.
func TestP20AccessibilityDefaultOffAndZeroFrameAlloc(t *testing.T) {
	pv := &plainP20View{}
	baseLive := win32.LiveSimpleProviderCount()
	baseStates, baseRoutes := semanticWindowStateCount(), semanticRouteCount()

	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "default off", Width: 400, Height: 260}, pv)
		if err != nil {
			return err
		}
		defer w.Close()
		for i := 0; i < 30; i++ {
			p20DrawNow(w)
		}
		if w.a11y != nil {
			t.Fatal("non-AccessibilityView window allocated a11y state")
		}
		if semanticWindowStateCount() != baseStates || semanticRouteCount() != baseRoutes {
			t.Fatalf("route/state counters moved for default window: states=%d routes=%d", semanticWindowStateCount(), semanticRouteCount())
		}
		for i := 0; i < 10; i++ {
			if _, ok := w.AccessibilitySnapshot(); ok {
				t.Fatal("default view must not expose semantic snapshot")
			}
		}
		if w.a11y != nil {
			t.Fatal("AccessibilitySnapshot() allocated state on non-enabled window")
		}
		allocs := testing.AllocsPerRun(200, func() {
			w.finishAccessibilityFrame(w.hwnd)
		})
		if allocs != 0 {
			t.Fatalf("non-enabled per-frame semantic hook allocations = %.2f, want 0", allocs)
		}

		for _, lp := range []uintptr{p20RootLpSign(), p20RootLpZeroExt(), uintptr(0xFFFFFFFC), 0, 0x1234} {
			got := win32.Send(w.hwnd, wmGetObject, 0, lp)
			want := win32.Default(w.hwnd, wmGetObject, 0, lp)
			if got != want {
				t.Fatalf("default WM_GETOBJECT lParam=%x got %x want default %x", lp, got, want)
			}
		}
		if win32.LiveSimpleProviderCount() != baseLive {
			t.Fatalf("provider created for default view: live=%d base=%d", win32.LiveSimpleProviderCount(), baseLive)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type uiaSysClientOut struct {
	tid                                      uint32
	hrCo, hrAuto, hrElem, hrName, hrNameProp int32
	hrEn, hrCT                               int32
	nameDirect, nameProp                     string
	namePropVT, enVT, ctVT                   uint16
	enVal, ctVal                             uintptr
	elemRel, autoRel                         uintptr
}

// runSystemUIAClientQuery queries an HWND via real CUIAutomation on a separate
// locked COM OS thread and releases all COM references before sending results.
func runSystemUIAClientQuery(hwnd uintptr, out chan<- uiaSysClientOut) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	r := uiaSysClientOut{tid: windows.GetCurrentThreadId()}
	hrCo, uninit := win32.CoInitCOMThread(false)
	r.hrCo = hrCo
	if uninit {
		defer win32.CoUninitCOMThread()
	}
	if hrCo < 0 {
		out <- r
		return
	}
	auto, hrA := win32.CoCreateUIAAutomation()
	r.hrAuto = hrA
	if hrA < 0 || auto == 0 {
		out <- r
		return
	}
	elem, hrE := win32.UIAClientElementFromHandle(auto, hwnd)
	r.hrElem = hrE
	if hrE < 0 || elem == 0 {
		r.autoRel = win32.ComReleaseIUnknown(auto)
		out <- r
		return
	}
	r.nameDirect, r.hrName = win32.UIAClientCurrentName(elem)
	r.nameProp, r.namePropVT, r.hrNameProp = win32.UIAClientPropertyNameString(elem, win32.UIAPropertyName)
	var enV, ctV uintptr
	r.enVT, enV, r.hrEn = win32.UIAClientProperty(elem, win32.UIAPropertyIsEnabled)
	r.ctVT, ctV, r.hrCT = win32.UIAClientProperty(elem, win32.UIAPropertyControlType)
	r.enVal, r.ctVal = enV, ctV
	r.elemRel = win32.UIAClientRelease(elem)
	r.autoRel = win32.ComReleaseIUnknown(auto)
	out <- r
}

// TestP20WMGetObjectRoutingCapabilityAndIllegalRequests verifies:
// 1. illegal WM_GETOBJECT IDs & missing UIA system functions fall back to default;
// 2. real system UIA client (separate COM thread) through WM_GETOBJECT token reads explicit root properties;
// 3. provider cached per window with exact Name BSTR, host provider and refcount release to baseline.
func TestP20WMGetObjectRoutingCapabilityAndIllegalRequests(t *testing.T) {
	v := newSemP20View("显式根名称 A")
	baseLive := win32.LiveSimpleProviderCount()
	baseStates, baseRoutes := semanticWindowStateCount(), semanticRouteCount()

	// Part A: negative routing & missing capability fallback (never calls UiaReturnProvider -> zero token).
	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "uia routing neg", Width: 420, Height: 300}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		p20DrawNow(w)
		if w.a11y == nil || w.a11y.provider != nil {
			t.Fatal("provider must be lazy (not created on frame paint)")
		}
		for _, lp := range []uintptr{0, 0x1234, uintptr(0xFFFFFFFC), p20NonUIALp(-3), p20NonUIALp(-1)} {
			if _, handled := w.handleA11yGetObject(w.hwnd, 0, lp); handled {
				t.Fatalf("illegal/non-root WM_GETOBJECT lParam=%x must fall back to default", lp)
			}
			_ = win32.Send(w.hwnd, wmGetObject, 0, lp)
			if w.a11y.provider != nil {
				t.Fatal("invalid WM_GETOBJECT created a provider")
			}
		}
		origCap := uiaHostProviderCapable
		uiaHostProviderCapable = func() bool { return false }
		_, hMissing := w.handleA11yGetObject(w.hwnd, 0, p20RootLpSign())
		rMissingSend := win32.Send(w.hwnd, wmGetObject, 0, p20RootLpSign())
		uiaHostProviderCapable = origCap
		if hMissing || rMissingSend != 0 {
			t.Fatalf("missing system capability must fall back to default (hMissing=%v rSend=%x)", hMissing, rMissingSend)
		}
		if w.a11y.provider != nil || win32.LiveSimpleProviderCount() != baseLive {
			t.Fatal("fallback paths must not allocate providers")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Part B: real UIA client through WM_GETOBJECT + UiaReturnRawElementProvider.
	vB := newSemP20View("显式根名称 A")
	var cres uiaSysClientOut
	var uiTID uint32
	err = Run(func(a *App) error {
		w, err := a.Open(Options{Title: "uia routing real", Width: 420, Height: 300}, vB)
		if err != nil {
			return err
		}
		uiTID = windows.GetCurrentThreadId()
		p20DrawNow(w)
		hwnd := w.hwnd
		resCh := make(chan uiaSysClientOut, 1)
		go runSystemUIAClientQuery(hwnd, resCh)
		f := &p20AsyncFlow{t: t, w: w, steps: []func(*p20AsyncFlow){
			func(fl *p20AsyncFlow) {
				fl.waitFor("real UIA client result", func() bool {
					select {
					case r := <-resCh:
						cres = r
						return true
					default:
						return false
					}
				}, func() {
					if w.a11y == nil || w.a11y.provider == nil {
						t.Errorf("WM_GETOBJECT did not create cached provider")
					}
					w.Close() // programmatic close
				})
			},
		}}
		_ = w.Post(f.run)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("real UIA client WM_GETOBJECT result: clientTid=%d uiTid=%d hrCo=0x%08X hrAuto=0x%08X hrElem=0x%08X hrName=0x%08X hrNameProp=0x%08X hrEn=0x%08X hrCT=0x%08X elemRel=%d autoRel=%d name=%q nameProp=%q",
		cres.tid, uiTID, u32(cres.hrCo), u32(cres.hrAuto), u32(cres.hrElem), u32(cres.hrName), u32(cres.hrNameProp), u32(cres.hrEn), u32(cres.hrCT),
		cres.elemRel, cres.autoRel, cres.nameDirect, cres.nameProp)
	if cres.tid == 0 || uiTID == 0 || cres.tid == uiTID {
		t.Fatalf("UIA client must run on a thread separate from UI thread: clientTid=%d uiTid=%d", cres.tid, uiTID)
	}
	if cres.hrCo < 0 || cres.hrAuto < 0 || cres.hrElem < 0 || cres.hrName < 0 || cres.hrNameProp < 0 || cres.hrEn < 0 || cres.hrCT < 0 {
		t.Fatalf("real UIA client HRESULT failure: %+v", cres)
	}
	if cres.nameDirect != "显式根名称 A" || cres.nameProp != "显式根名称 A" {
		t.Fatalf("real UIA client Name mismatch: direct=%q prop=%q want %q", cres.nameDirect, cres.nameProp, "显式根名称 A")
	}
	if cres.namePropVT != win32.VariantBSTR || cres.enVT != win32.VariantBool || cres.enVal&0xffff == 0 ||
		cres.ctVT != win32.VariantI4 || cres.ctVal != uintptr(win32.UIAWindowControlType) {
		t.Fatalf("real UIA client property types/values wrong: vtName=%d vtEn=%d enVal=%x vtCT=%d ctVal=%d",
			cres.namePropVT, cres.enVT, cres.enVal, cres.ctVT, cres.ctVal)
	}
	if cres.elemRel != 0 || cres.autoRel != 0 {
		t.Fatalf("client COM references not fully released: elemRel=%d autoRel=%d", cres.elemRel, cres.autoRel)
	}
	// UIA client consumed token and released element; window closed -> provider refs drain to baseline (bounded 2s poll).
	deadline := time.Now().Add(2 * time.Second)
	for win32.LiveSimpleProviderCount() != baseLive && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if win32.LiveSimpleProviderCount() != baseLive {
		t.Fatalf("after real UIA client release & close live providers=%d want base=%d", win32.LiveSimpleProviderCount(), baseLive)
	}

	// Part C: direct cached provider identity, refcount and property checks without minting tokens.
	vC := newSemP20View("显式根名称 A")
	err = Run(func(a *App) error {
		w, err := a.Open(Options{Title: "uia provider direct", Width: 420, Height: 300}, vC)
		if err != nil {
			return err
		}
		defer w.Close()
		p20DrawNow(w)
		p1 := w.ensureA11yRootProvider()
		if p1 == nil || win32.LiveSimpleProviderCount() != baseLive+1 {
			t.Fatalf("expected 1 lazy provider after ensure: live=%d", win32.LiveSimpleProviderCount())
		}
		for i := 0; i < 20; i++ {
			if p := w.ensureA11yRootProvider(); p != p1 {
				t.Fatal("provider not cached per window")
			}
		}
		if win32.LiveSimpleProviderCount() != baseLive+1 {
			t.Fatal("ensureA11yRootProvider leaked providers")
		}
		vName, hrName := providerGetProp(p1, win32.UIAPropertyName)
		vtName := vName.VT
		nameStr := p20BSTRStringCopy(vName.Val[0])
		win32.VariantClearValue(&vName)
		if hrName != uint32(win32.HRESuccess) || vtName != win32.VariantBSTR || nameStr != "显式根名称 A" {
			t.Fatalf("cached provider Name wrong: hr=%x vt=%d name=%q", hrName, vtName, nameStr)
		}
		var hostOut uintptr
		rHost, _, _ := syscall.SyscallN(p1.MethodEntry(6), p1.Ptr(), uintptr(unsafe.Pointer(&hostOut)))
		if uint32(rHost) != uint32(win32.HRESuccess) || hostOut == 0 {
			t.Fatalf("get_HostRawElementProvider failed: hr=%x", uint32(rHost))
		}
		win32.ComReleaseIUnknown(hostOut)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if win32.LiveSimpleProviderCount() != baseLive || semanticWindowStateCount() != baseStates || semanticRouteCount() != baseRoutes {
		t.Fatalf("baselines after Part C: live=%d(want %d) states=%d(want %d) routes=%d(want %d)",
			win32.LiveSimpleProviderCount(), baseLive, semanticWindowStateCount(), baseStates, semanticRouteCount(), baseRoutes)
	}
}

func u32(v int32) uint32 { return uint32(v) }

// TestP20SemanticsFocusGeometryDedupAndNoSecretLeak verifies in-process snapshots:
// explicit names only, no secret/password/pre-edit extraction, native EDIT exclusion,
// duplicate ID first-wins, zero ID skip, cross-window same ID isolation and focus from frame.
func TestP20SemanticsFocusGeometryDedupAndNoSecretLeak(t *testing.T) {
	v := newSemP20View("自定义语义根名称")
	v2 := newSemP20View("第二窗口根名称")
	err := Run(func(a *App) error {
		w1, err := a.Open(Options{Title: "sem1", Width: 420, Height: 300, Theme: gfx.DefaultTheme(false)}, v)
		if err != nil {
			return err
		}
		defer w1.Close()
		w2, err := a.Open(Options{Title: "sem2", Width: 420, Height: 300, Theme: gfx.DefaultTheme(true)}, v2)
		if err != nil {
			return err
		}
		defer w2.Close()
		w1.changeDPI(96)
		p20DrawNow(w1)
		p20DrawNow(w2)

		s1, ok := w1.AccessibilitySnapshot()
		if !ok || s1.WindowName != "自定义语义根名称" || len(s1.Nodes) != 3 {
			t.Fatalf("w1 snapshot wrong: ok=%v %+v", ok, s1)
		}
		if _, hasNative := findSemNode(s1, p20SecretNativeID); hasNative {
			t.Fatal("native secret EDIT must not be published in custom semantics")
		}
		for _, n := range s1.Nodes {
			if strings.Contains(n.Name, "机密") || strings.Contains(n.Name, "secretBody") || n.Name == "界面文字甲" {
				t.Fatalf("semantic name derived from forbidden source: %q", n.Name)
			}
			if n.ID == p20NodeBID && n.Enabled {
				t.Fatal("explicit Enabled=false flag must be preserved on node B")
			}
		}

		secretSlot := w1.children[p20SecretNativeID]
		if secretSlot != nil {
			win32.SetFocus(secretSlot.hwnd)
			win32.Send(secretSlot.hwnd, 0x10d, 0, 0)
			win32.SetText(secretSlot.hwnd, "组合中机密preedit")
			p20DrawNow(w1)
			sAfter, _ := w1.AccessibilitySnapshot()
			for _, n := range sAfter.Nodes {
				if strings.Contains(n.Name, "组合中机密") || strings.Contains(n.Name, "preedit") {
					t.Fatal("IME pre-edit text leaked into semantic names")
				}
			}
			win32.Send(secretSlot.hwnd, 0x10e, 0, 0)
		}

		clickClientAt(w1, (v.rA.Left+v.rA.Right)/2, (v.rA.Top+v.rA.Bottom)/2)
		p20DrawNow(w1)
		s1Focus, _ := w1.AccessibilitySnapshot()
		na, okA := findSemNode(s1Focus, p20NodeAID)
		if !okA || !na.Focused {
			t.Fatalf("node A should be focused after real click: %+v", na)
		}
		nb, _ := findSemNode(s1Focus, p20NodeBID)
		if nb.Focused {
			t.Fatal("node B must not be focused when A focused")
		}

		clickClientAt(w1, (v.rB.Left+v.rB.Right)/2, (v.rB.Top+v.rB.Bottom)/2)
		p20DrawNow(w1)
		disabled, _ := w1.AccessibilitySnapshot()
		if n, _ := findSemNode(disabled, p20NodeBID); n.Focused || n.Enabled {
			t.Fatal("disabled semantic node reported focus")
		}
		v.customOverride = []AccessibilityNode{
			{ID: p20NodeAID, Enabled: true, Rect: v.rA},
			{ID: p20NodeBID, Enabled: true, Rect: v.rB},
		}
		p20DrawNow(w1)
		s1B, _ := w1.AccessibilitySnapshot()
		na2, _ := findSemNode(s1B, p20NodeAID)
		nb2, _ := findSemNode(s1B, p20NodeBID)
		if na2.Focused || !nb2.Focused {
			t.Fatalf("focus not from current frame: A=%v B=%v", na2.Focused, nb2.Focused)
		}

		v.customOverride = []AccessibilityNode{
			{ID: 0, Name: "零ID", Enabled: true, Rect: v.rC},
			{ID: p20SecretNativeID, Name: "原生ID伪装", Enabled: true, Rect: v.rC},
			{ID: p20NodeAID, Role: AccessibilityRoleButton, Name: "first duplicate", Enabled: true, Rect: v.rA},
			{ID: p20NodeAID, Role: AccessibilityRoleButton, Name: "second duplicate", Enabled: true, Rect: v.rB},
		}
		p20DrawNow(w1)
		sDup, _ := w1.AccessibilitySnapshot()
		if len(sDup.Nodes) != 1 || sDup.Nodes[0].Name != "first duplicate" {
			t.Fatalf("duplicate ID/zero ID/native ID filtering wrong: %+v", sDup.Nodes)
		}
		v.customOverride = nil
		p20DrawNow(w1)

		s2, ok2 := w2.AccessibilitySnapshot()
		if !ok2 || s2.WindowName != "第二窗口根名称" || len(s2.Nodes) != 3 {
			t.Fatalf("w2 independent snapshot failed: %+v", s2)
		}
		if naW2, _ := findSemNode(s2, p20NodeAID); naW2.Focused {
			t.Fatal("w2 custom node A must not be focused by clicks on w1")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
