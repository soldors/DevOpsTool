package win32

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func p20VariantClearCall(v *UIAVariant) {
	if procVariantClear.Find() == nil {
		_, _, _ = procVariantClear.Call(uintptr(unsafe.Pointer(v)))
	}
}

func p20BSTRString(bstr uintptr) string {
	if bstr == 0 {
		return ""
	}
	n := SysStringLenOf(bstr)
	if n <= 0 {
		return ""
	}
	s := unsafe.Slice(addrPtr[uint16](bstr), n)
	cp := make([]uint16, n)
	copy(cp, s)
	return windows.UTF16ToString(cp)
}

func p20CreateHWND(t *testing.T) uintptr {
	t.Helper()
	u := windows.NewLazySystemDLL("user32.dll")
	cw := u.NewProc("CreateWindowExW")
	dw := u.NewProc("DestroyWindow")
	cls, _ := windows.UTF16PtrFromString("Static")
	h, _, err := cw.Call(0, uintptr(unsafe.Pointer(cls)), 0, 0x80000000, 0, 0, 64, 32, 0, 0, 0, 0)
	if h == 0 {
		t.Fatalf("CreateWindowExW failed: %v", err)
	}
	t.Cleanup(func() { _, _, _ = dw.Call(h) })
	return h
}

func p20HR(hr int32) uint32 { return uint32(hr) }

func p20RootLParamSign() uintptr { v := int32(UIARootObjectID); return uintptr(int64(v)) }

func p20CallEntry(method uintptr, args ...uintptr) uint32 {
	r, _, _ := syscall.SyscallN(method, args...)
	return uint32(r)
}

