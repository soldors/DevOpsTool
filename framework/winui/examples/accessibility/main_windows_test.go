package main

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/soldors/winui/host"
)

// TestMain runs example tests on an isolated private desktop under Job containment.
func TestMain(m *testing.M) {
	os.Exit(host.RunChecks(0, m.Run))
}

var (
	tUser32 = syscall.NewLazyDLL("user32.dll")
	tKernel = syscall.NewLazyDLL("kernel32.dll")
	tOle32  = syscall.NewLazyDLL("ole32.dll")
	tOleaut = syscall.NewLazyDLL("oleaut32.dll")

	tpEnumWindows       = tUser32.NewProc("EnumWindows")
	tGetWindowThreadPID = tUser32.NewProc("GetWindowThreadProcessId")
	tGetWindowRect      = tUser32.NewProc("GetWindowRect")
	tClientToScreen     = tUser32.NewProc("ClientToScreen")
	tSendMessageW       = tUser32.NewProc("SendMessageW")

	tGetCurrentThreadID = tKernel.NewProc("GetCurrentThreadId")

	tCoInitializeEx   = tOle32.NewProc("CoInitializeEx")
	tCoUninitialize   = tOle32.NewProc("CoUninitialize")
	tCoCreateInstance = tOle32.NewProc("CoCreateInstance")

	tSysFreeString = tOleaut.NewProc("SysFreeString")
	tSysStringLen  = tOleaut.NewProc("SysStringLen")
	tVariantClear  = tOleaut.NewProc("VariantClear")
)

type tRect struct{ Left, Top, Right, Bottom int32 }
type tPoint struct{ X, Y int32 }

type tGUID struct {
	D1 uint32
	D2 uint16
	D3 uint16
	D4 [8]byte
}

type tVariant struct {
	VT  uint16
	Res [3]uint16
	Val [2]uintptr
}

func rawAt[T any](addr uintptr) *T {
	return *(**T)(unsafe.Pointer(&addr))
}

func vtMethod(obj uintptr, index uintptr) uintptr {
	if obj == 0 {
		return 0
	}
	vt := *rawAt[uintptr](obj)
	return rawAt[[64]uintptr](vt)[index]
}

func syscallN(method uintptr, args ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(method, args...)
	return r
}

func findWindowByPlacement(w *host.Window) uintptr {
	p := w.Placement()
	wantPID := uint32(os.Getpid())
	var found uintptr
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var pid uint32
		syscall.SyscallN(tGetWindowThreadPID.Addr(), hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid != wantPID {
			return 1
		}
		var r tRect
		syscall.SyscallN(tGetWindowRect.Addr(), hwnd, uintptr(unsafe.Pointer(&r)))
		if int32(r.Left) == p.Left && int32(r.Top) == p.Top &&
			r.Right-r.Left == p.Width && r.Bottom-r.Top == p.Height {
			found = hwnd
			return 0
		}
		return 1
	})
	syscall.SyscallN(tpEnumWindows.Addr(), cb, 0)
	return found
}

func clientOriginScreen(hwnd uintptr) (int32, int32) {
	pt := tPoint{}
	syscall.SyscallN(tClientToScreen.Addr(), hwnd, uintptr(unsafe.Pointer(&pt)))
	return pt.X, pt.Y
}

func sendClick(hwnd uintptr, x, y int32) {
	lp := uintptr((uint32(y)&0xffff)<<16 | (uint32(x) & 0xffff))
	syscall.SyscallN(tSendMessageW.Addr(), hwnd, 0x201, 1, lp)
	syscall.SyscallN(tSendMessageW.Addr(), hwnd, 0x202, 0, lp)
}

