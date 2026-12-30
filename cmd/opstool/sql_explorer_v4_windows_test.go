package main

// v4 对象浏览器：几何、令牌、行模型、过滤、收藏/历史与绘制冒烟。

import (
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func v4TestSession() (*nativeWindow, *session) {
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme), explorerV4: true}
	runtime.SetFinalizer(d, func(w *nativeWindow) { p17ReleaseWindowGDI(w) })
	d.paintHover = &d.windowHover
	app.assets = []asset{
		{id: "pg1", name: "orders-prod", env: envProd, driver: "PostgreSQL", host: "10.0.0.8", port: "5432", db: "orders", kind: moduleSQL, readOnly: true},
		{id: "ms1", name: "analytics", env: envTest, driver: "SQL Server", host: `np:\\.\pipe\MSSQLSERVER\sql\query`, port: "1433", db: "analytics", kind: moduleSQL, readOnly: true},
	}
	s := app.currentSession()
	s.assetID = "pg1"
	s.browse = "pg1"
	e := &s.explorer
	e.nodes = map[string]*explorerNode{}
	e.fav = map[string]bool{}
	rootID := explorerRootID("pg1")
	root := &explorerNode{id: rootID, asset: "pg1", label: "orders-prod",
		request: browse.ExplorerRequest{Kind: browse.ExplorerDatabase}, open: true, loaded: true, total: 2}
	db := &explorerNode{id: rootID + "/db:orders", parent: rootID, asset: "pg1", label: "orders",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerDatabase, Database: "orders"}, open: true, loaded: true, total: 3}
	schema := &explorerNode{id: db.id + "/schema:public", parent: db.id, asset: "pg1", label: "public",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: "orders", Schema: "public"}, open: true, loaded: true, total: 2}
	tables := &explorerNode{id: schema.id + "/group:table", parent: schema.id, asset: "pg1", label: "表",
		request: browse.ExplorerRequest{Kind: browse.ExplorerTable}, open: true, loaded: true, total: 2}
	leaf1 := &explorerNode{id: tables.id + "/t1", parent: tables.id, asset: "pg1", label: "orders",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "orders", Schema: "public", Name: "orders"}}
	leaf2 := &explorerNode{id: tables.id + "/t2", parent: tables.id, asset: "pg1", label: "customers",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "orders", Schema: "public", Name: "customers"}}
	root.children = []string{db.id}
	db.children = []string{schema.id}
	schema.children = []string{tables.id}
	tables.children = []string{leaf1.id, leaf2.id}
	for _, n := range []*explorerNode{root, db, schema, tables, leaf1, leaf2} {
		e.nodes[n.id] = n
	}
	e.selected = rootID
	e.status = map[string]explorerHealth{"pg1": {ok: true, ms: 12}, "ms1": {bad: true}}
	return d, s
}

// TestV4PanelGeometry 面板四区、行高与缩进公式。
func TestV4PanelGeometry(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(268), Bottom: d.px(760)}
	header, search, _, tabbar := d.v4Geometry(rect)
	if got := d.unpx(header.Bottom - header.Top); got != v4HeaderH {
		t.Fatalf("header=%d", got)
	}
	if got := d.unpx(search.Bottom - search.Top); got != v4SearchH {
		t.Fatalf("search=%d", got)
	}
	if got := d.unpx(search.Top - header.Bottom); got != v4SearchPadV {
		t.Fatalf("search padding=%d", got)
	}
	if got := d.unpx(tabbar.Bottom - tabbar.Top); got != v4TabbarPadV*2+v4TabBtnH {
		t.Fatalf("tabbar=%d", got)
	}
	// 分段胶囊连续铺满。像素取整产生的段宽差最多为一个像素。
	b0 := d.v4TabRect(rect, 0)
	b1 := d.v4TabRect(rect, 1)
	b2 := d.v4TabRect(rect, 2)
	if b0.Right != b1.Left || b1.Right != b2.Left {
		t.Fatalf("segments are not adjacent: %+v %+v %+v", b0, b1, b2)
	}
	w0, w1, w2 := b0.Right-b0.Left, b1.Right-b1.Left, b2.Right-b2.Left
	if max(w0, w1, w2)-min(w0, w1, w2) > 1 {
		t.Fatalf("segment widths %d/%d/%d", w0, w1, w2)
	}
	content := d.v4VisibleContent(rect, s)
	for depth, want := range map[int]int{0: 0, 1: 26, 2: 42, 3: 58} {
		if got := int(d.unpx(d.v4RowIndent(content, depth) - content.Left)); got != want {
			t.Fatalf("indent depth %d = %d want %d", depth, got, want)
		}
	}
}

