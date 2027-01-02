package widget

import (
	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"testing"
)

func TestP36TableFocusIdentity(t *testing.T) {
	const tableID host.WidgetID = 700
	rowID := host.HashID(host.HashID(tableID, 2), 21)
	headerID := host.HashID(host.HashID(host.HashID(tableID, 1), 44), 1)
	tab := Table{view: gfx.Rect{Right: 200, Bottom: 80}, body: gfx.Rect{Top: 32, Right: 200, Bottom: 60}, line: 28,
		columns: []visibleColumn{{index: 0, key: 44, box: gfx.Rect{Right: 200, Bottom: 32}, header: headerID}},
		rows:    map[host.WidgetID]visibleRow{rowID: {key: 21, index: 0, top: 32}}}
	cols := []Column{{Key: 44}}
	nodes := tab.AccessibilityTreeNodes(tableID, 0, "Data", true, cols, 1, TableAccessibilityLabels{})
	if len(nodes) != 5 || nodes[2].ID != headerID || !nodes[2].Focusable || nodes[3].ID != rowID || !nodes[3].Focusable {
		t.Fatalf("focus targets differ from drawn controls: %+v", nodes)
	}
	if stale := tab.AccessibilityTreeNodes(tableID, 0, "Data", true, nil, 0, TableAccessibilityLabels{}); len(stale) != 0 {
		t.Fatal("published obsolete geometry")
	}
}
