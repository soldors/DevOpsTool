package win32

// UIA Grid and GridItem pattern provider COM objects (read-only).
// Separate COM interface objects per UIA pattern interface contract:
// - IGridProvider (6 slots): QI, AddRef, Release, GetItem, get_RowCount, get_ColumnCount.
// - IGridItemProvider (8 slots): QI, AddRef, Release, get_Row, get_Column,
//   get_RowSpan, get_ColumnSpan, get_ContainingGrid.
// Pattern QI supports only IUnknown and the specific pattern IID; unknown IIDs
// return E_NOINTERFACE with NULL output. Unsupported calls never touch HWNDs.

import (
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	iidGridProvider = windows.GUID{
		Data1: 0xb17d<<16 | 0x6187,
		Data2: 0x0907,
		Data3: 0x464b,
		Data4: [8]byte{0xa1, 0x68, 0x0e, 0xf1, 0x7a, 0x15, 0x72, 0xb1},
	}
	iidGridItemProvider = windows.GUID{
		Data1: 0xd025<<16 | 0x41f1,
		Data2: 0xfb81,
		Data3: 0x4d64,
		Data4: [8]byte{0xae, 0x32, 0xf5, 0x20, 0xf8, 0xa6, 0xdb, 0xd1},
	}
)

// UIAIIDGridProvider returns IID_IGridProvider by value.
func UIAIIDGridProvider() windows.GUID { return iidGridProvider }

// UIAIIDGridItemProvider returns IID_IGridItemProvider by value.
func UIAIIDGridItemProvider() windows.GUID { return iidGridItemProvider }

type gridPatternInterface struct {
	table *uintptr
	owner *GridPatternProvider
}

type gridItemPatternInterface struct {
	table *uintptr
	owner *GridItemPatternProvider
}

// GridPatternProvider implements IGridProvider for one table node.
type GridPatternProvider struct {
	iface  gridPatternInterface
	core   proxyCore
	nodeID uint64
}

// GridItemPatternProvider implements IGridItemProvider for one cell node.
type GridItemPatternProvider struct {
	iface  gridItemPatternInterface
	core   proxyCore
	nodeID uint64
}

var (
	gridTableOnce sync.Once
	gridTable     [6]uintptr
	gridItemTable [8]uintptr
)

func initGridTables() {
	gridTableOnce.Do(func() {
		gridTable = [6]uintptr{
			syscall.NewCallback(comGridQueryInterface),
			syscall.NewCallback(comGridAddRef),
			syscall.NewCallback(comGridRelease),
			syscall.NewCallback(comGridGetItem),
			syscall.NewCallback(comGridGetRowCount),
			syscall.NewCallback(comGridGetColumnCount),
		}
		gridItemTable = [8]uintptr{
			syscall.NewCallback(comGridItemQueryInterface),
			syscall.NewCallback(comGridItemAddRef),
			syscall.NewCallback(comGridItemRelease),
			syscall.NewCallback(comGridItemGetRow),
			syscall.NewCallback(comGridItemGetColumn),
			syscall.NewCallback(comGridItemGetRowSpan),
			syscall.NewCallback(comGridItemGetColSpan),
			syscall.NewCallback(comGridItemGetContainingGrid),
		}
	})
}

func newGridPatternProxy(root *SimpleProvider, nodeID uint64) *GridPatternProvider {
	gp := &GridPatternProvider{nodeID: nodeID}
	gp.iface = gridPatternInterface{table: gridPatternVTable(), owner: gp}
	gp.core.init(root, gp)
	return gp
}

func newGridItemPatternProxy(root *SimpleProvider, nodeID uint64) *GridItemPatternProvider {
	gp := &GridItemPatternProvider{nodeID: nodeID}
	gp.iface = gridItemPatternInterface{table: gridItemPatternVTable(), owner: gp}
	gp.core.init(root, gp)
	return gp
}

func gridPatternVTable() *uintptr {
	initGridTables()
	return &gridTable[0]
}

