package main

// explorer_click_model_test.go · 对象树"单击选中 / 箭头展开 / 双击打开"交互模型验收。
//
// 规格（与业界通用树控件一致）：
//   单击行文字区 → 仅选中 + 上下文/Inspector，不展开、不发远程目录请求
//   单击左侧箭头 → 立即展开/折叠（容器节点与表等可展开节点一致）
//   双击行文字区 → 容器节点展开/折叠；表/视图/分区/过程/函数执行默认打开动作
//   键盘 → / ← / Enter → 与鼠标语义对齐

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
)

// explorerClickFixture 返回一个折叠状态的全新树，避免受 v4TestSession 的默认展开态影响。
func explorerClickFixture(t *testing.T) (*nativeWindow, *session, map[string]*explorerNode) {
	t.Helper()
	d, s := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.dpi = 96
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	d.explorerV4 = true
	d.explorerCollapsed = false

	rootID := explorerRootID("pg1")
	root := s.explorer.nodes[rootID]
	db := s.explorer.nodes[rootID+"/db:orders"]
	schema := s.explorer.nodes[schemaIDForTest(db.id)]
	tables := s.explorer.nodes[tablesGroupIDForTest(schema.id)]
	table := s.explorer.nodes[tables.id+"/t1"]

	// 连接根保持展开（可见其数据库行），其余折叠——与真实"连接已展开"初态一致。
	root.open = true
	for _, n := range []*explorerNode{db, schema, tables} {
		n.open = false
	}
	table.open = false
	table.loaded = false // 表的子分类（列/索引）尚未加载
	table.children = nil
	table.request = browse.ExplorerRequest{Kind: browse.ExplorerColumn,
		Parent: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "orders", Schema: "public", Name: "orders"}}

	nodes := map[string]*explorerNode{"root": root, "db": db, "schema": schema, "tables": tables, "table": table}
	return d, s, nodes
}

func schemaIDForTest(dbID string) string          { return dbID + "/schema:public" }
func tablesGroupIDForTest(schemaID string) string { return schemaID + "/group:table" }

// ① 单击数据库 / Schema / 表行文字区：仅选中，open 不变，不触发远程目录请求。
func TestExplorerSingleClickOnlySelects(t *testing.T) {
	for _, key := range []string{"db", "schema", "table"} {
		d, s, nodes := explorerClickFixture(t)
		n := nodes[key]
		before := n.open
		d.explorerSelectNodeRow(s, n)
		if n.open != before {
			t.Fatalf("%s: single click must not toggle open (%v -> %v)", key, before, n.open)
		}
		if s.explorer.selected != n.id {
			t.Fatalf("%s: single click must select the node, selected=%q", key, s.explorer.selected)
		}
		// 未触发远程目录请求：无挂起加载、无错误提示。
		if n.load != "" {
			t.Fatalf("%s: single click must not start a catalog load (load=%q)", key, n.load)
		}
		if n.message != "" {
			t.Fatalf("%s: single click must not attempt a remote request (message=%q)", key, n.message)
		}
	}
}

// ② 单击左侧箭头：容器节点与表节点都能展开/折叠。
func TestExplorerArrowClickToggles(t *testing.T) {
	for _, key := range []string{"db", "schema", "tables", "table"} {
		d, s, nodes := explorerClickFixture(t)
		n := nodes[key]
		d.explorerToggleNodeRow(s, n)
		if !n.open {
			t.Fatalf("%s: arrow click must expand the node", key)
		}
		d.explorerToggleNodeRow(s, n)
		if n.open {
			t.Fatalf("%s: second arrow click must collapse the node", key)
		}
	}
	// 连接行箭头：asset 形态的 toggle 也要生效（先折叠再展开）。
	d, s, nodes := explorerClickFixture(t)
	root := nodes["root"]
	root.open = false
	d.explorerToggleAsset(s, "pg1")
	if !root.open {
		t.Fatal("connection arrow click must expand the connection root")
	}
	if s.explorer.selected != root.id {
		t.Fatalf("connection arrow click should also select the root, selected=%q", s.explorer.selected)
	}
}

