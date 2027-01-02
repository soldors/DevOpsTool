package win32

// Read-only UI Automation fragment tree provider.
// Verified against Windows SDK 10.0.26100.0 UIAutomationCore.h:
// - IRawElementProviderSimple: 7 slots (QI/AddRef/Release + ProviderOptions/Pattern/Property/Host).
// - IRawElementProviderFragment: 9 slots (IUnknown 3 + Navigate/GetRuntimeId/get_BoundingRectangle/
//   GetEmbeddedFragmentRoots/SetFocus/get_FragmentRoot). Inherits IUnknown directly!
// - IRawElementProviderFragmentRoot: 5 slots (IUnknown 3 + ElementProviderFromPoint/GetFocus).
//   Inherits IUnknown directly!
// - UiaReturnRawElementProvider takes IRawElementProviderSimple*; UIA then QIs for
//   IRawElementProviderFragment / IRawElementProviderFragmentRoot on that object.
//
// Standard COM multi-interface model:
// - Root SimpleProvider has three interface pointers (simple, rootFrag, rootFR) sharing
//   SimpleProvider COM refs and returning distinct typed interface pointers from QI.
// - Child FragmentProvider has two interface pointers (simple, frag) sharing proxyCore refs.
// - Pattern providers (Grid / GridItem) are separate COM interface objects (uia_patterns_windows.go).
// - COM callbacks only Load() immutable snapshots; they never touch HWND, Frame or UI objects.
//
// Double-precision ElementProviderFromPoint:
// - amd64: one process-lifetime RX trampoline converts XMM1/XMM2 to a 3-pointer-arg Go
//   NewCallback (Go's NewCallback rejects float64 parameters on amd64).
// - 386: stdcall stack passes doubles as two 32-bit words, read directly by NewCallback.

import (
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	UiaAppendRuntimeID int32 = 3

	UiaNavigateParent          int32 = 0
	UiaNavigateNextSibling     int32 = 1
	UiaNavigatePreviousSibling int32 = 2
	UiaNavigateFirstChild      int32 = 3
	UiaNavigateLastChild       int32 = 4

	UIAPropertyIsControlElement int32 = 30016
	UIAPropertyIsContentElement int32 = 30017
	UIAPropertyIsOffscreen      int32 = 30022
	UIAPropertyPositionInSet    int32 = 30152
	UIAPropertySizeOfSet        int32 = 30153

	UIAPropertyGridRowCount    int32 = 30062
	UIAPropertyGridColumnCount int32 = 30063
	UIAPropertyGridItemRow     int32 = 30064
	UIAPropertyGridItemColumn  int32 = 30065
	UIAPropertyGridItemRowSpan int32 = 30066
	UIAPropertyGridItemColSpan int32 = 30067

	UIAPatternInvoke   int32 = 10000
	UIAPatternGrid     int32 = 10006
	UIAPatternGridItem int32 = 10007

	UIAWindowControlTypeID      int32 = 50032
	UIAButtonControlTypeID      int32 = 50000
	UIACheckBoxControlTypeID    int32 = 50002
	UIAEditControlTypeID        int32 = 50004
	UIAListItemControlTypeID    int32 = 50007
	UIARadioButtonControlTypeID int32 = 50013
	UIAStatusBarControlTypeID   int32 = 50017
	UIATabItemControlTypeID     int32 = 50019
	UIATextControlTypeID        int32 = 50020
	UIACustomControlTypeID      int32 = 50025
	UIAGroupControlTypeID       int32 = 50026
	UIADataGridControlTypeID    int32 = 50028
	UIADataItemControlTypeID    int32 = 50029
	UIAHeaderControlTypeID      int32 = 50034
	UIAHeaderItemControlTypeID  int32 = 50035
	UIATableControlTypeID       int32 = 50036
)

var (
	iidRawFragment = windows.GUID{
		Data1: 0xf706<<16 | 0x3da8,
		Data2: 0x8359,
		Data3: 0x439c,
		Data4: [8]byte{0x92, 0x97, 0xbb, 0xc5, 0x29, 0x9a, 0x7d, 0x87},
	}
	iidRawFragmentRoot = windows.GUID{
		Data1: 0x620c<<16 | 0xe2a5,
		Data2: 0xab8f,
		Data3: 0x40a9,
		Data4: [8]byte{0x86, 0xcb, 0xde, 0x3c, 0x75, 0x59, 0x9b, 0x58},
	}
)

func UIAIIDFragment() windows.GUID     { return iidRawFragment }
func UIAIIDFragmentRoot() windows.GUID { return iidRawFragmentRoot }

// UIAIIDSimple returns IID_IRawElementProviderSimple by value.
func UIAIIDSimple() windows.GUID { return iidRawElementProviderSimple }

// UIAIIDUnknown returns IID_IUnknown by value.
func UIAIIDUnknown() windows.GUID { return iidIUnknown }

// UIARect matches C struct UiaRect (4 doubles = 32 bytes on both 386 and amd64).
type UIARect struct {
	Left, Top, Width, Height float64
}

type uiaDoublePair struct{ X, Y float64 }

