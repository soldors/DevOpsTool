package main

import (
	"slices"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	uiaInvokePattern   = 10000
	uiaAppendRuntimeID = 3

	uiaParent          = 0
	uiaNextSibling     = 1
	uiaPreviousSibling = 2
	uiaFirstChild      = 3
	uiaLastChild       = 4
)

var (
	uiaFragmentIID     = windows.GUID{Data1: 0xF7063DA8, Data2: 0x8359, Data3: 0x439C, Data4: [8]byte{0x92, 0x97, 0xBB, 0xC5, 0x29, 0x9A, 0x7D, 0x87}}
	uiaFragmentRootIID = windows.GUID{Data1: 0x620CE2A5, Data2: 0xAB8F, Data3: 0x40A9, Data4: [8]byte{0x86, 0xCB, 0xDE, 0x3C, 0x75, 0x59, 0x9B, 0x58}}
	uiaInvokeIID       = windows.GUID{Data1: 0x54FCB24B, Data2: 0xE18E, Data3: 0x47A2, Data4: [8]byte{0xB4, 0xD3, 0xEC, 0xCB, 0xE7, 0x75, 0x99, 0xA2}}
	uiaArrayCreate     = uiaOleAutomation.NewProc("SafeArrayCreateVector")
	uiaArrayPut        = uiaOleAutomation.NewProc("SafeArrayPutElement")
	uiaArrayDestroy    = uiaOleAutomation.NewProc("SafeArrayDestroy")
)

type uiaWindow struct {
	hwnd   atomic.Uintptr
	root   *uiaWindowProvider
	view   atomic.Pointer[uiaView]
	post   atomic.Pointer[func(uiaItem, bool)]
	nextID int32 // written by the window thread
	// V20: event provider cache (item id → provider held with one extra ref for raising events).
	// Guarded by UI-thread use; released in closeUIARoot so repeated open/close does not leak pins.
	eventProviders map[int32]*uiaWindowProvider
}

type uiaView struct {
	bounds [4]float64
	items  []uiaItem
}

type uiaItemKey struct {
	action  action
	session int
	runID   string
	text    string
	object  uiaSQLObject
	result  *resultSnapshot
}

type uiaItem struct {
	id               int32
	key              uiaItemKey
	name             string
	controlType      uintptr
	bounds           [4]float64
	enabled, focused bool
}

func (obj *uiaWindowProvider) item() (uiaItem, bool) {
	if obj.window.hwnd.Load() == 0 {
		return uiaItem{}, false
	}
	view := obj.window.view.Load()
	if obj.id == 0 {
		root := uiaItem{name: a11yWindowName, controlType: uiaWindowControl, enabled: true}
		if view != nil {
			root.bounds = view.bounds
		}
		return root, true
	}
	if view != nil {
		for _, item := range view.items {
			if item.id == obj.id {
				return item, true
			}
		}
	}
	return uiaItem{}, false
}

func (window *uiaWindow) publish(view *uiaView) {
	old := window.view.Load()
	for i := range view.items {
		item := &view.items[i]
		if old != nil {
			for _, last := range old.items {
				if last.key == item.key {
					item.id = last.id
					break
				}
			}
		}
		if item.id == 0 {
			window.nextID++
			item.id = window.nextID
		}
	}
	window.view.Store(view)
	window.u20DropRemovedEventProviders(view)
	// V20: raise corrected UIA events for the old→new view diff (no-op without a listening client;
	// recover-protected so raise failures never affect GDI painting).
	u20RaiseOnPublish(window, old, view)
}

func (window *uiaWindow) rootRef(out **uiaInterface, fragmentRoot bool) uintptr {
	obj := window.root
	for {
		refs := obj.refs.Load()
		if refs <= 0 || window.hwnd.Load() == 0 {
			return uiaEElementUnavailable
		}
		if obj.refs.CompareAndSwap(refs, refs+1) {
			*out = &obj.fragment
			if fragmentRoot {
				*out = &obj.fragmentRoot
			}
			return uiaSOK
		}
	}
}

func (window *uiaWindow) childRef(item uiaItem, out **uiaInterface) {
	child := newUIAObject(window, item.id)
	child.invokable = item.key.action.kind != ""
	*out = &child.fragment
}