// TestP20ExampleFocusSwitchAndClose demonstrates explicit opt-in, focus switching
// by pointer input and clean close via public APIs on an isolated HWND.
func TestP20ExampleFocusSwitchAndClose(t *testing.T) {
	var flowErr error
	var wRef *host.Window
	err := host.Run(func(a *host.App) error {
		v := newExampleView()
		w, err := a.Open(host.Options{Title: "P20A example focus test", Width: 468, Height: 320}, v)
		if err != nil {
			return err
		}
		wRef = w
		if w.Snapshot() == nil {
			return errors.New("initial draw failed")
		}
		hwnd := findWindowByPlacement(w)
		if hwnd == 0 {
			return errors.New("could not locate example HWND")
		}
		ox, oy := clientOriginScreen(hwnd)

		// Focus status row first via real click, then second button.
		sendClick(hwnd, (v.rStatus.Left+v.rStatus.Right)/2, (v.rStatus.Top+v.rStatus.Bottom)/2)
		snap, ok := w.AccessibilitySnapshot()
		if !ok || len(snap.Nodes) != 3 {
			flowErr = fmt.Errorf("missing semantic snapshot after first click: ok=%v n=%d", ok, len(snap.Nodes))
			w.Close()
			return nil
		}
		for _, n := range snap.Nodes {
			if n.ID == exampleWidgetStatus && !n.Focused {
				flowErr = fmt.Errorf("status row should be focused after click: %+v", n)
			}
			if n.ID == exampleWidgetFirst && n.Focused {
				flowErr = fmt.Errorf("first button must not stay focused")
			}
			if n.ID == exampleWidgetStatus {
				wantL, wantT := v.rStatus.Left+ox, v.rStatus.Top+oy
				if n.ScreenRect.Left != wantL || n.ScreenRect.Top != wantT {
					flowErr = fmt.Errorf("screen rect = (%d,%d), want (%d,%d)", n.ScreenRect.Left, n.ScreenRect.Top, wantL, wantT)
				}
			}
		}
		if flowErr != nil {
			w.Close()
			return nil
		}

		sendClick(hwnd, (v.rFirst.Left+v.rFirst.Right)/2, (v.rFirst.Top+v.rFirst.Bottom)/2)
		snap2, ok := w.AccessibilitySnapshot()
		if !ok {
			flowErr = errors.New("snapshot lost after second focus switch")
			w.Close()
			return nil
		}
		focusSeen := false
		for _, n := range snap2.Nodes {
			if n.ID == exampleWidgetFirst {
				focusSeen = n.Focused
			}
			if n.ID == exampleWidgetStatus && n.Focused {
				flowErr = errors.New("previous node still focused after focus switch")
			}
		}
		if !focusSeen && flowErr == nil {
			flowErr = errors.New("first node did not receive focus")
		}
		// Mutating view's scratch slice after frame must not mutate published snapshot.
		v.nodeScratch[0].Name = "mutated after frame"
		afterMut, ok := w.AccessibilitySnapshot()
		if ok {
			for _, n := range afterMut.Nodes {
				if n.ID == exampleWidgetFirst && n.Name == "mutated after frame" {
					flowErr = errors.New("published snapshot borrowed view node slice")
				}
			}
		}
		w.Close() // programmatic close from UI thread inside test
		return nil
	})
	if err != nil {
		t.Fatalf("host.Run error: %v", err)
	}
	if flowErr != nil {
		t.Fatal(flowErr)
	}
	if wRef == nil {
		t.Fatal("example window never opened")
	}
	if _, ok := wRef.AccessibilitySnapshot(); ok {
		t.Fatal("AccessibilitySnapshot must be invalid after window destroy")
	}
}

type uiaClientResult struct {
	tid             uint32
	hrCoInit        int32
	hrCoCreate      int32
	hrElementFrom   int32
	hrGetName       int32
	hrGetNameProp   int32
	hrIsEnabled     int32
	hrHasFocus      int32
	nameDirect      string
	nameVariant     string
	enabledVT       uint16
	enabledVal      uintptr
	hasFocusVT      uint16
	hasFocusVal     uintptr
	elemReleaseRefs uintptr
	autoReleaseRefs uintptr
	errMsg          string
}

func readBSTR(bstr uintptr) string {
	if bstr == 0 {
		return ""
	}
	n, _, _ := syscall.SyscallN(tSysStringLen.Addr(), bstr)
	count := int(n)
	if count <= 0 {
		return ""
	}
	s := unsafe.Slice(rawAt[uint16](bstr), count)
	cp := make([]uint16, count)
	copy(cp, s)
	return string(utf16.Decode(cp))
}

