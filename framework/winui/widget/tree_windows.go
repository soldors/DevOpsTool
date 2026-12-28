package widget

import (
	"errors"
	"slices"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// TreeNode is a preorder entry. Children immediately follow their parent.
// The first node and all roots have depth zero. Keys must be nonzero.
type TreeNode struct {
	Key      uint64
	Label    string
	Depth    int
	Expanded bool
}

// Tree builds a visible index only when nodes or expansion change.
// Painting and hit storage are bounded by the viewport, not the tree size.
type Tree struct {
	Offset, Visible int
	Selected        uint64
	nodes           []TreeNode
	index           map[uint64]int
	visible         []int
	targets         map[host.WidgetID]uint64
}

// Reset snapshots a new tree. Invalid input leaves the prior tree intact.
func (t *Tree) Reset(nodes []TreeNode) error {
	index := make(map[uint64]int, len(nodes))
	for i, n := range nodes {
		if n.Depth < 0 || i == 0 && n.Depth != 0 || i > 0 && n.Depth > nodes[i-1].Depth+1 {
			return errors.New("winui: invalid tree depth")
		}
		if _, dup := index[n.Key]; dup || n.Key == 0 {
			return errors.New("winui: invalid tree key")
		}
		index[n.Key] = i
	}
	t.nodes = slices.Clone(nodes)
	t.index = index
	if _, ok := index[t.Selected]; !ok {
		t.Selected = 0
	}
	t.visible = nil
	t.Offset = 0
	t.rebuild()
	return nil
}

func (t *Tree) branch(i int) bool {
	return i+1 < len(t.nodes) && t.nodes[i+1].Depth > t.nodes[i].Depth
}

func (t *Tree) rebuild() {
	t.visible = t.visible[:0]
	clear(t.targets)
	hiddenBelow := -1
	for i, n := range t.nodes {
		if hiddenBelow >= 0 && n.Depth > hiddenBelow {
			continue
		}
		hiddenBelow = -1
		t.visible = append(t.visible, i)
		if !n.Expanded && t.branch(i) {
			hiddenBelow = n.Depth
		}
	}
}

// Toggle changes an expandable node, preserving descendant state.
func (t *Tree) Toggle(key uint64) bool {
	i, ok := t.index[key]
	if !ok || !t.branch(i) {
		return false
	}
	t.nodes[i].Expanded = !t.nodes[i].Expanded
	t.rebuild()
	return true
}

func (t *Tree) Count() int                   { return len(t.visible) }
func (t *Tree) Node(id host.WidgetID) uint64 { return t.targets[id] }

func (t *Tree) Draw(f *host.Frame, id host.WidgetID, cmd host.CommandID, b gfx.Rect) {
	clear(t.targets)
	t.Visible = 0
	line := f.Px(28)
	if line <= 0 || b.Right <= b.Left || b.Bottom-b.Top < line {
		return
	}
	t.Visible = int((b.Bottom - b.Top) / line)
	first, end := ListRange(len(t.visible), t.Offset, b.Bottom-b.Top, line)
	t.Offset = first
	if t.targets == nil {
		t.targets = make(map[host.WidgetID]uint64, end-first)
	}
	for _, i := range t.visible[first:end] {
		n := t.nodes[i]
		rid := host.HashID(id, n.Key)
		t.targets[rid] = n.Key
		r := rect(b.Left, b.Top, b.Right, b.Top+line)
		paintTreeNode(f, r, n.Label, n.Depth, t.branch(i), n.Expanded, n.Key == t.Selected, f.Hit(rid, cmd, r))
		b.Top += line
	}
}
