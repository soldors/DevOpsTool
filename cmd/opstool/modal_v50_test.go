package main

import (
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

func TestModalWindowStyleIsOwnedAndFlatEdit(t *testing.T) {
	if modalWindowExStyle()&0x00000008 != 0 {
		t.Fatal("modal must not be WS_EX_TOPMOST")
	}
	if modalEditStyle()&0x00000200 != 0 || modalEditStyle()&0x00800000 != 0 {
		t.Fatal("flat edit must not use WS_EX_CLIENTEDGE/WS_BORDER")
	}
	if modalEditStyle()&0x40000000 == 0 {
		t.Fatal("flat edit must remain WS_CHILD")
	}
}

func TestModalPaintInputHasCloseAndMultilinePreview(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.settings = defaultSettings()
	d.app.theme = newTheme(false)
	d.modal = modalDialog{open: true, kind: modalInput, title: "新建表", subtitle: "1 · IcsHis6 / dbo · SQL Server",
		width: 500, height: 400, editRect: box(24, 108, 452, 30), preview: "CREATE TABLE [orders] (\n  [id] BIGINT\n);",
		okLabel: "生成 SQL", validateIdent: true, pressed: -1}
	buf := popupBackBuffer(0, 500, 400)
	if buf == nil {
		t.Skip("no DIB")
	}
	defer releasePopupBuffer(0)
	d.paintModal(buf.mem)
	if d.modal.closeRect == (wapi.RECT{}) {
		t.Fatal("close button not laid out")
	}
	if d.modal.okRect == (wapi.RECT{}) || d.modal.noRect == (wapi.RECT{}) {
		t.Fatal("footer buttons not laid out")
	}
	if err := modalIdentError("bad[name]"); err == "" {
		t.Fatal("invalid identifier not rejected")
	}
}

func TestModalSearchRegistersChipsAndRows(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.app.settings = defaultSettings()
	d.app.theme = newTheme(false)
	d.modal = modalDialog{open: true, kind: modalSearch, title: "全局搜索", subtitle: "1 · demo",
		width: 640, height: 480, editRect: box(24, 82, 592, 30), searchAll: true,
		searchFilters: [3]bool{true, true, true}, searchHits: []searchHit{
			{Kind: "TABLE", Qualified: "dbo.orders", Detail: "table"},
			{Kind: "COLUMN", Qualified: "dbo.orders.id", Detail: "column"},
		}, pressed: -1}
	buf := popupBackBuffer(0, 640, 480)
	if buf == nil {
		t.Skip("no DIB")
	}
	defer releasePopupBuffer(0)
	d.paintModal(buf.mem)
	if d.modal.chipRects[0] == (wapi.RECT{}) || d.modal.chipRects[3] == (wapi.RECT{}) {
		t.Fatal("search scope chips not laid out")
	}
	if len(d.modal.searchRects) != 2 || d.modal.searchRects[0] == (wapi.RECT{}) {
		t.Fatalf("search rows=%+v", d.modal.searchRects)
	}
}

func TestNewViewTabNameAndCleanState(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.app.settings = defaultSettings()
	n := &explorerNode{id: "t1", asset: "pg1", label: "orders",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "demo", Schema: "dbo", Name: "orders"}}
	d.runMaintenance(n, "新建视图 new_view", sqlident.CreateViewTemplateSQL(sqlident.Postgres, "dbo", "new_view", "orders", nil), false)
	s := d.app.currentSession()
	if s == nil || strings.Contains(strings.ToLower(s.name), "view") && !strings.Contains(s.name, "视图") {
		t.Fatalf("view tab name=%q", s.name)
	}
	if s.dirty {
		t.Fatal("new generated view tab must start clean")
	}
}

func TestTableMenuActionsKeepDistinctBindings(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(d.painter.release)
	n := &explorerNode{id: "t1", asset: "pg1", label: "orders",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "demo", Schema: "dbo", Name: "orders"}}
	items := d.explorerMenuItems(s, n)
	found := map[string]string{}
	var walk func([]explorerMenuEntry)
	walk = func(list []explorerMenuEntry) {
		for _, it := range list {
			if it.kind != "" {
				found[it.label] = it.kind
			}
			walk(it.children)
		}
	}
	walk(items)
	if found["查看建表 DDL"] != "view-ddl" || found["查看依赖关系"] != "dependencies" {
		t.Fatalf("DDL/dependency actions crossed: %+v", found)
	}
	if found["删除表 (DROP)"] != "drop-table" || found["清空表数据 (TRUNCATE)"] != "truncate-table" {
		t.Fatalf("danger actions crossed: %+v", found)
	}
}

func TestEffectiveSidebarFilterScope(t *testing.T) {
	if got := effectiveSidebarFilter("IcsHis6:"); got != "" {
		t.Fatalf("scope prefix should not filter: %q", got)
	}
	if got := effectiveSidebarFilter("dbo:ord"); got != "ord" {
		t.Fatalf("scope query=%q", got)
	}
	if !sqlObjObjectMatches("sales.orders", "dbo:ord") {
		t.Fatal("scoped query should match object tail")
	}
}