// TestV4PaletteTokens 双主题令牌与规范一致。
func TestV4PaletteTokens(t *testing.T) {
	light := v4PaletteFor(false)
	if light.Surface != 0xFFFFFF || light.Accent != 0x4F46E5 || light.AccentSoft != 0xEDEEFF ||
		light.Text != 0x0F172A || light.Text3 != 0x475569 || light.Border != 0xD8DEE9 {
		t.Fatalf("light palette mismatch: %+v", light)
	}
	dark := v4PaletteFor(true)
	if dark.Surface != 0x161B23 || dark.Accent != 0x7C78F8 || dark.AccentSoft != 0x222643 ||
		dark.Text != 0xE4E9F1 || dark.Border != 0x252D3A {
		t.Fatalf("dark palette mismatch: %+v", dark)
	}
}

// TestV4DriverBadges 驱动徽章标签（配色统一由 driverBadgeFill 跟随主题）。
func TestV4DriverBadges(t *testing.T) {
	cases := map[string]string{
		"PostgreSQL": "PG", "MySQL": "MY", "SQL Server": "MS", "Oracle": "OR", "Redis": "RD", "DB": "DB",
	}
	for driver, want := range cases {
		if got := v4DriverLabel(driver); got != want {
			t.Fatalf("%s => %s want %s", driver, got, want)
		}
	}
}

// TestV4CountFormatting 计数胶囊格式。
func TestV4CountFormatting(t *testing.T) {
	cases := map[int64]string{0: "0", 1024: "1,024", 15000: "15K", 3600000: "3.6M"}
	for n, want := range cases {
		if got := formatCount(n); got != want {
			t.Fatalf("%d => %q want %q", n, got, want)
		}
	}
}

// TestV4RowsFilteringAndEmpty 行模型、搜索过滤与空结果。
func TestV4RowsFilteringAndEmpty(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(268), Bottom: d.px(760)}
	content := d.v4VisibleContent(rect, s)
	rows := d.v4BuildRows(s, content)
	var conns, dirs, leaves int
	for _, r := range rows {
		switch r.kind {
		case v4RowConn:
			conns++
		case v4RowDir:
			dirs++
		case v4RowLeaf:
			leaves++
		}
	}
	if conns != 2 {
		t.Fatalf("connections=%d（应平铺 2 个，无环境分组）", conns)
	}
	if dirs == 0 || leaves < 2 {
		t.Fatalf("tree rows: dirs=%d leaves=%d", dirs, leaves)
	}
	// 过滤：只保留命中分支并自动展开。
	d.app.sidebarFilter = "customers"
	filtered := d.v4BuildRows(s, content)
	found := false
	for _, r := range filtered {
		if r.kind == v4RowLeaf && r.label == "customers" {
			found = true
		}
		if r.kind == v4RowLeaf && r.label == "orders" {
			t.Fatalf("过滤后仍显示未命中叶子 orders")
		}
	}
	if !found {
		t.Fatalf("过滤未保留命中项")
	}
	// 无结果：提示行。
	d.app.sidebarFilter = "zzz-not-exist"
	empty := d.v4BuildRows(s, content)
	if len(empty) != 1 || empty[0].kind != v4RowHint {
		t.Fatalf("no-result rows=%+v", empty)
	}
}

