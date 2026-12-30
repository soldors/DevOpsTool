package main

// zz_explorer_expand_fix_test.go · 对象树双击整行展开、箭头热区随缩进、选中行无竖条（联审 1-3）。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
)

// expandFixTree 造一棵 连接 → 库 → Schema → 分类 → 表 的树，全部折叠。
func expandFixTree(t *testing.T) (*nativeWindow, *session, map[string]*explorerNode) {
	t.Helper()
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.dpi = 96
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	d.explorerV4 = true
	d.layout = d.computeLayout(box(0, 0, d.px(1400), d.px(900)))

	rootID := explorerRootID("pg1")
	root := s.explorer.nodes[rootID]
	dbID := rootID + "/db:orders"
	schemaID := dbID + "/schema:public"
	groupID := schemaID + "/group:table"
	tableID := groupID + "/t1"
	s.explorer.nodes[dbID] = &explorerNode{id: dbID, parent: rootID, asset: "pg1", label: "orders",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerDatabase, Database: "orders"}, loaded: true, total: 1}
	s.explorer.nodes[schemaID] = &explorerNode{id: schemaID, parent: dbID, asset: "pg1", label: "public",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: "orders", Schema: "public"}, loaded: true, total: 1}
	s.explorer.nodes[groupID] = &explorerNode{id: groupID, parent: schemaID, asset: "pg1", label: "表",
		request: browse.ExplorerRequest{Kind: browse.ExplorerTable}, loaded: true, total: 1}
	s.explorer.nodes[tableID] = &explorerNode{id: tableID, parent: groupID, asset: "pg1", label: "biz_visit_info",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "orders", Schema: "public", Name: "biz_visit_info"}}
	root.children = []string{dbID}
	s.explorer.nodes[dbID].children = []string{schemaID}
	s.explorer.nodes[schemaID].children = []string{groupID}
	s.explorer.nodes[groupID].children = []string{tableID}
	root.open, s.explorer.nodes[dbID].open = false, false
	s.explorer.nodes[schemaID].open, s.explorer.nodes[groupID].open = false, false
	s.explorer.selected = rootID

	nodes := map[string]*explorerNode{
		"conn": root, "db": s.explorer.nodes[dbID],
		"schema": s.explorer.nodes[schemaID], "group": s.explorer.nodes[groupID],
		"table": s.explorer.nodes[tableID],
	}
	return d, s, nodes
}

// packPoint 把客户区坐标打包成 WM_* 的 lParam。
func packPoint(x, y int32) uintptr {
	return uintptr(uint32(uint16(int16(x))) | uint32(uint16(int16(y)))<<16)
}

// xUnused 占位，保持 rect 语义清晰。\nconst xUnused = 0\n\n// doubleClickRow 用命中区域模拟一次"双击整行文字区"。
func doubleClickRow(t *testing.T, d *nativeWindow, s *session, nodeID string, assetID string) bool {
	t.Helper()
	kind := "explorer-node"
	key := nodeID
	if assetID != "" {
		kind = "explorer-select-conn"
		key = assetID
	}
	rect := box(d.px(60), d.px(40), d.px(200), d.px(20))
	return d.explorerDoubleClickHit(hitRegion{rect: rect, action: d.explorerHit(s, kind, key), focus: true}, s)
}

// ① 空状态（0 个查询标签）双击连接 / 数据库 / Schema 行：展开，再次双击折叠。
func TestExplorerDoubleClickContainerInEmptyState(t *testing.T) {
	d, s, nodes := expandFixTree(t)
	d.emptyExplorer = &session{id: -1, explorer: s.explorer, view: defaultView()}
	d.app.sessions, d.app.active = nil, -1
	if d.app.currentSession() != nil {
		t.Fatal("precondition: empty state must have no session")
	}

	cases := []struct {
		key    string
		node   *explorerNode
		asset  string
		expand func()
	}{
		// 连接行：root 一开始折叠；父链打开后才能看到子行，这里直接对节点断言。
		{key: "conn", node: nodes["conn"], asset: "pg1"},
		{key: "db", node: nodes["db"]},
		{key: "schema", node: nodes["schema"]},
	}
	for _, tc := range cases {
		before := tc.node.open
		if !doubleClickRow(t, d, d.emptyExplorer, tc.node.id, tc.asset) {
			t.Fatalf("%s: double click must be handled in empty state", tc.key)
		}
		if tc.node.open == before {
			t.Fatalf("%s: double click must toggle open (%v)", tc.key, tc.node.open)
		}
		// 再次双击切回。
		if !doubleClickRow(t, d, d.emptyExplorer, tc.node.id, tc.asset) {
			t.Fatalf("%s: second double click not handled", tc.key)
		}
		if tc.node.open != before {
			t.Fatalf("%s: second double click must restore open=%v, got %v", tc.key, before, tc.node.open)
		}
	}
}

// ① 已打开查询标签时双击容器行同样要展开/折叠（含命中记录 id 与当前会话不一致）。
func TestExplorerDoubleClickContainerWithOpenTab(t *testing.T) {
	d, s, nodes := expandFixTree(t)
	// 正常情况：命中记录的 session id 与当前会话一致。
	db := nodes["db"]
	before := db.open
	if !doubleClickRow(t, d, s, db.id, "") {
		t.Fatal("double click on database row must be handled")
	}
	if db.open == before {
		t.Fatal("double click must toggle the database node")
	}
	// 回归：命中来自空态树（id=-1）而当前存在会话，旧实现会因 id 不匹配直接 return false。
	d.emptyExplorer = &session{id: -1, explorer: s.explorer, view: defaultView()}
	before = db.open
	if !doubleClickRow(t, d, d.emptyExplorer, db.id, "") {
		t.Fatal("double click must still work when the hit was painted for the empty-state tree")
	}
	if db.open == before {
		t.Fatal("mismatched hit session id must not swallow the double click")
	}
}