// ③ 双击容器节点行：展开，再次双击折叠。
func TestExplorerDoubleClickContainerToggles(t *testing.T) {
	for _, key := range []string{"db", "schema", "tables"} {
		d, s, nodes := explorerClickFixture(t)
		n := nodes[key]
		d.explorerOpenNode(s, n)
		if !n.open {
			t.Fatalf("%s: double click must expand the container", key)
		}
		d.explorerOpenNode(s, n)
		if n.open {
			t.Fatalf("%s: second double click must collapse the container", key)
		}
	}
}

// ④ 双击表节点：执行默认打开，且不展开其子分类。
func TestExplorerDoubleClickTablePreviewsWithoutToggling(t *testing.T) {
	d, s, nodes := explorerClickFixture(t)
	table := nodes["table"]
	d.explorerOpenNode(s, table)
	if table.open {
		t.Fatal("double click on a table must not expand its child groups")
	}
	if len(table.children) != 0 || table.loaded {
		t.Fatalf("double click on a table must not load columns/index children: %+v", table.children)
	}
}

// ④b 双击表节点（可生成草稿的方言）必须打开"预览前 100 行"草稿标签。
func TestExplorerDoubleClickTableOpensPreviewTab(t *testing.T) {
	d, s, _ := completionTestWindow(t)
	d.dpi = 96
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	d.app.assets = []asset{{id: "ms1b", name: "analytics", driver: "SQL Server", db: "analytics", kind: moduleSQL}}

	rootID := explorerRootID("ms1b")
	root := &explorerNode{id: rootID, asset: "ms1b", label: "analytics", open: true, loaded: true,
		request: browse.ExplorerRequest{Kind: browse.ExplorerDatabase}}
	table := &explorerNode{id: rootID + "/t1", parent: rootID, asset: "ms1b", label: "orders",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "analytics", Schema: "dbo", Name: "orders"}}
	root.children = []string{table.id}
	s.explorer.nodes = map[string]*explorerNode{root.id: root, table.id: table}
	s.assetID, s.browse = "ms1b", "ms1b"
	s.explorer.selected = table.id

	before := len(d.app.sessions)
	d.explorerOpenNode(s, table)

	if len(d.app.sessions) <= before {
		t.Fatal("double click on a table should open the preview draft in a new tab")
	}
	opened := d.app.sessions[len(d.app.sessions)-1]
	if opened == nil || strings.TrimSpace(opened.text) == "" {
		t.Fatalf("preview tab should carry generated SQL: %+v", opened)
	}
	if !strings.Contains(strings.ToUpper(opened.text), "TOP 100") &&
		!strings.Contains(strings.ToUpper(opened.text), "LIMIT") {
		t.Fatalf("preview SQL should be bounded to 100 rows: %q", opened.text)
	}
	if table.open {
		t.Fatal("table must not be expanded by the open action")
	}
}

// ⑤ 键盘 → / ← 展开/折叠；连接行同样支持。
func TestExplorerKeyboardArrowsToggle(t *testing.T) {
	d, s, nodes := explorerClickFixture(t)
	db := nodes["db"]
	// 直接把焦点放到 db 行（等价于点击选中后再按键）。
	d.focusIndex = 0
	d.hits.reset()
	d.hits.addFocus(box(0, 0, d.px(200), d.px(20)), act("explorer-node", db.id, s.id), db.label)
	d.focusIndex = 0
	if !d.explorerTreeKey(s, act("explorer-node", db.id, s.id), vkRight, false) || !db.open {
		t.Fatalf("→ must expand the focused node, open=%v", db.open)
	}
	if !d.explorerTreeKey(s, act("explorer-node", db.id, s.id), vkLeft, false) || db.open {
		t.Fatalf("← must collapse the focused node, open=%v", db.open)
	}
	// 连接行（explorer-select-conn）也要支持 →。
	d, s, nodes = explorerClickFixture(t)
	root := nodes["root"]
	d.hits.reset()
	d.hits.addFocus(box(0, 0, d.px(200), d.px(20)), act("explorer-select-conn", "pg1", s.id), root.label)
	d.focusIndex = 0
	if !d.explorerTreeKey(s, act("explorer-select-conn", "pg1", s.id), vkRight, false) || !root.open {
		t.Fatalf("→ on connection row must expand the connection, open=%v", root.open)
	}
}

