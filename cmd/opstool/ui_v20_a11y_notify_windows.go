package main

// ui_v20_a11y_notify_windows.go · day-v20 D1–D4: corrected UIA event raise (ABI per SDK header).
//
// Corrects day-v19 defects flagged in review:
//  - Property API: VARIANT parameters are passed BY VALUE (not pointers). On x64 a >8-byte struct is
//    passed as a pointer to a caller copy, so syscall can pass &variant; on x86 the 16-byte VARIANT
//    is pushed by value on the stack using 4 DWORDs per VARIANT.
//  - BOOL true is VARIANT_TRUE = -1 (0xFFFF in low 16 bits), not 1.
//  - Structure change uses the dedicated 4-arg UiaRaiseStructureChangedEvent(provider, type, int* rt, len).
//  - Provider objects for events are ref-managed and released on window close (see ui_v20_a11y_provider).
//
// API signatures (verified against SDK UIAutomationCoreApi.h + native ref checks/D1-ref-*.log):
//   UiaRaiseAutomationPropertyChangedEvent(provider, PROPERTYID, VARIANT old, VARIANT new)  // by value
//   UiaRaiseAutomationEvent(provider, EVENTID)
//   UiaRaiseStructureChangedEvent(provider, StructureChangeType, int* pRuntimeId, int cRuntimeIdLen)

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	u20FocusChangedEventId = 20005
	u20NamePropertyId      = 30005
	u20IsEnabledPropertyId = 30010
)

var (
	u20Core              = windows.NewLazySystemDLL("UIAutomationCore.dll")
	u20OleAut            = windows.NewLazySystemDLL("oleaut32.dll")
	u20RaiseEvent        = u20Core.NewProc("UiaRaiseAutomationEvent")
	u20RaiseProp         = u20Core.NewProc("UiaRaiseAutomationPropertyChangedEvent")
	u20RaiseStruct       = u20Core.NewProc("UiaRaiseStructureChangedEvent")
	u20ClientsListen     = u20Core.NewProc("UiaClientsAreListening")
	u20SysAllocStringLen = u20OleAut.NewProc("SysAllocStringLen")
	u20SysFreeString     = u20OleAut.NewProc("SysFreeString")
)

func u20Available() bool {
	return u20RaiseProp.Find() == nil && u20RaiseEvent.Find() == nil && u20RaiseStruct.Find() == nil && u20ClientsListen.Find() == nil
}

func u20ClientsListening() bool {
	if !u20Available() {
		return false
	}
	r, _, _ := u20ClientsListen.Call()
	return r != 0
}

func u20AllocBSTR(s string) uintptr {
	if s == "" {
		return 0
	}
	v, err := windows.UTF16FromString(s)
	if err != nil || len(v) == 0 {
		return 0
	}
	p, _, _ := u20SysAllocStringLen.Call(uintptr(unsafe.Pointer(&v[0])), uintptr(len(v)-1))
	return p
}

func u20FreeBSTR(b uintptr) {
	if b != 0 && u20SysFreeString.Find() == nil {
		u20SysFreeString.Call(b)
	}
}

// u20RaisePropertyBool raises a BOOL property change (VARIANT_TRUE/-1 semantics).
func u20RaisePropertyBool(provider uintptr, prop uintptr, oldB, newB bool) uintptr {
	if provider == 0 || !u20Available() {
		return u20EInvalidArg
	}
	oldV := u20VariantBool(oldB)
	newV := u20VariantBool(newB)
	hr, errno := u20RaisePropertyVariant(provider, prop, &oldV, &newV)
	_ = errno
	return hr
}

// u20RaisePropertyName raises a BSTR Name change with correct BSTR lifetime.
func u20RaisePropertyName(provider uintptr, oldS, newS string) uintptr {
	if provider == 0 || !u20Available() {
		return u20EInvalidArg
	}
	oldB := u20AllocBSTR(oldS)
	newB := u20AllocBSTR(newS)
	defer u20FreeBSTR(oldB)
	defer u20FreeBSTR(newB)
	oldV := u20VariantBSTR(oldB)
	newV := u20VariantBSTR(newB)
	hr, _ := u20RaisePropertyVariant(provider, u20NamePropertyId, &oldV, &newV)
	return hr
}

// u20RaiseFocus raises the focus-changed event for a provider.
func u20RaiseFocus(provider uintptr) uintptr {
	if provider == 0 || !u20Available() {
		return u20EInvalidArg
	}
	hr, _, _ := u20RaiseEvent.Call(provider, uintptr(u20FocusChangedEventId))
	return hr
}

func u20RaiseStructure(provider uintptr, changeType int32, runtimeID []int32) uintptr {
	if provider == 0 || !u20Available() {
		return u20EInvalidArg
	}
	var rt *int32
	if changeType == u20StructureChildRemoved {
		if len(runtimeID) == 0 {
			return u20EInvalidArg
		}
		rt = &runtimeID[0]
	} else {
		runtimeID = nil
	}
	hr, _, _ := u20RaiseStruct.Call(provider, uintptr(uint32(changeType)), uintptr(unsafe.Pointer(rt)), uintptr(len(runtimeID)))
	return hr
}

// UIA E_INVALIDARG
const u20EInvalidArg = 0x80070057
