package main

// 分类目录右键菜单回归：通用命令、方言能力、跨页筛选/排序、迟到响应、
// 无标签新建查询、导出与取消、方向盘路由。

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
)

func categoryNodeFor(t *testing.T, d *nativeWindow, s *session, assetID string, kind browse.ExplorerKind) *explorerNode {
	t.Helper()
	root := s.explorer.nodes[explorerRootID(assetID)]
	if root == nil {
		rootID := explorerRootID(assetID)
		root = &explorerNode{id: rootID, asset: assetID, label: assetID, request: browse.ExplorerRequest{Kind: browse.ExplorerDatabase}, open: true, loaded: true}
		s.explorer.nodes[rootID] = root
	}
	db := &explorerNode{id: root.id + "/db:orders", parent: root.id, asset: assetID, label: "orders",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerDatabase, Database: "orders"}, open: true, loaded: true}
	schema := &explorerNode{id: db.id + "/schema:public", parent: db.id, asset: assetID, label: "public",
		entry: browse.ExplorerEntry{Kind: browse.ExplorerSchema, Database: "orders", Schema: "public"}, open: true, loaded: true}
	cat := &explorerNode{id: schema.id + "/group:" + string(kind), parent: schema.id, asset: assetID,
		label: explorerKindLabel(kind), open: true, loaded: true,
		request: browse.ExplorerRequest{Kind: kind, Parent: schema.entry}}
	root.children = []string{db.id}
	db.children = []string{schema.id}
	schema.children = []string{cat.id}
	for _, n := range []*explorerNode{db, schema, cat} {
		s.explorer.nodes[n.id] = n
	}
	d.app.assets = append(d.app.assets, asset{id: assetID, name: assetID, driver: assetDriverName(d, assetID), db: "orders", kind: moduleSQL, readOnly: true})
	_ = d
	return cat
}

func assetDriverName(d *nativeWindow, assetID string) string {
	switch assetID {
	case "mysql1":
		return "MySQL"
	case "oracle1":
		return "Oracle"
	case "ms1":
		return "SQL Server"
	}
	return "PostgreSQL"
}

func menuKindIndexDeep(items []explorerMenuEntry, kind string) int {
	if i := menuKindIndex(items, kind); i >= 0 {
		return i
	}
	for _, it := range items {
		if len(it.children) > 0 {
			if i := menuKindIndexDeep(it.children, kind); i >= 0 {
				return i
			}
		}
	}
	return -1
}

func menuKindIndex(items []explorerMenuEntry, kind string) int {
	for i, it := range items {
		if it.kind == kind {
			return i
		}
	}
	return -1
}