func getPropScalar(elem uintptr, prop int32) (uint16, uintptr, int32) {
	var v tVariant
	r := syscallN(vtMethod(elem, 10), elem, uintptr(prop), uintptr(unsafe.Pointer(&v)))
	vt, val := v.VT, v.Val[0]
	syscall.SyscallN(tVariantClear.Addr(), uintptr(unsafe.Pointer(&v)))
	return vt, val, int32(uint32(r))
}

func runSystemUIAClient(hwnd uintptr, out chan<- uiaClientResult) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	res := uiaClientResult{}
	tid, _, _ := syscall.SyscallN(tGetCurrentThreadID.Addr())
	res.tid = uint32(tid)

	// MTA on dedicated COM thread (UIA recommended threading model for background callers).
	rco, _, _ := syscall.SyscallN(tCoInitializeEx.Addr(), 0, 0)
	res.hrCoInit = int32(uint32(rco))
	shouldUninit := res.hrCoInit >= 0
	defer func() {
		if shouldUninit {
			syscall.SyscallN(tCoUninitialize.Addr())
		}
	}()

	clsid := tGUID{D1: 0xFF48DBA4, D2: 0x60EF, D3: 0x4201, D4: [8]byte{0xAA, 0x87, 0x54, 0x10, 0x3E, 0xEF, 0x59, 0x4E}}
	iid := tGUID{D1: 0x30CBE57D, D2: 0xD9D0, D3: 0x452A, D4: [8]byte{0xAB, 0x13, 0x7A, 0xC5, 0xAC, 0x48, 0x25, 0xEE}}
	var auto uintptr
	rc, _, _ := syscall.SyscallN(tCoCreateInstance.Addr(),
		uintptr(unsafe.Pointer(&clsid)), 0, 1,
		uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&auto)))
	res.hrCoCreate = int32(uint32(rc))
	if res.hrCoCreate < 0 || auto == 0 {
		res.errMsg = fmt.Sprintf("CoCreateInstance CUIAutomation failed hr=0x%08X", uint32(res.hrCoCreate))
		out <- res
		return
	}
	defer func() {
		res.autoReleaseRefs = syscallN(vtMethod(auto, 2), auto)
		out <- res
	}()

	var elem uintptr
	// IUIAutomation::ElementFromHandle = vtable index 6.
	hrEF := syscallN(vtMethod(auto, 6), auto, hwnd, uintptr(unsafe.Pointer(&elem)))
	res.hrElementFrom = int32(uint32(hrEF))
	if res.hrElementFrom < 0 || elem == 0 {
		res.errMsg = fmt.Sprintf("IUIAutomation::ElementFromHandle failed hr=0x%08X", uint32(res.hrElementFrom))
		return
	}
	defer func() {
		res.elemReleaseRefs = syscallN(vtMethod(elem, 2), elem)
	}()

	// get_CurrentName = vtable index 23 -> BSTR (must SysFreeString).
	var bstr uintptr
	rName := syscallN(vtMethod(elem, 23), elem, uintptr(unsafe.Pointer(&bstr)))
	res.hrGetName = int32(uint32(rName))
	if res.hrGetName >= 0 {
		res.nameDirect = readBSTR(bstr)
	}
	syscall.SyscallN(tSysFreeString.Addr(), bstr)

	// GetCurrentPropertyValue = vtable index 10 (VARIANT + VariantClear).
	res.nameVariant, res.hrGetNameProp = getNamePropertyString(elem, 30005)

	res.enabledVT, res.enabledVal, res.hrIsEnabled = getPropScalar(elem, 30010)
	res.hasFocusVT, res.hasFocusVal, res.hrHasFocus = getPropScalar(elem, 30008)
}

func getNamePropertyString(elem uintptr, prop int32) (string, int32) {
	var v tVariant
	r := syscallN(vtMethod(elem, 10), elem, uintptr(prop), uintptr(unsafe.Pointer(&v)))
	vt := v.VT
	var s string
	if vt == 8 && v.Val[0] != 0 {
		s = readBSTR(v.Val[0])
	}
	syscall.SyscallN(tVariantClear.Addr(), uintptr(unsafe.Pointer(&v)))
	return s, int32(uint32(r))
}

