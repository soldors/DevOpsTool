package main

// ui_v17_sql_columndetail_windows_test.go · night-v17 D3: 列字段详情与对象归属。
//
// 参考 DevTools R01。驱动既有入口 onLiveBrowse（不改共享）：逐对象打开列详情，核对列类型/可空性/
// 对象全名；快速切表后**旧对象的迟到列响应(旧 columnID) 被丢弃**，不覆盖新对象的列与 object 绑定；
// 记录两次切换前后的对象 ID(object/objectAsset)。

import (
	"testing"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

func d3Session() *session {
	s := &session{id: 5, assetID: "orders-prod", browse: "orders-prod"}
	s.object = "sales.orders"
	s.objectAsset = "orders-prod"
	s.catalog.req = browse.BrowseRequest{Kind: browse.KindColumns, Database: "db", Schema: "sales", Relation: "sales.orders"}
	s.catalog.columnID = "colA"
	return s
}

func d3Cols(schema, table string) *browse.BrowseResult {
	return &browse.BrowseResult{Kind: browse.KindColumns, Columns: []core.ColumnInfo{
		{Schema: schema, Table: table, Name: "id", TypeName: "integer", Nullable: false, Position: 1},
		{Schema: schema, Table: table, Name: "total", TypeName: "numeric(12,2)", Nullable: true, Position: 2},
	}}
}

// 列类型/可空性/对象全名按协议字段核对。
func TestD3ColumnDetailFields(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	s := d3Session()
	d.app.sessions = []*session{s}
	d.onLiveBrowse(core.Event{ID: "colA", SessionID: core.SessionID("5"), State: string(core.BrowseReady), Payload: d3Cols("sales", "orders")})
	if len(s.catalog.columns) != 2 {
		t.Fatalf("columns=%d want 2", len(s.catalog.columns))
	}
	c := s.catalog.columns
	if c[0].Name != "id" || c[0].TypeName != "integer" || c[0].Nullable {
		t.Fatalf("col0 wrong: %+v", c[0])
	}
	if c[1].Name != "total" || c[1].TypeName != "numeric(12,2)" || !c[1].Nullable {
		t.Fatalf("col1 wrong: %+v", c[1])
	}
	if c[0].Schema != "sales" || c[0].Table != "orders" {
		t.Fatalf("object full name wrong: %s.%s", c[0].Schema, c[0].Table)
	}
}

// 快速切表：旧对象迟到列响应(旧 columnID)被丢弃，不覆盖新对象列与 object 绑定。
func TestD3LateColumnResponseDropped(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	s := d3Session()
	d.app.sessions = []*session{s}
	// 先填 A 的列。
	d.onLiveBrowse(core.Event{ID: "colA", SessionID: core.SessionID("5"), State: string(core.BrowseReady), Payload: d3Cols("sales", "orders")})

	// 切到对象 B（模拟 catalog-item on relations）：object 改为 B，columnID 改为 colB，清旧列。
	objBefore, assetBefore := s.object, s.objectAsset
	s.object, s.objectAsset = "sales.customers", "orders-prod"
	s.catalog.columnID = "colB"
	s.catalog.columns = nil
	_ = objBefore
	_ = assetBefore

	// 迟到：A 的旧 colA 响应到达 → 不匹配当前 colB → default:return 丢弃。
	d.onLiveBrowse(core.Event{ID: "colA", SessionID: core.SessionID("5"), State: string(core.BrowseReady), Payload: d3Cols("sales", "orders")})
	if s.catalog.columns != nil {
		t.Fatalf("late A response overwrote new object columns: %v", s.catalog.columns)
	}
	if s.object != "sales.customers" || s.objectAsset != "orders-prod" {
		t.Fatalf("object binding changed by late response: %s/%s", s.object, s.objectAsset)
	}
	// B 的正常响应才应用。
	d.onLiveBrowse(core.Event{ID: "colB", SessionID: core.SessionID("5"), State: string(core.BrowseReady), Payload: d3Cols("sales", "customers")})
	if len(s.catalog.columns) != 2 || s.catalog.columns[0].Table != "customers" {
		t.Fatalf("B columns not applied: %+v", s.catalog.columns)
	}
}

// 收起面板：columnID 清空后迟到响应走 default 丢弃，不复活已收起对象的列。
func TestD3CollapseDropsLate(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	s := d3Session()
	d.app.sessions = []*session{s}
	// 收起：清 columnID/columns。
	s.catalog.columnID, s.catalog.columns = "", nil
	d.onLiveBrowse(core.Event{ID: "colA", SessionID: core.SessionID("5"), State: string(core.BrowseReady), Payload: d3Cols("sales", "orders")})
	if s.catalog.columns != nil {
		t.Fatalf("late response revived columns after collapse")
	}
}
