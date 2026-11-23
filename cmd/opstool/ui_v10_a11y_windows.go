package main

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The experiment exposes the application's window element. Its HWND-backed host
// provider continues to handle standard window properties and native children.
const (
	wmGetObject     = 0x003D
	uiaRootObjectID = -25

	uiaSOK                 = 0
	uiaENoInterface        = 0x80004002
	uiaEPointer            = 0x80004003
	uiaEOutOfMemory        = 0x8007000E
	uiaEElementUnavailable = 0x80040201

	uiaServerSideProvider = 2
	uiaNameProperty       = 30005
	uiaControlType        = 30003
	uiaHelpTextProperty   = 30013
	uiaWindowControl      = 50032

	variantI4   = 3
	variantBSTR = 8

	uiaWindowHelp = "OpsTool 窗口辅助功能（实验）"
)

var (
	uiaCore                  = windows.NewLazySystemDLL("UIAutomationCore.dll")
	uiaReturnProvider        = uiaCore.NewProc("UiaReturnRawElementProvider")
	uiaHostProvider          = uiaCore.NewProc("UiaHostProviderFromHwnd")
	uiaDisconnectProvider    = uiaCore.NewProc("UiaDisconnectProvider")
	uiaSysAllocStringLen     = windows.NewLazySystemDLL("oleaut32.dll").NewProc("SysAllocStringLen")
	uiaCOM                   = windows.NewLazySystemDLL("ole32.dll")
	uiaCoInitialize          = uiaCOM.NewProc("CoInitializeEx")
	uiaCoUninitialize        = uiaCOM.NewProc("CoUninitialize")
	uiaUnknownIID            = windows.GUID{Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	uiaRawElementProviderIID = windows.GUID{Data1: 0xD6DD68D1, Data2: 0x86FD, Data3: 0x4332, Data4: [8]byte{0x86, 0x66, 0x9A, 0xBE, 0xDE, 0xA2, 0xD2, 0x4C}}
	uiaRootPins              sync.Map // *uiaWindowProvider -> *runtime.Pinner, until the final COM Release
	uiaInitRootVTable        sync.Once
	uiaRootVTable            [7]uintptr
)

// This is the native IRawElementProviderSimple layout. The first field is its
// vtable address. The callbacks only read atomic lifetime data, never the UI.
type uiaWindowProvider struct {
	vtable *[7]uintptr
	refs   atomic.Int32
	hwnd   atomic.Uintptr
}

// VARIANT starts with a type tag and three reserved words. The union is large
// enough for two pointers (the BRECORD member) on both Windows architectures.
type uiaVariant struct {
	kind     uint16
	reserved [3]uint16
	value    [2]uintptr
}

func startUIAApartment() bool {
	if !providerAvailable() {
		return false
	}
	result, _, _ := uiaCoInitialize.Call(0, 2) // COINIT_APARTMENTTHREADED
	return int32(result) >= 0
}

func providerAvailable() bool {
	return uiaReturnProvider.Find() == nil && uiaHostProvider.Find() == nil && uiaSysAllocStringLen.Find() == nil
}

func (d *nativeWindow) providerShouldActivate() bool {
	return d != nil && d.uiaExperimental && providerAvailable()
}

func (d *nativeWindow) handleGetObject(lParam uintptr) bool {
	// WM_GETOBJECT defines lParam as a signed 32-bit object ID. OBJID_CLIENT
	// belongs to MSAA and remains handled by the system.
	return int32(lParam) == uiaRootObjectID && d.providerShouldActivate()
}

func (d *nativeWindow) returnUIARoot(hwnd, wParam, lParam uintptr) uintptr {
	if !d.handleGetObject(lParam) {
		return 0
	}
	if d.uiaRoot == nil {
		d.uiaRoot = newUIARoot(hwnd)
	}
	result, _, _ := uiaReturnProvider.Call(hwnd, wParam, lParam, uintptr(unsafe.Pointer(d.uiaRoot)))
	return result
}

func (d *nativeWindow) closeUIARoot() {
	root := d.uiaRoot
	if root == nil {
		return
	}
	d.uiaRoot = nil
	hwnd := root.hwnd.Swap(0)
	if uiaDisconnectProvider.Find() == nil {
		uiaDisconnectProvider.Call(uintptr(unsafe.Pointer(root)))
	}
	uiaReturnProvider.Call(hwnd, 0, 0, 0)
	uiaRelease(root)
}

func newUIARoot(hwnd uintptr) *uiaWindowProvider {
	uiaInitRootVTable.Do(func() {
		uiaRootVTable = [7]uintptr{
			syscall.NewCallback(uiaQueryInterface),
			syscall.NewCallback(uiaAddRef),
			syscall.NewCallback(uiaRelease),
			syscall.NewCallback(uiaGetOptions),
			syscall.NewCallback(uiaGetPattern),
			syscall.NewCallback(uiaGetProperty),
			syscall.NewCallback(uiaGetHost),
		}
	})
	root := &uiaWindowProvider{vtable: &uiaRootVTable}
	root.hwnd.Store(hwnd)
	root.refs.Store(1) // The window's reference.
	pin := new(runtime.Pinner)
	pin.Pin(root)
	uiaRootPins.Store(root, pin)
	return root
}

func uiaQueryInterface(root *uiaWindowProvider, iid *windows.GUID, out **uiaWindowProvider) uintptr {
	if iid == nil || out == nil {
		return uiaEPointer
	}
	*out = nil
	if *iid != uiaUnknownIID && *iid != uiaRawElementProviderIID {
		return uiaENoInterface
	}
	uiaAddRef(root)
	*out = root
	return uiaSOK
}

func uiaAddRef(root *uiaWindowProvider) uintptr {
	return uintptr(root.refs.Add(1))
}

func uiaRelease(root *uiaWindowProvider) uintptr {
	refs := root.refs.Add(-1)
	if refs == 0 {
		pin, _ := uiaRootPins.LoadAndDelete(root)
		pin.(*runtime.Pinner).Unpin()
	}
	return uintptr(refs)
}

func uiaGetOptions(_ *uiaWindowProvider, out *int32) uintptr {
	if out == nil {
		return uiaEPointer
	}
	*out = uiaServerSideProvider
	return uiaSOK
}

func uiaGetPattern(root *uiaWindowProvider, _ int32, out *uintptr) uintptr {
	if out == nil {
		return uiaEPointer
	}
	*out = 0
	if root.hwnd.Load() == 0 {
		return uiaEElementUnavailable
	}
	return uiaSOK
}

func uiaGetProperty(root *uiaWindowProvider, property int32, out *uiaVariant) uintptr {
	if out == nil {
		return uiaEPointer
	}
	*out = uiaVariant{}
	if root.hwnd.Load() == 0 {
		return uiaEElementUnavailable
	}
	switch property {
	case uiaControlType:
		out.kind = variantI4
		out.value[0] = uiaWindowControl
	case uiaNameProperty:
		return uiaTextProperty(out, a11yWindowName)
	case uiaHelpTextProperty:
		return uiaTextProperty(out, uiaWindowHelp)
	}
	return uiaSOK
}

func uiaTextProperty(out *uiaVariant, text string) uintptr {
	value, _ := windows.UTF16FromString(text)
	bstr, _, _ := uiaSysAllocStringLen.Call(uintptr(unsafe.Pointer(&value[0])), uintptr(len(value)-1))
	runtime.KeepAlive(value)
	if bstr == 0 {
		return uiaEOutOfMemory
	}
	out.kind = variantBSTR
	out.value[0] = bstr
	return uiaSOK
}

func uiaGetHost(root *uiaWindowProvider, out *uintptr) uintptr {
	if out == nil {
		return uiaEPointer
	}
	*out = 0
	hwnd := root.hwnd.Load()
	if hwnd == 0 {
		return uiaEElementUnavailable
	}
	result, _, _ := uiaHostProvider.Call(hwnd, uintptr(unsafe.Pointer(out)))
	return result
}
