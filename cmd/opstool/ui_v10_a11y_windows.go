package main

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmGetObject     = 0x003D
	uiaRootObjectID = -25

	uiaSOK                 = 0
	uiaENoInterface        = 0x80004002
	uiaEPointer            = 0x80004003
	uiaEOutOfMemory        = 0x8007000E
	uiaEElementUnavailable = 0x80040201
	uiaEElementNotEnabled  = 0x80040200

	uiaServerSideProvider  = 2
	uiaControlType         = 30003
	uiaNameProperty        = 30005
	uiaHasKeyboardFocus    = 30008
	uiaIsKeyboardFocusable = 30009
	uiaIsEnabled           = 30010
	uiaHelpTextProperty    = 30013
	uiaIsControlElement    = 30016
	uiaIsContentElement    = 30017
	uiaIsOffscreen         = 30022
	uiaWindowControl       = 50032

	variantI4   = 3
	variantBSTR = 8
	variantBool = 11

	uiaWindowHelp = "OpsTool 窗口辅助功能（实验）"
)

var (
	uiaCore                  = windows.NewLazySystemDLL("UIAutomationCore.dll")
	uiaReturnProvider        = uiaCore.NewProc("UiaReturnRawElementProvider")
	uiaHostProvider          = uiaCore.NewProc("UiaHostProviderFromHwnd")
	uiaDisconnectProvider    = uiaCore.NewProc("UiaDisconnectProvider")
	uiaOleAutomation         = windows.NewLazySystemDLL("oleaut32.dll")
	uiaSysAllocStringLen     = uiaOleAutomation.NewProc("SysAllocStringLen")
	uiaCOM                   = windows.NewLazySystemDLL("ole32.dll")
	uiaCoInitialize          = uiaCOM.NewProc("CoInitializeEx")
	uiaCoUninitialize        = uiaCOM.NewProc("CoUninitialize")
	uiaUnknownIID            = windows.GUID{Data4: [8]byte{0xC0, 0, 0, 0, 0, 0, 0, 0x46}}
	uiaRawElementProviderIID = windows.GUID{Data1: 0xD6DD68D1, Data2: 0x86FD, Data3: 0x4332, Data4: [8]byte{0x86, 0x66, 0x9A, 0xBE, 0xDE, 0xA2, 0xD2, 0x4C}}
	uiaPins                  sync.Map // *uiaWindowProvider -> *runtime.Pinner, until the final COM Release
	uiaInitTables            sync.Once
	uiaSimpleTable           [7]uintptr
	uiaFragmentTable         [9]uintptr
	uiaFragmentRootTable     [5]uintptr
	uiaInvokeTable           [4]uintptr
)

// The SDK declares each interface as an independent IUnknown. Each exposed
// pointer starts at its own vtable and shares the enclosing object's lifetime.
type uiaInterface struct {
	table  *uintptr
	object *uiaWindowProvider
}

type uiaWindowProvider struct {
	simple, fragment, fragmentRoot, invoke uiaInterface
	refs                                   atomic.Int32
	window                                 *uiaWindow
	id                                     int32 // zero is the HWND root
	invokable                              bool
}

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
	return int32(lParam) == uiaRootObjectID && d.providerShouldActivate()
}

func (d *nativeWindow) returnUIARoot(hwnd, wParam, lParam uintptr) uintptr {
	if !d.handleGetObject(lParam) || d.closed {
		return 0
	}
	if d.uiaRoot == nil {
		d.uiaRoot = newUIARoot(hwnd)
		post := func(item uiaItem, focus bool) { d.postToUI(func() { d.applyUIA(item, focus) }) }
		d.uiaRoot.window.post.Store(&post)
		d.refreshUIA()
	}
	result, _, _ := uiaReturnProvider.Call(hwnd, wParam, lParam, uintptr(unsafe.Pointer(&d.uiaRoot.simple)))
	return result
}

func (d *nativeWindow) closeUIARoot() {
	root := d.uiaRoot
	if root == nil {
		return
	}
	d.uiaRoot = nil
	window := root.window
	window.post.Store(nil)
	window.view.Store(nil)
	// V20: release cached event providers so repeated open/close does not leak pinned objects.
	window.u20ReleaseEventProviders()
	hwnd := window.hwnd.Swap(0)
	if uiaDisconnectProvider.Find() == nil {
		uiaDisconnectProvider.Call(uintptr(unsafe.Pointer(&root.simple)))
	}
	uiaReturnProvider.Call(hwnd, 0, 0, 0)
	uiaRelease(&root.simple)
}

func newUIARoot(hwnd uintptr) *uiaWindowProvider {
	window := &uiaWindow{}
	window.hwnd.Store(hwnd)
	root := newUIAObject(window, 0)
	window.root = root
	return root
}

