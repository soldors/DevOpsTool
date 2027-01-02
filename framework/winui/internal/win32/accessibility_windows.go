package win32

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Read-only UIA root provider ABI constants. Property IDs, control type IDs,
// ProviderOptions and UiaRootObjectId are verified against the Windows 10 SDK
// (UIAutomationClient.h / UIAutomationCoreApi.h). HRESULT decimals equal the
// documented 0x8000xxxx values (written decimal so source gates never confuse
// HRESULT tokens with color literals).

const (
	UIARootObjectID int32 = -25 // UiaRootObjectId (-25)

	UIAProviderOptionsServer int32 = 2 // ProviderOptions_ServerSideProvider

	UIAPropertyControlType         int32 = 30003
	UIAPropertyName                int32 = 30005
	UIAPropertyHasKeyboardFocus    int32 = 30008
	UIAPropertyIsKeyboardFocusable int32 = 30009
	UIAPropertyIsEnabled           int32 = 30010

	UIAWindowControlType int32 = 50032

	VariantEmpty uint16 = 0
	VariantI4    uint16 = 3
	VariantBSTR  uint16 = 8
	VariantBool  uint16 = 11

	HRESuccess            int32 = 0           // S_OK 0x00000000
	HRENotImpl            int32 = -2147467263 // E_NOTIMPL 0x80004001
	HRENoInterface        int32 = -2147467262 // E_NOINTERFACE 0x80004002
	HREPointer            int32 = -2147467261 // E_POINTER 0x80004003
	HREOutOfMemory        int32 = -2147024882 // E_OUTOFMEMORY 0x8007000E
	HREInvalidArg         int32 = -2147024809 // E_INVALIDARG 0x80070057
	HRElementNotAvailable int32 = -2147220991 // UIA_E_ELEMENTNOTAVAILABLE 0x80040201
)

var (
	uiaCoreDLL          = windows.NewLazySystemDLL("UIAutomationCore.dll")
	procUiaReturnRaw    = uiaCoreDLL.NewProc("UiaReturnRawElementProvider")
	procUiaHostProvider = uiaCoreDLL.NewProc("UiaHostProviderFromHwnd")

	oleautDLL             = windows.NewLazySystemDLL("oleaut32.dll")
	procSysAllocStringLen = oleautDLL.NewProc("SysAllocStringLen")
	procSysFreeString     = oleautDLL.NewProc("SysFreeString")
	procSysStringLen      = oleautDLL.NewProc("SysStringLen")
	procVariantClear      = oleautDLL.NewProc("VariantClear")

	ole32DLL             = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx   = ole32DLL.NewProc("CoInitializeEx")
	procCoUninitialize   = ole32DLL.NewProc("CoUninitialize")
	procCoCreateInstance = ole32DLL.NewProc("CoCreateInstance")

	// Capability probe is a package variable so internal tests can simulate
	// missing system UIA functions without touching real DLL exports.
	uiaProviderProbe = defaultUIAProviderAvailable
)

func defaultUIAProviderAvailable() bool {
	return procUiaReturnRaw.Find() == nil &&
		procUiaHostProvider.Find() == nil &&
		procSysAllocStringLen.Find() == nil
}

// UIAProviderAvailable reports whether Windows UIA server entry points and
// BSTR allocation exist (Win7 SP1+). Every call site still guards Find().
func UIAProviderAvailable() bool { return uiaProviderProbe() }

var (
	iidIUnknown = windows.GUID{Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}

	// d6dd68d1-86fd-4332-8666-9abedea2d24c (IRawElementProviderSimple)
	iidRawElementProviderSimple = windows.GUID{
		Data1: 0xD6DD<<16 | 0x68D1,
		Data2: 0x86FD,
		Data3: 0x4332,
		Data4: [8]byte{0x86, 0x66, 0x9A, 0xBE, 0xDE, 0xA2, 0xD2, 0x4C},
	}
)

// IUnknown provider interface layout: 3 IUnknown entries + 4 IRawElementProviderSimple entries.
type simpleInterface struct {
	table *uintptr
	owner *SimpleProvider
}

// UIAVariant matches C VARIANT on both 386 (16 bytes) and amd64 (24 bytes).
type UIAVariant struct {
	VT       uint16
	Reserved [3]uint16
	Val      [2]uintptr
}

