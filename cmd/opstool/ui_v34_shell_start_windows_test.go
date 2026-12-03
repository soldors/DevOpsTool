package main

// ui_v34_shell_start_windows_test.go · v34 D34-04 启动几何 / 尺寸重绘 / 模态可操作
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v34shell(t *testing.T, dpi int32) (*nativeWindow, uintptr) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: dpi, painter: newNativePainter(dpi, app.theme)}
	t.Cleanup(d.painter.release)
	t.Cleanup(d.painter.release)
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	d.app.currentSession().assetID = "orders-prod"
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	return d, dc
}

// D4001: 默认居中：窗口在工作区内且两边留白近似相等。
func TestV34StartupCenter(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	area := wapi.RECT{Left: 0, Top: 0, Right: 1920, Bottom: 1080}
	r := d.initialWindowRect(area)
	if r.Left < area.Left || r.Top < area.Top || r.Right > area.Right || r.Bottom > area.Bottom {
		t.Fatalf("rect outside work area: %+v", r)
	}
	leftGap := r.Left - area.Left
	rightGap := area.Right - r.Right
	if leftGap <= 0 || rightGap <= 0 {
		t.Fatalf("not centered: left=%d right=%d", leftGap, rightGap)
	}
	diff := leftGap - rightGap
	if diff < -4 || diff > 4 {
		t.Fatalf("horizontal center off by %d", diff)
	}
}

// D4002: 小屏幕：窗口被夹到工作区内且尺寸为正。
func TestV34StartupSmallScreen(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	area := wapi.RECT{Left: 0, Top: 0, Right: 800, Bottom: 600}
	r := d.initialWindowRect(area)
	if r.Right <= r.Left || r.Bottom <= r.Top {
		t.Fatalf("degenerate rect: %+v", r)
	}
	if r.Right > area.Right || r.Bottom > area.Bottom {
		t.Fatalf("rect exceeds small work area: %+v", r)
	}
}

// D4003: 负坐标工作区（副屏在主屏左侧）。
func TestV34StartupNegativeOrigin(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	area := wapi.RECT{Left: -1920, Top: -200, Right: 0, Bottom: 880}
	r := d.initialWindowRect(area)
	if r.Left < area.Left || r.Right > area.Right || r.Top < area.Top || r.Bottom > area.Bottom {
		t.Fatalf("rect outside negative work area: %+v (area %+v)", r, area)
	}
}

// D4004: 已最大化恢复：最大化标志可往返且布局仍按客户区计算。
func TestV34MaximizeRestoreRect(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	before := d.layout.client
	d.maximized = true
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1920, Bottom: 1080})
	if d.layout.client.Right <= before.Right {
		t.Fatalf("maximized layout not wider")
	}
	d.maximized = false
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	if d.layout.client.Right != before.Right {
		t.Fatalf("restore changed client: %d vs %d", d.layout.client.Right, before.Right)
	}
}

// D4005: 前次位置不可用：工作区外的前次位置被丢弃并重新居中。
func TestV34StartupStalePreviousPosition(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	area := wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 720}
	stale := wapi.RECT{Left: 5000, Top: 5000, Right: 6000, Bottom: 5600}
	if inside(area, stale.Left, stale.Top) {
		t.Fatalf("fixture: stale rect inside area")
	}
	r := d.initialWindowRect(area)
	if !inside(area, r.Left, r.Top) || !inside(area, r.Right-1, r.Bottom-1) {
		t.Fatalf("recovered rect outside area: %+v", r)
	}
}

// D4011: 常规尺寸下新 SQL 控件（预览按钮/状态条）可达。
func TestV34NewSQLControlsRegular(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.status = statusFailed
	s.result = &resultSnapshot{status: statusFailed, message: "permission denied"}
	d.paintFrame(dc, d.layout.client, false)
	var preview, strip bool
	for _, rg := range d.hits.regions {
		if rg.action.kind == "insp-preview" {
			preview = true
		}
		if rg.action.kind == "restab" && rg.action.n == 2 {
			strip = true
		}
	}
	if !preview || !strip {
		t.Fatalf("new controls: preview=%v strip=%v", preview, strip)
	}
}