// UiaTreeNodeInput is one immutable per-frame node input supplied by host on UI thread.
type UiaTreeNodeInput struct {
	ID, ParentID     uint64
	Name             string
	ControlType      int32
	Enabled          bool
	Focused          bool
	Focusable        bool
	Rect             Rect
	PosInSet         int32
	SetSize          int32
	IsGrid           bool
	GridRows         int32
	GridCols         int32
	IsGridItem       bool
	Row, Col         int32
	RowSpan, ColSpan int32
	GridID           uint64
}

type gridCellKey struct{ r, c int32 }

type uiaNode struct {
	id, parentID                uint64
	firstChild, lastChild       uint64
	nextSibling, prevSibling    uint64
	name                        string
	controlType                 int32
	enabled, focused, focusable bool
	rect                        Rect
	posInSet, setSize           int32
	isGrid                      bool
	gridRows, gridCols          int32
	isGridItem                  bool
	row, col, rowSpan, colSpan  int32
	gridID                      uint64
}

type uiaTreeState struct {
	rootRect   Rect
	focusedID  uint64
	key0, key1 int32
	byID       map[uint64]*uiaNode
	roots      []*uiaNode
	order      []*uiaNode
	gridMaps   map[uint64]map[gridCellKey]*uiaNode
}

func newUiaTreeState(key0, key1 int32, rootRect Rect, focusedID uint64, inputs []UiaTreeNodeInput) *uiaTreeState {
	s := &uiaTreeState{
		rootRect: rootRect, focusedID: focusedID, key0: key0, key1: key1,
		byID:     make(map[uint64]*uiaNode, len(inputs)),
		gridMaps: make(map[uint64]map[gridCellKey]*uiaNode),
	}
	ids := make([]uint64, 0, len(inputs))
	declaredParent := make(map[uint64]uint64, len(inputs))
	declaredGridID := make(map[uint64]uint64, len(inputs))
	for _, in := range inputs {
		if in.ID == 0 {
			continue
		}
		if _, dup := s.byID[in.ID]; dup {
			continue
		}
		n := &uiaNode{
			id: in.ID, name: in.Name, controlType: in.ControlType,
			enabled: in.Enabled, focused: in.Focused, focusable: in.Focusable, rect: in.Rect,
			posInSet: in.PosInSet, setSize: in.SetSize,
			isGrid: in.IsGrid, gridRows: in.GridRows, gridCols: in.GridCols,
			isGridItem: in.IsGridItem, row: in.Row, col: in.Col, rowSpan: in.RowSpan, colSpan: in.ColSpan,
		}
		if n.rowSpan <= 0 {
			n.rowSpan = 1
		}
		if n.colSpan <= 0 {
			n.colSpan = 1
		}
		s.byID[n.id] = n
		ids = append(ids, n.id)
		declaredParent[n.id] = in.ParentID
		declaredGridID[n.id] = in.GridID
	}

	kids := make(map[uint64][]uint64)
	rootIDs := make([]uint64, 0)
	for _, id := range ids {
		p := declaredParent[id]
		if p == 0 || p == id || s.byID[p] == nil {
			rootIDs = append(rootIDs, id)
		} else {
			kids[p] = append(kids[p], id)
		}
	}

	visited := make(map[uint64]bool, len(ids))
	var visit func(n *uiaNode, parent uint64)
	visit = func(n *uiaNode, parent uint64) {
		if n == nil || visited[n.id] {
			return
		}
		visited[n.id] = true
		n.parentID = parent
		s.order = append(s.order, n)
		for _, cid := range kids[n.id] {
			if !visited[cid] {
				visit(s.byID[cid], n.id)
			}
		}
	}
	for _, id := range rootIDs {
		visit(s.byID[id], 0)
	}
	for _, id := range ids {
		if !visited[id] {
			visit(s.byID[id], 0)
		}
	}

	// Each node has at most one incoming link in the resolved tree: parentID chains are acyclic.
	childLists := make(map[uint64][]uint64, len(s.order))
	rootIDsClean := make([]uint64, 0)
	for _, n := range s.order {
		n.firstChild, n.lastChild, n.nextSibling, n.prevSibling = 0, 0, 0, 0
		if n.parentID == 0 {
			rootIDsClean = append(rootIDsClean, n.id)
		} else {
			childLists[n.parentID] = append(childLists[n.parentID], n.id)
		}
	}
	s.roots = s.roots[:0]
	for _, id := range rootIDsClean {
		s.roots = append(s.roots, s.byID[id])
	}
	linkList := func(list []uint64) {
		for i, id := range list {
			n := s.byID[id]
			if i > 0 {
				n.prevSibling = list[i-1]
			}
			if i+1 < len(list) {
				n.nextSibling = list[i+1]
			}
		}
	}
	linkList(rootIDsClean)
	for parentID, list := range childLists {
		p := s.byID[parentID]
		if len(list) > 0 && p != nil {
			p.firstChild = list[0]
			p.lastChild = list[len(list)-1]
		}
		linkList(list)
	}

	for _, n := range s.order {
		if !n.isGridItem {
			continue
		}
		gid := declaredGridID[n.id]
		valid := func(id uint64) bool { g := s.byID[id]; return id != 0 && g != nil && g.isGrid }
		if !valid(gid) {
			gid = 0
			for p := n.parentID; p != 0; p = s.byID[p].parentID {
				pn := s.byID[p]
				if pn == nil {
					break
				}
				if pn.isGrid {
					gid = p
					break
				}
			}
		}
		if valid(gid) {
			n.gridID = gid
			m := s.gridMaps[gid]
			if m == nil {
				m = make(map[gridCellKey]*uiaNode)
				s.gridMaps[gid] = m
			}
			m[gridCellKey{n.row, n.col}] = n
		}
	}
	return s
}

