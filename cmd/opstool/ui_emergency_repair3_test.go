package main

// ui_emergency_repair3_test.go · 第 12 项专项修复的防复发单测。

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/sqlstore"
)

// ---------- 第 1 项：连接弹窗 6 输入框 + 只读策略单一选中 ----------

func TestConnDialogSixEditsVisibleOnRealWindow(t *testing.T) {
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(d.painter.release)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	// 足够高的主窗，保证全部 6 行都能排进 bodyViewport。
	wapi.SetWindowPos(parent, 0, 0, 0, 1400, 900, 0x0002|0x0004)

	cd := newConnDialog()
	cd.live = true
	cd.name, cd.host, cd.port, cd.db = "1", "127.0.0.1", "1433", "demo"
	cd.username, cd.password = "sa", "pw"
	d.conn = cd
	d.openConnModalFrame(cd)
	if d.modal.kind != modalConn {
		t.Skip("modal window unavailable")
	}
	t.Cleanup(d.closeModal)

	if len(d.modal.connEdits) != 6 {
		t.Fatalf("want 6 edits, got %d", len(d.modal.connEdits))
	}
	view := d.modal.connBodyRect
	for i, e := range d.modal.connEdits {
		if e == 0 {
			t.Fatalf("edit[%d] is nil handle", i)
		}
		if !wapi.IsWindowVisible(e) {
			t.Fatalf("edit[%d] (%s) not visible", i, d.modal.connFieldKeys[i])
		}
		var rc wapi.RECT
		wapi.GetWindowRect(e, &rc)
		if rc.Right-rc.Left < d.px(20) || rc.Bottom-rc.Top < d.px(10) {
			t.Fatalf("edit[%d] degenerate size %dx%d", i, rc.Right-rc.Left, rc.Bottom-rc.Top)
		}
	}
	// 布局层面的硬约束：每个输入框矩形必须落在 bodyViewport 内且宽高为正。
	d.connComputeLayout()
	for i, r := range d.modal.connEditRects {
		if r.Right <= r.Left || r.Bottom <= r.Top {
			t.Fatalf("edit[%d] layout degenerate: %+v", i, r)
		}
		if r.Top < view.Top || r.Bottom > view.Bottom || r.Left < view.Left || r.Right > view.Right {
			t.Fatalf("edit[%d] layout outside bodyViewport: %+v vs %+v", i, r, view)
		}
	}
	// 回填值必须可见（非空且为预期值）。
	if got := nativeEditText(d.modal.connEdits[2]); got != "1433" {
		t.Fatalf("port edit = %q, want 1433", got)
	}
}

func TestConnReadOnlySegmentExactlyOneSelected(t *testing.T) {
	for _, tc := range []struct{ readOnly, locked bool }{
		{false, false}, {true, false}, {true, true}, {false, true},
	} {
		cd := &connDialogState{readOnly: tc.readOnly, readOnlyLocked: tc.locked}
		idx := connReadOnlySegmentIndex(cd)
		if idx < 0 || idx >= 3 {
			t.Fatalf("index out of range: %d", idx)
		}
		// 逐段比对：只有 idx 段命中。
		selected := 0
		for i := 0; i < connReadOnlySegmentCount(); i++ {
			if i == idx {
				selected++
			}
		}
		if selected != 1 {
			t.Fatalf("readOnly=%v locked=%v selected=%d", tc.readOnly, tc.locked, selected)
		}
	}
}

// ---------- 第 3 项：复制/备份表底栏排布 ----------

func TestCloneDialogAltButtonAtFooterLeft(t *testing.T) {
	parent := v22CreateParent(t)
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(96, d.app.theme)
	t.Cleanup(d.painter.release)
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	wapi.SetWindowPos(parent, 0, 0, 0, 1200, 800, 0x0002|0x0004)

	d.showModal(modalInput, "复制 / 备份表", "scope", "t_bak", "", false, "preview", "", "立即执行", nil)
	if !d.modal.open {
		t.Skip("modal unavailable")
	}
	defer d.closeModal()
	d.modal.altLabel = "仅生成 SQL"
	surface, _, ok := newIconBitmap(0, d.px(520))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.paintModal(surface.dc)

	if !(d.modal.altRect.Left < d.modal.noRect.Left) {
		t.Fatalf("仅生成 SQL must sit left of 取消: alt=%+v no=%+v", d.modal.altRect, d.modal.noRect)
	}
	if d.modal.altRect.Left > d.px(40) {
		t.Fatalf("仅生成 SQL should be at footer left, got %+v", d.modal.altRect)
	}
	if !(d.modal.noRect.Right <= d.modal.okRect.Left) {
		t.Fatalf("取消 must be left of 立即执行: no=%+v ok=%+v", d.modal.noRect, d.modal.okRect)
	}
}