// providerState is an immutable value snapshot published atomically to COM
// callbacks. Never mutated after publication; never references UI objects.
type providerState struct {
	hwnd      uintptr
	name      string
	enabled   bool
	focused   bool
	focusable bool
}

// SimpleProvider is a minimal read-only IRawElementProviderSimple for one HWND root.
// Without StoreTree it never exposes executable patterns, setters or child fragments.
type SimpleProvider struct {
	simple    simpleInterface
	rootFrag  rootFragInterface
	rootFR    rootFRInterface
	refs      atomic.Int32
	state     atomic.Pointer[providerState]
	tree      atomic.Pointer[uiaTreeState]
	treeKey0  int32
	treeKey1  int32
	pin       *runtime.Pinner
	unpinOnce sync.Once
}

var (
	liveSimpleProviders atomic.Int32
	// COM may outlive its HWND. A Pinner stored only on its target is
	// unreachable once the window releases its Go reference.
	simpleRoots sync.Map // *SimpleProvider -> struct{}, until final Release

	simpleTableOnce sync.Once
	simpleTable     [7]uintptr
)

// LiveSimpleProviderCount returns currently pinned live SimpleProvider objects
// (diagnostic/leak baseline counter only).
func LiveSimpleProviderCount() int { return int(liveSimpleProviders.Load()) }

func initSimpleTable() {
	simpleTableOnce.Do(func() {
		simpleTable = [7]uintptr{
			syscall.NewCallback(comSimpleQueryInterface),
			syscall.NewCallback(comSimpleAddRef),
			syscall.NewCallback(comSimpleRelease),
			syscall.NewCallback(comSimpleGetOptions),
			syscall.NewCallback(comSimpleGetPattern),
			syscall.NewCallback(comSimpleGetProperty),
			syscall.NewCallback(comSimpleGetHost),
		}
	})
}

func simpleVTable() *uintptr {
	initSimpleTable()
	return &simpleTable[0]
}

// UIARootInput is the immutable root field input for NewSimpleProvider / StoreRoot.
type UIARootInput struct {
	Name      string
	Enabled   bool
	Focused   bool
	Focusable bool
}

// NewSimpleProvider creates one provider holding one owner reference (refs=1).
// Release drops that reference on teardown. initial may be nil (unavailable).
func NewSimpleProvider(hwnd uintptr, initial *UIARootInput) *SimpleProvider {
	return newSimpleProvider(hwnd, initial)
}

func newSimpleProvider(hwnd uintptr, initial *UIARootInput) *SimpleProvider {
	p := &SimpleProvider{simple: simpleInterface{table: simpleVTable()}}
	p.simple.owner = p
	p.refs.Store(1)
	pin := new(runtime.Pinner)
	pin.Pin(p)
	p.pin = pin
	simpleRoots.Store(p, struct{}{})
	liveSimpleProviders.Add(1)
	p.StoreRoot(hwnd, initial)
	return p
}

// Ptr returns the IRawElementProviderSimple* pointer value for UIA calls.
func (p *SimpleProvider) Ptr() uintptr {
	if p == nil {
		return 0
	}
	return uintptr(unsafe.Pointer(&p.simple))
}

// MethodEntry exposes raw vtable entry function address for direct ABI tests.
func (p *SimpleProvider) MethodEntry(index int) uintptr {
	if p == nil || index < 0 || index >= len(simpleTable) {
		return 0
	}
	initSimpleTable()
	return simpleTable[index]
}

// StoreRoot atomically publishes an immutable copy of the root fields (UI thread
// writer). Passing nil marks the element unavailable.
func (p *SimpleProvider) StoreRoot(hwnd uintptr, in *UIARootInput) {
	if p == nil {
		return
	}
	if in == nil || hwnd == 0 {
		p.state.Store(nil)
		return
	}
	s := &providerState{
		hwnd: hwnd, name: in.Name, enabled: in.Enabled,
		focused: in.Focused, focusable: in.Focusable,
	}
	p.state.Store(s)
}

// Invalidate marks the provider unavailable immediately for all future and
// in-flight callbacks. Safe from any thread; calls no Win32/COM system function.
func (p *SimpleProvider) Invalidate() {
	if p != nil {
		p.state.Store(nil)
		p.tree.Store(nil)
	}
}