func (s *uiaTreeState) rootFirstChild() uint64 {
	if s == nil || len(s.roots) == 0 {
		return 0
	}
	return s.roots[0].id
}

func (s *uiaTreeState) rootLastChild() uint64 {
	if s == nil || len(s.roots) == 0 {
		return 0
	}
	return s.roots[len(s.roots)-1].id
}

// ---- Shared proxy pinning / COM lifetime core ----

type proxyCore struct {
	root      *SimpleProvider
	refs      atomic.Int32
	pin       *runtime.Pinner
	unpinOnce sync.Once
}

var (
	extraProxies     sync.Map
	liveExtraProxies atomic.Int32
)

func (c *proxyCore) init(root *SimpleProvider, self any) {
	c.root = root
	c.refs.Store(1)
	pin := new(runtime.Pinner)
	pin.Pin(self)
	c.pin = pin
	extraProxies.Store(self, struct{}{})
	liveExtraProxies.Add(1)
	root.addRef() // child/pattern proxies hold one root COM reference
}

func (c *proxyCore) release(self any) uintptr {
	if c == nil {
		return 0
	}
	n := c.refs.Add(-1)
	if n == 0 {
		c.unpinOnce.Do(func() {
			c.pin.Unpin()
			extraProxies.Delete(self)
			liveExtraProxies.Add(-1)
			c.root.release()
		})
		return 0
	}
	if n < 0 {
		return 0
	}
	return uintptr(n)
}

// LiveUIAProxyCount returns live pinned child-fragment and pattern proxy objects.
func LiveUIAProxyCount() int { return int(liveExtraProxies.Load()) }

// ---- Interface pointer holder types (each is 2 words: table + typed owner) ----

// Root has three separate interface pointers on SimpleProvider (added in win32 struct below via fields).
type rootFragInterface struct {
	table *uintptr
	owner *SimpleProvider
}

type rootFRInterface struct {
	table *uintptr
	owner *SimpleProvider
}

type childSimpleInterface struct {
	table *uintptr
	owner *FragmentProvider
}

type childFragInterface struct {
	table *uintptr
	owner *FragmentProvider
}

// FragmentProvider is one child fragment proxy with Simple (7-slot) and Fragment
// (9-slot) interface pointers sharing one COM refcount (core).
type FragmentProvider struct {
	simple childSimpleInterface
	frag   childFragInterface
	core   proxyCore
	nodeID uint64
}

func newFragmentProxy(root *SimpleProvider, id uint64) *FragmentProvider {
	fp := &FragmentProvider{nodeID: id}
	fp.simple = childSimpleInterface{table: childSimpleVTable(), owner: fp}
	fp.frag = childFragInterface{table: childFragVTable(), owner: fp}
	fp.core.init(root, fp)
	return fp
}

// SimplePtr returns IRawElementProviderSimple* pointer for this child.
func (fp *FragmentProvider) SimplePtr() uintptr {
	if fp == nil {
		return 0
	}
	return uintptr(unsafe.Pointer(&fp.simple))
}

// FragmentPtr returns IRawElementProviderFragment* pointer for this child.
func (fp *FragmentProvider) FragmentPtr() uintptr {
	if fp == nil {
		return 0
	}
	return uintptr(unsafe.Pointer(&fp.frag))
}

func (fp *FragmentProvider) AddRef() uintptr {
	if fp == nil {
		return 0
	}
	return uintptr(fp.core.refs.Add(1))
}

func (fp *FragmentProvider) Release() uintptr {
	if fp == nil {
		return 0
	}
	return fp.core.release(fp)
}

func childSimplePtrForID(root *SimpleProvider, id uint64) uintptr {
	return newFragmentProxy(root, id).SimplePtr()
}

func childFragmentPtrForID(root *SimpleProvider, id uint64) uintptr {
	return newFragmentProxy(root, id).FragmentPtr()
}

func rootFragmentPtr(p *SimpleProvider) uintptr {
	return uintptr(unsafe.Pointer(&p.rootFrag))
}

func rootFragmentRootPtr(p *SimpleProvider) uintptr {
	return uintptr(unsafe.Pointer(&p.rootFR))
}

// FragmentPtr returns root's IRawElementProviderFragment* interface pointer (for tests/inspection).
func (p *SimpleProvider) FragmentPtr() uintptr {
	if p == nil {
		return 0
	}
	return rootFragmentPtr(p)
}

// FragmentRootPtr returns root's IRawElementProviderFragmentRoot* interface pointer.
func (p *SimpleProvider) FragmentRootPtr() uintptr {
	if p == nil {
		return 0
	}
	return rootFragmentRootPtr(p)
}