// TestP20Win32SimpleProviderABI verifies the exact COM vtable layout and each method.
func TestP20Win32SimpleProviderABI(t *testing.T) {
	if unsafe.Sizeof(simpleInterface{}) != 2*unsafe.Sizeof(uintptr(0)) {
		t.Fatalf("simpleInterface must be 2 pointers, size=%d", unsafe.Sizeof(simpleInterface{}))
	}
	wantVar := uintptr(16)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		wantVar = 24
	}
	if unsafe.Sizeof(UIAVariant{}) != wantVar {
		t.Fatalf("VARIANT size = %d, want %d", unsafe.Sizeof(UIAVariant{}), wantVar)
	}

	baseLive := LiveSimpleProviderCount()
	hwnd := p20CreateHWND(t)
	rootIn := &UIARootInput{Name: "根名称测试 甲", Enabled: true, Focused: true, Focusable: true}
	p := NewSimpleProvider(hwnd, rootIn)
	if LiveSimpleProviderCount() != baseLive+1 {
		t.Fatalf("live provider count = %d, want base+1", LiveSimpleProviderCount())
	}
	ifacePtr := p.Ptr()

	q := func(iid *windows.GUID) (*simpleInterface, uint32) {
		var out *simpleInterface
		hr := p20CallEntry(simpleTable[0], ifacePtr, uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&out)))
		return out, hr
	}

	// QI IUnknown and IRawElementProviderSimple succeed and AddRef.
	qiu, hr1 := q(&iidIUnknown)
	qis, hr2 := q(&iidRawElementProviderSimple)
	if hr1 != p20HR(HRESuccess) || hr2 != p20HR(HRESuccess) || qiu != &p.simple || qis != &p.simple {
		t.Fatalf("QI IUnknown/Simple failed: hr=%x/%x", hr1, hr2)
	}
	if refs := p.AddRef(); refs != 4 {
		t.Fatalf("expected refs=4 after initial+2QI+AddRef, got %d", refs)
	}
	if r := p.Release(); r != 3 {
		t.Fatalf("Release count = %d, want 3", r)
	}
	// Release two QI refs to return to owner ref=1.
	p.Release()
	p.Release()
	if p.refs.Load() != 1 {
		t.Fatalf("owner ref should be 1, got %d", p.refs.Load())
	}

	// Unsupported QI -> E_NOINTERFACE + nil out; nil pointers -> E_POINTER.
	bogus := windows.GUID{Data1: 0x1234}
	qiuBad, hrBad := q(&bogus)
	if hrBad != p20HR(HRENoInterface) || qiuBad != nil {
		t.Fatalf("unsupported QI returned hr=%x out=%p", hrBad, qiuBad)
	}
	var nilOut *simpleInterface
	if hr := p20CallEntry(simpleTable[0], ifacePtr, uintptr(unsafe.Pointer(&bogus)), 0); hr != p20HR(HREPointer) {
		t.Fatalf("QI nil out hr=%x", hr)
	}
	_ = nilOut

	// get_ProviderOptions
	var opts int32
	if hr := p20CallEntry(simpleTable[3], ifacePtr, uintptr(unsafe.Pointer(&opts))); hr != p20HR(HRESuccess) || opts != UIAProviderOptionsServer {
		t.Fatalf("ProviderOptions hr=%x opts=%d", hr, opts)
	}

	// GetPropertyValue for each supported property.
	propCheck := func(id int32) (UIAVariant, uint32) {
		var v UIAVariant
		hr := p20CallEntry(simpleTable[5], ifacePtr, uintptr(id), uintptr(unsafe.Pointer(&v)))
		return v, hr
	}
	vName, hrN := propCheck(UIAPropertyName)
	if hrN != p20HR(HRESuccess) || vName.VT != VariantBSTR || p20BSTRString(vName.Val[0]) != rootIn.Name {
		t.Fatalf("Name property failed: hr=%x vt=%d str=%q", hrN, vName.VT, p20BSTRString(vName.Val[0]))
	}
	p20VariantClearCall(&vName) // releases BSTR
	if vName.VT != VariantEmpty {
		// VariantClear may zero or leave type; call on fresh only once -> after VariantClear it is VT_EMPTY per COM.
		t.Logf("after VariantClear vt=%d (system may keep vt, value cleared)", vName.VT)
	}

	vCT, hrCT := propCheck(UIAPropertyControlType)
	if hrCT != p20HR(HRESuccess) || vCT.VT != VariantI4 || vCT.Val[0] != uintptr(UIAWindowControlType) {
		t.Fatalf("ControlType property wrong: hr=%x %+v", hrCT, vCT)
	}
	vEn, _ := propCheck(UIAPropertyIsEnabled)
	if vEn.VT != VariantBool || vEn.Val[0] != 0xffff {
		t.Fatalf("IsEnabled true expected: %+v", vEn)
	}
	vFoc, _ := propCheck(UIAPropertyHasKeyboardFocus)
	if vFoc.VT != VariantBool || vFoc.Val[0] != 0xffff {
		t.Fatalf("HasKeyboardFocus true expected: %+v", vFoc)
	}
	vFocAble, _ := propCheck(UIAPropertyIsKeyboardFocusable)
	if vFocAble.VT != VariantBool || vFocAble.Val[0] != 0xffff {
		t.Fatalf("IsKeyboardFocusable true expected: %+v", vFocAble)
	}
	// Toggle Enabled/Focused -> snapshot updated atomically.
	p.StoreRoot(hwnd, &UIARootInput{Name: rootIn.Name, Enabled: false, Focused: false, Focusable: false})
	vEn2, _ := propCheck(UIAPropertyIsEnabled)
	if vEn2.VT != VariantBool || vEn2.Val[0] != 0 {
		t.Fatalf("IsEnabled false expected, got %+v", vEn2)
	}
	p.StoreRoot(hwnd, rootIn)

	// Unsupported property -> S_OK + VT_EMPTY. Unsupported pattern -> S_OK + nil pattern.
	vUnk, hrU := propCheck(29999)
	if hrU != p20HR(HRESuccess) || vUnk.VT != VariantEmpty || vUnk.Val[0] != 0 {
		t.Fatalf("unsupported property must be VT_EMPTY: hr=%x %+v", hrU, vUnk)
	}
	var pat uintptr = 12345
	if hr := p20CallEntry(simpleTable[4], ifacePtr, 10000, uintptr(unsafe.Pointer(&pat))); hr != p20HR(HRESuccess) || pat != 0 {
		t.Fatalf("GetPatternProvider must return S_OK + nil: hr=%x pat=%x", hr, pat)
	}

	// Host provider from real HWND -> valid COM provider released cleanly.
	var hostProv uintptr
	if hr := p20CallEntry(simpleTable[6], ifacePtr, uintptr(unsafe.Pointer(&hostProv))); hr != p20HR(HRESuccess) || hostProv == 0 {
		t.Fatalf("get_HostRawElementProvider failed: hr=%x ptr=%x", hr, hostProv)
	}
	relFn := vtableFn(hostProv, 2)
	if fnAddr := relFn; fnAddr != 0 {
		p20CallEntry(fnAddr, hostProv)
	}

	// Invalidate -> unavailable with zeroed VARIANT; owner ref released, provider count -> baseline.
	p.Invalidate()
	vDead, hrD := propCheck(UIAPropertyName)
	if hrD != p20HR(HRElementNotAvailable) || vDead.VT != VariantEmpty || vDead.Val[0] != 0 {
		t.Fatalf("invalidated provider must return E_ELEMENTNOTAVAILABLE + VT_EMPTY: hr=%x %+v", hrD, vDead)
	}
	p.Release() // drop owner ref -> live count back to baseline
	if LiveSimpleProviderCount() != baseLive {
		t.Fatalf("provider count after release = %d, want base %d", LiveSimpleProviderCount(), baseLive)
	}
}