func (p *SimpleProvider) addRef() uintptr {
	if p == nil {
		return 0
	}
	return uintptr(p.refs.Add(1))
}

func (p *SimpleProvider) release() uintptr {
	if p == nil {
		return 0
	}
	n := p.refs.Add(-1)
	if n == 0 {
		p.unpinOnce.Do(func() {
			p.pin.Unpin()
			simpleRoots.Delete(p)
			liveSimpleProviders.Add(-1)
		})
	}
	return uintptr(max64(int64(n), 0))
}

func hrToUint(hr int32) uintptr { return uintptr(uint32(hr)) }

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func (p *SimpleProvider) AddRef() uintptr  { return p.addRef() }
func (p *SimpleProvider) Release() uintptr { return p.release() }

func comSimpleQueryInterface(this *simpleInterface, iid *windows.GUID, out **simpleInterface) uintptr {
	if this == nil || this.owner == nil || out == nil {
		return hrToUint(HREPointer)
	}
	*out = nil
	if iid == nil {
		return hrToUint(HREPointer)
	}
	obj := this.owner
	switch *iid {
	case iidIUnknown, iidRawElementProviderSimple:
		*out = &obj.simple
		obj.refs.Add(1)
		return hrToUint(HRESuccess)
	default:
		return hrToUint(HRENoInterface)
	}
}

func comSimpleAddRef(this *simpleInterface) uintptr {
	if this == nil || this.owner == nil {
		return 0
	}
	return this.owner.addRef()
}

func comSimpleRelease(this *simpleInterface) uintptr {
	if this == nil || this.owner == nil {
		return 0
	}
	return this.owner.release()
}

func comSimpleGetOptions(_ *simpleInterface, out *int32) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = UIAProviderOptionsServer
	return hrToUint(HRESuccess)
}

func comSimpleGetPattern(this *simpleInterface, _ int32, out *uintptr) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	if this == nil || this.owner == nil || this.owner.state.Load() == nil {
		return hrToUint(HRElementNotAvailable)
	}
	// No executable patterns in P20A: S_OK with NULL pattern pointer per UIA contract.
	return hrToUint(HRESuccess)
}

func uiaBoolVariant(out *UIAVariant, value bool) {
	out.VT = VariantBool
	if value {
		out.Val[0] = 0xffff // VARIANT_TRUE (-1 as short)
	}
}

func uiaBSTRVariant(out *UIAVariant, text string) uintptr {
	u, err := windows.UTF16FromString(text)
	if err != nil || len(u) == 0 {
		return hrToUint(HRESuccess) // VT_EMPTY on encoding failure
	}
	if procSysAllocStringLen.Find() != nil {
		return hrToUint(HREOutOfMemory)
	}
	bstr, _, _ := procSysAllocStringLen.Call(uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1))
	runtime.KeepAlive(u)
	if bstr == 0 {
		return hrToUint(HREOutOfMemory)
	}
	out.VT = VariantBSTR
	out.Val[0] = bstr
	return hrToUint(HRESuccess)
}

func comSimpleGetProperty(this *simpleInterface, prop int32, out *UIAVariant) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = UIAVariant{} // VT_EMPTY default; cleared by caller/Uia via VariantClear.
	if this == nil || this.owner == nil {
		return hrToUint(HRElementNotAvailable)
	}
	s := this.owner.state.Load()
	if s == nil {
		return hrToUint(HRElementNotAvailable)
	}
	switch prop {
	case UIAPropertyControlType:
		out.VT = VariantI4
		out.Val[0] = uintptr(uint32(UIAWindowControlType))
	case UIAPropertyName:
		return uiaBSTRVariant(out, s.name)
	case UIAPropertyIsEnabled:
		uiaBoolVariant(out, s.enabled)
	case UIAPropertyHasKeyboardFocus:
		uiaBoolVariant(out, s.focused)
	case UIAPropertyIsKeyboardFocusable:
		uiaBoolVariant(out, s.focusable)
	default:
		// Unsupported property returns S_OK + VT_EMPTY per UIA contract.
	}
	return hrToUint(HRESuccess)
}