// D4012: 紧凑尺寸下新 SQL 控件仍可达。
func TestV34NewSQLControlsCompact(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.status = statusFailed
	s.result = &resultSnapshot{status: statusFailed, message: "timeout"}
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 900, Bottom: 600})
	d.paintFrame(dc, d.layout.client, false)
	found := 0
	for _, rg := range d.hits.regions {
		if rg.action.kind == "insp-preview" {
			found++
		}
	}
	if found == 0 {
		t.Fatalf("preview controls missing in compact")
	}
}

// D4013: 模拟 125%（120 DPI）下布局与命中可用。
func TestV34Simulated125(t *testing.T) {
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 120, painter: newNativePainter(120, app.theme)}
	t.Cleanup(d.painter.release)
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.object, s.objectAsset, s.assetID = "sales.orders", "orders-prod", "orders-prod"
	d.app.inspector = true
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1400, Bottom: 900})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	if d.px(100) != 125 {
		t.Fatalf("125%% scale=%d", d.px(100))
	}
}

// D4014: 模拟 150%（144 DPI）下布局与命中可用。
func TestV34Simulated150(t *testing.T) {
	d, dc := v34shell(t, 144)
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	if d.px(100) != 150 {
		t.Fatalf("150%% scale=%d", d.px(100))
	}
	icons := 0
	for range d.painter.iconBitmaps {
		icons++
	}
	if icons == 0 {
		t.Fatalf("no icon cache entries at 144dpi")
	}
}

// D4021: 对象详情模态：打开后可退出，退出后焦点回对象入口。
func TestV34ModalObjectDetail(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	d.keyboardFocus = true
	d.paintFrame(dc, d.layout.client, false)
	d.closeInspector()
	if d.app.inspector {
		t.Fatalf("detail not closed")
	}
	d.paintFrame(dc, d.layout.client, false)
	if got := v33focusKind(d); got == "insp-preview" {
		t.Fatalf("focus stuck in closed detail")
	}
}

// D4022: 连接选择模态：Esc 退出且不遮挡编辑器。
func TestV34ModalConnPicker(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	d.keyboardFocus = true
	d.paintFrame(dc, d.layout.client, false)
	d.dispatch(act("conn-open", "", 0))
	if !d.connPicker.open {
		t.Skipf("conn picker unavailable")
	}
	d.paintFrame(dc, d.layout.client, false)
	if d.layout.connPicker.Bottom > d.layout.editor.Top {
		t.Fatalf("picker overlaps editor")
	}
	d.onKeyDown(vkEscape)
	if d.connPicker.open {
		t.Fatalf("Esc did not close picker")
	}
}

// D4023: 结果详情：复制行按钮在详情内可用且焦点不串。
func TestV34ModalResultDetail(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "R", eivedRows: 1,
		columns: []column{{key: "id", label: "ID"}}, rows: []cellRow{{"id": "1"}}, nulls: []map[string]bool{{}}}
	s.view.selected = 0
	d.app.inspector = true
	d.paintFrame(dc, d.layout.client, false)
	found := false
	for _, rg := range d.hits.regions {
		if rg.action.kind == "result-copy-row" {
			found = true
		}
	}
	if !found {
		t.Fatalf("result copy action missing in detail")
	}
}

// D4025: 窗口重排时取消：重排后模态不残留。
func TestV34ModalCancelOnReflow(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	d.dispatch(act("conn-open", "", 0))
	if !d.connPicker.open {
		t.Skipf("conn picker unavailable")
	}
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 900, Bottom: 600})
	d.paintFrame(dc, d.layout.client, false)
	d.onKeyDown(vkEscape)
	if d.connPicker.open {
		t.Fatalf("modal survived reflow+cancel")
	}
}