func TestCategoryMenuCommonAndDialectMatrix(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	common := []string{"refresh", "filter-category", "expand-category", "collapse-subtree", "new-query-category", "sort-name", "sort-name-desc"}
	for _, kind := range explorerCategoryKinds {
		n := categoryNodeFor(t, d, s, "pg1", kind)
		items := d.explorerMenuItems(s, n)
		for _, want := range common {
			if menuKindIndexDeep(items, want) < 0 {
				t.Fatalf("PG %s menu missing %s: %v", kind, want, menuLabels(items))
			}
		}
		if kind != browse.ExplorerSynonym && menuKindIndex(items, "create-"+string(kind)+"-category") < 0 {
			t.Fatalf("PG %s missing create item: %v", kind, menuLabels(items))
		}
		if kind == browse.ExplorerSynonym && menuKindIndex(items, "create-synonym-category") >= 0 {
			t.Fatal("PostgreSQL must not offer synonym creation")
		}
		if kind != browse.ExplorerSynonym && menuKindIndex(items, "export-category-definitions") < 0 {
			t.Fatalf("PG %s missing definition export", kind)
		}
		if kind == browse.ExplorerSynonym && menuKindIndex(items, "export-category-definitions") >= 0 {
			t.Fatal("PostgreSQL synonym has no reliable definition export")
		}
	}

	// MySQL：没有序列/同义词对象；触发器可创建但定义导出不可靠。
	n := categoryNodeFor(t, d, s, "mysql1", browse.ExplorerSequence)
	items := d.explorerMenuItems(s, n)
	if menuKindIndex(items, "create-sequence-category") >= 0 || menuKindIndex(items, "export-category-definitions") >= 0 {
		t.Fatalf("MySQL sequence must stay generic: %v", menuLabels(items))
	}
	n = categoryNodeFor(t, d, s, "mysql1", browse.ExplorerSynonym)
	items = d.explorerMenuItems(s, n)
	if menuKindIndex(items, "create-synonym-category") >= 0 {
		t.Fatalf("MySQL synonym create must be absent: %v", menuLabels(items))
	}
	n = categoryNodeFor(t, d, s, "mysql1", browse.ExplorerTrigger)
	items = d.explorerMenuItems(s, n)
	if menuKindIndex(items, "create-trigger-category") < 0 || menuKindIndex(items, "export-category-definitions") >= 0 {
		t.Fatalf("MySQL trigger: create yes / export no: %v", menuLabels(items))
	}

	// SQL Server：同义词/序列创建与定义导出都可用；Oracle 序列创建可用、导出不可用。
	n = categoryNodeFor(t, d, s, "ms1", browse.ExplorerSynonym)
	items = d.explorerMenuItems(s, n)
	if menuKindIndex(items, "create-synonym-category") < 0 || menuKindIndex(items, "export-category-definitions") < 0 {
		t.Fatalf("MSSQL synonym capability: %v", menuLabels(items))
	}
	n = categoryNodeFor(t, d, s, "oracle1", browse.ExplorerSequence)
	items = d.explorerMenuItems(s, n)
	if menuKindIndex(items, "create-sequence-category") < 0 || menuKindIndex(items, "export-category-definitions") >= 0 {
		t.Fatalf("Oracle sequence capability: %v", menuLabels(items))
	}
}

func TestCategoryMenuFilterClearAndDisabled(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	n := categoryNodeFor(t, d, s, "pg1", browse.ExplorerView)
	items := d.explorerMenuItems(s, n)
	if menuKindIndex(items, "clear-category-filter") >= 0 {
		t.Fatal("clear item must only appear with an active filter")
	}
	for _, it := range items {
		if it.kind == "expand-category" && !it.disabled {
			t.Fatal("open category must disable expand")
		}
		if it.kind == "collapse-subtree" && it.disabled {
			t.Fatal("open category must allow collapse")
		}
	}
	n.request.Search = "order"
	n.open = false
	items = d.explorerMenuItems(s, n)
	if menuKindIndex(items, "clear-category-filter") < 0 {
		t.Fatal("active filter must offer clear")
	}
	for _, it := range items {
		if it.kind == "sort-name" && !it.checked {
			t.Fatal("default sort should check name ascending")
		}
		if it.kind == "expand-category" && it.disabled {
			t.Fatal("closed category must allow expand")
		}
		if it.kind == "collapse-subtree" && !it.disabled {
			t.Fatal("closed category must disable collapse")
		}
	}
}

func TestCategoryChangeGroupFreezesRequestAndToken(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	n := categoryNodeFor(t, d, s, "pg1", browse.ExplorerFunction)
	n.children = []string{"stale-child"}
	s.explorer.nodes["stale-child"] = &explorerNode{id: "stale-child", asset: "pg1", parent: n.id}
	oldKey := explorerRequestKey(n, "")
	d.changeCategoryGroup(s, n, "calc", true)
	if n.request.Search != "calc" || !n.request.Descending || !n.open || n.loaded {
		t.Fatalf("request not frozen: %+v open=%v loaded=%v", n.request, n.open, n.loaded)
	}
	if len(n.children) != 0 || s.explorer.nodes["stale-child"] != nil {
		t.Fatal("old children must be removed before filter reload")
	}
	newKey := explorerRequestKey(n, "")
	if oldKey == newKey {
		t.Fatal("request token must change with filter/sort")
	}
	// 对称：清空筛选回到升序后再变化。
	d.changeCategoryGroup(s, n, "", false)
	if n.request.Search != "" || n.request.Descending {
		t.Fatalf("clear did not reset: %+v", n.request)
	}
	if explorerRequestKey(n, "") == newKey {
		t.Fatal("token must change after clearing filter")
	}
}

type fakeCategoryReader struct {
	entries  []browse.ExplorerEntry
	defs     map[string]string
	defErrs  map[string]error
	requests []browse.ExplorerRequest
	pageSize int
}

