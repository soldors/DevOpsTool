package main

// V601 · 连接选择下拉（本线原型）回归：打开/选择/关闭、运行冻结、绘制命中。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV601ConnPickerChooseBindsAndResets(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	// 当前绑定 orders-prod；选择第 2 个 SQL 连接（inventory-staging）。
	opts := d.sqlConnOptions()
	if len(opts) < 2 {
		t.Fatalf("need >=2 sql conns, got %d", len(opts))
	}
	want := opts[1].id
	if !d.connPickerChoose(1) {
		t.Fatal("choose returned false")
	}
	if s.assetID != want {
		t.Fatalf("assetID=%q want %q", s.assetID, want)
	}
	if s.result != nil {
		t.Fatal("result should reset after connection change")
	}
	if s.view.selected != -1 || s.view.page != 1 {
		t.Fatalf("view not reset: %+v", s.view)
	}
}

func TestV601ConnPickerFrozenWhileRunning(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	before := s.assetID
	s.status = statusRunning
	if d.connPickerChoose(1) {
		t.Fatal("choose should be refused while running")
	}
	if s.assetID != before {
		t.Fatal("asset changed despite running freeze")
	}
	s.status = statusIdle
}

func TestV601ConnPickerOpenClose(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	if d.connPicker.open {
		t.Fatal("should start closed")
	}
	d.connPickerOpen()
	if !d.connPicker.open {
		t.Fatal("open failed")
	}
	d.connPickerClose()
	if d.connPicker.open {
		t.Fatal("close failed")
	}
	d.connPickerToggle()
	if !d.connPicker.open {
		t.Fatal("toggle failed")
	}
}

// TestV601ConnPickerRendersRows 内存 DC 绘制下拉，断言每个连接登记 conn-pick 焦点动作、
// 且面板矩形覆盖在工具栏下方（D273 展示环境/库/只读/长名）。
func TestV601ConnPickerRendersRows(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(d.dpi, d.app.theme)
	d.paintHover = &d.windowHover
	defer d.painter.release()
	dc, _, _ := getDC.Call(0)
	if dc == 0 {
		t.Skip("no DC")
	}
	defer releaseDC.Call(0, dc)

	// 设定布局（工具栏区）以便 pickerRect 有位置。
	d.layout = layout{
		toolbar: wapi.RECT{Left: 268, Top: 106, Right: d.px(1440), Bottom: d.px(106) + d.px(32)},
	}
	d.connPicker.open = true
	d.hits.reset()
	d.paintConnPicker(dc)

	n := len(d.sqlConnOptions())
	picks := 0
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok && r.action.kind == "conn-pick" {
			picks++
		}
	}
	if picks < n {
		t.Fatalf("conn-pick rows=%d, want >= %d", picks, n)
	}
	// 面板在工具栏下方。
	pr := d.connPickerRect()
	if pr.Top < d.layout.toolbar.Bottom {
		t.Fatalf("picker top=%d < toolbar bottom=%d", pr.Top, d.layout.toolbar.Bottom)
	}
}