// FragmentMethodEntry returns vtable entry for root Fragment (9 slots) or FragmentRoot
// when index >= 9 maps into rootFR (kept simple: indices 0..8 Fragment, 100..104 FragmentRoot
// for convenience in tests; prefer ComVTableMethod for arbitrary interface pointers).
func (p *SimpleProvider) FragmentMethodEntry(index int) uintptr {
	if p == nil || index < 0 || index >= 9 {
		return 0
	}
	initTreeVTables()
	return rootFragTable[index]
}

// ---- Vtables ----

var (
	treeVTOnce sync.Once

	rootSimpleTable [7]uintptr
	rootFragTable   [9]uintptr
	rootFRTable     [5]uintptr
	childSimpleTbl  [7]uintptr
	childFragTable  [9]uintptr

	fragWideCb        uintptr
	fragStackCb       uintptr
	fromPointOnce     sync.Once
	fromPointStubAddr uintptr
)

func simpleEntry(i int) uintptr {
	initSimpleTable()
	return simpleTable[i]
}

func initTreeVTables() {
	treeVTOnce.Do(func() {
		childSimpleTbl = [7]uintptr{
			syscall.NewCallback(comChildSimpleQI),
			syscall.NewCallback(comChildSimpleAddRef),
			syscall.NewCallback(comChildSimpleRelease),
			syscall.NewCallback(comChildSimpleOptions),
			syscall.NewCallback(comChildSimplePattern),
			syscall.NewCallback(comChildSimpleProperty),
			syscall.NewCallback(comChildSimpleHost),
		}
		childFragTable = [9]uintptr{
			syscall.NewCallback(comChildFragQI),
			syscall.NewCallback(comChildFragAddRef),
			syscall.NewCallback(comChildFragRelease),
			syscall.NewCallback(comChildFragNavigate),
			syscall.NewCallback(comChildFragGetRuntimeID),
			syscall.NewCallback(comChildFragGetBoundingRect),
			syscall.NewCallback(comChildFragGetEmbeddedRoots),
			syscall.NewCallback(comChildFragSetFocus),
			syscall.NewCallback(comChildFragGetFragmentRoot),
		}
		rootSimpleTable = [7]uintptr{
			syscall.NewCallback(comRootSimpleQI),
			simpleEntry(1),
			simpleEntry(2),
			simpleEntry(3),
			simpleEntry(4),
			simpleEntry(5),
			simpleEntry(6),
		}
		rootFragTable = [9]uintptr{
			syscall.NewCallback(comRootFragQI),
			syscall.NewCallback(comRootFragAddRef),
			syscall.NewCallback(comRootFragRelease),
			syscall.NewCallback(comRootFragNavigate),
			syscall.NewCallback(comRootFragGetRuntimeID),
			syscall.NewCallback(comRootFragGetBoundingRect),
			syscall.NewCallback(comRootFragGetEmbeddedRoots),
			syscall.NewCallback(comRootFragSetFocus),
			syscall.NewCallback(comRootFragGetFragmentRoot),
		}
		fragWideCb = syscall.NewCallback(comFRFromPointWide)
		fragStackCb = syscall.NewCallback(comFRFromPointStack)
		rootFRTable = [5]uintptr{
			syscall.NewCallback(comRootFRQI),
			syscall.NewCallback(comRootFRAddRef),
			syscall.NewCallback(comRootFRRelease),
			fragmentFromPointVTableEntry(),
			syscall.NewCallback(comRootFRGetFocus),
		}
	})
}

func childSimpleVTable() *uintptr { initTreeVTables(); return &childSimpleTbl[0] }
func childFragVTable() *uintptr   { initTreeVTables(); return &childFragTable[0] }
func rootSimpleVTable() *uintptr  { initTreeVTables(); return &rootSimpleTable[0] }
func rootFragVTable() *uintptr    { initTreeVTables(); return &rootFragTable[0] }
func rootFRVTable() *uintptr      { initTreeVTables(); return &rootFRTable[0] }

func fragmentFromPointVTableEntry() uintptr {
	if unsafe.Sizeof(uintptr(0)) == 4 {
		return fragStackCb
	}
	fromPointOnce.Do(func() {
		fromPointStubAddr = buildAmd64FromPointTrampoline(fragWideCb)
	})
	if fromPointStubAddr != 0 {
		return fromPointStubAddr
	}
	// Safe non-crashing fallback: callable stub returning E_NOTIMPL.
	return syscall.NewCallback(func(this *rootFRInterface) uintptr {
		return hrToUint(HRENotImpl)
	})
}

// buildAmd64FromPointTrampoline returns executable address of 41-byte stub converting
// hardware (RCX=this, XMM1=x, XMM2=y, R9=out) into Go callback (RCX=this, RDX=&{x,y}, R8=out).
func buildAmd64FromPointTrampoline(goCallback uintptr) uintptr {
	if runtime.GOARCH != "amd64" || goCallback == 0 {
		return 0
	}
	code := []byte{
		0x48, 0x83, 0xEC, 0x38, // sub rsp, 56
		0xF2, 0x0F, 0x11, 0x4C, 0x24, 0x20, // movsd [rsp+32], xmm1
		0xF2, 0x0F, 0x11, 0x54, 0x24, 0x28, // movsd [rsp+40], xmm2
		0x48, 0x8D, 0x54, 0x24, 0x20, // lea rdx, [rsp+32]
		0x4D, 0x89, 0xC8, // mov r8, r9
		0x48, 0xB8, // movabs rax, imm64
	}
	immOff := len(code)
	code = append(code, 0, 0, 0, 0, 0, 0, 0, 0)
	code = append(code, 0xFF, 0xD0)             // call rax
	code = append(code, 0x48, 0x83, 0xC4, 0x38) // add rsp, 56
	code = append(code, 0xC3)                   // ret
	addr := uint64(goCallback)
	for i := 0; i < 8; i++ {
		code[immOff+i] = byte(addr >> uint(8*i))
	}
	return execMemoryFromBytes(code)
}

