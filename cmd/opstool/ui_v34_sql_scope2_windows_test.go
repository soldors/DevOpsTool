package main

// ui_v34_sql_scope2_windows_test.go · v34 D34-01 执行目标不变（D3866–D3870）
import (
	"strings"
	"testing"

	"opstool/internal/core"
)

// D3866: 浏览资产与绑定资产不同时，预览/插入不变更绑定。
func TestV34PreviewKeepsBinding(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.browse = "inventory-staging"
	s.catalog.req.Database = "shop"
	s.catalog.columns = []core.ColumnInfo{{Name: "id", TypeName: "bigint", Position: 1}}
	before := s.assetID
	_ = v34PreviewSQL(v34ObjectMetaFor(d))
	_, _, _ = d.v34InsertPreview(false)
	if s.assetID != before {
		t.Fatalf("binding changed: %q", s.assetID)
	}
	if s.browse != "inventory-staging" {
		t.Fatalf("browse changed: %q", s.browse)
	}
}

// D3867: schema 与库前缀只影响预览文本，不影响执行目标。
func TestV34PreviewSchemaPrefix(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.catalog.req.Database = "shop"
	s.catalog.req.Schema = "sales"
	meta := v34ObjectMetaFor(d)
	if meta.Qualified != "shop.sales.orders" {
		t.Fatalf("qualified=%q", meta.Qualified)
	}
	if s.assetID != "orders-prod" || s.catalog.req.Database != "shop" {
		t.Fatalf("scope mutated")
	}
}

// D3868: 旧标签（非活动会话）的详情预览不影响活动会话。
func TestV34PreviewOldTab(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	a := d.app.currentSession()
	old := &session{id: 9912, name: "OLD", assetID: "inventory-staging", view: defaultView()}
	old.object, old.objectAsset = "sales.orders", "orders-prod"
	d.app.sessions = append([]*session{old}, d.app.sessions...)
	d.app.active = 1
	beforeID := a.assetID
	_ = v34PreviewSQL(v34ObjectMetaFor(d))
	if a.assetID != beforeID {
		t.Fatalf("active session touched")
	}
	d.app.active = 0
	if got := v34ObjectMetaFor(d).Object; got != "sales.orders" {
		t.Fatalf("old tab object=%q", got)
	}
}

// D3869: 运行中查看预览不改运行态与 RunID。
func TestV34PreviewDuringRun(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.status = statusRunning
	s.runID = "run-keep"
	d.app.runningSession = s.id
	s.catalog.columns = nil
	if sqlText := v34PreviewSQL(v34ObjectMetaFor(d)); sqlText == "" {
		t.Fatalf("preview unavailable during run")
	}
	if s.status != statusRunning || s.runID != "run-keep" || d.app.runningSession != s.id {
		t.Fatalf("run state changed by preview")
	}
}

// D3870: 只读与生产徽标下预览仍可用且不改权限语义。
func TestV34PreviewReadonlyProd(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "analytics-prod")
	defer freeDC(0, dc)
	for i := range d.app.assets {
		if d.app.assets[i].id == "analytics-prod" {
			d.app.assets[i].readOnly = true
			d.app.assets[i].env = envProd
		}
	}
	s := d.app.currentSession()
	meta := v34ObjectMetaFor(d)
	if v34PreviewSQL(meta) == "" {
		t.Fatalf("preview unavailable on readonly prod")
	}
	if s.assetID != "analytics-prod" {
		t.Fatalf("binding changed")
	}
	// 预览语句为只读 SELECT，不含写操作
	if sql := v34PreviewSQL(meta); sql != "" && (strings.Contains(strings.ToLower(sql), "insert") || strings.Contains(strings.ToLower(sql), "update ") || strings.Contains(strings.ToLower(sql), "delete ")) {
		t.Fatalf("preview contains write op: %q", sql)
	}
}