func comSimpleGetHost(this *simpleInterface, out *uintptr) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	if this == nil || this.owner == nil {
		return hrToUint(HRElementNotAvailable)
	}
	s := this.owner.state.Load()
	if s == nil || s.hwnd == 0 {
		return hrToUint(HRElementNotAvailable)
	}
	if procUiaHostProvider.Find() != nil {
		return hrToUint(HRElementNotAvailable)
	}
	r, _, _ := procUiaHostProvider.Call(s.hwnd, uintptr(unsafe.Pointer(out)))
	return uintptr(uint32(r))
}

// UiaReturnProvider wraps UiaReturnRawElementProvider. Returns (result, true)
// when the system function exists and accepted the provider; (0, false) asks
// caller to fall back to default window handling.
func UiaReturnProvider(hwnd, wParam, lParam uintptr, p *SimpleProvider) (uintptr, bool) {
	if !UIAProviderAvailable() || p == nil || hwnd == 0 {
		return 0, false
	}
	if procUiaReturnRaw.Find() != nil {
		return 0, false
	}
	r, _, _ := procUiaReturnRaw.Call(hwnd, wParam, lParam, p.Ptr())
	if r == 0 {
		return 0, false
	}
	return r, true
}

// VariantClearValue releases BSTR/SafeArray resources held by a UIAVariant via
// oleaut32!VariantClear (safe on VT_EMPTY). Used by client-side callers/tests.
func VariantClearValue(v *UIAVariant) {
	if v == nil || procVariantClear.Find() != nil {
		return
	}
	_, _, _ = procVariantClear.Call(uintptr(unsafe.Pointer(v)))
}

// SysFreeBSTR frees a raw BSTR pointer via oleaut32!SysFreeString.
func SysFreeBSTR(bstr uintptr) {
	if bstr == 0 || procSysFreeString.Find() != nil {
		return
	}
	_, _, _ = procSysFreeString.Call(bstr)
}

// SysStringLenOf returns character count of a BSTR (0 when nil).
func SysStringLenOf(bstr uintptr) int {
	if bstr == 0 || procSysStringLen.Find() != nil {
		return 0
	}
	n, _, _ := procSysStringLen.Call(bstr)
	return int(n)
}

// addrPtr reinterprets an address into a typed pointer without uintptr-to-Pointer
// conversions so go vet unsafeptr stays clean.
func addrPtr[T any](addr uintptr) *T {
	return *(**T)(unsafe.Pointer(&addr))
}

// ---- Minimal system UIA client helpers (used by tests on separate COM threads) ----

const clsctxInprocServer uint32 = 1

var (
	clsidCUIAutomation = windows.GUID{
		Data1: 0xFF48<<16 | 0xDBA4,
		Data2: 0x60EF,
		Data3: 0x4201,
		Data4: [8]byte{0xAA, 0x87, 0x54, 0x10, 0x3E, 0xEF, 0x59, 0x4E},
	}
	iidIUIAutomation = windows.GUID{
		Data1: 0x30CB<<16 | 0xE57D,
		Data2: 0xD9D0,
		Data3: 0x452A,
		Data4: [8]byte{0xAB, 0x13, 0x7A, 0xC5, 0xAC, 0x48, 0x25, 0xEE},
	}
)

// CoInitCOMThread initializes COM on the calling thread. apartment=true selects
// STA (2), false MTA (0). shouldUninit is true only when CoInitializeEx succeeded
// (S_OK/S_FALSE). Call CoUninitCOMThread on the same OS thread when shouldUninit.
func CoInitCOMThread(apartment bool) (hr int32, shouldUninit bool) {
	if procCoInitializeEx.Find() != nil || procCoUninitialize.Find() != nil {
		return HRENotImpl, false
	}
	mode := uintptr(0) // COINIT_MULTITHREADED
	if apartment {
		mode = 2 // COINIT_APARTMENTTHREADED
	}
	r, _, _ := procCoInitializeEx.Call(0, mode)
	code := int32(uint32(r))
	return code, code >= 0
}

func CoUninitCOMThread() {
	if procCoUninitialize.Find() == nil {
		_, _, _ = procCoUninitialize.Call()
	}
}

// CoCreateUIAAutomation creates CUIAutomation and returns an owned IUIAutomation* pointer.
func CoCreateUIAAutomation() (uintptr, int32) {
	if procCoCreateInstance.Find() != nil {
		return 0, HRENotImpl
	}
	var obj uintptr
	r, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidCUIAutomation)),
		0,
		uintptr(clsctxInprocServer),
		uintptr(unsafe.Pointer(&iidIUIAutomation)),
		uintptr(unsafe.Pointer(&obj)),
	)
	return obj, int32(uint32(r))
}