func gridItemPatternVTable() *uintptr {
	initGridTables()
	return &gridItemTable[0]
}

// Ptr returns IGridProvider* pointer (owned by caller reference).
func (gp *GridPatternProvider) Ptr() uintptr {
	if gp == nil {
		return 0
	}
	return uintptr(unsafe.Pointer(&gp.iface))
}

// Ptr returns IGridItemProvider* pointer.
func (gp *GridItemPatternProvider) Ptr() uintptr {
	if gp == nil {
		return 0
	}
	return uintptr(unsafe.Pointer(&gp.iface))
}

// MethodEntry returns raw vtable entry for ABI tests (0..5 / 0..7).
func (gp *GridPatternProvider) MethodEntry(index int) uintptr {
	if gp == nil || index < 0 || index >= 6 {
		return 0
	}
	initGridTables()
	return gridTable[index]
}

func (gp *GridItemPatternProvider) MethodEntry(index int) uintptr {
	if gp == nil || index < 0 || index >= 8 {
		return 0
	}
	initGridTables()
	return gridItemTable[index]
}

func (gp *GridPatternProvider) AddRef() uintptr {
	if gp == nil {
		return 0
	}
	return uintptr(gp.core.refs.Add(1))
}

func (gp *GridPatternProvider) Release() uintptr {
	if gp == nil {
		return 0
	}
	return gp.core.release(gp)
}

func (gp *GridItemPatternProvider) AddRef() uintptr {
	if gp == nil {
		return 0
	}
	return uintptr(gp.core.refs.Add(1))
}

func (gp *GridItemPatternProvider) Release() uintptr {
	if gp == nil {
		return 0
	}
	return gp.core.release(gp)
}

func comGridQueryInterface(this *gridPatternInterface, iid *windows.GUID, out *uintptr) uintptr {
	if this == nil || this.owner == nil || out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	if iid == nil {
		return hrToUint(HREPointer)
	}
	switch *iid {
	case iidIUnknown, iidGridProvider:
		obj := this.owner
		*out = obj.Ptr()
		obj.core.refs.Add(1)
		return hrToUint(HRESuccess)
	default:
		return hrToUint(HRENoInterface)
	}
}

func comGridAddRef(this *gridPatternInterface) uintptr {
	if this == nil || this.owner == nil {
		return 0
	}
	return this.owner.AddRef()
}

func comGridRelease(this *gridPatternInterface) uintptr {
	if this == nil || this.owner == nil {
		return 0
	}
	return this.owner.Release()
}

func validGridPattern(owner *GridPatternProvider) (*uiaTreeState, *uiaNode) {
	if owner == nil || owner.core.root == nil || owner.core.root.state.Load() == nil {
		return nil, nil
	}
	t := owner.core.root.tree.Load()
	if t == nil {
		return nil, nil
	}
	n := t.byID[owner.nodeID]
	if n == nil || !n.isGrid {
		return nil, nil
	}
	return t, n
}

func comGridGetItem(this *gridPatternInterface, row, col int32, out *uintptr) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	t, n := validGridPattern(thisOwnerGrid(this))
	if n == nil || t == nil {
		return hrToUint(HRElementNotAvailable)
	}
	if row < 0 || row >= n.gridRows || col < 0 || col >= n.gridCols {
		return hrToUint(HREInvalidArg)
	}
	m := t.gridMaps[n.id]
	if m == nil {
		return hrToUint(HRESuccess) // valid logical coordinates but cell not materialized in viewport
	}
	cell := m[gridCellKey{row, col}]
	if cell == nil {
		return hrToUint(HRESuccess) // offscreen/unmaterialized -> S_OK + NULL
	}
	*out = childSimplePtrForID(this.owner.core.root, cell.id)
	return hrToUint(HRESuccess)
}

func thisOwnerGrid(gi *gridPatternInterface) *GridPatternProvider {
	if gi == nil {
		return nil
	}
	return gi.owner
}

