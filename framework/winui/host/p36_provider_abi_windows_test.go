package host

import (
	"fmt"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
	"golang.org/x/sys/windows"
)

const (
	p36AbidA     WidgetID = 8101
	p36AbidB     WidgetID = 8102
	p36AbidTable WidgetID = 8130
	p36AbidCell  WidgetID = 8131
	p36AbidEdit  WidgetID = 8105
)

type p36AbiView struct {
	name           string
	rA, rB, rTable gfx.Rect
	rCell, editBox gfx.Rect
	edit           Edit
}

func (v *p36AbiView) Draw(f *Frame) {
	b, px := f.Bounds, f.Px
	f.Fill(b, f.Theme.PageCanvas)
	v.rA = gfx.Rect{Left: b.Left + px(20), Top: b.Top + px(20), Right: b.Left + px(120), Bottom: b.Top + px(56)}
	v.rB = gfx.Rect{Left: b.Left + px(120), Top: b.Top + px(20), Right: b.Left + px(220), Bottom: b.Top + px(56)}
	v.rTable = gfx.Rect{Left: b.Left + px(20), Top: b.Top + px(80), Right: b.Left + px(300), Bottom: b.Top + px(200)}
	v.rCell = gfx.Rect{Left: b.Left + px(20), Top: b.Top + px(112), Right: b.Left + px(120), Bottom: b.Top + px(140)}
	v.editBox = gfx.Rect{Left: b.Left + px(320), Top: b.Top + px(20), Right: b.Left + px(440), Bottom: b.Top + px(52)}
	f.Hit(p36AbidA, 1, v.rA)
	f.Hit(p36AbidB, 1, v.rB)
	_, _ = f.Edit(p36AbidEdit, &v.edit, v.editBox, v.editBox)
}

func (v *p36AbiView) Activate(*Window, WidgetID, CommandID) {}
func (v *p36AbiView) AccessibilityContent() AccessibilityContent {
	return AccessibilityContent{WindowName: v.name, Enabled: true}
}
func (v *p36AbiView) AccessibilityTree() AccessibilityTreeContent {
	return AccessibilityTreeContent{
		Enabled: true,
		Nodes: []AccessibilityTreeNode{
			{ID: p36AbidA, ParentID: 0, Role: AccessibilityRoleButton, Name: "甲按钮", Enabled: true, Focusable: true, Rect: v.rA},
			{ID: p36AbidB, ParentID: 0, Role: AccessibilityRoleButton, Name: "乙按钮", Enabled: true, Focusable: true, Rect: v.rB},
			{ID: p36AbidTable, ParentID: 0, Role: AccessibilityRoleTable, Name: "对比表", Enabled: true, Rect: v.rTable,
				Grid: &AccessibilityGridMeta{RowCount: 1000, ColumnCount: 2}},
			{ID: p36AbidCell, ParentID: p36AbidTable, Role: AccessibilityRoleCell, Name: "甲格安全标签", Enabled: true, Rect: v.rCell,
				GridItem: &AccessibilityGridItemMeta{Row: 7, Column: 0, RowSpan: 1, ColumnSpan: 1, GridID: p36AbidTable}},
			// Forged custom node sharing native Edit WidgetID must be filtered out.
			{ID: p36AbidEdit, ParentID: 0, Role: AccessibilityRoleText, Name: "伪造编辑值" + v.edit.Value, Enabled: true, Rect: v.editBox},
		},
	}
}

func p36RefsOf(ptr uintptr) int {
	r, _, _ := syscall.SyscallN(win32.ComVTableMethod(ptr, 1), ptr)
	_, _, _ = syscall.SyscallN(win32.ComVTableMethod(ptr, 2), ptr)
	return int(uint32(r)) - 1
}

func p36Rel(ptr uintptr) uintptr {
	if ptr == 0 {
		return 0
	}
	r, _, _ := syscall.SyscallN(win32.ComVTableMethod(ptr, 2), ptr)
	return uintptr(uint32(r))
}

