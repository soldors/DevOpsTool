package win32

// SAFEARRAY helpers for UIA RuntimeId / fragment array returns.
// Only oleaut32 allocation APIs are used; callbacks never touch HWNDs or UI state.

import (
	"unsafe"
)

const (
	uiavtI4      uint16 = 3
	uiavtUnknown uint16 = 13
)

type uiaSafeArrayBound struct {
	Elements uint32
	LBound   int32
}

var (
	procSafeArrayCreate       = oleautDLL.NewProc("SafeArrayCreate")
	procSafeArrayDestroy      = oleautDLL.NewProc("SafeArrayDestroy")
	procSafeArrayAccessData   = oleautDLL.NewProc("SafeArrayAccessData")
	procSafeArrayUnaccessData = oleautDLL.NewProc("SafeArrayUnaccessData")
	procSafeArrayGetLBound    = oleautDLL.NewProc("SafeArrayGetLBound")
	procSafeArrayGetUBound    = oleautDLL.NewProc("SafeArrayGetUBound")
	procSafeArrayGetVartype   = oleautDLL.NewProc("SafeArrayGetVartype")
)

func uiaSafeArrayProcsOK() bool {
	return procSafeArrayCreate.Find() == nil &&
		procSafeArrayDestroy.Find() == nil &&
		procSafeArrayAccessData.Find() == nil &&
		procSafeArrayUnaccessData.Find() == nil
}

// safeArrayCreateI4 allocates a 1-D VT_I4 SAFEARRAY owned by the caller.
func safeArrayCreateI4(values []int32) (uintptr, int32) {
	if !uiaSafeArrayProcsOK() {
		return 0, HRENotImpl
	}
	b := uiaSafeArrayBound{Elements: uint32(len(values)), LBound: 0}
	sa, _, _ := procSafeArrayCreate.Call(uintptr(uiavtI4), 1, uintptr(unsafe.Pointer(&b)))
	if sa == 0 {
		return 0, HREOutOfMemory
	}
	if len(values) > 0 {
		var data uintptr
		r, _, _ := procSafeArrayAccessData.Call(sa, uintptr(unsafe.Pointer(&data)))
		if int32(uint32(r)) < 0 || data == 0 {
			_, _, _ = procSafeArrayDestroy.Call(sa)
			return 0, HREOutOfMemory
		}
		dst := unsafe.Slice(addrPtr[int32](data), len(values))
		copy(dst, values)
		_, _, _ = procSafeArrayUnaccessData.Call(sa)
	}
	return sa, HRESuccess
}

// safeArrayCreateEmptyUnknown returns a valid empty 1-D VT_UNKNOWN SAFEARRAY.
func safeArrayCreateEmptyUnknown() (uintptr, int32) {
	if procSafeArrayCreate.Find() != nil || procSafeArrayDestroy.Find() != nil {
		return 0, HRENotImpl
	}
	b := uiaSafeArrayBound{Elements: 0, LBound: 0}
	sa, _, _ := procSafeArrayCreate.Call(uintptr(uiavtUnknown), 1, uintptr(unsafe.Pointer(&b)))
	if sa == 0 {
		return 0, HREOutOfMemory
	}
	return sa, HRESuccess
}

// SafeArrayI4Values reads a VT_I4 SAFEARRAY into a Go slice for client-side tests.
// Returns vt (actual array element VARTYPE) and HRESULT-style status.
func SafeArrayI4Values(sa uintptr) (values []int32, vt uint16, hr int32) {
	if sa == 0 {
		return nil, 0, HREPointer
	}
	if procSafeArrayGetVartype.Find() != nil || procSafeArrayGetLBound.Find() != nil || procSafeArrayGetUBound.Find() != nil || procSafeArrayAccessData.Find() != nil || procSafeArrayUnaccessData.Find() != nil {
		return nil, 0, HRENotImpl
	}
	var v uint16
	r, _, _ := procSafeArrayGetVartype.Call(sa, uintptr(unsafe.Pointer(&v)))
	if int32(uint32(r)) < 0 {
		return nil, 0, int32(uint32(r))
	}
	var lb, ub int32
	r1, _, _ := procSafeArrayGetLBound.Call(sa, 1, uintptr(unsafe.Pointer(&lb)))
	r2, _, _ := procSafeArrayGetUBound.Call(sa, 1, uintptr(unsafe.Pointer(&ub)))
	if int32(uint32(r1)) < 0 || int32(uint32(r2)) < 0 {
		return nil, v, int32(uint32(r1 | r2))
	}
	n := int64(ub) - int64(lb) + 1
	if n <= 0 {
		return []int32{}, v, HRESuccess
	}
	if n > 65536 {
		return nil, v, HREInvalidArg
	}
	var data uintptr
	r3, _, _ := procSafeArrayAccessData.Call(sa, uintptr(unsafe.Pointer(&data)))
	if int32(uint32(r3)) < 0 || data == 0 {
		return nil, v, HREInvalidArg
	}
	src := unsafe.Slice(addrPtr[int32](data), int(n))
	out := make([]int32, int(n))
	copy(out, src)
	_, _, _ = procSafeArrayUnaccessData.Call(sa)
	return out, v, HRESuccess
}

// SafeArrayLength returns the element count of a 1-D SAFEARRAY (any element VARTYPE).
func SafeArrayLength(sa uintptr) (int32, int32) {
	if sa == 0 {
		return 0, HREPointer
	}
	if procSafeArrayGetLBound.Find() != nil || procSafeArrayGetUBound.Find() != nil {
		return 0, HRENotImpl
	}
	var lb, ub int32
	r1, _, _ := procSafeArrayGetLBound.Call(sa, 1, uintptr(unsafe.Pointer(&lb)))
	r2, _, _ := procSafeArrayGetUBound.Call(sa, 1, uintptr(unsafe.Pointer(&ub)))
	if int32(uint32(r1)) < 0 || int32(uint32(r2)) < 0 {
		return 0, HREInvalidArg
	}
	n := int64(ub) - int64(lb) + 1
	if n < 0 {
		n = 0
	}
	return int32(n), HRESuccess
}

// SafeArrayDestroyHandle releases a SAFEARRAY obtained by the caller.
func SafeArrayDestroyHandle(sa uintptr) {
	if sa == 0 || procSafeArrayDestroy.Find() != nil {
		return
	}
	_, _, _ = procSafeArrayDestroy.Call(sa)
}