// ⑥ 命中区分离：箭头热区独立且优先于行主体，尺寸不小于 20×20 逻辑像素。
func TestExplorerArrowHitRegionSeparated(t *testing.T) {
	d, s, nodes := explorerClickFixture(t)
	nodes["db"].open = true // 让 db 行参与绘制
	_, _, _, release := v4PaintPanel(t, d, s)
	defer release()

	db := nodes["db"]
	var arrow *hitRegion
	var body *hitRegion
	for i := range d.hits.regions {
		r := &d.hits.regions[i]
		switch r.action.kind {
		case "explorer-toggle":
			if r.action.a == db.id {
				arrow = r
			}
		case "explorer-node":
			if r.action.a == db.id {
				body = r
			}
		}
	}
	if arrow == nil {
		t.Fatal("arrow hit region (explorer-toggle) missing for expandable node")
	}
	if body == nil {
		t.Fatal("row body hit region (explorer-node) missing")
	}
	if w := arrow.rect.Right - arrow.rect.Left; w < d.px(20) {
		t.Fatalf("arrow hit width %d < 20 logical px", w)
	}
	if h := arrow.rect.Bottom - arrow.rect.Top; h < d.px(20) {
		t.Fatalf("arrow hit height %d < 20 logical px", h)
	}
	// 箭头中心必须命中 toggle，不能落到行主体。
	cx, cy := (arrow.rect.Left+arrow.rect.Right)/2, (arrow.rect.Top+arrow.rect.Bottom)/2
	hit, ok := d.hits.at(cx, cy)
	if !ok || (hit.action.kind != "explorer-toggle" && hit.action.kind != "explorer-toggle-conn") {
		t.Fatalf("arrow center hit=%q want explorer-toggle", hit.action.kind)
	}
	// 行文字区（箭头右侧远处）必须命中行主体，而不是 toggle。
	tx := arrow.rect.Right + d.px(60)
	ty := (arrow.rect.Top + arrow.rect.Bottom) / 2
	hit, ok = d.hits.at(tx, ty)
	if !ok || hit.action.kind != "explorer-node" {
		t.Fatalf("row text hit=%q want explorer-node", hit.action.kind)
	}
}

// ④c 双击存储过程/函数：查看源码/DDL（尝试加载定义），不展开子节点。
func TestExplorerDoubleClickRoutineOpensSource(t *testing.T) {
	d, s, _ := explorerClickFixture(t)
	rootID := explorerRootID("pg1")
	proc := &explorerNode{id: rootID + "/p1", parent: rootID, asset: "pg1", label: "p_run",
		entry:    browse.ExplorerEntry{Kind: browse.ExplorerProcedure, Database: "orders", Schema: "public", Name: "p_run"},
		children: []string{rootID + "/p1/src"}, open: false}
	s.explorer.nodes[proc.id] = proc
	proc.open = false

	d.explorerOpenNode(s, proc)

	if proc.open {
		t.Fatal("double click on a procedure must not expand its children")
	}
	// 无 live 工作台时加载会留下明确提示，证明确实走了"读定义"而不是"展开"。
	if proc.message == "" && proc.load == "" {
		t.Fatal("double click on a procedure should attempt to load its definition")
	}
}