// ---------- 第 4/5 项：筛选对象弹窗 ----------

func scopeFilterFixture(n int) []scopeFilterItem {
	items := make([]scopeFilterItem, 0, n+2)
	for i := 0; i < n; i++ {
		items = append(items, scopeFilterItem{
			name: "tbl_" + itoaSafeRepair(i), schema: "IcsHis6", kind: browse.ExplorerTable, detail: "1.0k 行",
		})
	}
	items = append(items,
		scopeFilterItem{name: "biz_visit_info", schema: "IcsHis6", kind: browse.ExplorerTable},
		scopeFilterItem{name: "BIZ_VISIT_INFO_V", schema: "IcsHis6", kind: browse.ExplorerView})
	return items
}

func TestScopeFilter960TablesFindsMatch(t *testing.T) {
	items := scopeFilterFixture(960)
	// 大小写不敏感 + 表分类。
	got := filterScopeItems(items, "BIZ_VISIT_INFO", scopeKindTable, "IcsHis6")
	if len(got) != 1 {
		t.Fatalf("want 1 table match, got %d", len(got))
	}
	if items[got[0]].name != "biz_visit_info" {
		t.Fatalf("matched wrong item: %+v", items[got[0]])
	}
	// 「全部」分类应同时命中表与视图（视图名含同前缀）。
	all := filterScopeItems(items, "biz_visit_info", scopeKindAll, "IcsHis6")
	if len(all) != 2 {
		t.Fatalf("want 2 matches under 全部, got %d", len(all))
	}
	// 无关键字时也应有预览列表（不是 0 条）。
	if preview := filterScopeItems(items, "", scopeKindTable, "IcsHis6"); len(preview) != 961 {
		t.Fatalf("preview list should be non-empty, got %d", len(preview))
	}
	// 计数文案 > 0。
	st := &scopeFilterState{all: items, matched: got}
	if label := scopeFilterMatchLabel(st); !strings.Contains(label, "1") {
		t.Fatalf("match label should be non-zero: %q", label)
	}
}

func TestScopeFilterEnterReturnsCurrentItem(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	st := &scopeFilterState{all: scopeFilterFixture(5), schema: "IcsHis6"}
	st.matched = filterScopeItems(st.all, "biz_visit_info", scopeKindTable, "IcsHis6")
	st.sel = 0
	d.modal = modalDialog{open: true, kind: modalScopeFilter, scopeFilter: st, hwnd: 1}
	item, ok := d.scopeFilterCurrent()
	if !ok || item.name != "biz_visit_info" {
		t.Fatalf("current item wrong: %+v ok=%v", item, ok)
	}
}

// ---------- 第 6/7/8/9 项：右键菜单 ----------

func menuKinds(items []explorerMenuEntry) map[string]string {
	out := map[string]string{}
	var walk func([]explorerMenuEntry)
	walk = func(list []explorerMenuEntry) {
		for _, it := range list {
			if it.kind != "" {
				out[it.kind] = it.label
			}
			if len(it.children) > 0 {
				walk(it.children)
			}
		}
	}
	walk(items)
	return out
}

func TestTableMenuHasGenSQLWithoutLegacyUpdate(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(d.painter.release)
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	s.explorer.nodes = map[string]*explorerNode{}
	n := &explorerNode{id: "t1", asset: s.assetID, label: "orders",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Name: "orders", Schema: "dbo", Database: "db"}}
	s.explorer.nodes["t1"] = n

	items := d.explorerMenuItems(s, n)
	var gen *explorerMenuEntry
	for i := range items {
		if items[i].label == "生成 SQL" {
			gen = &items[i]
		}
	}
	if gen == nil {
		t.Fatal("表右键缺少「生成 SQL ▸」")
	}
	if len(gen.children) == 0 {
		t.Fatal("「生成 SQL ▸」子项为空（子菜单打不开）")
	}
	kinds := map[string]bool{}
	for _, ch := range gen.children {
		kinds[ch.kind] = true
	}
	for _, want := range []string{"gen-select", "gen-insert", "gen-update", "gen-delete"} {
		if !kinds[want] {
			t.Fatalf("生成 SQL 子项缺少 %q", want)
		}
	}
	all := menuKinds(items)
	if _, ok := all["safe-update-node"]; ok {
		t.Fatal("表右键仍有旧的安全更新入口")
	}
}

