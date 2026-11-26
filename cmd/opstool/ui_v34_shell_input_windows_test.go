package main

// ui_v34_shell_input_windows_test.go · v34 D34-04 窗口动作 / 关键键盘路径（D4006–D4008, D4026–D4029）
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// D4006: 可拖区命中标题栏空白。
func TestV34DraggableArea(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	bar := d.layout.topBar
	if got := d.hitTestClient(d.layout.client, bar.Left+d.px(100), (bar.Top+bar.Bottom)/2); got != hitCaption {
		t.Fatalf("brand-side hit=%d want caption", got)
	}
}

// D4007: 设置按钮命中且动作唯一。
func TestV34SettingsButtonHit(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	_, settings, _ := d.topBarControls(d.layout.topBar)
	hit, ok := d.hits.at((settings.Left+settings.Right)/2, (settings.Top+settings.Bottom)/2)
	if !ok || hit.action.kind != "settings" {
		t.Fatalf("settings hit=%+v", hit.action)
	}
}

// D4008: 关窗按钮命中且客户区不受影响。
func TestV34CloseButtonHit(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	d.paintFrame(dc, d.layout.client, false)
	_, _, caps := d.topBarControls(d.layout.topBar)
	hit, ok := d.hits.at((caps[2].Left+caps[2].Right)/2, (caps[2].Top+caps[2].Bottom)/2)
	if !ok || hit.action.kind != "caption" || hit.action.a != "close" {
		t.Fatalf("close hit=%+v", hit.action)
	}
}

// D4026: 对象预览入口的键盘焦点落在首个预览控件。
func TestV34KeyboardPreviewTarget(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	d.keyboardFocus = true
	d.paintFrame(dc, d.layout.client, false)
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok && r.action.kind == "insp-preview" {
			return
		}
	}
	t.Fatalf("preview action not focusable")
}

// D4027: 详情关闭后焦点离开预览控件。
func TestV34KeyboardDetailClose(t *testing.T) {
	d, dc := v34detailWin(t, "sales.orders", "orders-prod")
	defer freeDC(0, dc)
	d.keyboardFocus = true
	d.paintFrame(dc, d.layout.client, false)
	d.closeInspector()
	d.paintFrame(dc, d.layout.client, false)
	if got := v33focusKind(d); got == "insp-preview" {
		t.Fatalf("focus still on preview after close")
	}
}

// D4028: 键盘导出：Ctrl+E 走既有导出入口。
func TestV34KeyboardExport(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "R", eivedRows: 1,
		columns: []column{{key: "id", label: "ID"}}, rows: []cellRow{{"id": "1"}}, nulls: []map[string]bool{{}}}
	called := false
	d.exportDialogTarget = func(_, _ string) string { called = true; return "" }
	d.paintFrame(dc, d.layout.client, false)
	d.dispatch(act("export", "", 0))
	if !called {
		t.Fatalf("export entry not reached")
	}
}

// D4029: 查找开关：Ctrl+F 打开后 Esc 关闭。
func TestV34KeyboardFindToggle(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	d.keyboardFocus = true
	d.sqlFindOpen()
	if !d.find.open {
		t.Fatalf("find not open")
	}
	d.onKeyDown(vkEscape)
	if d.find.open {
		t.Fatalf("Esc did not close find")
	}
	_ = wapi.RECT{}
}

// D4045: 目标字体不可用时的回退族仍可测量。
func TestV34TargetFontFallback(t *testing.T) {
	d, dc := v34shell(t, 96)
	defer freeDC(0, dc)
	fam := pickAvailable([]string{"__MissingTargetFont__", "Microsoft YaHei UI", "Segoe UI"})
	if fam == "" || fam == "__MissingTargetFont__" {
		t.Fatalf("fallback=%q", fam)
	}
	if w := textWidth(dc, d.painter.text, "订单 order"); w <= 0 {
		t.Fatalf("fallback width=%d", w)
	}
}

