package main

// ui_night30_shell_compactfocus_windows_test.go · night-v30 D16: 紧凑布局与可见焦点。
//
// 窄窗口(<1024 逻辑宽)：紧凑侧栏宽(sidebarCompact)、主体/编辑区/结果区非空在窗内、分栏在编辑与结果之间；
// 主题/窗口按钮/会话栏/工具栏仍布局可达(非退化)。保证必要控件在窄窗可用。
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestN30CompactLayout(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 900, Bottom: 600})
	l := d.layout
	if !l.compact { t.Fatalf("900px should be compact") }
	// 紧凑侧栏宽
	if got := l.sidebar.Right - l.sidebar.Left; got != d.px(sidebarCompact) {
		t.Fatalf("compact sidebar width=%d want %d", got, d.px(sidebarCompact))
	}
	rects := map[string]wapi.RECT{"top": l.topBar, "sidebar": l.sidebar, "editor": l.editor, "results": l.results, "status": l.statusBar}
	for name, r := range rects {
		if r.Right <= r.Left || r.Bottom <= r.Top { t.Fatalf("%s nonpositive", name) }
		if r.Left < 0 || r.Right > 900 || r.Bottom > 600 { t.Fatalf("%s out of window", name) }
	}
	if l.splitter.Top < l.editor.Bottom-1 || l.splitter.Bottom > l.results.Top+1 { t.Fatalf("splitter not between") }
	// 窗口按钮可达（在顶栏内）
	_, _, caps := d.topBarControls(l.topBar)
	for i := range caps {
		if caps[i].Right > l.topBar.Right || caps[i].Left < l.topBar.Left { t.Fatalf("cap %d out", i) }
	}
}