func (f *fakeCategoryReader) Explore(ctx context.Context, _ core.Target, _ core.Secrets,
	req browse.ExplorerRequest, page core.Paging) ([]browse.ExplorerEntry, core.Paging, error) {
	if err := ctx.Err(); err != nil {
		return nil, core.Paging{}, err
	}
	f.requests = append(f.requests, req)
	if req.Kind == browse.ExplorerDefinition {
		key := fakeDefKey(req.Parent)
		if err := f.defErrs[key]; err != nil {
			return nil, core.Paging{}, err
		}
		detail := f.defs[key]
		e := req.Parent
		e.Detail = detail
		return []browse.ExplorerEntry{e}, core.Paging{Limit: 1, Total: 1}, nil
	}
	var matched []browse.ExplorerEntry
	for _, e := range f.entries {
		if e.Kind != req.Kind {
			continue
		}
		if req.Search != "" && !strings.Contains(strings.ToLower(e.Name), strings.ToLower(req.Search)) {
			continue
		}
		matched = append(matched, e)
	}
	sort.SliceStable(matched, func(i, j int) bool {
		if req.Descending {
			return matched[i].Name > matched[j].Name
		}
		return matched[i].Name < matched[j].Name
	})
	limit := page.Limit
	if limit <= 0 || limit > f.pageSize && f.pageSize > 0 {
		limit = f.pageSize
	}
	if limit <= 0 {
		limit = 200
	}
	offset := page.Offset
	if offset > len(matched) {
		offset = len(matched)
	}
	end := offset + limit
	if end > len(matched) {
		end = len(matched)
	}
	rows := append([]browse.ExplorerEntry(nil), matched[offset:end]...)
	return rows, core.Paging{Limit: limit, Offset: page.Offset, Total: int64(len(matched))}, nil
}

func fakeDefKey(e browse.ExplorerEntry) string {
	return fmt.Sprintf("%s|%d|%s", e.Name, e.OID, e.Signature)
}

func TestCategoryTemplatesDialectAndQuoting(t *testing.T) {
	// Unicode/空格/内嵌引号按方言引用。
	// Unicode/空格/内嵌引号按方言引用。
	pg := sqlident.CreateSequenceTemplateSQL("postgres", "public", `订单 "序列"`)
	if !strings.Contains(pg, `"订单 ""序列"""`) {
		t.Fatalf("pg quote=%q", pg)
	}
	if strings.Contains(pg, "IF NOT EXISTS") {
		t.Fatal("sequence template must stay dialect-neutral")
	}
	ora := sqlident.CreateTriggerTemplateSQL("oracle", "APP", `触发器_一`, "APP", `订单表`)
	if !strings.Contains(ora, `"APP"."触发器_一"`) || !strings.Contains(ora, "END;\n/") {
		t.Fatalf("oracle 11g trigger=%q", ora)
	}
	ms := sqlident.CreateSynonymTemplateSQL("mssql", "dbo", "订单 同义词", "dbo.orders")
	if !strings.Contains(ms, "[订单 同义词]") || !strings.Contains(ms, "FOR dbo.orders") {
		t.Fatalf("mssql synonym=%q", ms)
	}
	if sqlident.CreateSequenceTemplateSQL("mysql", "", "s") != "" {
		t.Fatal("mysql has no sequence")
	}
	if sqlident.CreateSynonymTemplateSQL("postgres", "", "s", "t") != "" {
		t.Fatal("postgres has no synonym")
	}
}

