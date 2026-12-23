package main

// ui_emergency_repair2_test.go · 第 16/17 项修复的防复发单测。

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
)

// ---------- 第 16 项：全局原生 EDIT 统一字体 + 垂直居中 ----------

// 每个单行 FlatRoundedEdit 必须绑定当前主题 uiFont，且在外壳内垂直居中、左右留白。
func TestFlatEditFontAndVerticalCentering(t *testing.T) {
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(d.painter.release)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")

	uiFont := d.flatEditFont(flatEditUI)
	codeFont := d.flatEditFont(flatEditCode)
	if uiFont == 0 || codeFont == 0 {
		t.Fatal("uiFont/codeFont must be non-zero")
	}
	if uiFont == codeFont {
		t.Fatal("single-line UI font must differ from monospace code font")
	}

	for _, kind := range []flatEditKind{flatEditUI, flatEditCode} {
		edit := d.createFlatEdit(parent, 0, kind)
		if edit == 0 {
			t.Skip("cannot create EDIT in this environment")
		}
		t.Cleanup(func() { procDestroyWindow.Call(edit) })

		want := d.flatEditFont(kind)
		if got := flatEditBoundFont(edit); got != want {
			t.Fatalf("kind=%d WM_GETFONT=%#x want %#x", kind, got, want)
		}

		shell := wapi.RECT{Left: d.px(24), Top: d.px(100), Right: d.px(524), Bottom: d.px(132)}
		r := d.layoutFlatSingleLineEdit(edit, shell, kind, 0)
		if r.Right <= r.Left || r.Bottom <= r.Top {
			t.Fatalf("kind=%d degenerate edit rect: %+v", kind, r)
		}
		topGap := r.Top - shell.Top
		bottomGap := shell.Bottom - r.Bottom
		if diff := topGap - bottomGap; diff < -2 || diff > 2 {
			t.Fatalf("kind=%d not vertically centered: topGap=%d bottomGap=%d rect=%+v shell=%+v",
				kind, topGap, bottomGap, r, shell)
		}
		if r.Left < shell.Left+d.px(8) {
			t.Fatalf("kind=%d left padding too small: %d", kind, r.Left-shell.Left)
		}
		if shell.Right-r.Right < d.px(8) {
			t.Fatalf("kind=%d right padding too small: %d", kind, shell.Right-r.Right)
		}
		// EDIT 必须完全落在外壳内。
		if r.Top < shell.Top || r.Bottom > shell.Bottom {
			t.Fatalf("kind=%d edit escapes shell vertically: %+v vs %+v", kind, r, shell)
		}
	}
}

// 密码框带右侧图标时，编辑区宽度必须给图标让位。
func TestFlatEditTrailingIconReserved(t *testing.T) {
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(d.painter.release)
	d.hwnd = parent
	shell := wapi.RECT{Left: d.px(24), Top: d.px(100), Right: d.px(524), Bottom: d.px(132)}
	e1 := d.createFlatEdit(parent, 0, flatEditUI)
	e2 := d.createFlatEdit(parent, 0, flatEditUI)
	if e1 == 0 || e2 == 0 {
		t.Skip("cannot create EDIT")
	}
	t.Cleanup(func() { procDestroyWindow.Call(e1); procDestroyWindow.Call(e2) })
	full := d.layoutFlatSingleLineEdit(e1, shell, flatEditUI, 0)
	narrow := d.layoutFlatSingleLineEdit(e2, shell, flatEditUI, d.px(34))
	if !(narrow.Right < full.Right) {
		t.Fatalf("trailing icon must shrink edit width: full=%d narrow=%d",
			full.Right-full.Left, narrow.Right-narrow.Left)
	}
}

// ---------- 第 17 项：作用域筛选弹窗 ----------

func scopeTestItems() []scopeFilterItem {
	return []scopeFilterItem{
		{nodeID: "n1", name: "orders", schema: "sales", kind: browse.ExplorerTable, detail: "1.2k 行"},
		{nodeID: "n2", name: "order_items", schema: "sales", kind: browse.ExplorerTable},
		{nodeID: "n3", name: "orders_view", schema: "sales", kind: browse.ExplorerView},
		{nodeID: "n4", name: "refresh_orders", schema: "sales", kind: browse.ExplorerProcedure},
		{nodeID: "n5", name: "order_total", schema: "sales", kind: browse.ExplorerFunction},
		{nodeID: "n6", name: "orders", schema: "public", kind: browse.ExplorerTable},
	}
}