var (
	kernel32ForExec       = windows.NewLazySystemDLL("kernel32.dll")
	procVirtualAlloc      = kernel32ForExec.NewProc("VirtualAlloc")
	procVirtualProtect    = kernel32ForExec.NewProc("VirtualProtect")
	procFlushInstructions = kernel32ForExec.NewProc("FlushInstructionCache")
)

func execMemoryFromBytes(code []byte) uintptr {
	if len(code) == 0 || procVirtualAlloc.Find() != nil || procVirtualProtect.Find() != nil || procFlushInstructions.Find() != nil {
		return 0
	}
	mem, _, _ := procVirtualAlloc.Call(0, uintptr(len(code)), 0x1000, 0x04) // MEM_COMMIT, PAGE_READWRITE
	if mem == 0 {
		return 0
	}
	copy(unsafe.Slice(addrPtr[byte](mem), len(code)), code)
	var oldProt uint32
	ok, _, _ := procVirtualProtect.Call(mem, uintptr(len(code)), 0x20, uintptr(unsafe.Pointer(&oldProt))) // PAGE_EXECUTE_READ
	if ok != 0 {
		ok, _, _ = procFlushInstructions.Call(uintptr(windows.CurrentProcess()), mem, uintptr(len(code)))
	}
	if ok == 0 {
		_ = windows.VirtualFree(mem, 0, windows.MEM_RELEASE)
		return 0
	}
	return mem
}

// NewFragmentRootProvider creates a pinned root provider with Simple (7), Fragment (9)
// and FragmentRoot (5) interface pointers wired via QI. Root Simple methods and
// properties remain identical to SimpleProvider.
func NewFragmentRootProvider(hwnd uintptr, initial *UIARootInput) *SimpleProvider {
	p := newSimpleProvider(hwnd, initial)
	p.simple.table = rootSimpleVTable()
	p.rootFrag = rootFragInterface{table: rootFragVTable(), owner: p}
	p.rootFR = rootFRInterface{table: rootFRVTable(), owner: p}
	p.treeKey0 = int32(uint32(hwnd))
	p.treeKey1 = int32(nextFragmentRootKey.Add(1))
	return p
}

var nextFragmentRootKey atomic.Uint32

// StoreTree atomically publishes immutable fragment tree (nil/empty inputs -> empty child list).
func (p *SimpleProvider) StoreTree(rootRect Rect, focusedID uint64, inputs []UiaTreeNodeInput) {
	if p == nil {
		return
	}
	p.tree.Store(newUiaTreeState(p.treeKey0, p.treeKey1, rootRect, focusedID, inputs))
}

// ClearTree removes published subtree without invalidating root Simple properties.
func (p *SimpleProvider) ClearTree() {
	if p != nil {
		p.tree.Store(nil)
	}
}

// ---- Root Simple interface QI (slot 0 of rootSimpleTable; slots 1..6 from simpleTable) ----

func comRootSimpleQI(this *simpleInterface, iid *windows.GUID, out *uintptr) uintptr {
	if this == nil || this.owner == nil || out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	if iid == nil {
		return hrToUint(HREPointer)
	}
	p := this.owner
	switch *iid {
	case iidIUnknown, iidRawElementProviderSimple:
		*out = p.Ptr()
		p.addRef()
		return hrToUint(HRESuccess)
	case iidRawFragment:
		*out = rootFragmentPtr(p)
		p.addRef()
		return hrToUint(HRESuccess)
	case iidRawFragmentRoot:
		*out = rootFragmentRootPtr(p)
		p.addRef()
		return hrToUint(HRESuccess)
	default:
		return hrToUint(HRENoInterface)
	}
}

// ---- Root Fragment (9-slot) callbacks (*rootFragInterface) ----

func comRootFragQI(this *rootFragInterface, iid *windows.GUID, out *uintptr) uintptr {
	if this == nil || this.owner == nil || out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	if iid == nil {
		return hrToUint(HREPointer)
	}
	p := this.owner
	switch *iid {
	case iidIUnknown, iidRawElementProviderSimple:
		*out = p.Ptr()
	case iidRawFragment:
		*out = rootFragmentPtr(p)
	case iidRawFragmentRoot:
		*out = rootFragmentRootPtr(p)
	default:
		return hrToUint(HRENoInterface)
	}
	p.addRef()
	return hrToUint(HRESuccess)
}

func comRootFragAddRef(this *rootFragInterface) uintptr {
	if this == nil || this.owner == nil {
		return 0
	}
	return this.owner.addRef()
}

func comRootFragRelease(this *rootFragInterface) uintptr {
	if this == nil || this.owner == nil {
		return 0
	}
	return this.owner.release()
}