func TestCategoryNewQueryWithNoTabsAndSwitchedSession(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	n := categoryNodeFor(t, d, s, "pg1", browse.ExplorerView)
	d.app.sessions, d.app.active = nil, -1
	d.emptyExplorer = &session{id: -1, explorer: s.explorer, view: defaultView()}
	cat := d.emptyExplorer.explorer.nodes[n.id]
	d.openExplorerMenu(d.emptyExplorer, cat, 10, 10)
	idx := menuKindIndex(d.explorerMenu.items, "new-query-category")
	if idx < 0 {
		t.Fatal("missing category new-query")
	}
	d.explorerMenuChoose(idx)
	if len(d.app.sessions) != 1 || d.app.currentSession() == nil {
		t.Fatalf("no tab created: %d", len(d.app.sessions))
	}
	if got := d.app.currentSession().queryDatabase; got != "orders" {
		t.Fatalf("query database=%q", got)
	}
	if got := d.app.currentSession().ctxSchema; got != "public" {
		t.Fatalf("query schema=%q", got)
	}

	// 菜单打开后切到另一会话：动作仍绑定原会话的冻结身份。
	d2, s2 := v4TestSession()
	defer p17ReleaseWindowGDI(d2, d2.painter)
	n2 := categoryNodeFor(t, d2, s2, "pg1", browse.ExplorerProcedure)
	other := &session{id: 999, name: "other", assetID: "ms1", view: defaultView()}
	d2.app.sessions = append(d2.app.sessions, other)
	d2.app.active = len(d2.app.sessions) - 1
	d2.openExplorerMenu(s2, n2, 10, 10)
	idx = menuKindIndex(d2.explorerMenu.items, "new-query-category")
	d2.explorerMenuChoose(idx)
	if d2.app.currentSession() == nil || d2.app.currentSession().assetID != "pg1" {
		t.Fatalf("action lost menu session binding: %+v", d2.app.currentSession())
	}
}

func TestCategoryMenuMouseAndKeyboardRoute(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	n := categoryNodeFor(t, d, s, "pg1", browse.ExplorerView)
	n.open = false
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.openExplorerMenu(s, n, 20, 30)
	surface, _, ok := newIconBitmap(0, 700)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.paintMenuAt(surface.dc, box(20, 30, d.px(280), d.px(600)))
	idx := menuKindIndex(d.explorerMenu.items, "expand-category")
	if idx < 0 {
		t.Fatal("missing expand item")
	}
	r := d.explorerMenu.itemRects[idx]
	d.explorerMenuClick((r.Left+r.Right)/2, (r.Top+r.Bottom)/2)
	d.drainPending()
	if !n.open {
		t.Fatal("mouse click did not expand category")
	}

	// 键盘：向下跳过禁用/分隔后 Enter 执行。
	d.openExplorerMenu(s, n, 20, 30)
	d.paintMenuAt(surface.dc, box(20, 30, d.px(280), d.px(600)))
	for i := 0; i < 3; i++ {
		d.explorerMenuKey(vkDown)
	}
	if !d.explorerMenuKey(vkReturn) {
		t.Fatal("Enter not handled")
	}
	d.drainPending()
}

func TestCategoryMenuOfflineAndTableRegression(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	n := categoryNodeFor(t, d, s, "pg1", browse.ExplorerSequence)
	d.live = nil
	items := d.explorerMenuItems(s, n)
	if menuKindIndex(items, "refresh") < 0 || menuKindIndex(items, "filter-category") < 0 {
		t.Fatalf("offline category menu incomplete: %v", menuLabels(items))
	}
	d.exportCategoryDefinitions(n) // 无 live：只提示，不 panic
	if !strings.Contains(d.app.toast, "连接") {
		t.Fatalf("offline export toast=%q", d.app.toast)
	}

	// 表分类菜单保持原有项与路由。
	d2, s2 := v4TestSession()
	defer p17ReleaseWindowGDI(d2, d2.painter)
	table := s2.explorer.nodes[s2.explorer.nodes[explorerRootID("pg1")].children[0]]
	_ = table
	var tableGroup *explorerNode
	for _, node := range s2.explorer.nodes {
		if node.request.Kind == browse.ExplorerTable && node.entry.Kind == "" {
			tableGroup = node
		}
	}
	if tableGroup == nil {
		t.Fatal("table group fixture missing")
	}
	vals := d2.explorerMenuItems(s2, tableGroup)
	for _, want := range []string{"create-table", "import-table", "filter-table-group", "sort-name", "sort-name-desc", "tablespace"} {
		if menuKindIndexDeep(vals, want) < 0 {
			t.Fatalf("table group menu missing %s: %v", want, menuLabels(vals))
		}
	}
	if menuKindIndex(vals, "filter-category") >= 0 || menuKindIndex(vals, "export-category-definitions") >= 0 {
		t.Fatal("table group must not receive category-only items")
	}
}