func uiaNavigate(this *uiaInterface, direction int32, out **uiaInterface) uintptr {
	if out == nil {
		return uiaEPointer
	}
	*out = nil
	obj := this.object
	window := obj.window
	if window.hwnd.Load() == 0 {
		return uiaEElementUnavailable
	}
	view := window.view.Load()
	if view == nil || len(view.items) == 0 {
		if obj.id != 0 {
			return uiaEElementUnavailable
		}
		return uiaSOK
	}
	if obj.id == 0 {
		switch direction {
		case uiaFirstChild:
			window.childRef(view.items[0], out)
		case uiaLastChild:
			window.childRef(view.items[len(view.items)-1], out)
		}
		return uiaSOK
	}
	index := slices.IndexFunc(view.items, func(item uiaItem) bool { return item.id == obj.id })
	if index < 0 {
		return uiaEElementUnavailable
	}
	switch direction {
	case uiaParent:
		return window.rootRef(out, false)
	case uiaNextSibling:
		if index+1 < len(view.items) {
			window.childRef(view.items[index+1], out)
		}
	case uiaPreviousSibling:
		if index > 0 {
			window.childRef(view.items[index-1], out)
		}
	}
	return uiaSOK
}

func uiaRuntimeID(this *uiaInterface, out *uintptr) uintptr {
	if out == nil {
		return uiaEPointer
	}
	*out = 0
	obj := this.object
	if _, ok := obj.item(); !ok {
		return uiaEElementUnavailable
	}
	if obj.id == 0 {
		return uiaSOK // UIA derives the HWND root's RuntimeID.
	}
	ids := [2]int32{uiaAppendRuntimeID, obj.id}
	array, _, _ := uiaArrayCreate.Call(variantI4, 0, uintptr(len(ids)))
	if array == 0 {
		return uiaEOutOfMemory
	}
	for i, value := range ids {
		index := int32(i)
		hr, _, _ := uiaArrayPut.Call(array, uintptr(unsafe.Pointer(&index)), uintptr(unsafe.Pointer(&value)))
		if int32(hr) < 0 {
			uiaArrayDestroy.Call(array)
			return hr
		}
	}
	*out = array
	return uiaSOK
}

func uiaBounds(this *uiaInterface, out *[4]float64) uintptr {
	if out == nil {
		return uiaEPointer
	}
	item, ok := this.object.item()
	*out = item.bounds
	if !ok {
		return uiaEElementUnavailable
	}
	return uiaSOK
}

func uiaEmbeddedRoots(this *uiaInterface, out *uintptr) uintptr {
	if out == nil {
		return uiaEPointer
	}
	*out = 0
	if _, ok := this.object.item(); !ok {
		return uiaEElementUnavailable
	}
	return uiaSOK
}

func uiaGetFragmentRoot(this *uiaInterface, out **uiaInterface) uintptr {
	if out == nil {
		return uiaEPointer
	}
	*out = nil
	if _, ok := this.object.item(); !ok {
		return uiaEElementUnavailable
	}
	return this.object.window.rootRef(out, true)
}

func uiaPoint(this *uiaInterface, x, y float64, out **uiaInterface) uintptr {
	if out == nil {
		return uiaEPointer
	}
	*out = nil
	window := this.object.window
	if window.hwnd.Load() == 0 {
		return uiaEElementUnavailable
	}
	view := window.view.Load()
	if view == nil {
		return uiaSOK
	}
	for _, item := range view.items {
		if uiaContains(item.bounds, x, y) {
			window.childRef(item, out)
			return uiaSOK
		}
	}
	if uiaContains(view.bounds, x, y) {
		return window.rootRef(out, false)
	}
	return uiaSOK
}

func uiaContains(rect [4]float64, x, y float64) bool {
	return x >= rect[0] && x < rect[0]+rect[2] && y >= rect[1] && y < rect[1]+rect[3]
}

func uiaGetFocus(this *uiaInterface, out **uiaInterface) uintptr {
	if out == nil {
		return uiaEPointer
	}
	*out = nil
	window := this.object.window
	if window.hwnd.Load() == 0 {
		return uiaEElementUnavailable
	}
	if view := window.view.Load(); view != nil {
		for _, item := range view.items {
			if item.focused {
				window.childRef(item, out)
				break
			}
		}
	}
	return uiaSOK
}

func uiaSetFocus(this *uiaInterface) uintptr { return uiaRequest(this.object, true) }
func uiaInvoke(this *uiaInterface) uintptr   { return uiaRequest(this.object, false) }

func uiaRequest(obj *uiaWindowProvider, focus bool) uintptr {
	item, ok := obj.item()
	post := obj.window.post.Load()
	if !ok || post == nil {
		return uiaEElementUnavailable
	}
	if !item.enabled || item.key.action.kind == "" && !(focus && obj.id == 0) {
		return uiaEElementNotEnabled
	}
	(*post)(item, focus)
	return uiaSOK
}