func validRootTree(p *SimpleProvider) *uiaTreeState {
	if p == nil || p.state.Load() == nil {
		return nil
	}
	return p.tree.Load()
}

func comRootFragNavigate(this *rootFragInterface, dir int32, out *uintptr) uintptr {

	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	t := validRootTree(this.owner)
	if t == nil {
		return hrToUint(HRElementNotAvailable)
	}
	p := this.owner
	switch dir {
	case UiaNavigateFirstChild:
		if id := t.rootFirstChild(); id != 0 {
			*out = childFragmentPtrForID(p, id)
		}
	case UiaNavigateLastChild:
		if id := t.rootLastChild(); id != 0 {
			*out = childFragmentPtrForID(p, id)
		}
	case UiaNavigateParent, UiaNavigateNextSibling, UiaNavigatePreviousSibling:
	default:
		return hrToUint(HREInvalidArg)
	}
	return hrToUint(HRESuccess)
}

func childRuntimeID(key0, key1 int32, id uint64) (uintptr, int32) {
	return safeArrayCreateI4([]int32{UiaAppendRuntimeID, key0, key1, int32(uint32(id)), int32(uint32(id >> 32))})
}

func comRootFragGetRuntimeID(this *rootFragInterface, out *uintptr) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	t := validRootTree(this.owner)
	if t == nil {
		return hrToUint(HRElementNotAvailable)
	}
	// A window-hosted fragment root gets its identity from the HWND.
	// Only children append fragment-local values to that identity.
	return hrToUint(HRESuccess)
}

func uiaRectFromScreen(out *UIARect, r Rect) {
	out.Left = float64(r.Left)
	out.Top = float64(r.Top)
	out.Width = float64(int64(r.Right) - int64(r.Left))
	out.Height = float64(int64(r.Bottom) - int64(r.Top))
}

func comRootFragGetBoundingRect(this *rootFragInterface, out *UIARect) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = UIARect{}
	t := validRootTree(this.owner)
	if t == nil {
		return hrToUint(HRElementNotAvailable)
	}
	uiaRectFromScreen(out, t.rootRect)
	return hrToUint(HRESuccess)
}

func comRootFragGetEmbeddedRoots(this *rootFragInterface, out *uintptr) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	if validRootTree(this.owner) == nil {
		return hrToUint(HRElementNotAvailable)
	}
	sa, hr := safeArrayCreateEmptyUnknown()
	if hr < 0 {
		return hrToUint(hr)
	}
	*out = sa
	return hrToUint(HRESuccess)
}

func comRootFragSetFocus(this *rootFragInterface) uintptr {
	if validRootTree(this.owner) == nil {
		return hrToUint(HRElementNotAvailable)
	}
	return hrToUint(HRENotImpl)
}

func comRootFragGetFragmentRoot(this *rootFragInterface, out *uintptr) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	if validRootTree(this.owner) == nil {
		return hrToUint(HRElementNotAvailable)
	}
	this.owner.addRef()
	*out = rootFragmentRootPtr(this.owner)
	return hrToUint(HRESuccess)
}

// ---- Root FragmentRoot (5-slot) callbacks (*rootFRInterface) ----

func comRootFRQI(this *rootFRInterface, iid *windows.GUID, out *uintptr) uintptr {
	if this == nil || this.owner == nil || out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	if iid == nil {
		return hrToUint(HREPointer)
	}
	p := this.owner
	switch *iid {
	case iidIUnknown, iidRawElementProviderSimple:
		*out = p.Ptr()
	case iidRawFragment:
		*out = rootFragmentPtr(p)
	case iidRawFragmentRoot:
		*out = rootFragmentRootPtr(p)
	default:
		return hrToUint(HRENoInterface)
	}
	p.addRef()
	return hrToUint(HRESuccess)
}

func comRootFRAddRef(this *rootFRInterface) uintptr {
	if this == nil || this.owner == nil {
		return 0
	}
	return this.owner.addRef()
}

func comRootFRRelease(this *rootFRInterface) uintptr {
	if this == nil || this.owner == nil {
		return 0
	}
	return this.owner.release()
}

func (p *SimpleProvider) elementFromPointRoot(x, y float64, out *uintptr) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	t := validRootTree(p)
	if t == nil {
		return hrToUint(HRElementNotAvailable)
	}
	r := t.rootRect
	if x < float64(r.Left) || x >= float64(r.Right) || y < float64(r.Top) || y >= float64(r.Bottom) {
		return hrToUint(HRESuccess)
	}
	for i := len(t.order) - 1; i >= 0; i-- {
		n := t.order[i]
		nr := n.rect
		if x >= float64(nr.Left) && x < float64(nr.Right) && y >= float64(nr.Top) && y < float64(nr.Bottom) {
			*out = childFragmentPtrForID(p, n.id)
			return hrToUint(HRESuccess)
		}
	}
	// Point inside root client but over no custom child: return root's Fragment interface.
	p.addRef()
	*out = rootFragmentPtr(p)
	return hrToUint(HRESuccess)
}

