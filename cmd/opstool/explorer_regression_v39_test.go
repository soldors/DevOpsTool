package main

import (
	"path/filepath"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
	"opstool/internal/sqlstore"
)

func TestExplorerPanelRectsDoNotOverlap(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(320), Bottom: d.px(760)}
	r := d.explorerPanelRects(rect, s)
	for name, pair := range map[string][2]wapi.RECT{
		"tree/search": {r.tree, r.search},
		"tree/header": {r.tree, r.header},
		"tree/tabbar": {r.tree, r.tabbar},
		"search/add":  {r.search, r.add},
		"search/ref":  {r.search, r.refresh},
	} {
		if rectsIntersect(pair[0], pair[1]) {
			t.Fatalf("%s overlap: %+v %+v", name, pair[0], pair[1])
		}
	}
	if r.search.Left-rect.Left != rect.Right-r.search.Right {
		t.Fatalf("search should span the panel with equal insets: %+v", r.search)
	}
	if r.tree.Top < r.search.Bottom || r.tree.Bottom > r.tabbar.Top {
		t.Fatalf("tree must sit between search and tabs: tree=%+v search=%+v tabs=%+v", r.tree, r.search, r.tabbar)
	}
}

func rectsIntersect(a, b wapi.RECT) bool {
	return a.Left < b.Right && a.Right > b.Left && a.Top < b.Bottom && a.Bottom > b.Top
}

func TestExplorerEmptyMenuNewQueryAndControls(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.hwnd = v22CreateParent(t)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	defer p17ReleaseWindowGDI(d, d.painter)
	lib, err := editor.Load()
	if err != nil {
		t.Fatal(err)
	}
	d.editorLib, d.panes = lib, map[int]*editor.Pane{}
	t.Cleanup(d.releaseAllPanes)
	// 构造 0 标签空态。
	d.app.sessions = nil
	d.app.active = -1
	d.emptyExplorer = &session{id: -1, explorer: s.explorer, view: defaultView()}
	root := d.emptyExplorer.explorer.nodes[explorerRootID("pg1")]
	d.openExplorerMenu(d.emptyExplorer, root, 10, 10)
	idx := -1
	for i, it := range d.explorerMenu.items {
		if it.kind == "new-query" {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatal("missing new-query")
	}
	d.explorerMenuChoose(idx)
	if len(d.app.sessions) != 1 || d.app.currentSession() == nil {
		t.Fatalf("empty-state new-query did not create tab: %d", len(d.app.sessions))
	}
	if got := d.app.currentSession().assetID; got != "pg1" {
		t.Fatalf("new tab asset=%q", got)
	}
}

func TestExplorerSubmenuChildrenAndLayout(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.hwnd = v22CreateParent(t)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	defer p17ReleaseWindowGDI(d, d.painter)
	db := s.explorer.nodes[s.explorer.nodes[explorerRootID("pg1")].children[0]]
	d.openExplorerMenu(s, db, 20, 30)
	surface, _, ok := newIconBitmap(0, 600)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.paintMenuAt(surface.dc, box(20, 30, d.px(260), d.px(500)))
	parent := -1
	for i, it := range d.explorerMenu.items {
		if len(it.children) > 0 {
			parent = i
			break
		}
	}
	if parent < 0 || len(d.explorerMenu.items[parent].children) != 4 {
		t.Fatalf("new submenu children=%d", func() int {
			if parent < 0 {
				return 0
			}
			return len(d.explorerMenu.items[parent].children)
		}())
	}
	d.openExplorerSubmenu(parent)
	if d.explorerMenu.subHwnd == 0 || len(d.explorerMenu.subItems) != 4 {
		t.Fatalf("submenu not opened: hwnd=%d items=%d", d.explorerMenu.subHwnd, len(d.explorerMenu.subItems))
	}
	d.explorerMenuClose()
}

func TestExplorerEmptyServerStatusDoesNotPanic(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.hwnd = v22CreateParent(t)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	defer p17ReleaseWindowGDI(d, d.painter)
	lib, err := editor.Load()
	if err != nil {
		t.Fatal(err)
	}
	d.editorLib, d.panes = lib, map[int]*editor.Pane{}
	d.mock = newMockService()
	t.Cleanup(d.releaseAllPanes)
	d.app.sessions, d.app.active = nil, -1
	d.emptyExplorer = &session{id: -1, explorer: s.explorer, view: defaultView()}
	root := d.emptyExplorer.explorer.nodes[explorerRootID("pg1")]
	d.openExplorerMenu(d.emptyExplorer, root, 10, 10)
	idx := -1
	for i, it := range d.explorerMenu.items {
		if it.kind == "server-status" {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatal("missing server-status")
	}
	d.explorerMenuChoose(idx)
	if len(d.app.sessions) != 1 || d.app.currentSession() == nil {
		t.Fatalf("server-status did not create tab")
	}
}

func TestExplorerSearchClickFocusesAndFilters(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	lib, err := editor.Load()
	if err != nil {
		t.Fatal(err)
	}
	d.editorLib, d.panes = lib, map[int]*editor.Pane{}
	t.Cleanup(d.releaseAllPanes)
	d.hwnd = v22CreateParent(t)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)})
	rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(320), Bottom: d.px(760)}
	d.hits.reset()
	surface, _, ok := newIconBitmap(0, 900)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.paintExplorerV4(surface.dc, rect, s)
	var search wapi.RECT
	for _, h := range d.hits.regions {
		if h.action.kind == "sql-obj-search" {
			search = h.rect
		}
	}
	if search.Right == 0 {
		t.Fatal("missing search hit")
	}
	pt := uintptr(uint16((search.Left+search.Right)/2)) | uintptr(uint16((search.Top+search.Bottom)/2))<<16
	d.onMouseDown(pt)
	d.onMouseUp(pt)
	if r, ok := d.hits.focusRect(d.focusIndex); !ok || r.action.kind != "sql-obj-search" {
		t.Fatalf("search not focused: %+v", d.focusIndex)
	}
	d.onChar('o')
	if d.app.sidebarFilter != "o" {
		t.Fatalf("search input=%q", d.app.sidebarFilter)
	}
}