// TestP20Win32SimpleProviderExternalRefAfterWindowGone verifies Pinner + atomic
// invalidation safety when a foreign client holds raw COM pointer and AddRef across
// owner release and runtime.GC.
func TestP20Win32SimpleProviderExternalRefAfterWindowGone(t *testing.T) {
	base := LiveSimpleProviderCount()
	p := NewSimpleProvider(77777, &UIARootInput{Name: "存活引用测试", Enabled: true, Focusable: true})
	rawPtr := p.Ptr()

	// External COM client holds an extra reference via raw vtable QI/AddRef.
	var extra *simpleInterface
	hrQI := p20CallEntry(simpleTable[0], rawPtr, uintptr(unsafe.Pointer(&iidIUnknown)), uintptr(unsafe.Pointer(&extra)))
	if hrQI != p20HR(HRESuccess) || extra == nil {
		t.Fatalf("external QI failed hr=%x", hrQI)
	}

	// Owner closes window: invalidate + release owner ref (simulating host destroyAccessibility).
	p.Invalidate()
	p.Release()
	if LiveSimpleProviderCount() != base+1 {
		t.Fatalf("external ref must keep provider pinned: live=%d want %d", LiveSimpleProviderCount(), base+1)
	}
	runtime.GC()

	// Concurrent external calls from a non-UI goroutine via raw vtable pointer after GC.
	done := make(chan uint32, 1)
	go func() {
		var v UIAVariant
		hrP := p20CallEntry(simpleTable[5], rawPtr, uintptr(UIAPropertyName), uintptr(unsafe.Pointer(&v)))
		var hostOut uintptr
		hrH := p20CallEntry(simpleTable[6], rawPtr, uintptr(unsafe.Pointer(&hostOut)))
		var patOut uintptr
		hrG := p20CallEntry(simpleTable[4], rawPtr, 10000, uintptr(unsafe.Pointer(&patOut)))
		if hrP == p20HR(HRElementNotAvailable) && hrH == p20HR(HRElementNotAvailable) && hrG == p20HR(HRElementNotAvailable) && v.VT == 0 && hostOut == 0 {
			done <- 0
		} else {
			done <- uint32(1)
		}
	}()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatal("stale external provider calls did not return E_ELEMENTNOTAVAILABLE cleanly")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("external reader goroutine hung after owner invalidation")
	}

	// External client releases its reference via raw vtable Release -> provider freed & unpinned.
	refsLeft := p20CallEntry(simpleTable[2], rawPtr)
	if refsLeft != 0 || LiveSimpleProviderCount() != base {
		t.Fatalf("final Release did not drain provider: refsLeft=%d live=%d base=%d", refsLeft, LiveSimpleProviderCount(), base)
	}
	runtime.GC()
}

