package win32

// Additional real UIA client COM wrappers (used by tests on separate COM threads)
// and a double-precision COM method invoker verified for both 386 and amd64.
// All callers own and must release returned interface pointers via UIAClientRelease.

import (
	"math"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	UIATreeScopeElement     int32 = 1
	UIATreeScopeChildren    int32 = 2
	UIATreeScopeDescendants int32 = 4
	UIATreeScopeSubtree     int32 = 7

	UIAPatternInvokeClient int32 = 10000
)

var (
	iidClientGridPattern = windows.GUID{
		Data1: 0x414c<<16 | 0x3cdc,
		Data2: 0x856b,
		Data3: 0x4f5b,
		Data4: [8]byte{0x85, 0x38, 0x31, 0x31, 0xc6, 0x30, 0x25, 0x50},
	}
	iidClientGridItemPattern = windows.GUID{
		Data1: 0x78f8<<16 | 0xef57,
		Data2: 0x66c3,
		Data3: 0x4e09,
		Data4: [8]byte{0xbd, 0x7c, 0xe7, 0x9b, 0x20, 0x04, 0x89, 0x4d},
	}
)

// UIAIIDClientGridPattern returns IID_IUIAutomationGridPattern by value.
func UIAIIDClientGridPattern() windows.GUID { return iidClientGridPattern }

// UIAIIDClientGridItemPattern returns IID_IUIAutomationGridItemPattern by value.
func UIAIIDClientGridItemPattern() windows.GUID { return iidClientGridItemPattern }

// ComVTableMethod returns raw method pointer at vtable index of any COM interface.
func ComVTableMethod(obj uintptr, index uintptr) uintptr {
	return vtableFn(obj, index)
}

// UIAClientAddRefIUnknown adds one reference on an owned COM interface pointer.
func UIAClientAddRefIUnknown(obj uintptr) uintptr {
	fn := vtableFn(obj, 1)
	if fn == 0 {
		return 0
	}
	return comCall(fn, obj)
}

var (
	clientFromPointOnce sync.Once
	clientFromPointAddr uintptr
)

// clientFromPointStubAddr returns a 19-byte process-lifetime RX trampoline on amd64:
// input SyscallN args (fn, this, &xy16, out): RCX=fn, RDX=this, R8=&xy, R9=out.
// Moves fn->RAX, this->RCX, loads XMM1/XMM2 from [R8]/[R8+8] (R8 preserved), tail-jmps RAX.
func clientFromPointStubAddr() uintptr {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		return 0
	}
	clientFromPointOnce.Do(func() {
		code := []byte{
			0x48, 0x89, 0xC8, // mov rax, rcx
			0x48, 0x89, 0xD1, // mov rcx, rdx
			0xF2, 0x41, 0x0F, 0x10, 0x08, // movsd xmm1, [r8]
			0xF2, 0x41, 0x0F, 0x10, 0x50, 0x08, // movsd xmm2, [r8+8]
			0xFF, 0xE0, // jmp rax
		}
		clientFromPointAddr = execMemoryFromBytes(code)
	})
	return clientFromPointAddr
}

// UIAClientElementFromPoint calls IUIAutomation::ElementFromPoint (slot 7, POINT by value).
func UIAClientElementFromPoint(auto uintptr, x, y int32) (uintptr, int32) {
	fn := vtableFn(auto, 7)
	if fn == 0 {
		return 0, HRENotImpl
	}
	var elem uintptr
	var r uintptr
	if unsafe.Sizeof(uintptr(0)) == 8 {
		pt := uintptr(uint32(x)) | uintptr(uint32(y))<<32
		r = comCall(fn, auto, pt, uintptr(unsafe.Pointer(&elem)))
	} else {
		r = comCall(fn, auto, uintptr(uint32(x)), uintptr(uint32(y)), uintptr(unsafe.Pointer(&elem)))
	}
	if int32(uint32(r)) < 0 {
		if elem != 0 {
			UIAClientRelease(elem)
		}
		return 0, int32(uint32(r))
	}
	return elem, int32(uint32(r))
}

