package main

// v13 SQL 空态：无标签页布局与首标签恢复。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV13SQLEmptyLayoutAndCreate(t *testing.T) {
	d, _ := v4TestSession()
	d.painter = newNativePainter(96, newTheme(false))
	d.app.theme = newTheme(false)
	d.explorerV4 = true
	d.app.sessions = nil
	d.app.active = -1
	rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)}
	d.layout = d.computeLayout(rect)
	if !d.layout.sqlEmpty {
		t.Fatal("0 标签页应进入空态布局")
	}
	if d.layout.sessionBar.Right != d.layout.sessionBar.Left || d.layout.results.Right != d.layout.results.Left {
		t.Fatalf("空态仍保留标签栏/结果区: bar=%+v results=%+v", d.layout.sessionBar, d.layout.results)
	}
	if d.layout.emptyCard.Right-d.layout.emptyCard.Left <= 0 {
		t.Fatal("空态卡片尺寸为空")
	}
	surface, _, ok := newIconBitmap(0, d.px(1200))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintSQL(surface.dc, d.layout)
	found := false
	for _, h := range d.hits.regions {
		if h.action.kind == "empty-new-query" {
			found = true
		}
	}
	if !found {
		t.Fatal("空态缺少新建查询按钮命中")
	}
	// 点击后创建首标签并恢复工作区。
	d.dispatch(act("empty-new-query", "", 0))
	if len(d.app.sessions) != 1 {
		t.Fatalf("空态新建未创建标签: %d", len(d.app.sessions))
	}
	l2 := d.computeLayout(rect)
	if l2.sqlEmpty || l2.editor.Right <= l2.editor.Left || l2.editor.Bottom != l2.statusBar.Top-d.px(12) {
		t.Fatalf("创建标签后未恢复工作区: %+v", l2)
	}
	if l2.results != (wapi.RECT{}) || l2.splitter != (wapi.RECT{}) || l2.resultReveal != (wapi.RECT{}) {
		t.Fatalf("首个查询标签还未执行，结果区应隐藏: %+v", l2)
	}
}
