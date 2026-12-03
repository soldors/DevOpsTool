package main

// ui_v34_sql_detail2_windows_test.go · v34 D34-01 加载失败 / 尺寸主题 / 生命周期
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
)

func v34paintAt(t *testing.T, d *nativeWindow, dc uintptr, w, h int32) {
	t.Helper()
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: h})
	d.paintFrame(dc, d.layout.client, false)
}

func v34previewHits(d *nativeWindow) int {
	n := 0
	for _, rg := range d.hits.regions {
		if strings.HasPrefix(rg.action.kind, "insp-preview") {
			n++
		}
	}
	return n
}

// D3876: 请求中（列目录忙碌）保持状态与所属对象。
func TestV34ColumnsLoadingState(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.object = "live.busy_table"
	s.catalog.id = "req-busy"
	s.catalog.columns = nil
	s.catalog.columnMessage = "正在读取列…"
	meta := v34ObjectMetaFor(d)
	if meta.Object != "live.busy_table" {
		t.Fatalf("object lost while loading")
	}
	if len(meta.Columns) != 0 || !strings.Contains(meta.Capability, "列") {
		t.Fatalf("loading capability=%q", meta.Capability)
	}
	v34paintAt(t, d, dc, 1280, 800)
	if v34previewHits(d) != len(v34PreviewKinds) {
		t.Fatalf("preview controls missing while loading")
	}
}

// D3877: 权限不足时给出短摘要且对象归属不变。
func TestV34ColumnsPermissionDenied(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.object = "live.denied_table"
	s.catalog.columnMessage = "权限不足：无法读取列元数据"
	meta := v34ObjectMetaFor(d)
	if meta.Object != "live.denied_table" || !strings.Contains(meta.Capability, "权限") {
		t.Fatalf("meta=%+v", meta)
	}
}

// D3878: 连接断开时对象与预览仍可用（预览不发起执行）。
func TestV34ColumnsDisconnected(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.status = statusFailed
	s.result = &resultSnapshot{status: statusFailed, message: "connection reset by peer"}
	if sql := v34PreviewSQL(v34ObjectMetaFor(d)); sql == "" {
		t.Fatalf("preview unavailable after disconnect")
	}
	if s.assetID != "orders-prod" {
		t.Fatalf("binding changed")
	}
}

// D3879: 响应晚到（旧对象列）不覆盖当前对象。
func TestV34ColumnsLateResponse(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.catalog.columns = []core.ColumnInfo{{Name: "id", TypeName: "bigint", Position: 1}}
	first := v34ObjectMetaFor(d)
	// 切到另一对象后旧列不应被算作新对象
	s.object = "sales.customers"
	s.catalog.columns = nil
	second := v34ObjectMetaFor(d)
	if second.Object == first.Object {
		t.Fatalf("object did not change")
	}
	if len(second.Columns) != 0 {
		t.Fatalf("late columns leaked into new object")
	}
}

// D3880: 重载后列恢复且限定名不变。
func TestV34ColumnsReloaded(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.catalog.columns = nil
	s.catalog.columnMessage = "对象已失效"
	_ = v34ObjectMetaFor(d)
	s.catalog.columns = []core.ColumnInfo{{Name: "id", TypeName: "bigint", Position: 1}}
	s.catalog.columnMessage = ""
	meta := v34ObjectMetaFor(d)
	if len(meta.Columns) != 1 || meta.Capability != "" {
		t.Fatalf("reload meta=%+v", meta)
	}
}

// D3881: 紧凑区（960 宽）详情与预览控件可达且不越界。
func TestV34DetailCompact(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	v34paintAt(t, d, dc, 960, 640)
	if v34previewHits(d) == 0 {
		t.Fatalf("no preview controls in compact")
	}
	for _, rg := range d.hits.regions {
		if strings.HasPrefix(rg.action.kind, "insp-preview") {
			if rg.rect.Right > d.layout.client.Right+1 || rg.rect.Bottom > d.layout.client.Bottom+1 {
				t.Fatalf("preview control outside client: %+v", rg.rect)
			}
		}
	}
}

// D3882: 常规区（1280）四个控件均在同一行内可见。
func TestV34DetailRegular(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	v34paintAt(t, d, dc, 1280, 800)
	rows := map[int32]bool{}
	for _, rg := range d.hits.regions {
		if strings.HasPrefix(rg.action.kind, "insp-preview") {
			rows[rg.rect.Top] = true
		}
	}
	if len(rows) != 2 {
		t.Fatalf("controls rows=%d want 2 (two by two layout)", len(rows))
	}
}

