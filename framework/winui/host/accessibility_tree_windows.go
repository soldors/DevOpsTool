package host

// Optional hierarchical read-only UIA semantics extension (P36).
// Existing AccessibilityView, AccessibilityContent, AccessibilityNode structs and
// root-only behavior are unchanged. A view opts into the control tree by ALSO
// implementing AccessibilityTreeView and returning AccessibilityTreeContent.Enabled=true.
// Until a tree is published (or when tree.Enabled is false), no tree state is built
// per frame and the UIA root behaves as the legacy read-only root without children.

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/internal/win32"
)

const (
	AccessibilityRoleTable      AccessibilityRole = "table"
	AccessibilityRoleRow        AccessibilityRole = "row"
	AccessibilityRoleCell       AccessibilityRole = "cell"
	AccessibilityRoleHeader     AccessibilityRole = "header"
	AccessibilityRoleHeaderItem AccessibilityRole = "header-item"
)

// AccessibilityGridMeta exposes read-only IGridProvider metadata on a table node.
// RowCount and ColumnCount are logical totals (RowCount may be large, e.g. 1,000,000).
// ColumnCount is the count of currently visible (non-hidden) columns.
type AccessibilityGridMeta struct {
	RowCount, ColumnCount int
}

// AccessibilityGridItemMeta exposes read-only IGridItemProvider metadata on a cell.
// Row is the absolute 0-based view row index in the current sorted/filtered source.
// Column is the 0-based ordinal among non-hidden columns in current column order.
// GridID is the WidgetID of the containing table node; when zero the host resolves
// the nearest ancestor node carrying Grid metadata.
type AccessibilityGridItemMeta struct {
	Row, Column         int
	RowSpan, ColumnSpan int
	GridID              WidgetID
}

// AccessibilityTreeNode describes one custom-drawn node in the fragment tree.
// Name must be an explicit safe label; never Edit.Value, password, pre-edit text,
// clipboard, file path or business record body. Rect is current-frame physical
// client pixels (already scaled once by f.Px). ParentID=0 attaches to UIA root.
type AccessibilityTreeNode struct {
	ID            WidgetID
	ParentID      WidgetID
	Role          AccessibilityRole
	Name          string
	Enabled       bool
	Focusable     bool
	Rect          gfx.Rect
	PositionInSet int
	SizeOfSet     int
	Grid          *AccessibilityGridMeta
	GridItem      *AccessibilityGridItemMeta
}

// AccessibilityTreeContent is returned by the optional AccessibilityTreeView.
type AccessibilityTreeContent struct {
	Enabled bool
	Nodes   []AccessibilityTreeNode
}

// AccessibilityTreeView is the optional opt-in extension alongside AccessibilityView.
// Views not implementing it keep exact legacy root-only UIA behavior and zero tree work.
type AccessibilityTreeView interface {
	AccessibilityTree() AccessibilityTreeContent
}

func a11yRoleControlTypeID(role AccessibilityRole) int32 {
	switch role {
	case AccessibilityRoleButton:
		return win32.UIAButtonControlTypeID
	case AccessibilityRoleCheckBox:
		return win32.UIACheckBoxControlTypeID
	case AccessibilityRoleRadio:
		return win32.UIARadioButtonControlTypeID
	case AccessibilityRoleTab:
		return win32.UIATabItemControlTypeID
	case AccessibilityRoleListItem:
		return win32.UIAListItemControlTypeID
	case AccessibilityRoleStatus:
		return win32.UIAStatusBarControlTypeID
	case AccessibilityRoleGroup:
		return win32.UIAGroupControlTypeID
	case AccessibilityRoleTable:
		return win32.UIATableControlTypeID
	case AccessibilityRoleRow:
		return win32.UIADataItemControlTypeID
	case AccessibilityRoleCell:
		return win32.UIADataItemControlTypeID
	case AccessibilityRoleHeader:
		return win32.UIAHeaderControlTypeID
	case AccessibilityRoleHeaderItem:
		return win32.UIAHeaderItemControlTypeID
	case AccessibilityRoleText, AccessibilityRoleLabel:
		return win32.UIATextControlTypeID
	default:
		return win32.UIACustomControlTypeID
	}
}

func uiaCountInt32(v int) int32 {
	n := int64(v)
	if n < 0 {
		n = 0
	}
	if n > 2147483647 {
		n = 2147483647
	}
	return int32(n)
}