func comFRFromPointWide(this *rootFRInterface, xy *uiaDoublePair, out *uintptr) uintptr {
	if this == nil || this.owner == nil || xy == nil || out == nil {
		if out != nil {
			*out = 0
		}
		return hrToUint(HREPointer)
	}
	return this.owner.elementFromPointRoot(xy.X, xy.Y, out)
}

func comFRFromPointStack(this *rootFRInterface, xlo, xhi, ylo, yhi uintptr, out *uintptr) uintptr {
	if this == nil || this.owner == nil || out == nil {
		if out != nil {
			*out = 0
		}
		return hrToUint(HREPointer)
	}
	if unsafe.Sizeof(uintptr(0)) != 4 {
		return hrToUint(HRENotImpl)
	}
	x := math.Float64frombits(uint64(uint32(xlo)) | uint64(uint32(xhi))<<32)
	y := math.Float64frombits(uint64(uint32(ylo)) | uint64(uint32(yhi))<<32)
	return this.owner.elementFromPointRoot(x, y, out)
}

func comRootFRGetFocus(this *rootFRInterface, out *uintptr) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	t := validRootTree(this.owner)
	if t == nil {
		return hrToUint(HRElementNotAvailable)
	}
	if t.focusedID != 0 && t.byID[t.focusedID] != nil {
		*out = childFragmentPtrForID(this.owner, t.focusedID)
	}
	return hrToUint(HRESuccess)
}

// ---- Child Simple interface callbacks (*childSimpleInterface) ----

func (fp *FragmentProvider) validNode() (*uiaTreeState, *uiaNode) {
	if fp == nil || fp.core.root == nil || fp.core.root.state.Load() == nil {
		return nil, nil
	}
	t := fp.core.root.tree.Load()
	if t == nil {
		return nil, nil
	}
	n := t.byID[fp.nodeID]
	if n == nil {
		return nil, nil
	}
	return t, n
}

func csOwner(s *childSimpleInterface) *FragmentProvider {
	if s == nil {
		return nil
	}
	return s.owner
}

func comChildSimpleQI(this *childSimpleInterface, iid *windows.GUID, out *uintptr) uintptr {

	if this == nil || this.owner == nil || out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	if iid == nil {
		return hrToUint(HREPointer)
	}
	fp := this.owner
	switch *iid {
	case iidIUnknown, iidRawElementProviderSimple:
		*out = fp.SimplePtr()
	case iidRawFragment:
		*out = fp.FragmentPtr()
	default:
		return hrToUint(HRENoInterface)
	}
	fp.core.refs.Add(1)
	return hrToUint(HRESuccess)
}

func comChildSimpleAddRef(this *childSimpleInterface) uintptr {
	if this == nil || this.owner == nil {
		return 0
	}
	return this.owner.AddRef()
}

func comChildSimpleRelease(this *childSimpleInterface) uintptr {
	if this == nil || this.owner == nil {
		return 0
	}
	return this.owner.Release()
}

func comChildSimpleOptions(_ *childSimpleInterface, out *int32) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = UIAProviderOptionsServer
	return hrToUint(HRESuccess)
}

func comChildSimplePattern(this *childSimpleInterface, pat int32, out *uintptr) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	_, n := csOwner(this).validNode()
	if n == nil {
		return hrToUint(HRElementNotAvailable)
	}
	if pat <= 0 {
		return hrToUint(HREInvalidArg)
	}
	root := this.owner.core.root
	switch {
	case n.isGrid && pat == UIAPatternGrid:
		gp := newGridPatternProxy(root, n.id)
		*out = gp.Ptr()
	case n.isGridItem && pat == UIAPatternGridItem:
		gp := newGridItemPatternProxy(root, n.id)
		*out = gp.Ptr()
	default:
		// Unsupported patterns return S_OK + NULL (never claim Invoke/Value/Toggle).
	}
	return hrToUint(HRESuccess)
}

func comChildSimpleProperty(this *childSimpleInterface, prop int32, out *UIAVariant) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = UIAVariant{}
	t, n := csOwner(this).validNode()

	if n == nil || t == nil {
		return hrToUint(HRElementNotAvailable)
	}
	switch prop {
	case UIAPropertyControlType:
		out.VT = VariantI4
		out.Val[0] = uintptr(uint32(n.controlType))
	case UIAPropertyName:
		return uiaBSTRVariant(out, n.name)
	case UIAPropertyIsEnabled:
		uiaBoolVariant(out, n.enabled)
	case UIAPropertyHasKeyboardFocus:
		uiaBoolVariant(out, n.focused && n.enabled)
	case UIAPropertyIsKeyboardFocusable:
		uiaBoolVariant(out, n.focusable && n.enabled)
	case UIAPropertyIsOffscreen:
		uiaBoolVariant(out, false)
	case UIAPropertyIsControlElement:
		uiaBoolVariant(out, true)
	case UIAPropertyIsContentElement:
		uiaBoolVariant(out, true)
	case UIAPropertyPositionInSet:
		if n.posInSet > 0 {
			out.VT = VariantI4
			out.Val[0] = uintptr(uint32(n.posInSet))
		}
	case UIAPropertySizeOfSet:
		if n.setSize > 0 {
			out.VT = VariantI4
			out.Val[0] = uintptr(uint32(n.setSize))
		}
	case UIAPropertyGridRowCount:
		if n.isGrid {
			out.VT = VariantI4
			out.Val[0] = uintptr(uint32(n.gridRows))
		}
	case UIAPropertyGridColumnCount:
		if n.isGrid {
			out.VT = VariantI4
			out.Val[0] = uintptr(uint32(n.gridCols))
		}
	case UIAPropertyGridItemRow:
		if n.isGridItem {
			out.VT = VariantI4
			out.Val[0] = uintptr(uint32(n.row))
		}
	case UIAPropertyGridItemColumn:
		if n.isGridItem {
			out.VT = VariantI4
			out.Val[0] = uintptr(uint32(n.col))
		}
	case UIAPropertyGridItemRowSpan:
		if n.isGridItem {
			out.VT = VariantI4
			out.Val[0] = uintptr(uint32(n.rowSpan))
		}
	case UIAPropertyGridItemColSpan:
		if n.isGridItem {
			out.VT = VariantI4
			out.Val[0] = uintptr(uint32(n.colSpan))
		}
	default:
	}
	return hrToUint(HRESuccess)
}

