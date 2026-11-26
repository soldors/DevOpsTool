package main

// ui_v34_sql_detail_windows_test.go · v34 D34-01 对象详情入口与列概览（D3851–D3855, D3856–D3860）
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/editor"
)

func v34detailWin(t *testing.T, object, assetID string) (*nativeWindow, uintptr) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme)}
	d.paintHover = &d.windowHover
	d.panes = map[int]*editor.Pane{}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = assetID
	s.browse = assetID
	s.object, s.objectAsset = object, assetID
	d.app.inspector = true
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	return d, dc
}

// D3851: 表对象详情的命中指向当前对象与资产。
func TestV34DetailHitTable(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	meta := v34ObjectMetaFor(d)
	if meta.Object != "sales.orders" || meta.AssetName == "" {
		t.Fatalf("meta=%+v", meta)
	}
	// 预览控件命中存在且布局在详情矩形内
	found := 0
	for _, rg := range d.hits.regions {
		if strings.HasPrefix(rg.action.kind, "insp-preview") {
			if rg.rect.Left < d.layout.inspector.Left || rg.rect.Right > d.layout.inspector.Right+1 {
				t.Fatalf("preview control outside inspector: %+v", rg.rect)
			}
			found++
		}
	}
	if found != len(v34PreviewKinds) {
		t.Fatalf("preview controls=%d want %d", found, len(v34PreviewKinds))
	}
}

// D3852: 视图对象同样按当前对象/资产解析。
func TestV34DetailHitView(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders_view", "orders-prod")
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	if got := d.inspectorTitle(); got != "对象详情" {
		t.Fatalf("title=%q", got)
	}
	if meta := v34ObjectMetaFor(d); meta.Object != "sales.orders_view" {
		t.Fatalf("object=%q", meta.Object)
	}
}

// D3853: 同名跨库时限定名带数据库前缀，且不串到他会话。
func TestV34DetailSameNameCrossDatabase(t *testing.T) {
	d, dc := v34detailWin(t, "public.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.catalog.req.Database = "shop"
	s.catalog.req.Schema = "public"
	meta := v34ObjectMetaFor(d)
	if meta.Qualified != "shop.public.orders" {
		t.Fatalf("qualified=%q", meta.Qualified)
	}
	// 另一会话同名对象互不影响
	s2 := &session{id: 9902, name: "B", assetID: "inventory-staging", view: defaultView()}
	s2.object, s2.objectAsset = "public.orders", "inventory-staging"
	s2.catalog.req.Database = "warehouse"
	d.app.sessions = append(d.app.sessions, s2)
	d.app.active = len(d.app.sessions) - 1
	if got := v34ObjectMetaFor(d).Qualified; got != "warehouse.public.orders" {
		t.Fatalf("session B qualified=%q", got)
	}
	d.app.active = 0
	if got := v34ObjectMetaFor(d).Qualified; got != "shop.public.orders" {
		t.Fatalf("session A qualified drifted=%q", got)
	}
}

// D3854: 列表重排（结果视图变化）后详情仍指向同一对象。
func TestV34DetailAfterReorder(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	before := v34ObjectMetaFor(d)
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "R", columns: []column{{key: "id", label: "ID"}}}
	s.result.rows = []cellRow{{"id": "1"}}
	s.result.nulls = []map[string]bool{{}}
	s.view.sortKey = "id"
	d.updateResultOrder(s, s.view)
	d.paintFrame(dc, d.layout.client, false)
	after := v34ObjectMetaFor(d)
	if after.Object != before.Object || after.Qualified != before.Qualified {
		t.Fatalf("detail drifted after reorder: %+v -> %+v", before, after)
	}
}

// D3855: 失效对象（目录已换层）不残留旧的列，且提示可读。
func TestV34DetailStaleObject(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.catalog.columns = nil
	s.catalog.columnMessage = "对象已失效：目录已刷新"
	meta := v34ObjectMetaFor(d)
	if meta.Capability == "" {
		t.Fatalf("capability hint missing")
	}
	d.paintFrame(dc, d.layout.client, false)
}

// D3856–D3860：列概览的序号/类型/可空与来源。
func TestV34ColumnOverview(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.catalog.columns = []core.ColumnInfo{
		{Name: "id", TypeName: "bigint", Nullable: false, Position: 1},
		{Name: "订单号", TypeName: "text", Nullable: true, Position: 2},
		{Name: "total_amount", TypeName: "numeric(18,2)", Nullable: true, Position: 3},
		{Name: "生成列", TypeName: "text", Nullable: true, Position: 4, Default: "''::text"},
	}
	meta := v34ObjectMetaFor(d)
	if len(meta.Columns) != 4 {
		t.Fatalf("columns=%d", len(meta.Columns))
	}
	if meta.Columns[0].Index != 1 || meta.Columns[0].Type != "bigint" || meta.Columns[0].Nullable {
		t.Fatalf("col0=%+v", meta.Columns[0])
	}
	if meta.Columns[1].Name != "订单号" || !meta.Columns[1].Nullable {
		t.Fatalf("cjk col=%+v", meta.Columns[1])
	}
	if meta.Columns[2].Type != "numeric(18,2)" {
		t.Fatalf("type=%q", meta.Columns[2].Type)
	}
	// 长字段名不丢
	long := strings.Repeat("very_long_column_", 8)
	s.catalog.columns = []core.ColumnInfo{{Name: long, TypeName: "text", Position: 1}}
	if got := v34ObjectMetaFor(d); got.Columns[0].Name != long {
		t.Fatalf("long name lost")
	}
}

// 空元数据：无列时给出能力不可用回退，预览仍可生成 SELECT *。
func TestV34EmptyColumnMetadata(t *testing.T) {
	d, dc := v34detailWin(t, "custom.unknown_table", "orders-prod")
	defer freeDC(0, dc)
	meta := v34ObjectMetaFor(d)
	if len(meta.Columns) != 0 {
		t.Fatalf("unexpected columns")
	}
	if meta.Capability == "" {
		t.Fatalf("no capability hint")
	}
	sqlText := v34PreviewSQL(meta)
	if !strings.Contains(sqlText, "SELECT *") || !strings.Contains(sqlText, "LIMIT 100") {
		t.Fatalf("preview=%q", sqlText)
	}
}