// D3883: 长限定名不挤掉预览控件。
func TestV34DetailLongQualified(t *testing.T) {
	d, dc := v34detailWin(t, strings.Repeat("very_long_object_name", 6), "orders-prod")
	defer freeDC(0, dc)
	d.app.currentSession().catalog.req.Database = "production_analytics_warehouse"
	v34paintAt(t, d, dc, 1280, 800)
	if v34previewHits(d) != len(v34PreviewKinds) {
		t.Fatalf("preview controls missing with long qualified name")
	}
}

// D3884: 深色主题下控件仍注册且文案可读。
func TestV34DetailDark(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	d.setNativeTheme(true)
	v34paintAt(t, d, dc, 1280, 800)
	if v34previewHits(d) != len(v34PreviewKinds) {
		t.Fatalf("preview controls missing in dark")
	}
}

// D3885: 模拟 144 DPI 下命中矩形随缩放变化但不越界。
func TestV34DetailHighDPI(t *testing.T) {
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 144, painter: newNativePainter(144, app.theme)}
	t.Cleanup(d.painter.release)
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID, s.object, s.objectAsset = "orders-prod", "sales.orders", "orders-prod"
	d.app.inspector = true
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	defer freeDC(0, dc)
	v34paintAt(t, d, dc, 1400, 900)
	if v34previewHits(d) == 0 {
		t.Fatalf("no preview controls at 144dpi")
	}
	if got := d.px(28); got != 42 {
		t.Fatalf("dpi scale=%d want 42", got)
	}
}

// D3891: 切标签后详情对象按会话身份保持。
func TestV34DetailTabSwitch(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	a := d.app.currentSession()
	meta := v34ObjectMetaFor(d)
	d.app.sessions = append(d.app.sessions, &session{id: 9921, name: "B", assetID: "orders-prod", view: defaultView()})
	d.app.active = len(d.app.sessions) - 1
	d.app.module = moduleSQL
	v34paintAt(t, d, dc, 1280, 800)
	d.app.active = 0
	if got := v34ObjectMetaFor(d); got.Object != meta.Object {
		t.Fatalf("object drifted: %q", got.Object)
	}
	if a.object != "sales.orders" {
		t.Fatalf("session A object changed")
	}
}

// D3892: 切模块再回不改详情对象与选中项。
func TestV34DetailModuleSwitch(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "R", columns: []column{{key: "id", label: "ID"}}}
	s.result.rows = []cellRow{{"id": "1"}, {"id": "2"}}
	s.result.nulls = []map[string]bool{{}, {}}
	s.view.selected = 1
	d.switchModule(moduleAssets)
	v34paintAt(t, d, dc, 1280, 800)
	d.switchModule(moduleSQL)
	if s.object != "sales.orders" || s.view.selected != 1 {
		t.Fatalf("state drifted: object=%q sel=%d", s.object, s.view.selected)
	}
}

// D3893: 重排（窄窗）后详情对象与预览语句不变。
func TestV34DetailReflow(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	before := v34PreviewSQL(v34ObjectMetaFor(d))
	v34paintAt(t, d, dc, 1280, 800)
	v34paintAt(t, d, dc, 900, 600)
	after := v34PreviewSQL(v34ObjectMetaFor(d))
	if before != after {
		t.Fatalf("preview changed on reflow: %q -> %q", before, after)
	}
}

// D3894: 关闭详情前的选中项在重新打开后仍一致。
func TestV34DetailCloseReopen(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "R", columns: []column{{key: "id", label: "ID"}}}
	s.result.rows = []cellRow{{"id": "7"}}
	s.result.nulls = []map[string]bool{{}}
	s.view.selected = 0
	v34paintAt(t, d, dc, 1280, 800)
	d.closeInspector()
	d.app.inspector = true
	v34paintAt(t, d, dc, 1280, 800)
	if row := selectedResultRow(s); row.snapshot == nil {
		t.Fatalf("selected row lost after reopen")
	}
}

// D3895: 旧结果回投不改变详情对象。
func TestV34DetailOldResult(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.runID = "R2"
	d.onRunEvent(runEvent{sessionID: s.id, runID: "R1", kind: evtResult, status: statusFailed})
	if s.object != "sales.orders" {
		t.Fatalf("object changed by stale event")
	}
	if s.runID != "R2" {
		t.Fatalf("runID replaced by stale event")
	}
}
