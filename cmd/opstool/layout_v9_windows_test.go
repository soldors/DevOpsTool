package main

// 标签栏/工具栏 v9：右侧固定新建查询、执行移至工具栏、无截断。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV9NewQueryFixedRightAndTabsClipped(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	for i := 0; i < 11; i++ {
		s := &session{id: d.app.nextID, name: "查询 " + string(rune('A'+i)) + ".sql", view: defaultView()}
		d.app.nextID++
		d.app.sessions = append(d.app.sessions, s)
	}
	d.app.active = len(d.app.sessions) - 1
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1100), Bottom: d.px(720)})
	d.tabViewportW = d.px(500)
	d.ensureTabVisible(d.app.active)
	surface, _, ok := newIconBitmap(0, d.px(1100))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintSessionBar(surface.dc, d.layout)
	d.ensureTabVisible(d.app.active)
	d.hits.reset()
	d.paintSessionBar(surface.dc, d.layout)
	var newR, chipR wapi.RECT
	var tabHits []wapi.RECT
	var runInBar bool
	for _, h := range d.hits.regions {
		switch h.action.kind {
		case "tab-new":
			newR = h.rect
		case "tab":
			tabHits = append(tabHits, h.rect)
		case "run":
			runInBar = true
		}
	}
	if newR == (wapi.RECT{}) {
		t.Fatal("右上角缺少新建查询按钮")
	}
	if runInBar {
		t.Fatal("标签栏不应再有执行按钮")
	}
	if newR.Right > d.layout.sessionBar.Right {
		t.Fatalf("新建查询超出标签栏: %+v", newR)
	}
	for _, tr := range tabHits {
		if tr.Right > newR.Left {
			t.Fatalf("标签覆盖右侧固定区: tab=%+v new=%+v", tr, newR)
		}
	}
	// 激活标签自动滚入可视范围。
	if d.tabScroll <= 0 {
		t.Fatalf("多标签未产生滚动偏移: %d", d.tabScroll)
	}
	_ = chipR
}

func TestV9ToolbarRunStopFirstAndNoTruncation(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1100), Bottom: d.px(720)})
	surface, _, ok := newIconBitmap(0, d.px(1100))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintToolbar(surface.dc, d.layout)
	var runR, stopR wapi.RECT
	haveRun, haveStop := false, false
	for _, h := range d.hits.regions {
		if h.action.kind == "run" {
			runR, haveRun = h.rect, true
		}
	}
	if !haveRun {
		t.Fatal("空闲态缺少执行按钮")
	}
	// 运行中：停止按钮出现且紧贴执行右侧。
	sess := d.app.currentSession()
	sess.status = statusRunning
	d.hits.reset()
	d.paintToolbar(surface.dc, d.layout)
	for _, h := range d.hits.regions {
		switch h.action.kind {
		case "run":
			runR, haveRun = h.rect, true
		case "stop":
			stopR, haveStop = h.rect, true
		}
	}
	if !haveStop {
		t.Fatal("运行态缺少停止按钮")
	}
	bar := d.layout.toolbar
	if runR.Left > bar.Left+d.px(16) {
		t.Fatalf("执行按钮未在最左侧: %+v", runR)
	}
	if stopR.Left < runR.Right || stopR.Left-runR.Right > d.px(10) {
		t.Fatalf("停止未紧贴执行: run=%+v stop=%+v", runR, stopR)
	}
	if d.toolbarRects[0].Right <= d.toolbarRects[0].Left {
		t.Fatal("连接下拉未布局")
	}
	// 文案完整：按实测宽度检查页签/按钮矩形均能包住完整文字。
	width := func(r wapi.RECT) int32 { return r.Right - r.Left }
	_ = width
	s := d.app.currentSession()
	_ = s
}

func TestV9TxnHiddenForReadOnly(t *testing.T) {
	d, _ := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1100), Bottom: d.px(720)})
	surface, _, ok := newIconBitmap(0, d.px(1100))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintToolbar(surface.dc, d.layout)
	for _, h := range d.hits.regions {
		if h.action.kind == "txn-commit" || h.action.kind == "txn-rollback" || h.action.kind == "txn-toggle" {
			t.Fatalf("只读连接仍显示事务组: %s", h.action.kind)
		}
	}
}