// UIAClientGetFocusedElement calls IUIAutomation::GetFocusedElement (slot 8).
func UIAClientGetFocusedElement(auto uintptr) (uintptr, int32) {
	var elem uintptr
	fn := vtableFn(auto, 8)
	if fn == 0 {
		return 0, HRENotImpl
	}
	r := comCall(fn, auto, uintptr(unsafe.Pointer(&elem)))
	hr := int32(uint32(r))
	if hr < 0 {
		if elem != 0 {
			UIAClientRelease(elem)
		}
		return 0, hr
	}
	return elem, hr
}

// UIAClientGetTreeWalker returns RawViewWalker (slot 16), ControlViewWalker (14) or ContentViewWalker (15).
// kind: 0 = raw, 1 = control, 2 = content.
func UIAClientGetTreeWalker(auto uintptr, kind int) (uintptr, int32) {
	slot := uintptr(16)
	switch kind {
	case 1:
		slot = 14
	case 2:
		slot = 15
	}
	var walker uintptr
	fn := vtableFn(auto, slot)
	if fn == 0 {
		return 0, HRENotImpl
	}
	r := comCall(fn, auto, uintptr(unsafe.Pointer(&walker)))
	hr := int32(uint32(r))
	if hr < 0 {
		if walker != 0 {
			UIAClientRelease(walker)
		}
		return 0, hr
	}
	return walker, hr
}

func uiaWalkerPair(slot uintptr, walker, elem uintptr) (uintptr, int32) {
	fn := vtableFn(walker, slot)
	if fn == 0 {
		return 0, HRENotImpl
	}
	var out uintptr
	r := comCall(fn, walker, elem, uintptr(unsafe.Pointer(&out)))
	hr := int32(uint32(r))
	if hr < 0 {
		if out != 0 {
			UIAClientRelease(out)
		}
		return 0, hr
	}
	return out, hr
}

func UIAClientWalkerParent(walker, elem uintptr) (uintptr, int32) {
	return uiaWalkerPair(3, walker, elem)
}
func UIAClientWalkerFirstChild(walker, elem uintptr) (uintptr, int32) {
	return uiaWalkerPair(4, walker, elem)
}
func UIAClientWalkerLastChild(walker, elem uintptr) (uintptr, int32) {
	return uiaWalkerPair(5, walker, elem)
}
func UIAClientWalkerNextSibling(walker, elem uintptr) (uintptr, int32) {
	return uiaWalkerPair(6, walker, elem)
}
func UIAClientWalkerPreviousSibling(walker, elem uintptr) (uintptr, int32) {
	return uiaWalkerPair(7, walker, elem)
}
func UIAClientWalkerNormalize(walker, elem uintptr) (uintptr, int32) {
	return uiaWalkerPair(8, walker, elem)
}

// UIAClientBoundingRect reads get_CurrentBoundingRectangle (slot 43, out RECT of 4 int32).
func UIAClientBoundingRect(elem uintptr) (l, t, r, b int32, hr int32) {
	fn := vtableFn(elem, 43)
	if fn == 0 {
		return 0, 0, 0, 0, HRENotImpl
	}
	var rect Rect
	rc := comCall(fn, elem, uintptr(unsafe.Pointer(&rect)))
	hr = int32(uint32(rc))
	return rect.Left, rect.Top, rect.Right, rect.Bottom, hr
}

// UIAClientGetRuntimeID returns an owned SAFEARRAY (caller must SafeArrayDestroyHandle).
func UIAClientGetRuntimeID(elem uintptr) (uintptr, int32) {
	var sa uintptr
	fn := vtableFn(elem, 4)
	if fn == 0 {
		return 0, HRENotImpl
	}
	r := comCall(fn, elem, uintptr(unsafe.Pointer(&sa)))
	hr := int32(uint32(r))
	if hr < 0 {
		if sa != 0 {
			SafeArrayDestroyHandle(sa)
		}
		return 0, hr
	}
	return sa, hr
}

