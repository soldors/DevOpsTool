package main

// ui_v33_sql_catalog_windows_test.go · v33 D33-02 目录身份（D3651–D3655）
import (
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func v33catSession(t *testing.T) (*nativeWindow, *session) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme), hwnd: 0}
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.browse = "orders-prod"
	s.catalog = liveCatalogState{}
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindRelations, Database: "db", Schema: "public"}
	s.catalog.result = &browse.BrowseResult{Kind: browse.KindRelations,
		Relations: []core.RelationInfo{{Name: "orders"}, {Name: "orders_view"}}}
	return d, s
}

func v33catItem(s *session, name string) action {
	a := act("catalog-item", s.browse, 0)
	a.a, a.b = s.browse, name
	a.catalog = s.catalogRowScope()
	return a
}

// D3651: 同名表与视图按当前层集合与 scope 解析，旧动作被拒绝。
func TestV33CatalogSameNameTableAndView(t *testing.T) {
	d, s := v33catSession(t)
	// 表：orders
	d.catalogAction(s, v33catItem(s, "orders"))
	if s.object != "orders" || s.objectAsset != "orders-prod" {
		t.Fatalf("table not opened: object=%q asset=%q", s.object, s.objectAsset)
	}
	if d.app.inspector {
		t.Fatalf("SQL 右侧详情抽屉已移除，不应再置 app.inspector")
	}
	// 模拟层推进到 columns（真实路径由 loadLiveCatalog 异步写入）：旧的同层动作必须被拒绝
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindColumns, Database: "db", Schema: "public", Relation: "orders"}
	s.catalog.result = &browse.BrowseResult{Kind: browse.KindColumns}
	before := s.object
	d.catalogAction(s, v33catItem(s, "orders_view"))
	if s.object != before {
		t.Fatalf("stale same-name action applied: %q", s.object)
	}
}

// D3652: 同名跨 schema 用 scope 区分（db/schema 不匹配即拒绝）。
func TestV33CatalogSameNameAcrossSchema(t *testing.T) {
	d, s := v33catSession(t)
	// 动作来自 public 层
	a := v33catItem(s, "orders")
	// 当前层换成 other schema（同名对象）
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindRelations, Database: "db", Schema: "other"}
	s.catalog.result = &browse.BrowseResult{Kind: browse.KindRelations,
		Relations: []core.RelationInfo{{Name: "orders"}}}
	d.catalogAction(s, a)
	if s.object != "" {
		t.Fatalf("cross-schema stale action applied: %q", s.object)
	}
	// 用当前 scope 重建动作后可打开
	d.catalogAction(s, v33catItem(s, "orders"))
	if s.object != "orders" {
		t.Fatalf("current-scope action rejected: %q", s.object)
	}
}

// D3653: 旧页点击（对象已不在当前集合）被拒绝。
func TestV33CatalogOldPageClick(t *testing.T) {
	d, s := v33catSession(t)
	a := v33catItem(s, "orders")
	// 翻页后当前集合不含该对象
	s.catalog.result = &browse.BrowseResult{Kind: browse.KindRelations,
		Relations: []core.RelationInfo{{Name: "invoices"}, {Name: "payments"}}}
	d.catalogAction(s, a)
	if s.object != "" {
		t.Fatalf("old-page action applied: %q", s.object)
	}
}

// D3654: 父层刷新回到上一层（parents 弹出、kind 回退）。
func TestV33CatalogParentRefresh(t *testing.T) {
	d, s := v33catSession(t)
	s.catalog.parents = []browse.BrowseRequest{
		{Kind: browse.KindDatabases},
		{Kind: browse.KindSchemas, Database: "db"},
	}
	d.catalogAction(s, act("catalog-up", "", 0))
	if len(s.catalog.parents) != 1 {
		t.Fatalf("parents=%d want 1", len(s.catalog.parents))
	}
	// 再上一层：parents 清空
	d.catalogAction(s, act("catalog-up", "", 0))
	if len(s.catalog.parents) != 0 {
		t.Fatalf("parents=%d want 0", len(s.catalog.parents))
	}
	// 读取中：父层刷新被拒绝（parents 不再变化）
	s.catalog.id = "busy"
	s.catalog.parents = []browse.BrowseRequest{{Kind: browse.KindDatabases}}
	d.catalogAction(s, act("catalog-up", "", 0))
	if len(s.catalog.parents) != 1 {
		t.Fatalf("busy parent refresh mutated parents: %d", len(s.catalog.parents))
	}
}

// D3655: 失败后重试入口在当前层可用；读取中（id 非空）时拒绝重试。
func TestV33CatalogRetryEntry(t *testing.T) {
	d, s := v33catSession(t)
	s.catalog.result = nil
	s.catalog.message = "目录读取失败：连接被拒绝"
	reqBefore := s.catalog.req
	d.catalogAction(s, act("catalog-retry", "", 0))
	if s.catalog.req != reqBefore {
		t.Fatalf("retry changed request identity")
	}
	// 读取中：重试应被拒绝（不改变状态）
	s.catalog.id = "busy"
	s.catalog.parents = []browse.BrowseRequest{{Kind: browse.KindDatabases}}
	d.catalogAction(s, act("catalog-retry", "", 0))
	if len(s.catalog.parents) != 1 {
		t.Fatalf("busy retry mutated parents: %d", len(s.catalog.parents))
	}
}