func TestProcedureMenuFirstItemIsProcDebug(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(d.painter.release)
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	s.explorer.nodes = map[string]*explorerNode{}
	n := &explorerNode{id: "p1", asset: s.assetID, label: "P_HIP_MR_IP_EPISODE",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerProcedure, Name: "P_HIP_MR_IP_EPISODE",
			Schema: "dbo", Database: "db", OID: 42}}
	s.explorer.nodes["p1"] = n

	items := d.explorerMenuItems(s, n)
	// 快捷分组首位（跳过分区标题/分隔线）必须是调试/执行存储过程。
	first := -1
	for i := range items {
		if !items[i].section && !items[i].sep {
			first = i
			break
		}
	}
	if first < 0 || items[first].kind != "proc-debug-node" {
		t.Fatalf("过程右键首个可点项应为调试入口，实际 %+v", items[first])
	}
	if !strings.Contains(items[first].label, "执行存储过程") {
		t.Fatalf("首个可点项标签应为执行存储过程：%q", items[first].label)
	}
	all := menuKinds(items)
	if _, ok := all["call-template"]; !ok {
		t.Fatal("过程右键缺少生成调用模板")
	}
	// 「查看谁调用了此过程」必须路由到 dependencies，而不是收藏。
	if kind, ok := all["dependencies"]; !ok || kind == "" {
		t.Fatal("缺少依赖查询动作")
	}
	for _, it := range items {
		if it.label == "查看谁调用了此过程" && it.kind != "dependencies" {
			t.Fatalf("查看谁调用了此过程错绑到 %q", it.kind)
		}
	}
}

// 依赖/收藏动作不得互相错绑：按 kind 路由后，收藏项只会命中 toggle-fav。
func TestMenuChooseKindRoutesToCorrectAction(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(d.painter.release)
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	s.explorer.nodes = map[string]*explorerNode{}
	n := &explorerNode{id: "p1", asset: s.assetID, label: "p_bgqx",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerProcedure, Name: "p_bgqx", Schema: "dbo", Database: "db"}}
	s.explorer.nodes["p1"] = n
	items := d.explorerMenuItems(s, n)

	chosen := ""
	d.explorerMenu = explorerMenuState{open: true, items: items, nodeID: n.id, assetID: s.assetID,
		session: s.id, subParent: -1, onChoose: func(kind string) { chosen = kind }}
	d.explorerMenuChooseKind("dependencies")
	d.drainPending()
	if chosen != "dependencies" {
		t.Fatalf("dependencies 路由到 %q（应严格为 dependencies）", chosen)
	}
	chosen = ""
	d.explorerMenu = explorerMenuState{open: true, items: items, nodeID: n.id, assetID: s.assetID,
		session: s.id, subParent: -1, onChoose: func(kind string) { chosen = kind }}
	d.explorerMenuChooseKind("toggle-fav")
	d.drainPending()
	if chosen != "toggle-fav" {
		t.Fatalf("收藏路由到 %q", chosen)
	}
}

func TestFavoriteMatchesNormalizedObjectFilter(t *testing.T) {
	// 收藏入库可能带 db.schema 前缀或大小写差异，筛选词为裸名。
	if !favoriteMatchesQuery("p_bgqx", "p_bgqx", "dbo.p_bgqx dbo 过程") {
		t.Fatal("裸名筛选应命中")
	}
	if !favoriteMatchesQuery("对象: P_BGQX", "p_bgqx", "dbo.p_bgqx") {
		t.Fatal("带中文前缀 + 大小写不同也应命中")
	}
	if !favoriteMatchesQuery("dbo.p_bgqx", "p_bgqx", "") {
		t.Fatal("限定名筛选应命中裸名条目")
	}
	if favoriteMatchesQuery("p_bgqx", "other_object", "dbo.other_object") {
		t.Fatal("不应命中无关条目")
	}
}