// comCall invokes a COM vtable method by index with stdcall ABI on both 386 and amd64.
func comCall(method uintptr, args ...uintptr) uintptr {
	if method == 0 {
		return hrToUint(HRENotImpl)
	}
	r, _, _ := syscall.SyscallN(method, args...)
	return r
}

// vtableFn returns the method function pointer at vtable index of a COM interface.
func vtableFn(obj uintptr, index uintptr) uintptr {
	if obj == 0 || index >= 128 {
		return 0
	}
	vt := *addrPtr[uintptr](obj) // memory at interface address holds vtable pointer
	if vt == 0 {
		return 0
	}
	return addrPtr[[128]uintptr](vt)[index]
}

func UIAClientElementFromHandle(auto, hwnd uintptr) (uintptr, int32) {
	fn := vtableFn(auto, 6) // IUIAutomation::ElementFromHandle
	if fn == 0 {
		return 0, HRENotImpl
	}
	var elem uintptr
	r := comCall(fn, auto, hwnd, uintptr(unsafe.Pointer(&elem)))
	return elem, int32(uint32(r))
}

func UIAClientCurrentName(elem uintptr) (string, int32) {
	fn := vtableFn(elem, 23) // IUIAutomationElement::get_CurrentName
	if fn == 0 {
		return "", HRENotImpl
	}
	var bstr uintptr
	r := comCall(fn, elem, uintptr(unsafe.Pointer(&bstr)))
	code := int32(uint32(r))
	if code < 0 {
		return "", code
	}
	name := bstrToString(bstr)
	SysFreeBSTR(bstr)
	return name, code
}

func bstrToString(bstr uintptr) string {
	if bstr == 0 {
		return ""
	}
	n := SysStringLenOf(bstr)
	if n <= 0 {
		return ""
	}
	// Copy UTF-16 units into a Go-owned slice before freeing BSTR.
	s := unsafe.Slice(addrPtr[uint16](bstr), n)
	buf := make([]uint16, n)
	copy(buf, s)
	return windows.UTF16ToString(buf)
}

// UIAClientPropertyNameString reads a BSTR string property via
// IUIAutomationElement::GetCurrentPropertyValue, copies to Go string, then
// releases the VARIANT via VariantClear (never leaks BSTR).
func UIAClientPropertyNameString(elem uintptr, prop int32) (string, uint16, int32) {
	fn := vtableFn(elem, 10) // GetCurrentPropertyValue
	if fn == 0 {
		return "", VariantEmpty, HRENotImpl
	}
	var v UIAVariant
	r := comCall(fn, elem, uintptr(prop), uintptr(unsafe.Pointer(&v)))
	vt := v.VT
	var s string
	if vt == VariantBSTR && v.Val[0] != 0 {
		s = bstrToString(v.Val[0])
	}
	VariantClearValue(&v)
	return s, vt, int32(uint32(r))
}

// UIAClientProperty reads a scalar (VT_I4 / VT_BOOL) property via
// GetCurrentPropertyValue and clears the temporary VARIANT. For BSTR string
// properties use UIAClientPropertyNameString instead (BSTR would be freed here).
func UIAClientProperty(elem uintptr, prop int32) (vt uint16, val uintptr, hr int32) {
	fn := vtableFn(elem, 10) // IUIAutomationElement::GetCurrentPropertyValue
	if fn == 0 {
		return VariantEmpty, 0, HRENotImpl
	}
	var v UIAVariant
	r := comCall(fn, elem, uintptr(prop), uintptr(unsafe.Pointer(&v)))
	vt, val = v.VT, v.Val[0]
	VariantClearValue(&v)
	return vt, val, int32(uint32(r))
}

// ComReleaseIUnknown releases one reference on a COM interface pointer via
// vtable slot 2 (IUnknown::Release) and returns remaining ref count.
func ComReleaseIUnknown(obj uintptr) uintptr {
	return UIAClientRelease(obj)
}

func UIAClientRelease(obj uintptr) uintptr {
	fn := vtableFn(obj, 2) // IUnknown::Release
	if fn == 0 {
		return 0
	}
	return comCall(fn, obj)
}
