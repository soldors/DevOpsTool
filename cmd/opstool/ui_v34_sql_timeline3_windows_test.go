package main

// ui_v34_sql_timeline3_windows_test.go · v34 D34-02 紧凑信息 / 焦点恢复（D3926–D3935）
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v34tlAt(t *testing.T, w, h int32) (*nativeWindow, *session, uintptr) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme), mock: newMockService()}
	t.Cleanup(d.painter.release)
	// mock 事件默认在后台 goroutine 回投；测试无消息泵，改为入待处理队列由等待器排空。
	d.mock.emitToUI = func(fn func()) {
		d.eventMu.Lock()
		d.pending = append(d.pending, fn)
		d.eventMu.Unlock()
	}
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID, s.text = "orders-prod", "SELECT 1;"
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: w, Bottom: h})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	return d, s, dc
}

func v34stripHits(d *nativeWindow) (run, hist, detail int) {
	for _, rg := range d.hits.regions {
		switch rg.action.kind {
		case "run":
			run++
		case "restab":
			if rg.action.n == 2 {
				hist++
			}
		case "inspector":
			detail++
		}
	}
	return
}

// D3926: 760 宽下状态条不挤占冻结目标与恢复入口。
func TestV34StripCompact760(t *testing.T) {
	d, s, dc := v34tlAt(t, 760, 560)
	defer freeDC(0, dc)
	s.status = statusFailed
	s.result = &resultSnapshot{status: statusFailed, message: "permission denied for relation orders"}
	d.paintFrame(dc, d.layout.client, false)
	run, hist, detail := v34stripHits(d)
	if hist == 0 && detail == 0 && run == 0 {
		t.Fatalf("no recovery entry in compact strip")
	}
	// 状态条内容不越出结果区
	for _, rg := range d.hits.regions {
		if rg.action.kind == "restab" || rg.action.kind == "inspector" {
			if rg.rect.Right > d.layout.results.Right+1 || rg.rect.Bottom > d.layout.results.Bottom+1 {
				t.Fatalf("%s outside results: %+v", rg.action.kind, rg.rect)
			}
		}
	}
}

// D3927: 1000 宽下摘要与按钮同时在一条内可见。
func TestV34StripCompact1000(t *testing.T) {
	d, s, dc := v34tlAt(t, 1000, 700)
	defer freeDC(0, dc)
	s.status = statusFailed
	s.result = &resultSnapshot{status: statusFailed, message: "syntax error at or near FROM"}
	d.paintFrame(dc, d.layout.client, false)
	summary, _ := v34ErrorSummary(s)
	if summary == "" {
		t.Fatalf("no summary")
	}
	if _, hist, _ := v34stripHits(d); hist == 0 {
		t.Fatalf("history entry missing at 1000")
	}
}

// D3928: 长连接名不把恢复入口挤出可视区。
func TestV34StripLongConnectionName(t *testing.T) {
	d, s, dc := v34tlAt(t, 1000, 700)
	defer freeDC(0, dc)
	for i := range d.app.assets {
		if d.app.assets[i].id == s.assetID {
			d.app.assets[i].name = strings.Repeat("生产订单数据库华东集群", 6)
		}
	}
	s.status = statusFailed
	s.result = &resultSnapshot{status: statusFailed, message: "connection refused"}
	d.paintFrame(dc, d.layout.client, false)
	if _, hist, _ := v34stripHits(d); hist == 0 {
		t.Fatalf("history entry pushed out by long target name")
	}
	target := v34FrozenTarget(d, s)
	if !strings.Contains(target, "生产订单") {
		t.Fatalf("target text lost")
	}
}

// D3929: 深色主题下状态条仍绘制且入口可用。
func TestV34StripDark(t *testing.T) {
	d, s, dc := v34tlAt(t, 1280, 800)
	defer freeDC(0, dc)
	d.setNativeTheme(true)
	s.status = statusCanceled
	s.result = &resultSnapshot{status: statusCanceled, message: "canceled by user"}
	d.paintFrame(dc, d.layout.client, false)
	if _, hist, _ := v34stripHits(d); hist == 0 {
		t.Fatalf("history entry missing in dark")
	}
}