// TestV4FavoritesAndHistory 收藏切换、收藏视图定位与历史插入。
func TestV4FavoritesAndHistory(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	e := &s.explorer
	leafID := e.nodes[explorerRootID("pg1")].children[0] + "/schema:public/group:table/t1"
	e.fav[leafID] = true
	e.tab = v4TabFavorites
	rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(268), Bottom: d.px(760)}
	rows := d.v4BuildRows(s, d.v4VisibleContent(rect, s))
	var section, item int
	for _, r := range rows {
		if r.kind == v4RowSection {
			section++
		}
		if r.kind == v4RowFav {
			item++
			if r.label != "orders" {
				t.Fatalf("fav label=%q", r.label)
			}
		}
	}
	if section != 1 || item != 1 {
		t.Fatalf("fav rows section=%d item=%d", section, item)
	}
	// 点击收藏项回到对象视图并选中、展开祖先。
	d.app.currentSession()
	d.v4JumpFavorite(s, leafID)
	if e.tab != v4TabObjects || e.selected != leafID {
		t.Fatalf("fav jump tab=%d selected=%q", e.tab, e.selected)
	}
	for cur := e.nodes[leafID]; cur != nil && cur.parent != ""; {
		parent := e.nodes[cur.parent]
		if parent == nil || !parent.open {
			t.Fatalf("ancestor %s not expanded", cur.parent)
		}
		cur = parent
	}
	// 历史：记录 + 插入编辑器。
	d.pushExplorerHistory(s, "orders", "SELECT * FROM public.orders")
	if len(e.hist) != 1 {
		t.Fatalf("hist=%d", len(e.hist))
	}
	if e.hist[0].at.IsZero() || e.hist[0].label != "orders" {
		t.Fatalf("hist entry=%+v", e.hist[0])
	}
}

// TestV4PaintHitsAndPixels 生产绘制路径：命中区与选中/切换栏像素。
func TestV4PaintHitsAndPixels(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	edge := d.px(268)
	surface, pixels, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	rect := wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: d.px(760)}
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(760)})
	d.hits.reset()
	d.paintExplorerV4(surface.dc, rect, s)
	flushIconGDI.Call()
	kinds := map[string]int{}
	for _, r := range d.hits.regions {
		kinds[r.action.kind]++
	}
	for _, want := range []string{"explorer-tab", "explorer-refresh", "sql-new-connection", "sql-obj-search", "explorer-select-conn"} {
		if kinds[want] == 0 {
			t.Fatalf("missing hit %q in %v", want, kinds)
		}
	}
	if kinds["explorer-tab"] != 3 {
		t.Fatalf("tabs=%d", kinds["explorer-tab"])
	}
	// 新视觉契约：选中连接行不再绘制左侧 accent 指示条，只保留整行柔和背景。
	content := d.v4VisibleContent(rect, s)
	connRowY := int(content.Top) + int(d.px(12+10))
	indicatorX := int(content.Left) + 1
	got := pixels[connRowY*int(edge)+indicatorX] & 0xffffff
	if got == v4PaletteFor(false).Accent {
		t.Fatalf("selected row must not paint the accent left bar, got %06X", got)
	}
	if got != v4PaletteFor(false).AccentSoft {
		t.Fatalf("selected row background=%06X want soft fill %06X", got, v4PaletteFor(false).AccentSoft)
	}
}

// TestV4DarkAndHighDPI 深色主题与 150% DPI 下绘制不越界、命中仍成立。
func TestV4DarkAndHighDPI(t *testing.T) {
	for _, dpi := range []int32{96, 144} {
		d, s := v4TestSession()
		defer p17ReleaseWindowGDI(d, d.painter)
		d.dpi = dpi
		d.app.theme = newTheme(true)
		d.painter = newNativePainter(dpi, d.app.theme)
		defer p17ReleaseWindowGDI(d, d.painter)
		edge := d.px(268)
		surface, _, ok := newIconBitmap(0, edge)
		if !ok {
			t.Skip("no memory DIB")
		}
		rect := wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: d.px(760)}
		d.hits.reset()
		d.paintExplorerV4(surface.dc, rect, s)
		flushIconGDI.Call()
		if len(d.hits.regions) == 0 {
			t.Fatalf("dpi=%d no hits", dpi)
		}
		tab := d.v4TabRect(rect, 2)
		if tab.Right > rect.Right || tab.Bottom > rect.Bottom {
			t.Fatalf("dpi=%d tab out of panel: %+v", dpi, tab)
		}
		surface.release()
	}
	_ = core.EnvTesting
}

