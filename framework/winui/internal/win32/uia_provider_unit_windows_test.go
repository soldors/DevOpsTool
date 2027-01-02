package win32

// Pure in-memory vtable/refcount checks for P36 fragment/pattern providers.
// Never creates an HWND (hwnd value is only a numeric tag in immutable state).

import (
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func uiaUnitCall(method uintptr, args ...uintptr) int32 {
	r, _, _ := syscall.SyscallN(method, args...)
	return int32(uint32(r))
}

func uiaUnitQI(obj uintptr, g windows.GUID) (uintptr, int32) {
	var out uintptr
	hr := uiaUnitCall(ComVTableMethod(obj, 0), obj, uintptr(unsafe.Pointer(&g)), uintptr(unsafe.Pointer(&out)))
	return out, hr
}

func TestUiaFragmentUnitProviderAndPatterns(t *testing.T) {
	if unsafe.Sizeof(uiaSafeArrayBound{}) != 8 || unsafe.Sizeof(UIARect{}) != 32 || unsafe.Sizeof(uiaDoublePair{}) != 16 {
		t.Fatalf("struct sizes wrong: bound=%d rect=%d pair=%d", unsafe.Sizeof(uiaSafeArrayBound{}), unsafe.Sizeof(UIARect{}), unsafe.Sizeof(uiaDoublePair{}))
	}
	baseRoot := LiveSimpleProviderCount()
	baseProxies := LiveUIAProxyCount()

	root := NewFragmentRootProvider(70001, &UIARootInput{Name: "树窗口", Enabled: true, Focusable: true})
	rawSimple := root.Ptr()
	rawFrag := root.FragmentPtr()
	rawFR := root.FragmentRootPtr()
	if rawSimple == 0 || rawFrag == 0 || rawFR == 0 || rawSimple == rawFrag || rawFR == rawFrag {
		t.Fatalf("distinct interface pointers expected: simple=%x frag=%x fr=%x", rawSimple, rawFrag, rawFR)
	}
	rootRect := Rect{Left: 100, Top: 200, Right: 500, Bottom: 600}
	root.StoreTree(rootRect, 1, []UiaTreeNodeInput{
		{ID: 1, ParentID: 0, Name: "按钮一", ControlType: UIAButtonControlTypeID, Enabled: true, Focusable: true, Rect: Rect{Left: 120, Top: 220, Right: 220, Bottom: 260}},
		{ID: 2, ParentID: 0, Name: "网格表", ControlType: UIATableControlTypeID, Enabled: true, Rect: Rect{Left: 120, Top: 280, Right: 480, Bottom: 560}, IsGrid: true, GridRows: 1000000, GridCols: 3},
		{ID: 10, ParentID: 2, Name: "格A", ControlType: UIADataItemControlTypeID, Enabled: true, Rect: Rect{Left: 120, Top: 312, Right: 240, Bottom: 340}, IsGridItem: true, Row: 50, Col: 1, GridID: 2},
		{ID: 11, ParentID: 2, Name: "格B", ControlType: UIADataItemControlTypeID, Enabled: true, Rect: Rect{Left: 240, Top: 312, Right: 360, Bottom: 340}, IsGridItem: true, Row: 50, Col: 2, GridID: 2},
	})
	rel := func(obj uintptr) uintptr { return UIAClientRelease(obj) }

	// 1. QI matrix across all three root interface pointers.
	qiFR, hrFR := uiaUnitQI(rawSimple, iidRawFragmentRoot)
	if hrFR != HRESuccess || qiFR != rawFR {
		t.Fatalf("QI FragmentRoot on Simple ptr failed: hr=%x got=%x want=%x", hrFR, qiFR, rawFR)
	}
	qiF, hrF := uiaUnitQI(rawFR, iidRawFragment)
	if hrF != HRESuccess || qiF != rawFrag {
		t.Fatalf("QI Fragment on FR ptr failed: hr=%x got=%x want=%x", hrF, qiF, rawFrag)
	}
	qiBad, hrBad := uiaUnitQI(rawFR, windows.GUID{Data1: 0x1234})
	if hrBad != HRENoInterface || qiBad != 0 {
		t.Fatalf("unknown IID must E_NOINTERFACE: hr=%x ptr=%x", hrBad, qiBad)
	}
	if hr := uiaUnitCall(ComVTableMethod(rawFR, 0), rawFR, uintptr(unsafe.Pointer(&iidRawFragment)), 0); hr != HREPointer {
		t.Fatalf("QI nil out expected E_POINTER: %x", hr)
	}
	rel(qiFR)
	rel(qiF)

	// 2. Root Fragment GetRuntimeId (slot 4 on 9-slot Fragment interface).
	var saRoot uintptr
	if hr := uiaUnitCall(ComVTableMethod(rawFrag, 4), rawFrag, uintptr(unsafe.Pointer(&saRoot))); hr != HRESuccess || saRoot == 0 {
		t.Fatalf("root GetRuntimeId failed: hr=%x", hr)
	}
	valsRoot, vtR, hrR := SafeArrayI4Values(saRoot)
	SafeArrayDestroyHandle(saRoot)
	if hrR != HRESuccess || vtR != uiavtI4 || len(valsRoot) != 3 || valsRoot[0] != UiaAppendRuntimeID {
		t.Fatalf("root runtime id wrong: %v vt=%d", valsRoot, vtR)
	}

	// 3. Root Navigate (slot 3 on Fragment interface) FirstChild -> node 1 Fragment*.
	var child1 uintptr
	if hr := uiaUnitCall(ComVTableMethod(rawFrag, 3), rawFrag, uintptr(UiaNavigateFirstChild), uintptr(unsafe.Pointer(&child1))); hr != HRESuccess || child1 == 0 {
		t.Fatalf("root FirstChild failed: hr=%x ptr=%x", hr, child1)
	}
	// Child Fragment QI FragmentRoot must fail E_NOINTERFACE; QI Simple succeeds.
	qiCFR, hrCFR := uiaUnitQI(child1, iidRawFragmentRoot)
	if hrCFR != HRENoInterface || qiCFR != 0 {
		t.Fatalf("child QI FragmentRoot must fail: hr=%x ptr=%x", hrCFR, qiCFR)
	}
	child1Simple, hrCS := uiaUnitQI(child1, iidRawElementProviderSimple)
	if hrCS != HRESuccess || child1Simple == 0 {
		t.Fatalf("child QI Simple failed: hr=%x", hrCS)
	}

	// NextSibling on child1 (Fragment slot 3) -> node 2 Fragment*.
	var child2 uintptr
	if hr := uiaUnitCall(ComVTableMethod(child1, 3), child1, uintptr(UiaNavigateNextSibling), uintptr(unsafe.Pointer(&child2))); hr != HRESuccess || child2 == 0 {
		t.Fatalf("NextSibling failed: hr=%x", hr)
	}
	// Parent of child1 (top-level) returns root Fragment* with AddRef -> compare pointer == rawFrag.
	var parentF uintptr
	if hr := uiaUnitCall(ComVTableMethod(child1, 3), child1, uintptr(UiaNavigateParent), uintptr(unsafe.Pointer(&parentF))); hr != HRESuccess || parentF != rawFrag {
		t.Fatalf("Parent of top-level node must be root Fragment*: hr=%x got=%x want=%x", hr, parentF, rawFrag)
	}
	// get_FragmentRoot on child (slot 8 on Fragment vtable) returns root FragmentRoot* (5 slots) -> equals rawFR.
	var frBack uintptr
	if hr := uiaUnitCall(ComVTableMethod(child1, 8), child1, uintptr(unsafe.Pointer(&frBack))); hr != HRESuccess || frBack != rawFR {
		t.Fatalf("get_FragmentRoot mismatch: hr=%x got=%x want=%x", hr, frBack, rawFR)
	}

	// 4. GetPatternProvider lives on child Simple interface (slot 4 of 7-slot Simple).
	child2Simple, hrCS2 := uiaUnitQI(child2, iidRawElementProviderSimple)
	if hrCS2 != HRESuccess {
		t.Fatalf("QI child2 Simple failed: %x", hrCS2)
	}
	var gridPat uintptr
	if hr := uiaUnitCall(ComVTableMethod(child2Simple, 4), child2Simple, uintptr(UIAPatternGrid), uintptr(unsafe.Pointer(&gridPat))); hr != HRESuccess || gridPat == 0 {
		t.Fatalf("Grid GetPatternProvider failed: hr=%x ptr=%x", hr, gridPat)
	}
	// Unknown pattern Invoke -> S_OK+NULL; pat 0 -> E_INVALIDARG; pattern QI Simple -> E_NOINTERFACE.
	var invPat uintptr = 1
	if hr := uiaUnitCall(ComVTableMethod(child2Simple, 4), child2Simple, uintptr(UIAPatternInvoke), uintptr(unsafe.Pointer(&invPat))); hr != HRESuccess || invPat != 0 {
		t.Fatalf("Invoke must be NULL: hr=%x ptr=%x", hr, invPat)
	}
	if hr := uiaUnitCall(ComVTableMethod(child2Simple, 4), child2Simple, 0, uintptr(unsafe.Pointer(&invPat))); hr != HREInvalidArg {
		t.Fatalf("patternId 0 expected E_INVALIDARG: %x", hr)
	}
	qiPatSimple, hrPatQI := uiaUnitQI(gridPat, iidRawElementProviderSimple)
	if hrPatQI != HRENoInterface || qiPatSimple != 0 {
		t.Fatalf("Grid pattern QI Simple must reject: hr=%x ptr=%x", hrPatQI, qiPatSimple)
	}

	// Grid GetItem (slot 3 on IGridProvider) returns IRawElementProviderSimple*.
	var cell10Simple uintptr
	if hr := uiaUnitCall(ComVTableMethod(gridPat, 3), gridPat, 50, 1, uintptr(unsafe.Pointer(&cell10Simple))); hr != HRESuccess || cell10Simple == 0 {
		t.Fatalf("GetItem(50,1) failed: hr=%x", hr)
	}
	var vRow UIAVariant
	if hr := uiaUnitCall(ComVTableMethod(cell10Simple, 5), cell10Simple, uintptr(UIAPropertyGridItemRow), uintptr(unsafe.Pointer(&vRow))); hr != HRESuccess || int32(uint32(vRow.Val[0])) != 50 {
		t.Fatalf("cell row property wrong: hr=%x val=%d", hr, int32(uint32(vRow.Val[0])))
	}
	VariantClearValue(&vRow)
	// Property Name via Simple slot 5.
	var vName UIAVariant
	uiaUnitCall(ComVTableMethod(cell10Simple, 5), cell10Simple, uintptr(UIAPropertyName), uintptr(unsafe.Pointer(&vName)))
	if bstrToString(vName.Val[0]) != "格A" {
		t.Fatalf("cell name wrong: %q", bstrToString(vName.Val[0]))
	}
	VariantClearValue(&vName)

	var itemPat uintptr
	if hr := uiaUnitCall(ComVTableMethod(cell10Simple, 4), cell10Simple, uintptr(UIAPatternGridItem), uintptr(unsafe.Pointer(&itemPat))); hr != HRESuccess || itemPat == 0 {
		t.Fatal("GridItem pattern missing")
	}
	var contGrid uintptr
	if hr := uiaUnitCall(ComVTableMethod(itemPat, 7), itemPat, uintptr(unsafe.Pointer(&contGrid))); hr != HRESuccess || contGrid == 0 {
		t.Fatalf("ContainingGrid failed: hr=%x", hr)
	}
	var vgn UIAVariant
	uiaUnitCall(ComVTableMethod(contGrid, 5), contGrid, uintptr(UIAPropertyName), uintptr(unsafe.Pointer(&vgn)))
	if bstrToString(vgn.Val[0]) != "网格表" {
		t.Fatalf("ContainingGrid name wrong: %q", bstrToString(vgn.Val[0]))
	}
	VariantClearValue(&vgn)

	// 5. Double precision ElementProviderFromPoint on root FR slot 3 -> child Fragment*.
	ptFrag, hrP := UiaCallElementFromPoint(ComVTableMethod(rawFR, 3), rawFR, 130.5, 315.25)
	if hrP != HRESuccess || ptFrag == 0 {
		t.Fatalf("FromPoint failed: hr=%x ptr=%x", hrP, ptFrag)
	}
	// QI Simple on hit fragment to read Name.
	ptSimple, hrPS := uiaUnitQI(ptFrag, iidRawElementProviderSimple)
	if hrPS != HRESuccess || ptSimple == 0 {
		t.Fatalf("QI Simple on hit fragment failed: %x", hrPS)
	}
	var vhit UIAVariant
	uiaUnitCall(ComVTableMethod(ptSimple, 5), ptSimple, uintptr(UIAPropertyName), uintptr(unsafe.Pointer(&vhit)))
	if bstrToString(vhit.Val[0]) != "格A" {
		t.Fatalf("FromPoint(130.5,315.25) expected 格A, got %q", bstrToString(vhit.Val[0]))
	}
	VariantClearValue(&vhit)

	// Fractional neighbor boundary: 240.25 is inside cell B (starts at 240) and outside cell A (ends 240).
	ptBFrag, hrPB := UiaCallElementFromPoint(ComVTableMethod(rawFR, 3), rawFR, 240.25, 315.25)
	if hrPB != HRESuccess || ptBFrag == 0 {
		t.Fatal("fractional hit B failed")
	}
	ptBSimple, _ := uiaUnitQI(ptBFrag, iidRawElementProviderSimple)
	var vb UIAVariant
	uiaUnitCall(ComVTableMethod(ptBSimple, 5), ptBSimple, uintptr(UIAPropertyName), uintptr(unsafe.Pointer(&vb)))
	nameB := bstrToString(vb.Val[0])
	VariantClearValue(&vb)
	if nameB != "格B" {
		t.Fatalf("FromPoint(240.25) expected 格B, got %q", nameB)
	}

	// 6. Root GetFocus (slot 4 on 5-slot FR interface) -> focused node 1 Fragment*.
	var focFrag uintptr
	if hr := uiaUnitCall(ComVTableMethod(rawFR, 4), rawFR, uintptr(unsafe.Pointer(&focFrag))); hr != HRESuccess || focFrag == 0 {
		t.Fatalf("GetFocus failed: hr=%x", hr)
	}
	// Child SetFocus slot 7 on Fragment -> E_NOTIMPL; invalid nil out -> E_POINTER.
	if hr := uiaUnitCall(ComVTableMethod(child1, 7), child1); hr != HRENotImpl {
		t.Fatalf("child SetFocus expected E_NOTIMPL: %x", hr)
	}
	if hr := uiaUnitCall(ComVTableMethod(child1, 3), child1, uintptr(UiaNavigateFirstChild), 0); hr != HREPointer {
		t.Fatalf("Navigate nil out expected E_POINTER: %x", hr)
	}
	// GetEmbeddedFragmentRoots slot 6 returns 0-length SAFEARRAY (VT_UNKNOWN).
	var emb uintptr
	if hr := uiaUnitCall(ComVTableMethod(child1, 6), child1, uintptr(unsafe.Pointer(&emb))); hr != HRESuccess || emb == 0 {
		t.Fatalf("GetEmbeddedFragmentRoots failed: hr=%x", hr)
	}
	embLen, hrEL := SafeArrayLength(emb)
	if hrEL < 0 || embLen != 0 {
		t.Fatalf("embedded roots length wrong: len=%d hr=%x", embLen, hrEL)
	}
	SafeArrayDestroyHandle(emb)

	// 7. Invalidate root -> all late child/pattern calls return E_ELEMENTNOTAVAILABLE, then release all cleanly.
	root.Invalidate()
	if hr := uiaUnitCall(ComVTableMethod(cell10Simple, 5), cell10Simple, uintptr(UIAPropertyName), uintptr(unsafe.Pointer(&vRow))); hr != HRElementNotAvailable {
		t.Fatalf("stale property after invalidate: %x", hr)
	}
	if _, hrD := UiaCallElementFromPoint(ComVTableMethod(rawFR, 3), rawFR, 130.5, 315.25); hrD != HRElementNotAvailable {
		t.Fatalf("stale FromPoint after invalidate: %x", hrD)
	}
	// Release every reference acquired above (all child simple/fragment proxies share core refs).
	rel(focFrag)
	rel(ptBSimple)
	rel(ptBFrag)
	rel(ptSimple)
	rel(ptFrag)
	rel(frBack)
	rel(contGrid)
	rel(itemPat)
	rel(cell10Simple)
	rel(gridPat)
	rel(parentF)
	rel(child2Simple)
	rel(child2)
	rel(child1Simple)
	rel(child1)
	root.Release() // owner ref last -> root refs reach 0 and unpin

	if LiveSimpleProviderCount() != baseRoot {
		t.Fatalf("root count not baseline: live=%d base=%d", LiveSimpleProviderCount(), baseRoot)
	}
	if LiveUIAProxyCount() != baseProxies {
		t.Fatalf("proxy count not baseline: live=%d base=%d", LiveUIAProxyCount(), baseProxies)
	}
}