// TestP20ExampleSystemUIAClientReadsRootName queries the isolated example HWND
// through the real Windows UIA COM client from a separate thread with bounded wait.
func TestP20ExampleSystemUIAClientReadsRootName(t *testing.T) {
	var res uiaClientResult
	var gotRes bool
	var flowErr error
	var uiTID uint32

	err := host.Run(func(a *host.App) error {
		v := newExampleView()
		w, err := a.Open(host.Options{Title: "P20A UIA client host", Width: 468, Height: 320}, v)
		if err != nil {
			return err
		}
		tid, _, _ := syscall.SyscallN(tGetCurrentThreadID.Addr())
		uiTID = uint32(tid)
		if w.Snapshot() == nil {
			return errors.New("initial example frame failed")
		}
		hwnd := findWindowByPlacement(w)
		if hwnd == 0 {
			return errors.New("example HWND not found")
		}

		resCh := make(chan uiaClientResult, 1)
		go runSystemUIAClient(hwnd, resCh)

		deadline := time.Now().Add(12 * time.Second)
		var poll func()
		poll = func() {
			select {
			case r := <-resCh:
				res, gotRes = r, true
				w.Close()
				return
			default:
			}
			if time.Now().After(deadline) {
				flowErr = errors.New("timed out (12s) waiting for cross-thread UIA client result")
				w.Close()
				return
			}
			time.AfterFunc(20*time.Millisecond, func() {
				_ = w.Post(poll)
			})
		}
		_ = w.Post(poll)
		return nil
	})
	if err != nil {
		t.Fatalf("host.Run failed: %v", err)
	}
	if flowErr != nil {
		t.Fatal(flowErr)
	}
	if !gotRes {
		t.Fatal("no UIA client result received")
	}
	t.Logf("UIA system client cross-thread result: uiTID=%d clientTID=%d hrCoInit=0x%08X hrCoCreate=0x%08X hrElementFrom=0x%08X hrName=0x%08X hrNameProp=0x%08X elemReleaseRefs=%d autoReleaseRefs=%d name=%q variantName=%q",
		uiTID, res.tid, uint32(res.hrCoInit), uint32(res.hrCoCreate), uint32(res.hrElementFrom), uint32(res.hrGetName), uint32(res.hrGetNameProp), res.elemReleaseRefs, res.autoReleaseRefs, res.nameDirect, res.nameVariant)

	if res.tid == uiTID {
		t.Fatal("system UIA client ran on UI thread instead of separate COM thread")
	}
	// COM client cleanup guaranteed by defer in runSystemUIAClient; check COM init HRESULT notes.
	if res.hrCoInit < 0 {
		t.Fatalf("client CoInitializeEx failed hr=0x%08X (%s)", uint32(res.hrCoInit), res.errMsg)
	}
	if res.errMsg != "" || res.hrElementFrom < 0 {
		t.Fatalf("system UIA client unavailable for isolated example HWND: %s (hrCoCreate=0x%08X hrElementFrom=0x%08X) — item remains unverified on system client",
			res.errMsg, uint32(res.hrCoCreate), uint32(res.hrElementFrom))
	}
	if res.hrGetName < 0 || res.hrGetNameProp < 0 {
		t.Fatalf("reading root name via system client failed: hrGetName=0x%08X hrGetNameProp=0x%08X",
			uint32(res.hrGetName), uint32(res.hrGetNameProp))
	}
	if res.nameDirect != exampleWindowName || res.nameVariant != exampleWindowName {
		t.Fatalf("system UIA client root name mismatch: direct=%q variant=%q want=%q",
			res.nameDirect, res.nameVariant, exampleWindowName)
	}
	if res.hrIsEnabled >= 0 {
		if res.enabledVT != 11 { // VT_BOOL
			t.Fatalf("IsEnabled variant type = %d, want VT_BOOL(11)", res.enabledVT)
		}
	}
	if res.hrHasFocus >= 0 && res.hasFocusVT != 11 {
		t.Fatalf("HasKeyboardFocus variant type = %d, want VT_BOOL(11)", res.hasFocusVT)
	}
}