// ② 箭头热区：中心与视觉箭头重合，且随层级缩进递增。
func TestExplorerArrowHitFollowsIndent(t *testing.T) {
	d, s, nodes := expandFixTree(t)
	// 展开父链，让 0/1/2/3 四级都出现在可视行里。
	nodes["conn"].open = true
	nodes["db"].open = true
	nodes["schema"].open = true
	nodes["group"].open = true
	paintExplorerForTest(t, d, s)

	content := d.v4VisibleContent(d.layout.sidebar, s)
	rows := d.v4BuildRows(s, content)
	wantCenters := map[string]int32{}
	for _, row := range rows {
		wantCenters[row.nodeID] = v4RowContentX(d.v4RowIndent(content, row.depth), s.explorer.scrollX) + d.px(13)/2
	}

	var prevLeft int32 = -1
	seen := map[int]bool{}
	for _, reg := range d.hits.regions {
		if reg.action.kind != "explorer-toggle" {
			continue
		}
		node := s.explorer.nodes[reg.action.a]
		if node == nil {
			continue
		}
		rowDepth := -1
		for _, row := range rows {
			if row.nodeID == node.id {
				rowDepth = row.depth
				break
			}
		}
		if rowDepth < 0 {
			continue
		}
		seen[rowDepth] = true
		center := (reg.rect.Left + reg.rect.Right) / 2
		if want := wantCenters[node.id]; center != want {
			t.Fatalf("depth=%d arrow hit center=%d want chevron center=%d (rect=%+v)", rowDepth, center, want, reg.rect)
		}
		if w := reg.rect.Right - reg.rect.Left; w < d.px(20) {
			t.Fatalf("depth=%d arrow hit width %d < 20", rowDepth, w)
		}
		if h := reg.rect.Bottom - reg.rect.Top; h < d.px(20) {
			t.Fatalf("depth=%d arrow hit height %d < 20", rowDepth, h)
		}
		// 深层节点的热区必须整体右移（不再固定在行左边界）。
		if rowDepth >= 2 {
			if reg.rect.Left <= content.Left+d.px(20) {
				t.Fatalf("depth=%d arrow hit must follow indentation, got left=%d content.Left=%d",
					rowDepth, reg.rect.Left, content.Left)
			}
		}
		if prevLeft >= 0 && rowDepth >= 2 && reg.rect.Left < prevLeft {
			t.Fatalf("arrow hit left must increase with depth: depth=%d left=%d prev=%d", rowDepth, reg.rect.Left, prevLeft)
		}
		if rowDepth >= 2 {
			prevLeft = reg.rect.Left
		}
	}
	if !seen[2] || !seen[3] {
		t.Fatalf("expected depth 2 and 3 arrow hits, saw %v", seen)
	}
	// 行最左空白处（缩进区）不得误命中 toggle。
	schemaRow := box(0, 0, 0, 0)
	for _, row := range rows {
		if row.nodeID == nodes["schema"].id {
			schemaRow = box(content.Left, row.y-d.app.sidebarScroll, content.Right-content.Left, row.h)
		}
	}
	if schemaRow.Right > schemaRow.Left {
		if hit, ok := d.hits.at(schemaRow.Left+d.px(2), (schemaRow.Top+schemaRow.Bottom)/2); ok {
			if hit.action.kind == "explorer-toggle" {
				t.Fatalf("blank indent area must not hit explorer-toggle: %+v", hit.rect)
			}
		}
	}
}

// ③ 选中行不得再出现最左侧蓝色竖条：最左几像素应等于整行选中底色。
func TestExplorerSelectedRowHasNoLeftBar(t *testing.T) {
	d, s, nodes := expandFixTree(t)
	nodes["conn"].open = true
	nodes["db"].open = true
	nodes["schema"].open = true
	nodes["group"].open = true
	s.explorer.selected = nodes["table"].id
	d.app.sidebarScroll = 0

	surface, pixels, side, release := v4PaintPanel(t, d, s)
	defer release()
	_ = surface
	content := d.v4VisibleContent(box(0, 0, d.px(268), d.px(760)), s)
	rows := d.v4BuildRows(s, content)
	var tableRow *v4Row
	for i := range rows {
		if rows[i].nodeID == nodes["table"].id {
			tableRow = &rows[i]
			break
		}
	}
	if tableRow == nil {
		t.Fatal("selected table row not painted")
	}
	pal := v4PaletteFor(false)
	midY := int(tableRow.y - d.app.sidebarScroll + tableRow.h/2)
	if midY <= 0 || midY >= int(d.px(760)) {
		t.Fatalf("row y out of range: %d", midY)
	}
	for _, dx := range []int32{1, 2, 3} {
		idx := midY*int(side) + int(content.Left+dx)
		if idx < 0 || idx >= len(pixels) {
			continue
		}
		got := pixels[idx] & 0xffffff
		if got == pal.Accent&0xffffff {
			t.Fatalf("selected row still draws the accent left bar at dx=%d", dx)
		}
		if got != pal.AccentSoft&0xffffff {
			t.Fatalf("selected row background should be the soft fill at dx=%d: got %06X want %06X",
				dx, got, pal.AccentSoft&0xffffff)
		}
	}
}