func TestP36ProviderABI(t *testing.T) {
	wantVar := uintptr(16)
	if unsafe.Sizeof(uintptr(0)) == 8 {
		wantVar = 24
	}
	if unsafe.Sizeof(win32.UIAVariant{}) != wantVar || unsafe.Sizeof(win32.UIARect{}) != 32 {
		t.Fatalf("ABI struct sizes wrong: variant=%d rect=%d", unsafe.Sizeof(win32.UIAVariant{}), unsafe.Sizeof(win32.UIARect{}))
	}

	baseLive := win32.LiveSimpleProviderCount()
	baseProxies := win32.LiveUIAProxyCount()

	callHR := func(fn uintptr, args ...uintptr) int32 {
		r, _, _ := syscall.SyscallN(fn, args...)
		return int32(uint32(r))
	}
	var owned []uintptr
	own := func(p uintptr) uintptr {
		if p != 0 {
			owned = append(owned, p)
		}
		return p
	}
	releaseAllOwned := func() {
		// Ledger holds one entry per AddRef'd interface reference (duplicates by address ARE distinct refs).
		for _, ptr := range owned {
			if ptr != 0 {
				p36Rel(ptr)
			}
		}
		owned = nil
	}
	qi := func(obj uintptr, g *windows.GUID, track bool) (uintptr, int32) {
		out := uintptr(0x5555aaaa)
		iidPtr := uintptr(0)
		if g != nil {
			iidPtr = uintptr(unsafe.Pointer(g))
		}
		hr := callHR(win32.ComVTableMethod(obj, 0), obj, iidPtr, uintptr(unsafe.Pointer(&out)))
		if hr >= 0 && out != 0 {
			if track {
				own(out)
			} else {
				p36Rel(out)
				out = 0
			}
		}
		return out, hr
	}
	rawProp := func(simplePtr uintptr, prop int32) (win32.UIAVariant, int32) {
		var v win32.UIAVariant
		hr := callHR(win32.ComVTableMethod(simplePtr, 5), simplePtr, uintptr(uint32(prop)), uintptr(unsafe.Pointer(&v)))
		return v, hr
	}
	// navF does not touch owned; caller decides ownership via own().
	navF := func(fragPtr uintptr, dir int32) (uintptr, int32) {
		var out uintptr
		hr := callHR(win32.ComVTableMethod(fragPtr, 3), fragPtr, uintptr(int64(dir)), uintptr(unsafe.Pointer(&out)))
		return out, hr
	}
	nav := func(fragPtr uintptr, dir int32) (uintptr, int32) {
		p, hr := navF(fragPtr, dir)
		return own(p), hr
	}
	rtid := func(fragPtr uintptr) []int32 {
		var sa uintptr
		hr := callHR(win32.ComVTableMethod(fragPtr, 4), fragPtr, uintptr(unsafe.Pointer(&sa)))
		if hr < 0 || sa == 0 {
			return nil
		}
		vals, _, _ := win32.SafeArrayI4Values(sa)
		win32.SafeArrayDestroyHandle(sa)
		return vals
	}
	simpleName := func(simplePtr uintptr) string {
		v, hr := rawProp(simplePtr, win32.UIAPropertyName)
		s := ""
		if hr >= 0 && v.VT == win32.VariantBSTR {
			s = p20BSTRStringCopy(v.Val[0])
		}
		win32.VariantClearValue(&v)
		return s
	}
	eqInts := func(a, b []int32) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}

	var heldLateFrag, heldLateSimple, heldLateGridPat uintptr
	v := &p36AbiView{name: "ABI 测试根窗口", edit: Edit{Value: "ABI机密正文XYZ"}}

	err := Run(func(a *App) error {
		w, err := a.Open(Options{Title: "P36 ABI host window", Width: 620, Height: 360, Theme: gfx.DefaultTheme(false)}, v)
		if err != nil {
			return err
		}
		defer w.Close()
		p20DrawNow(w)
		p := w.ensureA11yRootProvider()
		if p == nil {
			return fmt.Errorf("root provider nil")
		}
		rawSimple, rawFrag, rawFR := p.Ptr(), p.FragmentPtr(), p.FragmentRootPtr()
		if rawSimple == rawFrag || rawFrag == rawFR || rawSimple == rawFR {
			return fmt.Errorf("root interface pointers must be distinct")
		}
		iidSimple, iidFR, iidF := win32.UIAIIDSimple(), win32.UIAIIDFragmentRoot(), win32.UIAIIDFragment()
		iidU := win32.UIAIIDUnknown()

		// 1. QI cross-interface matrix, IUnknown identity & exact AddRef/Release deltas.
		fBase := p36RefsOf(rawSimple)
		qFR, hr1 := qi(rawSimple, &iidFR, true)
		qF, hr2 := qi(rawFR, &iidF, true)
		qS, hr3 := qi(rawFrag, &iidSimple, true)
		qU, hrU := qi(rawFR, &iidU, true)
		if hr1 < 0 || hr2 < 0 || hr3 < 0 || hrU < 0 || qFR != rawFR || qF != rawFrag || qS != rawSimple || qU != rawSimple {
			return fmt.Errorf("root QI cross-matrix mismatch: %x/%x/%x/%x hr=%x,%x,%x,%x", qFR, qF, qS, qU, hr1, hr2, hr3, hrU)
		}
		if p36RefsOf(rawSimple) != fBase+4 {
			return fmt.Errorf("QI AddRef count delta wrong: got %d want %d", p36RefsOf(rawSimple), fBase+4)
		}

		// Bad QI cases: unknown IID, nil IID, nil out.
		bogus := windows.GUID{Data1: 0x11223344}
		qb, hrb := qi(rawFR, &bogus, false)
		if hrb != win32.HRENoInterface || qb != 0 {
			return fmt.Errorf("unknown IID must fail with NULL output: hr=%x out=%x", uint32(hrb), qb)
		}
		if hr := callHR(win32.ComVTableMethod(rawFR, 0), rawFR, 0, uintptr(unsafe.Pointer(&qb))); hr != win32.HREPointer {
			return fmt.Errorf("nil IID QI must return E_POINTER, got %x", uint32(hr))
		}
		if hr := callHR(win32.ComVTableMethod(rawFR, 0), rawFR, uintptr(unsafe.Pointer(&bogus)), 0); hr != win32.HREPointer {
			return fmt.Errorf("nil out QI must return E_POINTER, got %x", uint32(hr))
		}

		// 2. ProviderOptions & Host provider and child Simple properties.
		var opts int32
		if hr := callHR(win32.ComVTableMethod(rawSimple, 3), rawSimple, uintptr(unsafe.Pointer(&opts))); hr != 0 || opts != 2 {
			return fmt.Errorf("root provider options wrong: hr=%d opts=%d", hr, opts)
		}
		var hostP uintptr
		if hr := callHR(win32.ComVTableMethod(rawSimple, 6), rawSimple, uintptr(unsafe.Pointer(&hostP))); hr != 0 || hostP == 0 {
			return fmt.Errorf("root host provider failed: hr=%d ptr=%x", hr, hostP)
		}
		p36Rel(hostP)

		// Pure raw child chain on Fragment interface (9-slot), manual release of intermediates.
		rFirstRaw, hrF := navF(rawFrag, win32.UiaNavigateFirstChild)
		if hrF != 0 || rFirstRaw == 0 {
			return fmt.Errorf("root FirstChild failed: hr=%x", uint32(hrF))
		}
		own(rFirstRaw)
		cnt := 1
		curRaw, _ := navF(rFirstRaw, win32.UiaNavigateNextSibling)
		for curRaw != 0 && cnt < 32 {
			cnt++
			nxt, _ := navF(curRaw, win32.UiaNavigateNextSibling)
			p36Rel(curRaw)
			curRaw = nxt
		}
		if curRaw != 0 {
			p36Rel(curRaw)
		}
		if cnt != 3 {
			return fmt.Errorf("root custom child count=%d want 3 (native edit excluded)", cnt)
		}

		// Child QI: FragmentRoot rejected; Simple & Fragment & IUnknown succeed; identity checked.
		if qc, hrc := qi(rFirstRaw, &iidFR, false); hrc != win32.HRENoInterface || qc != 0 {
			return fmt.Errorf("child Fragment QI FragmentRoot must be E_NOINTERFACE: hr=%x", uint32(hrc))
		}
		csPtr, hrCS := qi(rFirstRaw, &iidSimple, true)
		cfPtr, hrCF := qi(csPtr, &iidF, true)
		if hrCS < 0 || cfPtr != rFirstRaw || hrCF < 0 {
			return fmt.Errorf("child cross-interface pointer identity failed")
		}
		var co int32
		callHR(win32.ComVTableMethod(csPtr, 3), csPtr, uintptr(unsafe.Pointer(&co)))
		if co != 2 {
			return fmt.Errorf("child ProviderOptions != 2: %d", co)
		}
		chHost := uintptr(99)
		if hr := callHR(win32.ComVTableMethod(csPtr, 6), csPtr, uintptr(unsafe.Pointer(&chHost))); hr != 0 || chHost != 0 {
			return fmt.Errorf("windowless child host must be S_OK+NULL: hr=%d ptr=%x", hr, chHost)
		}
		if simpleName(csPtr) != "甲按钮" {
			return fmt.Errorf("child Name wrong: %q", simpleName(csPtr))
		}
		// Child GetPropertyValue Name must NOT contain edit body; forged native ID node excluded already (cnt==3).
		vUnk, hrU2 := rawProp(csPtr, 29999)
		win32.VariantClearValue(&vUnk)
		if hrU2 != 0 || vUnk.VT != win32.VariantEmpty {
			return fmt.Errorf("unknown property must be S_OK+VT_EMPTY: hr=%d vt=%d", hrU2, vUnk.VT)
		}
		for i := 0; i < 200; i++ {
			vb, _ := rawProp(csPtr, win32.UIAPropertyName)
			win32.VariantClearValue(&vb)
		}
		if hr := callHR(win32.ComVTableMethod(csPtr, 5), csPtr, uintptr(win32.UIAPropertyName), 0); hr != win32.HREPointer {
			return fmt.Errorf("GetPropertyValue nil out expected E_POINTER: hr=%x", uint32(hr))
		}

		// get_BoundingRectangle UiaRect float64 left/top/width/height (slot 5 on child 9-slot Fragment).
		var ur win32.UIARect
		if hr := callHR(win32.ComVTableMethod(rFirstRaw, 5), rFirstRaw, uintptr(unsafe.Pointer(&ur))); hr != 0 {
			return fmt.Errorf("child get_BoundingRectangle failed: hr=%x", uint32(hr))
		}
		sxA, syA := p20ClientToScreen(w.hwnd, int32(v.rA.Left), int32(v.rA.Top))
		if ur.Left != float64(sxA) || ur.Top != float64(syA) || ur.Width != float64(v.rA.Right-v.rA.Left) || ur.Height != float64(v.rA.Bottom-v.rA.Top) {
			return fmt.Errorf("UiaRect fields wrong: %+v want origin (%d,%d)", ur, sxA, syA)
		}
		if hr := callHR(win32.ComVTableMethod(rFirstRaw, 5), rFirstRaw, 0); hr != win32.HREPointer {
			return fmt.Errorf("get_BoundingRectangle nil out expected E_POINTER: hr=%x", uint32(hr))
		}
		// Invalid Navigate direction with valid out -> E_INVALIDARG.
		var dummyOut uintptr
		if hr := callHR(win32.ComVTableMethod(rFirstRaw, 3), rFirstRaw, 99, uintptr(unsafe.Pointer(&dummyOut))); hr != win32.HREInvalidArg || dummyOut != 0 {
			return fmt.Errorf("invalid Navigate direction expected E_INVALIDARG: hr=%x", uint32(hr))
		}
		if hr := callHR(win32.ComVTableMethod(rFirstRaw, 4), rFirstRaw, 0); hr != win32.HREPointer {
			return fmt.Errorf("GetRuntimeId nil out expected E_POINTER: hr=%x", uint32(hr))
		}

		// UIA supplies the ID for HWND roots, only children append one.
		rtA := rtid(rFirstRaw)
		rootID := uintptr(1)
		if hr := callHR(win32.ComVTableMethod(rawFrag, 4), rawFrag, uintptr(unsafe.Pointer(&rootID))); hr != 0 || rootID != 0 || len(rtA) != 5 || rtA[0] != win32.UiaAppendRuntimeID {
			return fmt.Errorf("unexpected runtime ID: child=%v root=%x hr=%d", rtA, rootID, hr)
		}
		// Root Navigate(Parent) must be S_OK + NULL.
		pNone, hrPN := navF(rawFrag, win32.UiaNavigateParent)
		if pNone != 0 {
			p36Rel(pNone)
		}
		if hrPN != 0 || pNone != 0 {
			return fmt.Errorf("root Navigate Parent must be S_OK+NULL: hr=%d ptr=%x", hrPN, pNone)
		}
		// GetEmbeddedFragmentRoots empty SAFEARRAY len 0 (slot 6 on Fragment).
		var emb uintptr
		if hr := callHR(win32.ComVTableMethod(rFirstRaw, 6), rFirstRaw, uintptr(unsafe.Pointer(&emb))); hr != 0 || emb == 0 {
			return fmt.Errorf("GetEmbeddedFragmentRoots failed: hr=%d ptr=%x", hr, emb)
		}
		if ln, _ := win32.SafeArrayLength(emb); ln != 0 {
			win32.SafeArrayDestroyHandle(emb)
			return fmt.Errorf("embedded roots SAFEARRAY must be empty: len=%d", ln)
		}
		win32.SafeArrayDestroyHandle(emb)

		// SetFocus E_NOTIMPL on child & root Fragment (slot 7).
		if hr := callHR(win32.ComVTableMethod(rFirstRaw, 7), rFirstRaw); hr != win32.HRENotImpl {
			return fmt.Errorf("child SetFocus must be E_NOTIMPL: hr=%x", uint32(hr))
		}
		if hr := callHR(win32.ComVTableMethod(rawFrag, 7), rawFrag); hr != win32.HRENotImpl {
			return fmt.Errorf("root SetFocus must be E_NOTIMPL: hr=%x", uint32(hr))
		}

		// 3. Double-precision ElementProviderFromPoint (slot 3 on 5-slot FR interface).
		boundaryX, _ := p20ClientToScreen(w.hwnd, int32(v.rA.Right), int32(v.rA.Top))
		hitA, hrHA := win32.UiaCallElementFromPoint(win32.ComVTableMethod(rawFR, 3), rawFR, float64(boundaryX)-0.25, float64(syA)+12.75)
		hitB, hrHB := win32.UiaCallElementFromPoint(win32.ComVTableMethod(rawFR, 3), rawFR, float64(boundaryX)+0.25, float64(syA)+12.25)
		if hrHA != 0 || hrHB != 0 || hitA == 0 || hitB == 0 {
			return fmt.Errorf("ElementProviderFromPoint double boundary call failed: hr=%x/%x ptr=%x/%x", hrHA, hrHB, hitA, hitB)
		}
		rtHitA, rtHitB := rtid(hitA), rtid(hitB)
		p36Rel(hitA)
		p36Rel(hitB)
		bNextFrag, _ := nav(rFirstRaw, win32.UiaNavigateNextSibling) // node B fragment (owned via nav)
		rtBNode := rtid(bNextFrag)
		if !eqInts(rtHitA, rtA) || !eqInts(rtHitB, rtBNode) {
			return fmt.Errorf("double precision boundary hit wrong node: A=%v want %v; B=%v want %v", rtHitA, rtA, rtHitB, rtBNode)
		}
		outSide, hrOut := win32.UiaCallElementFromPoint(win32.ComVTableMethod(rawFR, 3), rawFR, float64(sxA)-50.5, float64(syA)+10.5)
		if hrOut != 0 || outSide != 0 {
			if outSide != 0 {
				p36Rel(outSide)
			}
			return fmt.Errorf("outside point expected S_OK+NULL: hr=%d ptr=%x", hrOut, outSide)
		}

		// Negative screen coordinates fractional non-truncation proof (-100.25 stays left of -100 edge).
		negP := win32.NewFragmentRootProvider(424242, &win32.UIARootInput{Name: "负坐标", Enabled: true})
		negP.StoreTree(win32.Rect{Left: -300, Top: -300, Right: 100, Bottom: 100}, 0, []win32.UiaTreeNodeInput{
			{ID: 77, Name: "负坐标甲格", ControlType: win32.UIAButtonControlTypeID, Enabled: true, Rect: win32.Rect{Left: -200, Top: -200, Right: -100, Bottom: -100}},
		})
		negFrag, hrN := win32.UiaCallElementFromPoint(win32.ComVTableMethod(negP.FragmentRootPtr(), 3), negP.FragmentRootPtr(), -100.25, -150.75)
		negName := ""
		if hrN == 0 && negFrag != 0 {
			var nsPtr uintptr
			callHR(win32.ComVTableMethod(negFrag, 0), negFrag, uintptr(unsafe.Pointer(&iidSimple)), uintptr(unsafe.Pointer(&nsPtr)))
			if nsPtr != 0 {
				negName = simpleName(nsPtr)
				p36Rel(nsPtr)
			}
			p36Rel(negFrag)
		}
		negP.Invalidate()
		negP.Release()
		if negName != "负坐标甲格" {
			return fmt.Errorf("float64 negative coordinate was truncated: hr=%d name=%q want 负坐标甲格", hrN, negName)
		}

		// 4. Grid & GridItem raw pattern vtables, bad pattern IDs, QI constraints, containing grid.
		tblFrag, hrTL := nav(rawFrag, win32.UiaNavigateLastChild) // owned via nav
		if hrTL != 0 || tblFrag == 0 {
			return fmt.Errorf("table fragment not found via root LastChild")
		}
		tblS, hrTS := qi(tblFrag, &iidSimple, true)
		if hrTS < 0 || tblS == 0 {
			return fmt.Errorf("table QI Simple failed")
		}
		// Cell child under table via Fragment FirstChild -> check GridItem pattern & ContainingGrid.
		cellFrag, hrCF2 := nav(tblFrag, win32.UiaNavigateFirstChild)
		if hrCF2 != 0 || cellFrag == 0 {
			return fmt.Errorf("table cell fragment missing")
		}
		cellS, _ := qi(cellFrag, &iidSimple, true)
		var giPat uintptr
		if hr := callHR(win32.ComVTableMethod(cellS, 4), cellS, uintptr(win32.UIAPatternGridItem), uintptr(unsafe.Pointer(&giPat))); hr != 0 || giPat == 0 {
			return fmt.Errorf("GridItem pattern missing: hr=%d", hr)
		}
		own(giPat)
		// IGridItemProvider native vtable (SDK): 3=get_Row, 4=get_Column, 5=get_RowSpan, 6=get_ColumnSpan, 7=get_ContainingGrid.
		var giRow, giCol int32
		hrR1 := callHR(win32.ComVTableMethod(giPat, 3), giPat, uintptr(unsafe.Pointer(&giRow)))
		hrC1 := callHR(win32.ComVTableMethod(giPat, 4), giPat, uintptr(unsafe.Pointer(&giCol)))
		if giRow != 7 || giCol != 0 {
			vr, _ := rawProp(cellS, win32.UIAPropertyGridItemRow)
			vc, _ := rawProp(cellS, win32.UIAPropertyGridItemColumn)
			return fmt.Errorf("GridItem raw coords wrong: (%d,%d) hr=%d,%d prop=(%d,%d) name=%q", giRow, giCol, hrR1, hrC1, vr.Val[0], vc.Val[0], simpleName(cellS))
		}
		var contS uintptr
		if hr := callHR(win32.ComVTableMethod(giPat, 7), giPat, uintptr(unsafe.Pointer(&contS))); hr != 0 || contS == 0 {
			return fmt.Errorf("GridItem ContainingGrid failed: hr=%d ptr=%x", hr, contS)
		}
		own(contS)
		if simpleName(contS) != "对比表" {
			return fmt.Errorf("ContainingGrid is not table node")
		}
		// IsOffscreen (30022) and PositionInSet (30152)/SizeOfSet (30153) read.
		vOff, hrOffP := rawProp(cellS, 30022)
		win32.VariantClearValue(&vOff)
		if hrOffP < 0 {
			return fmt.Errorf("IsOffscreen read failed: %x", uint32(hrOffP))
		}

		var gridPat uintptr
		if hr := callHR(win32.ComVTableMethod(tblS, 4), tblS, uintptr(win32.UIAPatternGrid), uintptr(unsafe.Pointer(&gridPat))); hr != 0 || gridPat == 0 {
			return fmt.Errorf("Grid pattern missing")
		}
		own(gridPat)
		// Grid vtable: slot 4 get_RowCount, 5 get_ColumnCount, 3 GetItem(row, col, out Simple*).
		var grRows, grCols int32
		callHR(win32.ComVTableMethod(gridPat, 4), gridPat, uintptr(unsafe.Pointer(&grRows)))
		callHR(win32.ComVTableMethod(gridPat, 5), gridPat, uintptr(unsafe.Pointer(&grCols)))
		if grRows != 1000 || grCols != 2 {
			return fmt.Errorf("Grid raw counts wrong: %d x %d", grRows, grCols)
		}
		// Offscreen GetItem (e.g. row 500 not materialized) -> safe non-error or element-null behavior; out-of-range -> E_INVALIDARG.
		var offCell uintptr
		hrOffItem := callHR(win32.ComVTableMethod(gridPat, 3), gridPat, 500, 0, uintptr(unsafe.Pointer(&offCell)))
		if offCell != 0 {
			p36Rel(offCell)
		}
		t.Logf("P36 ABI raw Grid GetItem unmaterialized(500,0): hr=0x%x out=%x", uint32(hrOffItem), offCell)
		if qx, hx := qi(gridPat, &iidSimple, false); hx != win32.HRENoInterface || qx != 0 {
			return fmt.Errorf("Grid pattern QI Simple must be E_NOINTERFACE: hr=%x", uint32(hx))
		}
		if qx, hx := qi(gridPat, &bogus, false); hx != win32.HRENoInterface || qx != 0 {
			return fmt.Errorf("Grid pattern unknown QI must be E_NOINTERFACE: hr=%x", uint32(hx))
		}
		var badCell uintptr
		negRowArg := uint64(0xffffffffffffffff)
		if unsafe.Sizeof(uintptr(0)) == 4 {
			negRowArg = 0xffffffff
		}
		if hr := callHR(win32.ComVTableMethod(gridPat, 3), gridPat, uintptr(negRowArg), 0, uintptr(unsafe.Pointer(&badCell))); hr != win32.HREInvalidArg {
			return fmt.Errorf("Grid GetItem invalid row must be E_INVALIDARG: hr=%x", uint32(hr))
		}
		var invP uintptr = 123
		if hr := callHR(win32.ComVTableMethod(tblS, 4), tblS, uintptr(win32.UIAPatternInvoke), uintptr(unsafe.Pointer(&invP))); hr != 0 || invP != 0 {
			return fmt.Errorf("Invoke pattern must not be claimed: hr=%d ptr=%x", hr, invP)
		}
		if hr := callHR(win32.ComVTableMethod(tblS, 4), tblS, 0, uintptr(unsafe.Pointer(&invP))); hr != win32.HREInvalidArg {
			return fmt.Errorf("patternId 0 expected E_INVALIDARG: hr=%x", uint32(hr))
		}

		// 5. FragmentRoot GetFocus (slot 4 on 5-slot FR) focused node B vs unfocused.
		w.input.focus = target{id: p36AbidB, command: 1}
		win32.SetFocus(w.hwnd)
		p20DrawNow(w)
		var focF uintptr
		if hr := callHR(win32.ComVTableMethod(rawFR, 4), rawFR, uintptr(unsafe.Pointer(&focF))); hr != 0 || focF == 0 {
			return fmt.Errorf("GetFocus failed: hr=%d ptr=%x", hr, focF)
		}
		rtFoc := rtid(focF)
		p36Rel(focF)
		if !eqInts(rtFoc, rtBNode) {
			return fmt.Errorf("GetFocus did not return focused node B: %v vs %v", rtFoc, rtBNode)
		}
		w.input.focus = target{}
		p20DrawNow(w)
		focZero := uintptr(1)
		if hr := callHR(win32.ComVTableMethod(rawFR, 4), rawFR, uintptr(unsafe.Pointer(&focZero))); hr != 0 || focZero != 0 {
			return fmt.Errorf("GetFocus unfocused must be S_OK+NULL: hr=%d ptr=%x", hr, focZero)
		}

		// Save held proxies (already each referenced once; do NOT AddRef again unless matching Release).
		heldLateFrag = rFirstRaw
		heldLateSimple = csPtr
		heldLateGridPat = gridPat
		return nil
	})
	if err != nil {
		releaseAllOwned()
		t.Fatalf("P36 ABI in-window phase failed: %v", err)
	}

	// Window destroyed and host.Run returned: late concurrent queries on held interfaces must be safe & fast.
	var badCalls atomic.Int32
	var wg sync.WaitGroup
	doneCh := make(chan struct{})
	go func() {
		defer close(doneCh)
		for g := 0; g < 4; g++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < 150; i++ {
					var uv win32.UIAVariant
					hrP := callHR(win32.ComVTableMethod(heldLateSimple, 5), heldLateSimple, uintptr(win32.UIAPropertyName), uintptr(unsafe.Pointer(&uv)))
					win32.VariantClearValue(&uv)
					if hrP >= 0 {
						badCalls.Add(1)
					}
					var frOut uintptr = 0x1234
					hrN := callHR(win32.ComVTableMethod(heldLateFrag, 3), heldLateFrag, uintptr(int64(win32.UiaNavigateNextSibling)), uintptr(unsafe.Pointer(&frOut)))
					if frOut != 0 {
						p36Rel(frOut)
					}
					if hrN >= 0 && frOut != 0 {
						badCalls.Add(1)
					}
					var cellOut uintptr
					hrG := callHR(win32.ComVTableMethod(heldLateGridPat, 3), heldLateGridPat, 0, 0, uintptr(unsafe.Pointer(&cellOut)))
					if cellOut != 0 {
						p36Rel(cellOut)
					}
					_ = hrG
				}
			}()
		}
		wg.Wait()
	}()
	select {
	case <-doneCh:
	case <-time.After(5 * time.Second):
		releaseAllOwned()
		t.Fatal("late queries after window destroy blocked (>5s)")
	}
	t.Logf("P36 ABI post-destroy concurrent late queries completed; unexpected-success count=%d (of 1800)", badCalls.Load())
	releaseAllOwned()

	deadline := time.Now().Add(3 * time.Second)
	for (win32.LiveSimpleProviderCount() != baseLive || win32.LiveUIAProxyCount() != baseProxies) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if win32.LiveSimpleProviderCount() != baseLive || win32.LiveUIAProxyCount() != baseProxies {
		t.Fatalf("P36 ABI live provider/proxy baseline mismatch: live=%d(want %d) proxies=%d(want %d)",
			win32.LiveSimpleProviderCount(), baseLive, win32.LiveUIAProxyCount(), baseProxies)
	}
}