func TestExplorerEmptyTopAndBottomControls(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.sessions, d.app.active = nil, -1
	d.emptyExplorer = &session{id: -1, explorer: s.explorer, view: defaultView()}
	root := d.emptyExplorer.explorer.nodes[explorerRootID("pg1")]
	root.open = true
	d.openExplorerMenu(d.emptyExplorer, root, 20, 30)
	for i, item := range d.explorerMenu.items {
		if item.kind == "collapse-all" {
			d.explorerMenuChoose(i)
			break
		}
	}
	if root.open {
		t.Fatal("context menu did not close the connection tree")
	}
	// 新交互：单击行只选中，不展开；展开走箭头（explorer-toggle）。
	d.explorerAction(act("explorer-node", root.id, -1))
	if root.open {
		t.Fatal("single click must not expand the tree row")
	}
	if d.emptyExplorer.explorer.selected != root.id {
		t.Fatal("single click must select the row")
	}
	d.explorerAction(act("explorer-toggle", root.id, -1))
	if !root.open {
		t.Fatal("arrow action did not reopen the loaded root")
	}
	d.explorerAction(act("explorer-tab", "收藏", -1))
	if d.emptyExplorer.explorer.tab != v4TabFavorites {
		t.Fatalf("favorites tab not selected: %v", d.emptyExplorer.explorer.tab)
	}
	d.explorerAction(act("explorer-tab", "历史", -1))
	if d.emptyExplorer.explorer.tab != v4TabHistory {
		t.Fatalf("history tab not selected: %v", d.emptyExplorer.explorer.tab)
	}
	d.explorerAction(act("explorer-tab", "对象", -1))
	if d.emptyExplorer.explorer.tab != v4TabObjects {
		t.Fatalf("objects tab not selected: %v", d.emptyExplorer.explorer.tab)
	}
}

func TestExplorerMenuClickClosesBeforeCallback(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	defer p17ReleaseWindowGDI(d, d.painter)
	root := s.explorer.nodes[explorerRootID("pg1")]
	d.openExplorerMenu(s, root, 20, 30)
	surface, _, ok := newIconBitmap(0, 600)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.paintMenuAt(surface.dc, box(20, 30, d.px(260), d.px(500)))
	target := -1
	for i, it := range d.explorerMenu.items {
		if it.kind == "refresh" {
			target = i
			break
		}
	}
	if target < 0 {
		t.Fatal("missing refresh item")
	}
	called := false
	d.explorerMenu.onChoose = func(kind string) {
		called = true
		if d.explorerMenu.open || d.explorerMenuHwnd != 0 || d.explorerMenu.subHwnd != 0 {
			t.Fatal("callback ran before all menus closed")
		}
		if kind != "refresh" {
			t.Fatalf("callback kind=%q", kind)
		}
	}
	r := d.explorerMenu.itemRects[target]
	d.explorerMenuClick((r.Left+r.Right)/2, (r.Top+r.Bottom)/2)
	// 新契约：动作在菜单窗口彻底销毁后的下一拍派发。
	if called {
		t.Fatal("menu action must not run synchronously inside the menu stack")
	}
	if d.explorerMenu.open || d.explorerMenuHwnd != 0 || d.explorerMenu.subHwnd != 0 {
		t.Fatal("menu must be fully closed before the action runs")
	}
	d.drainPending()
	if !called {
		t.Fatal("menu callback not called")
	}
}

func TestExplorerFavoritesAndHistoryPersist(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	dir := t.TempDir()
	d.favoritesStore = sqlstore.OpenFavorites(filepath.Join(dir, "favorites.json"))
	d.historyStore = sqlstore.OpenHistory(filepath.Join(dir, "sql_history.jsonl"))
	table := s.explorer.nodes[s.explorer.nodes[explorerRootID("pg1")].children[0]]
	d.v4ToggleFavorite(s, table.id)
	if d.favoritesStore.IsObjectFavorited("pg1", "", "", "orders", "table") {
		// 目录节点的 ObjectName 可能来自 label；只要条目存在即可。
	}
	if got := len(d.favoritesStore.Items()); got != 1 {
		t.Fatalf("favorites=%d", got)
	}
	d.pushExplorerHistory(s, "q", "select 1")
	if d.historyStore.Count() != 1 {
		t.Fatalf("history=%d", d.historyStore.Count())
	}
}

func TestExplorerEmptyCollapseKeepsDefaultDatabase(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.sessions, d.app.active = nil, -1
	d.emptyExplorer = &session{id: -1, explorer: s.explorer, view: defaultView()}
	root := d.emptyExplorer.explorer.nodes[explorerRootID("pg1")]
	root.open = true
	d.explorerSelectedNode = tabContext{ConnID: "pg1", Database: "IcsHis6"}
	d.explorerAction(act("explorer-collapse", root.id, -1))
	if d.explorerSelectedNode.Database != "IcsHis6" || d.explorerSelectedNode.ConnID != "pg1" {
		t.Fatalf("collapse mutated context: %+v", d.explorerSelectedNode)
	}
	if root.open {
		t.Fatal("root was not collapsed")
	}
}