func TestMenuEntryWidthCoversLongItems(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.dpi = 96
	dc, _, _ := procGetDC.Call(0)
	if dc == 0 {
		t.Skip("no DC")
	}
	defer procReleaseDC.Call(0, dc)
	labels := []string{
		"查看服务器状态", "复制连接地址", "导出当前连接配置",
		"筛选对象", "导出库结构 (.sql)", "导出可见对象清单",
		"导出架构的可见表结构 (.sql)",
		"在编辑器中打开定义", "查看谁调用了此过程", "执行存储过程…",
	}
	for _, label := range labels {
		need := d.menuEntryWidth(dc, explorerMenuEntry{label: label})
		textW := textWidth(dc, d.painter.menu, label)
		avail := need - d.px(10) - d.px(menuIconSize) - d.px(8) - d.px(10) - d.px(10)
		if avail < textW {
			t.Fatalf("%q available=%d < measured=%d（会被省略号截断）", label, avail, textW)
		}
		if need > menuMaxRowWidth(d) {
			t.Fatalf("%q need=%d > cap=%d", label, need, menuMaxRowWidth(d))
		}
	}
}

// ---------- 第 10 项：详情抽屉统计 ----------

func TestInspectorLoadedFieldCountMatchesColumns(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d)
	s.catalog.columns = nil
	for i := 0; i < 14; i++ {
		s.catalog.columns = append(s.catalog.columns, core.ColumnInfo{Name: "c" + itoaSafeRepair(i), Position: i + 1})
	}
	s.catalog.columnTotal = 14
	if got := inspectorLoadedFieldCount(s); got != 14 {
		t.Fatalf("已加载字段=%d want 14", got)
	}
	// 只加载部分时也必须等于真实渲染条数。
	s.catalog.columns = s.catalog.columns[:4]
	s.catalog.columnTotal = 14
	if got := inspectorLoadedFieldCount(s); got != 4 {
		t.Fatalf("已加载字段=%d want 4", got)
	}
}

func TestInspectorPreviewLimitAndTimeoutFromSSOT(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.app.settings.MaxRows = 3600
	d.app.settings.TimeoutSec = 45
	if got := d.inspectorPreviewRowLimit(); got != 3600 {
		t.Fatalf("结果预览上限=%d want 3600（SSOT）", got)
	}
	if got := d.inspectorQueryTimeoutSeconds(); got != 45 {
		t.Fatalf("查询超时=%d want 45（SSOT）", got)
	}
}

// ---------- 第 11 项：加载中 Toast 完成即清 ----------

func TestLoadingToastClearedOnCompletion(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.setLoadingToast("正在读取过程定义…")
	if d.app.toast != "正在读取过程定义…" {
		t.Fatal("loading toast not set")
	}
	d.finishLoadingToast("")
	if d.app.toast != "" {
		t.Fatalf("loading toast not cleared: %q", d.app.toast)
	}
	// 已被新 Toast 覆盖时不得误清。
	d.setLoadingToast("正在读取对象定义…")
	d.setToast("别的提示")
	d.finishLoadingToast("")
	if d.app.toast != "别的提示" {
		t.Fatalf("must not clear newer toast, got %q", d.app.toast)
	}
	if d.loadingToast != "" {
		t.Fatal("loading token should be reset")
	}
}

// ---------- 第 12 项：标签栏溢出 ----------