func comChildSimpleHost(this *childSimpleInterface, out *uintptr) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	if _, n := csOwner(this).validNode(); n == nil {
		return hrToUint(HRElementNotAvailable)
	}
	// Windowless fragment: host HWND provider is served by root only.
	return hrToUint(HRESuccess)
}

// ---- Child Fragment interface callbacks (*childFragInterface) ----

func cfOwner(fi *childFragInterface) *FragmentProvider {
	if fi == nil {
		return nil
	}
	return fi.owner
}

func comChildFragQI(this *childFragInterface, iid *windows.GUID, out *uintptr) uintptr {

	if this == nil || this.owner == nil || out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	if iid == nil {
		return hrToUint(HREPointer)
	}
	fp := this.owner
	switch *iid {
	case iidIUnknown, iidRawElementProviderSimple:
		*out = fp.SimplePtr()
	case iidRawFragment:
		*out = fp.FragmentPtr()
	default:
		return hrToUint(HRENoInterface)
	}
	fp.core.refs.Add(1)
	return hrToUint(HRESuccess)
}

func comChildFragAddRef(this *childFragInterface) uintptr {
	if this == nil || this.owner == nil {
		return 0
	}
	return this.owner.AddRef()
}

func comChildFragRelease(this *childFragInterface) uintptr {
	if this == nil || this.owner == nil {
		return 0
	}
	return this.owner.Release()
}

func comChildFragNavigate(this *childFragInterface, dir int32, out *uintptr) uintptr {

	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	fp := cfOwner(this)
	t, n := fp.validNode()
	if n == nil {
		return hrToUint(HRElementNotAvailable)
	}
	root := fp.core.root
	var target uint64
	switch dir {
	case UiaNavigateParent:
		target = n.parentID
	case UiaNavigateFirstChild:
		target = n.firstChild
	case UiaNavigateLastChild:
		target = n.lastChild
	case UiaNavigateNextSibling:
		target = n.nextSibling
	case UiaNavigatePreviousSibling:
		target = n.prevSibling
	default:
		return hrToUint(HREInvalidArg)
	}
	if target != 0 && t.byID[target] != nil {
		*out = childFragmentPtrForID(root, target)
		return hrToUint(HRESuccess)
	}
	if dir == UiaNavigateParent && n.parentID == 0 {
		// Parent of top-level custom node is root's Fragment interface.
		root.addRef()
		*out = rootFragmentPtr(root)
	}
	return hrToUint(HRESuccess)
}

func comChildFragGetRuntimeID(this *childFragInterface, out *uintptr) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	t, n := cfOwner(this).validNode()
	if n == nil || t == nil {
		return hrToUint(HRElementNotAvailable)
	}
	sa, hr := childRuntimeID(t.key0, t.key1, n.id)
	if hr < 0 {
		return hrToUint(hr)
	}
	*out = sa
	return hrToUint(HRESuccess)
}

func comChildFragGetBoundingRect(this *childFragInterface, out *UIARect) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = UIARect{}
	_, n := cfOwner(this).validNode()
	if n == nil {
		return hrToUint(HRElementNotAvailable)
	}
	uiaRectFromScreen(out, n.rect)
	return hrToUint(HRESuccess)
}

func comChildFragGetEmbeddedRoots(this *childFragInterface, out *uintptr) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	if _, n := cfOwner(this).validNode(); n == nil {
		return hrToUint(HRElementNotAvailable)
	}
	sa, hr := safeArrayCreateEmptyUnknown()
	if hr < 0 {
		return hrToUint(hr)
	}
	*out = sa
	return hrToUint(HRESuccess)
}

func comChildFragSetFocus(this *childFragInterface) uintptr {
	if _, n := cfOwner(this).validNode(); n == nil {
		return hrToUint(HRElementNotAvailable)
	}
	return hrToUint(HRENotImpl)
}

func comChildFragGetFragmentRoot(this *childFragInterface, out *uintptr) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	_, n := cfOwner(this).validNode()
	if n == nil {
		return hrToUint(HRElementNotAvailable)
	}
	root := this.owner.core.root
	root.addRef()
	*out = rootFragmentRootPtr(root)
	return hrToUint(HRESuccess)
}
