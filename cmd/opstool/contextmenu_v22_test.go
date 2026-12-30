package main

// v22 统一右键菜单（编辑器/结果集/标签栏）。

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV22EditorContextMenuStates(t *testing.T) {
	d, s, pane := completionTestWindow(t)
	s.assetID = "pg1"
	pane.SetText("SELECT 1")
	pane.SetSelection(0, 0)
	d.showEditorContextMenu(pane, 10, 10, false)
	if !d.explorerMenu.open {
		t.Fatal("编辑器右键菜单未打开")
	}
	labels := map[string]explorerMenuEntry{}
	for _, it := range d.explorerMenu.items {
		labels[it.label] = it
	}
	if it, ok := labels["剪切"]; !ok || !it.disabled {
		t.Fatal("无选区时剪切应置灰")
	}
	if it, ok := labels["复制"]; !ok || !it.disabled {
		t.Fatal("无选区时复制应置灰")
	}
	if it, ok := labels["执行当前 / 选中语句"]; !ok || !strings.Contains(it.shortcut, "F5") {
		t.Fatal("缺少执行项或快捷键")
	}
	d.explorerMenuClose()
	// 选中文本后：首项文案与复制可用性变化。
	pane.SetSelection(0, 6)
	d.showEditorContextMenu(pane, 10, 10, true)
	found := false
	for _, it := range d.explorerMenu.items {
		if it.label == "执行选中 SQL" {
			found = true
		}
		if it.label == "复制" && it.disabled {
			t.Fatal("有选区时复制应可用")
		}
	}
	if !found {
		t.Fatal("选区状态未切换执行文案")
	}
	d.explorerMenuClose()
}

func TestV22ResultContextMenuSingleLine(t *testing.T) {
	d, s, _ := completionTestWindow(t)
	d.painter = newNativePainter(96, newTheme(false))
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &d.windowHover
	d.app.theme = newTheme(false)
	res := &resultSnapshot{status: statusDone, eivedRows: 6}
	res.columns = []column{{key: "a", label: "A"}, {key: "b", label: "B"}, {key: "c", label: "C"}, {key: "d", label: "D"}}
	for i := 0; i < 6; i++ {
		res.rows = append(res.rows, cellRow{"a": "v", "b": "1", "c": "2", "d": "3"})
	}
	s.result = res
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: d.px(1200), Bottom: d.px(800)})
	surface, _, ok := newIconBitmap(0, d.px(1200))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	d.hits.reset()
	d.paintResults(surface.dc, d.layout)
	var cell wapi.RECT
	for _, h := range d.hits.regions {
		if h.action.kind == "cell" {
			cell = h.rect
			break
		}
	}
	if cell.Right == 0 {
		t.Skip("no cell hit")
	}
	d.showResultContextMenu((cell.Left+cell.Right)/2, (cell.Top+cell.Bottom)/2)
	if !d.explorerMenu.open {
		t.Fatal("结果集右键菜单未打开")
	}
	labels := map[string]bool{}
	for _, it := range d.explorerMenu.items {
		labels[it.label] = true
	}
	for _, want := range []string{"复制当前整行（含表头）", "复制选中列为 SQL IN (...)", "导出当前结果为 CSV…", "导出当前结果为 Excel (.xlsx)…", "导出当前结果为 INSERT SQL…"} {
		if !labels[want] {
			t.Fatalf("缺少菜单项 %q", want)
		}
	}
	d.explorerMenuClose()
}