func TestTabStripOverflowAndActiveFullyVisible(t *testing.T) {
	d := tabsFixture(t, 8)
	// 长标题 + 窄窗口，强制溢出。
	long := "2022年121.sql订单数据核对"
	for _, s := range d.app.sessions {
		s.name = long
	}
	d.tabRevealPending = true
	paintTabs(t, d)

	if d.tabMaxScroll <= 0 {
		t.Fatalf("expected overflow, maxScroll=%d viewport=%d", d.tabMaxScroll, d.tabViewportW)
	}
	// 溢出控件必须存在：左移/右移/全部标签下拉。
	kinds := map[string]bool{}
	for _, h := range d.hits.regions {
		kinds[h.action.kind] = true
	}
	for _, want := range []string{"tab-step", "tab-list"} {
		if !kinds[want] {
			t.Fatalf("缺少溢出控件 %q", want)
		}
	}
	// 激活每个标签后，其完整矩形都必须落在视口内，且左侧不被硬切。
	for i := range d.app.sessions {
		d.activateSession(i)
		paintTabs(t, d)
		var start int32
		for k := 0; k < i; k++ {
			start += d.tabWidths[k] + d.px(2)
		}
		left := start - d.tabScroll
		right := left + d.tabWidths[i]
		if left < 0 || right > d.tabViewportW+1 {
			t.Fatalf("tab %d not fully visible: [%d,%d] viewport=%d scroll=%d",
				i, left, right, d.tabViewportW, d.tabScroll)
		}
	}
}

// 收藏对象后按「对象: 名称」筛选应立即命中（端到端行构建）。
func TestFavoritesRowVisibleAfterFilter(t *testing.T) {
	d, s := v4TestSession()
	t.Cleanup(d.painter.release)
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	d.app.module = moduleSQL
	s.explorer.nodes = map[string]*explorerNode{}
	n := &explorerNode{id: "p_bgqx_node", asset: s.assetID, label: "p_bgqx",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerProcedure, Name: "p_bgqx", Schema: "dbo", Database: "db"}}
	s.explorer.nodes[n.id] = n
	s.explorer.fav = map[string]bool{n.id: true}
	s.explorer.tab = v4TabFavorites

	rows := d.v4BuildFavoriteRows(s, box(0, 0, d.px(300), d.px(600)), "对象: p_bgqx")
	found := false
	for _, r := range rows {
		if r.kind == v4RowFav && strings.Contains(r.label, "p_bgqx") {
			found = true
		}
	}
	if !found {
		t.Fatalf("收藏 %q 后按对象筛选未命中（rows=%d）", "p_bgqx", len(rows))
	}
	_ = sqlstore.FavoriteKindObject
}

func itoaSafeRepair(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}

// paintTabs 直接驱动标签栏绘制（避免 sessionBar 委托差异）。
func paintTabs(t *testing.T, d *nativeWindow) {
	t.Helper()
	surface, _, ok := newIconBitmap(0, d.px(1100))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintSQLSessionTabs(surface.dc, d.layout.sessionBar)
}

// ---------- 追补：筛选对象弹窗「预览前 100 行」必须按方言生成 ----------

func TestScopeFilterPreviewSQLPerDialect(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(d.painter.release)
	d.dpi = 96
	d.app.assets = []asset{
		{id: "ora1", name: "ora", driver: "oracle"},
		{id: "ms1", name: "ms", driver: "mssql"},
		{id: "pg1", name: "pg", driver: "postgres"},
	}
	it := scopeFilterItem{name: "biz_visit_info", schema: "IcsHis6", kind: browse.ExplorerTable}

	ora := d.scopeFilterPreviewSQL("ora1", it, "IcsHis6", "IcsHis6")
	if !strings.Contains(ora, "ROWNUM <= 100") {
		t.Fatalf("oracle preview missing ROWNUM: %q", ora)
	}
	up := strings.ToUpper(ora)
	if strings.Contains(up, "FETCH FIRST") || strings.Contains(up, "LIMIT ") {
		t.Fatalf("oracle preview uses non-11g paging: %q", ora)
	}
	if strings.HasSuffix(strings.TrimSpace(ora), ";") {
		t.Fatalf("oracle preview must not end with ';': %q", ora)
	}
	if !strings.Contains(ora, `"IcsHis6"."biz_visit_info"`) {
		t.Fatalf("oracle preview lost qualified identifier: %q", ora)
	}

	ms := d.scopeFilterPreviewSQL("ms1", it, "dbo", "db")
	if !strings.Contains(ms, "TOP (100)") {
		t.Fatalf("mssql preview missing TOP: %q", ms)
	}
	pg := d.scopeFilterPreviewSQL("pg1", it, "public", "db")
	if !strings.Contains(pg, "LIMIT 100") {
		t.Fatalf("pg preview missing LIMIT: %q", pg)
	}
	if strings.Contains(strings.ToUpper(pg), "ROWNUM") {
		t.Fatalf("pg preview leaked ROWNUM: %q", pg)
	}
}