// TestV4ExpandableRowTogglesOnClickAndDoubleClick 目录行单击/双击都展开折叠，不弹详情。
func TestV4ExpandableRowTogglesOnClickAndDoubleClick(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	e := &s.explorer
	dbID := e.nodes[explorerRootID("pg1")].children[0]
	db := e.nodes[dbID]
	db.open = false
	// 单一入口：v4 行主体注册为 explorer-node（单击展开/折叠 + 选中）。
	if got := d.explorerHit(s, "explorer-node", dbID); got.kind != "explorer-node" || got.n != s.id {
		t.Fatalf("hit=%+v", got)
	}
	db.request.Kind = "" // 目录节点：避免测试中触发真实加载
	db.loaded = true
	d.toggleExplorerNode(s, db)
	if !db.open {
		t.Fatal("单击未展开目录节点")
	}
	// 双击：目录只切换展开，不弹详情。
	d.explorerOpenNode(s, db)
	if db.open {
		t.Fatal("双击未折叠目录节点")
	}
	d.explorerOpenNode(s, db)
	if !db.open {
		t.Fatal("双击未再次展开")
	}
	if strings.Contains(d.app.toast, "对象详情") || d.popupKind != "" {
		t.Fatalf("目录双击弹出了详情: toast=%q popup=%q", d.app.toast, d.popupKind)
	}
	// 列节点：双击不再进入 MessageBox 详情路径（只重绘）。
	col := &explorerNode{id: "col-1", label: "id", entry: browse.ExplorerEntry{Kind: browse.ExplorerColumn, Name: "id"}}
	d.explorerOpenNode(s, col)
	if d.popup != 0 || d.popupKind != "" {
		t.Fatalf("列双击弹出了模态框")
	}
}

// TestV4CountPillHiddenWhenEmpty 未统计/为 0 时隐藏计数胶囊。
func TestV4CountPillHiddenWhenEmpty(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	e := &s.explorer
	dbID := e.nodes[explorerRootID("pg1")].children[0]
	e.nodes[dbID].total = 0
	e.nodes[dbID].loaded = true
	rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(268), Bottom: d.px(760)}
	rows := d.v4BuildRows(s, d.v4VisibleContent(rect, s))
	for _, r := range rows {
		if r.nodeID == dbID && r.hasCount {
			t.Fatalf("空计数仍显示胶囊")
		}
	}
}

// TestV5TableHeadGradient 表头渐变两端色（浅/深）。
func TestV5TableHeadGradient(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	if from, to := d.wsTableHeadColors(); from != 0xFAFBFD || to != 0xF8F9FB {
		t.Fatalf("light head=%06X/%06X", from, to)
	}
	d.app.theme = newTheme(true)
	if from, to := d.wsTableHeadColors(); from != 0x1B212A || to != 0x181E26 {
		t.Fatalf("dark head=%06X/%06X", from, to)
	}
}

func TestSQLNewConnectionIgnoresAssetCategory(t *testing.T) {
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app = newWorkbenchState()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(box(0, 0, 1200, 760))
	surface, _, ok := newIconBitmap(0, 760)
	if !ok {
		t.Fatal("sidebar bitmap")
	}
	defer surface.release()
	for _, v4 := range []bool{false, true} {
		d.explorerV4 = v4
		d.hits.reset()
		d.paintSidebar(surface.dc, d.layout)
		var add action
		for _, r := range d.hits.regions {
			switch r.action.kind {
			case "asset-new":
				t.Fatal("SQL sidebar opens general asset menu")
			case "sql-new-connection":
				add = r.action
			}
		}
		if add.kind == "" {
			t.Fatalf("missing SQL add action, v4=%v", v4)
		}
		for _, kind := range []string{"all", "api", "ssh", "sql"} {
			d.app.inventory.kind = kind
			d.conn = nil
			d.dispatch(add)
			if d.conn == nil || d.conn.title != connDialogDefaultTitle() || d.explorerMenu.open || d.app.inventory.kind != kind {
				t.Fatalf("SQL add did not open database dialog independently: v4=%v category=%s", v4, kind)
			}
		}
	}
}