func comGridGetRowCount(this *gridPatternInterface, out *int32) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	_, n := validGridPattern(thisOwnerGrid(this))
	if n == nil {
		return hrToUint(HRElementNotAvailable)
	}
	*out = maxInt32(0, n.gridRows)
	return hrToUint(HRESuccess)
}

func comGridGetColumnCount(this *gridPatternInterface, out *int32) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	_, n := validGridPattern(thisOwnerGrid(this))
	if n == nil {
		return hrToUint(HRElementNotAvailable)
	}
	*out = maxInt32(0, n.gridCols)
	return hrToUint(HRESuccess)
}

func maxInt32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func comGridItemQueryInterface(this *gridItemPatternInterface, iid *windows.GUID, out *uintptr) uintptr {
	if this == nil || this.owner == nil || out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	if iid == nil {
		return hrToUint(HREPointer)
	}
	switch *iid {
	case iidIUnknown, iidGridItemProvider:
		obj := this.owner
		*out = obj.Ptr()
		obj.core.refs.Add(1)
		return hrToUint(HRESuccess)
	default:
		return hrToUint(HRENoInterface)
	}
}

func comGridItemAddRef(this *gridItemPatternInterface) uintptr {
	if this == nil || this.owner == nil {
		return 0
	}
	return this.owner.AddRef()
}

func comGridItemRelease(this *gridItemPatternInterface) uintptr {
	if this == nil || this.owner == nil {
		return 0
	}
	return this.owner.Release()
}

func validGridItemPattern(owner *GridItemPatternProvider) (*uiaTreeState, *uiaNode) {
	if owner == nil || owner.core.root == nil || owner.core.root.state.Load() == nil {
		return nil, nil
	}
	t := owner.core.root.tree.Load()
	if t == nil {
		return nil, nil
	}
	n := t.byID[owner.nodeID]
	if n == nil || !n.isGridItem {
		return nil, nil
	}
	return t, n
}

func comGridItemGetRow(this *gridItemPatternInterface, out *int32) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	_, n := validGridItemPattern(thisOwnerGridItem(this))
	if n == nil {
		return hrToUint(HRElementNotAvailable)
	}
	*out = n.row
	return hrToUint(HRESuccess)
}

func comGridItemGetColumn(this *gridItemPatternInterface, out *int32) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	_, n := validGridItemPattern(thisOwnerGridItem(this))
	if n == nil {
		return hrToUint(HRElementNotAvailable)
	}
	*out = n.col
	return hrToUint(HRESuccess)
}

func comGridItemGetRowSpan(this *gridItemPatternInterface, out *int32) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	_, n := validGridItemPattern(thisOwnerGridItem(this))
	if n == nil {
		return hrToUint(HRElementNotAvailable)
	}
	*out = n.rowSpan
	return hrToUint(HRESuccess)
}

func comGridItemGetColSpan(this *gridItemPatternInterface, out *int32) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	_, n := validGridItemPattern(thisOwnerGridItem(this))
	if n == nil {
		return hrToUint(HRElementNotAvailable)
	}
	*out = n.colSpan
	return hrToUint(HRESuccess)
}

func comGridItemGetContainingGrid(this *gridItemPatternInterface, out *uintptr) uintptr {
	if out == nil {
		return hrToUint(HREPointer)
	}
	*out = 0
	t, n := validGridItemPattern(thisOwnerGridItem(this))
	if n == nil || t == nil {
		return hrToUint(HRElementNotAvailable)
	}
	g := t.byID[n.gridID]
	if g == nil || !g.isGrid {
		return hrToUint(HRESuccess)
	}
	*out = childSimplePtrForID(this.owner.core.root, g.id)
	return hrToUint(HRESuccess)
}

func thisOwnerGridItem(gi *gridItemPatternInterface) *GridItemPatternProvider {
	if gi == nil {
		return nil
	}
	return gi.owner
}