func TestModalFrameRealWindow(t *testing.T) {
	if os.Getenv("GLM_MODAL_WINDOW") == "" {
		t.Skip("GLM_MODAL_WINDOW 未设置")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, _ := v4TestSession()
	d.painter = newNativePainter(96, newTheme(false))
	t.Cleanup(d.painter.release)
	d.app.settings = defaultSettings()
	d.app.theme = newTheme(false)
	d.instance = wapi.GetModuleHandleW("")
	parent := wapi.CreateWindowEx(0, "STATIC", "", 0x00CF0000, 0, 0, 1000, 700, 0, 0, d.instance, 0)
	if parent == 0 {
		t.Fatal("create parent")
	}
	defer procDestroyWindow.Call(parent)
	d.hwnd, d.dpi, d.baseDPI = parent, 96, 96
	d.showModal(modalInput, "新建表", "1 · demo / dbo · SQL Server", "new_table", "", false,
		"CREATE TABLE [new_table] (\n  [id] BIGINT\n);", "", "生成 SQL", nil)
	if d.modal.hwnd == 0 || d.modal.backdrop == 0 || d.modal.edit == 0 {
		t.Fatalf("modal frame incomplete: %+v", d.modal)
	}
	if ex, _, _ := getWindowLongPtrW.Call(d.modal.hwnd, ^uintptr(19)); ex&0x00000008 != 0 {
		t.Fatal("real modal has WS_EX_TOPMOST")
	}
	if style, _, _ := getWindowLongPtrW.Call(d.modal.edit, ^uintptr(15)); style&0x00000200 != 0 {
		t.Fatal("flat edit still has WS_EX_CLIENTEDGE")
	}
	var cr wapi.RECT
	wapi.GetClientRect(parent, &cr)
	var br wapi.RECT
	wapi.GetWindowRect(d.modal.backdrop, &br)
	if br.Right-br.Left != cr.Right || br.Bottom-br.Top != cr.Bottom {
		t.Fatalf("backdrop not client-sized: %+v", br)
	}
	d.closeModal()
	if d.modal.hwnd != 0 || d.modal.backdrop != 0 {
		t.Fatal("modal did not tear down")
	}
}

func TestBeginObjectFilterSetsObjectTabAndScope(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d)
	n := &explorerNode{id: "schema", asset: "pg1", label: "dbo", loaded: true,
		entry: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: "IcsHis6", Schema: "dbo"}}
	s.explorer.nodes = map[string]*explorerNode{"schema": n}
	s.explorer.tab = v4TabFavorites
	d.beginObjectFilter(s, n)
	if s.explorer.tab != v4TabObjects {
		t.Fatal("filter did not switch to object tab")
	}
	if d.app.sidebarFilter != "dbo:" {
		t.Fatalf("scope=%q", d.app.sidebarFilter)
	}
	if d.focusAfterPaint.kind != "explorer-search" {
		t.Fatalf("focus action=%+v", d.focusAfterPaint)
	}
}

func TestTableSortMenuCheckedFollowsState(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d)
	n := &explorerNode{id: "tables", asset: "pg1", label: "表", entry: browse.ExplorerEntry{Database: "demo", Schema: "dbo"}}
	check := func() (bool, bool) {
		items := d.explorerMenuItems(s, n)
		var name, rows bool
		for _, it := range items {
			for _, child := range it.children {
				switch child.kind {
				case "sort-name":
					name = child.checked
				case "sort-rows":
					rows = child.checked
				}
			}
		}
		return name, rows
	}
	if name, rows := check(); !name || rows {
		t.Fatalf("default sort checks name=%v rows=%v", name, rows)
	}
	d.explorerSort = "rows"
	if name, rows := check(); name || !rows {
		t.Fatalf("rows sort checks name=%v rows=%v", name, rows)
	}
}

func TestExplorerMenuParentClickOpensSubmenuAndCopy(t *testing.T) {
	// 窗口创建、弹窗显示与销毁必须留在同一 GUI 线程：
	// popupShowFirstFrame 的 SetWindowPos 会向属主窗口同步发消息，
	// 协程漂移到无消息泵的线程后该调用会永久阻塞。
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	d, s := v4TestSession()
	oldPainter := d.painter
	d.painter = newNativePainter(96, newTheme(false))
	oldPainter.release()
	t.Cleanup(d.painter.release)
	d.app.theme = newTheme(false)
	d.instance = wapi.GetModuleHandleW("")
	parent := wapi.CreateWindowEx(0, "STATIC", "", 0x00CF0000, 0, 0, 900, 600, 0, 0, d.instance, 0)
	if parent == 0 {
		t.Skip("no parent")
	}
	defer procDestroyWindow.Call(parent)
	d.hwnd, d.dpi, d.baseDPI = parent, 96, 96
	n := &explorerNode{id: "t1", asset: "pg1", label: "orders",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "demo", Schema: "dbo", Name: "orders"}}
	items := d.explorerMenuItems(s, n)
	d.showExplorerMenuPopup(s, n.id, n.asset, items, "", 100, 100)
	if d.explorerMenuHwnd == 0 {
		t.Fatal("menu not created")
	}
	for i, it := range d.explorerMenu.items {
		if it.label != "复制" || len(it.children) == 0 {
			continue
		}
		if i >= len(d.explorerMenu.itemRects) {
			continue
		}
		r := d.explorerMenu.itemRects[i]
		d.explorerMenuClick((r.Left+r.Right)/2, (r.Top+r.Bottom)/2)
		if d.explorerMenu.subHwnd == 0 {
			t.Fatalf("copy parent did not open submenu: %+v", d.explorerMenu.itemRects[i])
		}
		d.closeMenuPopup()
		return
	}
	t.Fatal("copy parent missing")
}

func TestToastMetricsWrapLongChinese(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	defer freeDC(0, dc)
	bw, h, multi := toastMetrics(dc, d.painter.table, "已加载表结构定义并刷新对象树，当前页面显示全部匹配的数据库对象与源码片段", 420, d.px)
	if !multi || bw != 420-d.px(96) || h <= d.px(36) {
		t.Fatalf("toast metrics bw=%d h=%d multi=%v", bw, h, multi)
	}
}
