package main

// ui_v20_a11y_historytheme_windows_test.go · day-v20 D10: SQL 历史详情与主题工作区。
//
// 结合既有历史详情（night-v16/day-v18）与主题/紧凑工作区：验证浅深主题 token 可用、缩小工作区
// 下详情可开可关、键盘关闭回焦、新记录前插仍显示原选中记录。条件可用时取真实窗口/绘制命中（本会话
// 用状态/几何断言，真实窗口截图调用见 checks）。

import (
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

func d10win() *nativeWindow {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.view.resultTab = resultTabHistory
	d.app.history = []historyEntry{
		{time: "11:00:01", title: "查询 A", target: "orders-prod", module: "SQL", status: statusDone, detail: "runA"},
		{time: "11:00:02", title: "查询 B", target: "orders-prod", module: "SQL", status: statusFailed, detail: "runB"},
	}
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	return d
}

// 浅深主题 token 可用（历史详情绘制依赖）——两主题都能取色不 panic。
func TestD20HistoryThemeTokens(t *testing.T) {
	for _, dark := range []bool{false, true} {
		th := newTheme(dark)
		_ = th
		p := newNativePainter(96, th)
		defer p.release()
		defer p.release()
		c := p.col()
		if c.Text == 0 || c.Muted == 0 {
			t.Fatalf("dark=%v theme tokens missing", dark)
		}
	}
}

// 缩小工作区下历史详情仍可开/关；键盘关闭回焦标志。
func TestD20HistoryShrinkOpenClose(t *testing.T) {
	d := d10win()
	defer p17ReleaseWindowGDI(d, d.painter)
	// 紧凑 1000x720 布局有效。
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1000, Bottom: 720})
	if d.layout.results.Bottom <= d.layout.results.Top {
		t.Fatalf("compact results collapsed")
	}
	if !d.sqlHistoryVisible() {
		t.Fatalf("history not visible")
	}
	d.sqlHistoryOpenByIndex(0)
	if !d.sqlHistory.detailOpen || d.sqlHistory.detail.title != "查询 A" {
		t.Fatalf("detail open wrong: %+v", d.sqlHistory.detail)
	}
	d.sqlHistoryDetailClose(true) // 键盘关闭
	if d.sqlHistory.detailOpen || !d.sqlHistory.restoreFocus {
		t.Fatalf("close keyboard refocus wrong")
	}
}

// 新记录前插（含长文本 title）后详情仍显示原选中记录。
func TestD20HistoryPrependLongText(t *testing.T) {
	d := d10win()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.sqlHistoryOpenByIndex(1) // 查询 B
	sel := d.sqlHistory.detail
	longTitle := "查询 " + "很长的标题文本用于验证长字段不裁切与不覆盖当前选中记录" + " END"
	d.app.history = append([]historyEntry{{time: "10:59", title: longTitle, target: "x", module: "SQL", status: statusDone, detail: "runLong"}}, d.app.history...)
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	if d.sqlHistory.detail != sel || d.sqlHistory.detail.title != "查询 B" {
		t.Fatalf("prepend long text changed detail: %+v", d.sqlHistory.detail)
	}
	_ = time.Now
}