func newUIAObject(window *uiaWindow, id int32) *uiaWindowProvider {
	uiaInitTables.Do(func() {
		unknown := [3]uintptr{syscall.NewCallback(uiaQueryInterface), syscall.NewCallback(uiaAddRef), syscall.NewCallback(uiaRelease)}
		uiaSimpleTable = [7]uintptr{unknown[0], unknown[1], unknown[2],
			syscall.NewCallback(uiaGetOptions), syscall.NewCallback(uiaGetPattern),
			syscall.NewCallback(uiaGetProperty), syscall.NewCallback(uiaGetHost)}
		uiaFragmentTable = [9]uintptr{unknown[0], unknown[1], unknown[2],
			syscall.NewCallback(uiaNavigate), syscall.NewCallback(uiaRuntimeID),
			syscall.NewCallback(uiaBounds), syscall.NewCallback(uiaEmbeddedRoots),
			syscall.NewCallback(uiaSetFocus), syscall.NewCallback(uiaGetFragmentRoot)}
		uiaFragmentRootTable = [5]uintptr{unknown[0], unknown[1], unknown[2],
			uiaPointAddress(), syscall.NewCallback(uiaGetFocus)}
		uiaInvokeTable = [4]uintptr{unknown[0], unknown[1], unknown[2], syscall.NewCallback(uiaInvoke)}
	})
	obj := &uiaWindowProvider{window: window, id: id}
	obj.simple = uiaInterface{&uiaSimpleTable[0], obj}
	obj.fragment = uiaInterface{&uiaFragmentTable[0], obj}
	obj.fragmentRoot = uiaInterface{&uiaFragmentRootTable[0], obj}
	obj.invoke = uiaInterface{&uiaInvokeTable[0], obj}
	obj.refs.Store(1)
	pin := new(runtime.Pinner)
	pin.Pin(obj)
	uiaPins.Store(obj, pin)
	return obj
}

func uiaQueryInterface(this *uiaInterface, iid *windows.GUID, out **uiaInterface) uintptr {
	if iid == nil || out == nil {
		return uiaEPointer
	}
	*out = nil
	obj := this.object
	switch *iid {
	case uiaUnknownIID, uiaRawElementProviderIID:
		*out = &obj.simple
	case uiaFragmentIID:
		*out = &obj.fragment
	case uiaFragmentRootIID:
		if obj.id == 0 {
			*out = &obj.fragmentRoot
		}
	case uiaInvokeIID:
		if obj.invokable {
			*out = &obj.invoke
		}
	}
	if *out == nil {
		return uiaENoInterface
	}
	uiaAddRef(this)
	return uiaSOK
}

func uiaAddRef(this *uiaInterface) uintptr {
	return uintptr(this.object.refs.Add(1))
}

func uiaRelease(this *uiaInterface) uintptr {
	obj := this.object
	refs := obj.refs.Add(-1)
	if refs == 0 {
		pin, _ := uiaPins.LoadAndDelete(obj)
		pin.(*runtime.Pinner).Unpin()
	}
	return uintptr(refs)
}

func uiaGetOptions(_ *uiaInterface, out *int32) uintptr {
	if out == nil {
		return uiaEPointer
	}
	*out = uiaServerSideProvider
	return uiaSOK
}

func uiaGetPattern(this *uiaInterface, pattern int32, out **uiaInterface) uintptr {
	if out == nil {
		return uiaEPointer
	}
	*out = nil
	obj := this.object
	item, ok := obj.item()
	if !ok {
		return uiaEElementUnavailable
	}
	if pattern == uiaInvokePattern && item.key.action.kind != "" {
		uiaAddRef(this)
		*out = &obj.invoke
	}
	return uiaSOK
}

func uiaGetProperty(this *uiaInterface, property int32, out *uiaVariant) uintptr {
	if out == nil {
		return uiaEPointer
	}
	*out = uiaVariant{}
	item, ok := this.object.item()
	if !ok {
		return uiaEElementUnavailable
	}
	switch property {
	case uiaControlType:
		out.kind, out.value[0] = variantI4, item.controlType
	case uiaNameProperty:
		return uiaTextProperty(out, item.name)
	case uiaHelpTextProperty:
		if this.object.id == 0 {
			return uiaTextProperty(out, uiaWindowHelp)
		}
	case uiaIsEnabled, uiaIsKeyboardFocusable, uiaHasKeyboardFocus, uiaIsOffscreen:
		if this.object.id != 0 {
			values := map[int32]bool{uiaIsEnabled: item.enabled, uiaIsKeyboardFocusable: item.enabled && item.key.action.kind != "",
				uiaHasKeyboardFocus: item.focused, uiaIsOffscreen: false}
			uiaBoolProperty(out, values[property])
		}
	case uiaIsControlElement, uiaIsContentElement:
		if this.object.id != 0 {
			uiaBoolProperty(out, true)
		}
	}
	return uiaSOK
}

func uiaBoolProperty(out *uiaVariant, value bool) {
	out.kind = variantBool
	if value {
		out.value[0] = 0xffff // VARIANT_TRUE
	}
}

func uiaTextProperty(out *uiaVariant, text string) uintptr {
	value, err := windows.UTF16FromString(text)
	if err != nil {
		return uiaSOK
	}
	bstr, _, _ := uiaSysAllocStringLen.Call(uintptr(unsafe.Pointer(&value[0])), uintptr(len(value)-1))
	runtime.KeepAlive(value)
	if bstr == 0 {
		return uiaEOutOfMemory
	}
	out.kind = variantBSTR
	out.value[0] = bstr
	return uiaSOK
}

func uiaGetHost(this *uiaInterface, out *uintptr) uintptr {
	if out == nil {
		return uiaEPointer
	}
	*out = 0
	obj := this.object
	hwnd := obj.window.hwnd.Load()
	if hwnd == 0 {
		return uiaEElementUnavailable
	}
	if obj.id != 0 {
		return uiaSOK
	}
	result, _, _ := uiaHostProvider.Call(hwnd, uintptr(unsafe.Pointer(out)))
	return result
}