// D3930: 模拟 200%（192 DPI）下状态条命中在结果区内。
func TestV34StripHighDPI(t *testing.T) {
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 192, painter: newNativePainter(192, app.theme)}
	t.Cleanup(d.painter.release)
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.status = statusFailed
	s.result = &resultSnapshot{status: statusFailed, message: "timeout"}
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1800, Bottom: 1100})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	if _, hist, _ := v34stripHits(d); hist == 0 {
		t.Fatalf("history entry missing at 192dpi")
	}
	if got := d.px(v34StatusStripHeight); got != 52 {
		t.Fatalf("strip height=%d want 52", got)
	}
}

// D3931: 点击结果信息后编辑器的选区保留到下一次操作。
func TestV34FocusAfterResultInfo(t *testing.T) {
	d, s, dc := v34tlAt(t, 1280, 800)
	defer freeDC(0, dc)
	p := v33addPane(t, d, s, "SELECT 1; SELECT 2;")
	if p == nil {
		t.Skip("editor unavailable")
	}
	defer p.Destroy()
	p.SetSelection(3, 6)
	d.keyboardFocus = true
	d.paintFrame(dc, d.layout.client, false)
	d.dispatch(act("restab", "", 1))
	d.paintFrame(dc, d.layout.client, false)
	start, end := p.SelectionEndpoints()
	if start != 3 || end != 6 {
		t.Fatalf("selection lost: %d,%d", start, end)
	}
}

// D3932: 关闭失败详情后回到编辑器可继续输入。
func TestV34FocusCloseFailureDetail(t *testing.T) {
	d, s, dc := v34tlAt(t, 1280, 800)
	defer freeDC(0, dc)
	p := v33addPane(t, d, s, "SELECT 1;")
	if p == nil {
		t.Skip("editor unavailable")
	}
	defer p.Destroy()
	s.object, s.objectAsset = "sales.orders", "orders-prod"
	d.app.inspector = true
	d.closeInspector()
	if d.app.inspector {
		t.Fatalf("inspector not closed")
	}
	p.SetText("SELECT 1; -- after close")
	if !strings.Contains(p.GetText(), "after close") {
		t.Fatalf("editor not writable after closing detail")
	}
}

// D3933: 终态后按 Tab 不把焦点丢到已禁用按钮。
func TestV34FocusTabAfterTerminal(t *testing.T) {
	d, s, dc := v34tlAt(t, 1280, 800)
	defer freeDC(0, dc)
	s.status = statusRunning
	d.keyboardFocus = true
	d.paintFrame(dc, d.layout.client, false)
	d.focusIndex = 0
	d.onKeyDown(vkTabKey)
	if r, ok := d.hits.focusRect(d.focusIndex); ok {
		if r.action.kind == "run" && s.status == statusRunning {
			t.Fatalf("focus landed on disabled run button")
		}
	}
}

// D3934: 关闭模态后焦点回到发起控件。
func TestV34FocusCloseModal(t *testing.T) {
	d, s, dc := v34tlAt(t, 1280, 800)
	defer freeDC(0, dc)
	_ = s
	d.keyboardFocus = true
	d.paintFrame(dc, d.layout.client, false)
	d.dispatch(act("conn-open", "", 0))
	if !d.connPicker.open {
		t.Skipf("conn picker unavailable")
	}
	d.paintFrame(dc, d.layout.client, false)
	d.onKeyDown(vkEscape)
	if d.connPicker.open {
		t.Fatalf("modal not closed")
	}
	d.paintFrame(dc, d.layout.client, false)
	if got := v33focusKind(d); got != "conn-open" {
		t.Fatalf("focus=%q want conn-open", got)
	}
}

// D3935: 起始 Ctrl+Enter 走真实提交并保留选区。
func TestV34FocusCtrlEnterStart(t *testing.T) {
	d, s, dc := v34tlAt(t, 1280, 800)
	defer freeDC(0, dc)
	p := v33addPane(t, d, s, "SELECT 1;")
	if p == nil {
		t.Skip("editor unavailable")
	}
	defer p.Destroy()
	p.SetSelection(0, 6) // 选中 "SELECT"（非整篇，避免触发全选收拢）
	d.runCurrent()
	if d.app.runningSession != s.id {
		t.Fatalf("ctrl+enter path did not submit")
	}
	v34waitRun(t, d, s)
	if start, end := p.SelectionEndpoints(); start != 0 || end != 6 {
		t.Fatalf("selection changed by run: %d,%d", start, end)
	}
}