// buildTreeInputs is a pure function (no Win32/UI object access) converting visible
// current-frame AccessibilityTreeContent into immutable win32 node inputs. It applies
// the exact P20 visibility/clip/overlay/native-EDIT exclusion rules and reattaches
// surviving children of filtered ancestors to their nearest surviving ancestor.
func buildTreeInputs(
	nodes []AccessibilityTreeNode, rootEnabled bool,
	nativeIDs []WidgetID, clip, client gfx.Rect, hasOverlay bool, overlayRect gfx.Rect,
	originX, originY int32, focusID WidgetID,
) []win32.UiaTreeNodeInput {
	if len(nodes) == 0 {
		return nil
	}
	nativeSet := make(map[WidgetID]struct{}, len(nativeIDs))
	for _, id := range nativeIDs {
		nativeSet[id] = struct{}{}
	}
	type keptItem struct {
		node AccessibilityTreeNode
		vis  gfx.Rect
	}
	kept := make([]keptItem, 0, len(nodes))
	seen := make(map[WidgetID]bool, len(nodes))
	declared := make(map[WidgetID]WidgetID, len(nodes))
	clipArea := a11yIntersect(clip, client)
	for _, n := range nodes {
		if n.ID == 0 || seen[n.ID] {
			continue
		}
		if _, native := nativeSet[n.ID]; native {
			continue
		}
		seen[n.ID] = true
		declared[n.ID] = n.ParentID
		vis := a11yIntersect(n.Rect, clipArea)
		if a11yRectEmpty(vis) {
			continue
		}
		if hasOverlay && !a11yRectEmpty(overlayRect) {
			// Tree containers are kept when their center is not covered by the popup;
			// individual controls whose center is inside overlay bounds are occluded.
			cx := int32((int64(vis.Left) + int64(vis.Right)) / 2)
			cy := int32((int64(vis.Top) + int64(vis.Bottom)) / 2)
			if a11yContainsInt32Rect(overlayRect, cx, cy) {
				continue
			}
		}
		kept = append(kept, keptItem{node: n, vis: vis})
	}
	if len(kept) == 0 {
		return nil
	}
	keptSet := make(map[WidgetID]bool, len(kept))
	for _, k := range kept {
		keptSet[k.node.ID] = true
	}
	resolveParent := func(start WidgetID) WidgetID {
		p := declared[start]
		pathSeen := map[WidgetID]bool{start: true}
		for p != 0 {
			if pathSeen[p] {
				return 0
			}
			pathSeen[p] = true
			if keptSet[p] {
				return p
			}
			next, known := declared[p]
			if !known || next == p {
				return 0
			}
			p = next
		}
		return 0
	}

	out := make([]win32.UiaTreeNodeInput, 0, len(kept))
	for _, k := range kept {
		n := k.node
		vis := k.vis
		sr := win32.Rect{
			Left:   int32(int64(vis.Left) + int64(originX)),
			Top:    int32(int64(vis.Top) + int64(originY)),
			Right:  int32(int64(vis.Right) + int64(originX)),
			Bottom: int32(int64(vis.Bottom) + int64(originY)),
		}
		en := rootEnabled && n.Enabled
		foc := en && focusID != 0 && n.ID == focusID
		uin := win32.UiaTreeNodeInput{
			ID: uint64(n.ID), ParentID: uint64(resolveParent(n.ID)),
			Name: n.Name, ControlType: a11yRoleControlTypeID(n.Role),
			Enabled: en, Focused: foc, Focusable: n.Focusable, Rect: sr,
			PosInSet: uiaCountInt32(n.PositionInSet), SetSize: uiaCountInt32(n.SizeOfSet),
		}
		if n.Grid != nil {
			uin.IsGrid = true
			uin.GridRows = uiaCountInt32(n.Grid.RowCount)
			uin.GridCols = uiaCountInt32(n.Grid.ColumnCount)
		}
		if n.GridItem != nil {
			uin.IsGridItem = true
			uin.Row = uiaCountInt32(n.GridItem.Row)
			uin.Col = uiaCountInt32(n.GridItem.Column)
			uin.RowSpan = uiaCountInt32(n.GridItem.RowSpan)
			uin.ColSpan = uiaCountInt32(n.GridItem.ColumnSpan)
			uin.GridID = uint64(n.GridItem.GridID)
		}
		out = append(out, uin)
	}
	return out
}

// updateAccessibilityTreeFrame runs on UI thread inside finishAccessibilityFrame.
// Non-tree views return immediately with zero allocations and zero tree state.
func (w *Window) updateAccessibilityTreeFrame(
	st *a11yWindowState, rootEnabled bool, nativeIDs []WidgetID,
	fullClient, clip gfx.Rect, hasOv bool, ovBounds gfx.Rect,
	focusCustomID WidgetID, originX, originY int32,
) {
	if st == nil {
		return
	}
	tv, ok := w.view.(AccessibilityTreeView)
	if !ok {
		if st.treeReady {
			st.clearTreeFrame()
			if st.provider != nil {
				st.provider.ClearTree()
			}
		}
		return
	}
	tc := tv.AccessibilityTree()
	if !tc.Enabled {
		if st.treeReady {
			st.clearTreeFrame()
			if st.provider != nil {
				st.provider.ClearTree()
			}
		}
		return
	}
	inputs := buildTreeInputs(tc.Nodes, rootEnabled, nativeIDs, clip, fullClient, hasOv, ovBounds, originX, originY, focusCustomID)
	rootRect := win32.Rect{
		Left:   int32(int64(fullClient.Left) + int64(originX)),
		Top:    int32(int64(fullClient.Top) + int64(originY)),
		Right:  int32(int64(fullClient.Right) + int64(originX)),
		Bottom: int32(int64(fullClient.Bottom) + int64(originY)),
	}
	st.treeInputs = inputs
	st.treeRootRect = rootRect
	st.treeFocusID = focusCustomID
	st.treeReady = true
	st.treeApplied = false
	if st.provider != nil {
		st.provider.StoreTree(rootRect, uint64(focusCustomID), inputs)
		st.treeApplied = true
	}
}

func (st *a11yWindowState) clearTreeFrame() {
	st.treeInputs = nil
	st.treeRootRect = win32.Rect{}
	st.treeFocusID = 0
	st.treeReady = false
	st.treeApplied = false
}