// UIAClientCompareElements calls IUIAutomation::CompareElements (slot 3).
func UIAClientCompareElements(auto, e1, e2 uintptr) (bool, int32) {
	fn := vtableFn(auto, 3)
	if fn == 0 {
		return false, HRENotImpl
	}
	var same int32
	r := comCall(fn, auto, e1, e2, uintptr(unsafe.Pointer(&same)))
	return same != 0, int32(uint32(r))
}

// UIAClientCompareRuntimeIDs calls IUIAutomation::CompareRuntimeIds (slot 4).
func UIAClientCompareRuntimeIDs(auto, sa1, sa2 uintptr) (bool, int32) {
	fn := vtableFn(auto, 4)
	if fn == 0 {
		return false, HRENotImpl
	}
	var same int32
	r := comCall(fn, auto, sa1, sa2, uintptr(unsafe.Pointer(&same)))
	return same != 0, int32(uint32(r))
}

// UIAClientElementSetFocus calls IUIAutomationElement::SetFocus (slot 3).
func UIAClientElementSetFocus(elem uintptr) int32 {
	fn := vtableFn(elem, 3)
	if fn == 0 {
		return HRENotImpl
	}
	return int32(uint32(comCall(fn, elem)))
}

// UIAClientGetCurrentPatternAs calls IUIAutomationElement::GetCurrentPatternAs (slot 14).
func UIAClientGetCurrentPatternAs(elem uintptr, patternID int32, iid *windows.GUID) (uintptr, int32) {
	fn := vtableFn(elem, 14)
	if fn == 0 || iid == nil {
		return 0, HRENotImpl
	}
	var pat uintptr
	r := comCall(fn, elem, uintptr(uint32(patternID)), uintptr(unsafe.Pointer(iid)), uintptr(unsafe.Pointer(&pat)))
	hr := int32(uint32(r))
	if hr < 0 {
		if pat != 0 {
			UIAClientRelease(pat)
		}
		return 0, hr
	}
	return pat, hr
}

// UIAClientCreateTrueCondition calls IUIAutomation::CreateTrueCondition (slot 21).
func UIAClientCreateTrueCondition(auto uintptr) (uintptr, int32) {
	fn := vtableFn(auto, 21)
	if fn == 0 {
		return 0, HRENotImpl
	}
	var cond uintptr
	r := comCall(fn, auto, uintptr(unsafe.Pointer(&cond)))
	hr := int32(uint32(r))
	if hr < 0 {
		if cond != 0 {
			UIAClientRelease(cond)
		}
		return 0, hr
	}
	return cond, hr
}

// UIAClientFindAll calls IUIAutomationElement::FindAll (slot 6).
func UIAClientFindAll(elem uintptr, scope int32, cond uintptr) (uintptr, int32) {
	fn := vtableFn(elem, 6)
	if fn == 0 {
		return 0, HRENotImpl
	}
	var arr uintptr
	r := comCall(fn, elem, uintptr(uint32(scope)), cond, uintptr(unsafe.Pointer(&arr)))
	hr := int32(uint32(r))
	if hr < 0 {
		if arr != 0 {
			UIAClientRelease(arr)
		}
		return 0, hr
	}
	return arr, hr
}

// UIAClientElementArrayLength reads IUIAutomationElementArray::get_Length (slot 3).
func UIAClientElementArrayLength(arr uintptr) (int32, int32) {
	fn := vtableFn(arr, 3)
	if fn == 0 {
		return 0, HRENotImpl
	}
	var n int32
	r := comCall(fn, arr, uintptr(unsafe.Pointer(&n)))
	return n, int32(uint32(r))
}

// UIAClientElementArrayAt calls IUIAutomationElementArray::GetElement (slot 4).
func UIAClientElementArrayAt(arr uintptr, index int32) (uintptr, int32) {
	fn := vtableFn(arr, 4)
	if fn == 0 {
		return 0, HRENotImpl
	}
	var elem uintptr
	r := comCall(fn, arr, uintptr(int32ToUint32(index)), uintptr(unsafe.Pointer(&elem)))
	hr := int32(uint32(r))
	if hr < 0 {
		if elem != 0 {
			UIAClientRelease(elem)
		}
		return 0, hr
	}
	return elem, hr
}