func TestP20Win32SimpleProviderConcurrentReadersAndMissingSystemAPI(t *testing.T) {
	hwnd := p20CreateHWND(t)
	base := LiveSimpleProviderCount()
	for cycle := 0; cycle < 10; cycle++ {
		p := NewSimpleProvider(hwnd, &UIARootInput{Name: "并发名称A", Enabled: true, Focusable: true})
		rawPtr := p.Ptr()
		p.AddRef() // extra ref so readers never run after refs=0

		startCh := make(chan struct{})
		stop := make(chan struct{})
		var ready, goodReads, unavailReads, badCount atomic.Int64
		var wg sync.WaitGroup
		for r := 0; r < 4; r++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ready.Add(1)
				<-startCh
				for {
					select {
					case <-stop:
						return
					default:
					}
					var v UIAVariant
					hr := p20CallEntry(simpleTable[5], rawPtr, uintptr(UIAPropertyName), uintptr(unsafe.Pointer(&v)))
					if hr == uint32(HRESuccess) && v.VT == VariantBSTR {
						s := p20BSTRString(v.Val[0])
						if s != "并发名称A" && s != "并发名称B" {
							badCount.Add(1)
						}
						p20VariantClearCall(&v)
						goodReads.Add(1)
					} else if hr == p20HR(HRElementNotAvailable) {
						if v.VT != 0 {
							badCount.Add(1)
						}
						unavailReads.Add(1)
					} else {
						badCount.Add(1)
					}
				}
			}()
		}
		// Wait for all 4 reader goroutines to reach start barrier.
		readyDeadline := time.Now().Add(3 * time.Second)
		for ready.Load() != 4 {
			if time.Now().After(readyDeadline) {
				t.Fatal("reader goroutines did not reach start barrier")
			}
			runtime.Gosched()
		}
		close(startCh)

		// Writer updates and invalidates concurrently with readers.
		for w := 0; w < 60; w++ {
			name := "并发名称A"
			if w%2 == 1 {
				name = "并发名称B"
			}
			p.StoreRoot(hwnd, &UIARootInput{Name: name, Enabled: w%3 != 0, Focusable: true})
			if w%4 == 3 {
				p.Invalidate()
			}
			time.Sleep(200 * time.Microsecond)
		}
		p.StoreRoot(hwnd, &UIARootInput{Name: "并发名称A", Enabled: true, Focusable: true})

		// Keep readers running until both success and unavailable paths observed with >= 5000 reads.
		joinDeadline := time.Now().Add(5 * time.Second)
		for (goodReads.Load() < 5000 || unavailReads.Load() < 10) && time.Now().Before(joinDeadline) {
			time.Sleep(time.Millisecond)
		}
		close(stop)
		doneWG := make(chan struct{})
		go func() { wg.Wait(); close(doneWG) }()
		select {
		case <-doneWG:
		case <-time.After(10 * time.Second):
			t.Fatal("concurrent readers did not stop within 10s")
		}
		p.Release() // extra ref
		p.Release() // owner ref
		if badCount.Load() != 0 || goodReads.Load() < 5000 || unavailReads.Load() < 10 {
			t.Fatalf("cycle %d concurrent results bad=%d good=%d unavail=%d", cycle, badCount.Load(), goodReads.Load(), unavailReads.Load())
		}
		if LiveSimpleProviderCount() != base {
			t.Fatalf("cycle %d live provider count %d != baseline %d", cycle, LiveSimpleProviderCount(), base)
		}
		if cycle == 0 {
			t.Logf("concurrent overlap evidence: good=%d unavailable=%d bad=%d", goodReads.Load(), unavailReads.Load(), badCount.Load())
		}
	}

	// Missing system UIA function simulation: UiaReturnProvider must decline.
	orig := uiaProviderProbe
	t.Cleanup(func() { uiaProviderProbe = orig })
	uiaProviderProbe = func() bool { return false }
	if UIAProviderAvailable() {
		t.Fatal("override probe should report unavailable")
	}
	tmpP := NewSimpleProvider(hwnd, nil)
	if r, ok := UiaReturnProvider(hwnd, 0, p20RootLParamSign(), tmpP); ok || r != 0 {
		t.Fatal("UiaReturnProvider must fail closed when system API unavailable")
	}
	tmpP.Invalidate()
	tmpP.Release()

	// Simulate missing DLL export itself via Find() failure (not just probe override):
	savedProc := procUiaReturnRaw
	origProbe := uiaProviderProbe
	uiaProviderProbe = defaultUIAProviderAvailable
	t.Cleanup(func() {
		procUiaReturnRaw = savedProc
		uiaProviderProbe = origProbe
	})
	procUiaReturnRaw = uiaCoreDLL.NewProc("UiaReturnRawElementProvider_Missing_P20_Test")
	if defaultUIAProviderAvailable() {
		t.Fatal("missing UiaReturnRawElementProvider export must fail Find() capability check")
	}
	if r, ok := UiaReturnProvider(hwnd, 0, p20RootLParamSign(), p20NewDummyProvider(t, hwnd)); ok || r != 0 {
		t.Fatal("UiaReturnProvider must decline when proc Find() fails")
	}
}