func TestFilterScopeItemsByKeywordAndKind(t *testing.T) {
	items := scopeTestItems()
	// 关键词 + Schema 限定：只返回 sales 内命中。
	got := filterScopeItems(items, "order", scopeKindAll, "sales")
	if len(got) != 5 {
		t.Fatalf("want 5 sales matches, got %d", len(got))
	}
	for _, idx := range got {
		if items[idx].schema != "sales" {
			t.Fatalf("leaked cross-schema item: %+v", items[idx])
		}
	}
	// 类型胶囊：只表。
	tables := filterScopeItems(items, "order", scopeKindTable, "sales")
	if len(tables) != 2 {
		t.Fatalf("want 2 tables, got %d", len(tables))
	}
	for _, idx := range tables {
		if items[idx].kind != browse.ExplorerTable {
			t.Fatalf("non-table leaked: %+v", items[idx])
		}
	}
	// 视图 / 存储过程 / 函数。
	if v := filterScopeItems(items, "", scopeKindView, "sales"); len(v) != 1 || items[v[0]].name != "orders_view" {
		t.Fatalf("view filter wrong: %+v", v)
	}
	if p := filterScopeItems(items, "", scopeKindProc, "sales"); len(p) != 1 || items[p[0]].name != "refresh_orders" {
		t.Fatalf("proc filter wrong: %+v", p)
	}
	if f := filterScopeItems(items, "", scopeKindFunc, "sales"); len(f) != 1 || items[f[0]].name != "order_total" {
		t.Fatalf("func filter wrong: %+v", f)
	}
	// 空关键词 + 空 Schema：全部。
	if all := filterScopeItems(items, "", scopeKindAll, ""); len(all) != len(items) {
		t.Fatalf("empty schema should keep all: %d", len(all))
	}
}

// 触发作用域筛选必须打开 ModalDialogFrame，且不修改对象浏览器顶部筛选框。
func TestScopeFilterModalDoesNotTouchSidebarFilter(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(d.painter.release)
	d.dpi = 96
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	s.explorer.nodes = map[string]*explorerNode{}
	db := &explorerNode{id: "db1", asset: s.assetID, label: "orders",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerDatabase, Name: "orders"}}
	sch := &explorerNode{id: "sch1", asset: s.assetID, parent: "db1", label: "sales",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Name: "sales", Database: "orders"}}
	tbl := &explorerNode{id: "t1", asset: s.assetID, parent: "sch1", label: "orders_tbl",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Name: "orders_tbl", Schema: "sales", Database: "orders"}}
	sch.children = []string{"t1"}
	db.children = []string{"sch1"}
	s.explorer.nodes["db1"], s.explorer.nodes["sch1"], s.explorer.nodes["t1"] = db, sch, tbl
	d.app.sidebarFilter = "KEEP-ME"

	d.openScopeFilter(s, db)
	if d.modal.kind != modalScopeFilter {
		t.Fatalf("scope filter modal not opened: kind=%v", d.modal.kind)
	}
	if d.app.sidebarFilter != "KEEP-ME" {
		t.Fatalf("sidebar filter must not change, got %q", d.app.sidebarFilter)
	}
	st := d.modal.scopeFilter
	if st == nil || st.database != "orders" {
		t.Fatalf("scope context wrong: %+v", st)
	}
	// 弹窗尺寸按规范 600×(460 或主窗 85% 上限)。
	if d.modal.width != d.px(600) {
		t.Fatalf("scope modal width=%d want %d", d.modal.width, d.px(600))
	}
	var client wapi.RECT
	wapi.GetClientRect(d.hwnd, &client)
	wantH := d.px(460)
	if maxH := int32(float64(client.Bottom) * 0.85); wantH > maxH {
		wantH = maxH
	}
	if d.modal.height != wantH {
		t.Fatalf("scope modal height=%d want %d (client=%d)", d.modal.height, wantH, client.Bottom)
	}
	d.closeModal()
}

// 作用域胶囊文案 + 命中计数。
func TestScopeFilterLabels(t *testing.T) {
	st := &scopeFilterState{connName: "1 · IcsHis6", database: "IcsHis6", schema: "dbo"}
	if got := scopeFilterScopeLabel(st); !strings.Contains(got, "dbo") {
		t.Fatalf("scope label missing schema: %q", got)
	}
	st.all = scopeTestItems()
	st.matched = filterScopeItems(st.all, "", scopeKindAll, "sales")
	if got := scopeFilterMatchLabel(st); !strings.Contains(got, "5") || !strings.Contains(got, "6") {
		t.Fatalf("match label wrong: %q", got)
	}
}

// 右键菜单长文本项测宽必须完整（不被 340px 旧上限与贴边省略号截断）。
func TestMenuEntryWidthFitsLongLabel(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.dpi = 96
	dc, _, _ := procGetDC.Call(0)
	if dc == 0 {
		t.Skip("no DC")
	}
	defer procReleaseDC.Call(0, dc)

	label := "导出架构的可见表结构 (.sql)…"
	need := d.menuEntryWidth(dc, explorerMenuEntry{label: label})
	if need <= 0 {
		t.Fatal("menuEntryWidth returned 0")
	}
	if need > menuMaxRowWidth(d) {
		t.Fatalf("long entry needs %d > cap %d", need, menuMaxRowWidth(d))
	}
	// 旧 340px 上限必须已被放宽。
	if menuMaxRowWidth(d) <= d.px(340) {
		t.Fatalf("menu row cap must be widened beyond 340: %d", menuMaxRowWidth(d))
	}
	// 可用文本宽度（去掉图标/内边距/安全余量）必须 >= 文本实测宽度。
	textW := textWidth(dc, d.painter.menu, label)
	avail := need - d.px(10) - d.px(menuIconSize) - d.px(8) - d.px(10) - d.px(10)
	if avail < textW {
		t.Fatalf("available %d < measured %d", avail, textW)
	}
}