func int32ToUint32(v int32) uint32 { return uint32(v) }

// IUIAutomationGridPattern client wrappers (slots 3, 4, 5).
func UIAClientGridGetItem(pat uintptr, row, col int32) (uintptr, int32) {
	fn := vtableFn(pat, 3)
	if fn == 0 {
		return 0, HRENotImpl
	}
	var elem uintptr
	r := comCall(fn, pat, int32ToUintptr(row), int32ToUintptr(col), uintptr(unsafe.Pointer(&elem)))
	hr := int32(uint32(r))
	if hr < 0 {
		if elem != 0 {
			UIAClientRelease(elem)
		}
		return 0, hr
	}
	return elem, hr
}

func int32ToUintptr(v int32) uintptr { return uintptr(uint32(v)) }

func UIAClientGridCounts(pat uintptr) (rows, cols int32, hr int32) {
	fnR := vtableFn(pat, 4)
	fnC := vtableFn(pat, 5)
	if fnR == 0 || fnC == 0 {
		return 0, 0, HRENotImpl
	}
	r1 := comCall(fnR, pat, uintptr(unsafe.Pointer(&rows)))
	if int32(uint32(r1)) < 0 {
		return 0, 0, int32(uint32(r1))
	}
	r2 := comCall(fnC, pat, uintptr(unsafe.Pointer(&cols)))
	return rows, cols, int32(uint32(r2))
}

// IUIAutomationGridItemPattern client wrappers (slots 3, 4, 5, 6, 7).
func UIAClientGridItemContainingGrid(pat uintptr) (uintptr, int32) {
	var elem uintptr
	fn := vtableFn(pat, 3)
	if fn == 0 {
		return 0, HRENotImpl
	}
	r := comCall(fn, pat, uintptr(unsafe.Pointer(&elem)))
	hr := int32(uint32(r))
	if hr < 0 {
		if elem != 0 {
			UIAClientRelease(elem)
		}
		return 0, hr
	}
	return elem, hr
}

func UIAClientGridItemCoords(pat uintptr) (row, col, rowSpan, colSpan int32, hr int32) {
	slots := [4]uintptr{4, 5, 6, 7}
	ptrs := [4]*int32{&row, &col, &rowSpan, &colSpan}
	for i := 0; i < 4; i++ {
		fn := vtableFn(pat, slots[i])
		if fn == 0 {
			return 0, 0, 0, 0, HRENotImpl
		}
		r := comCall(fn, pat, uintptr(unsafe.Pointer(ptrs[i])))
		if int32(uint32(r)) < 0 {
			return 0, 0, 0, 0, int32(uint32(r))
		}
	}
	return row, col, rowSpan, colSpan, HRESuccess
}

// UiaCallElementFromPoint invokes an IRawElementProviderFragmentRoot::ElementProviderFromPoint
// vtable function pointer with true C double-precision ABI (float64 x, y).
// It is used by direct ABI tests to verify raw double coordinates on 386 and amd64.
func UiaCallElementFromPoint(method, thisPtr uintptr, x, y float64) (outPtr uintptr, hr int32) {
	if method == 0 || thisPtr == 0 {
		return 0, HRENotImpl
	}
	if unsafe.Sizeof(uintptr(0)) == 4 {
		xb := math.Float64bits(x)
		yb := math.Float64bits(y)
		r, _, _ := syscall.SyscallN(method, thisPtr,
			uintptr(uint32(xb)), uintptr(uint32(xb>>32)),
			uintptr(uint32(yb)), uintptr(uint32(yb>>32)),
			uintptr(unsafe.Pointer(&outPtr)))
		return outPtr, int32(uint32(r))
	}
	stub := clientFromPointStubAddr()
	if stub == 0 {
		return 0, HRENotImpl
	}
	pair := [2]float64{x, y}
	r, _, _ := syscall.SyscallN(stub, method, thisPtr,
		uintptr(unsafe.Pointer(&pair[0])), uintptr(unsafe.Pointer(&outPtr)))
	runtime.KeepAlive(pair)
	return outPtr, int32(uint32(r))
}