func p20NewDummyProvider(t *testing.T, hwnd uintptr) *SimpleProvider {
	t.Helper()
	p := NewSimpleProvider(hwnd, nil)
	t.Cleanup(func() { p.Invalidate(); p.Release() })
	return p
}

// TestP20Win32UiaReturnProviderFailurePreservesRefs verifies that declined/failed
// UiaReturnProvider calls never add or drop COM references on the caller's provider.
func TestP20Win32UiaReturnProviderFailurePreservesRefs(t *testing.T) {
	base := LiveSimpleProviderCount()
	hwnd := p20CreateHWND(t)
	p := NewSimpleProvider(hwnd, &UIARootInput{Name: "ref guard", Enabled: true})
	refsOf := func() int {
		r, _, _ := syscall.SyscallN(p.MethodEntry(1), p.Ptr()) // IUnknown::AddRef
		n := int(uint32(r)) - 1
		syscall.SyscallN(p.MethodEntry(2), p.Ptr()) // IUnknown::Release
		return n
	}
	refsBefore := refsOf()

	// 1. Zero hwnd -> decline without touching refs.
	if r, ok := UiaReturnProvider(0, 0, p20RootLParamSign(), p); ok || r != 0 {
		t.Fatalf("UiaReturnProvider(hwnd=0) unexpectedly succeeded: r=%x ok=%v", r, ok)
	}
	// 2. Nil provider -> decline cleanly.
	if r, ok := UiaReturnProvider(hwnd, 0, p20RootLParamSign(), nil); ok || r != 0 {
		t.Fatalf("UiaReturnProvider(p=nil) unexpectedly succeeded: r=%x ok=%v", r, ok)
	}
	// 3. Capability unavailable -> decline without touching refs.
	origProbe := uiaProviderProbe
	uiaProviderProbe = func() bool { return false }
	rCap, okCap := UiaReturnProvider(hwnd, 0, p20RootLParamSign(), p)
	uiaProviderProbe = origProbe
	if okCap || rCap != 0 {
		t.Fatalf("UiaReturnProvider with unavailable capability succeeded: r=%x ok=%v", rCap, okCap)
	}
	if got := refsOf(); got != refsBefore {
		t.Fatalf("failure paths changed provider ref count: before=%d after=%d", refsBefore, got)
	}

	p.Invalidate()
	p.Release() // owner ref; refsBefore was 1 -> now released
	if LiveSimpleProviderCount() != base {
		t.Fatalf("provider count after release = %d, want baseline %d", LiveSimpleProviderCount(), base)
	}
}
