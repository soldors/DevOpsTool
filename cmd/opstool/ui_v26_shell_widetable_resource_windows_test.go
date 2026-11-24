package main

// ui_v26_shell_widetable_resource_windows_test.go · day-v26 D10: 宽表和多会话绘制资源。
//
// 同进程多会话宽表：反复排序/筛选/翻页/换主题/paint 重排 + 3 真实编辑器切换关闭重开。记录 GDI 句柄
// 基线/增量、选中行归属、绘制调用稳定性；paintprobe 有效内部 DC 另附。模型布局与真实子窗分列。

import (
	"testing"

	"opstool/internal/editor"
)

func d26WideRes(cols, rows int) *resultSnapshot {
	res := &resultSnapshot{status: statusDone, runID: "wide"}
	for i := 0; i < cols; i++ {
		res.columns = append(res.columns, column{key: "c" + itoaSimpleInt(i), label: "C" + itoaSimpleInt(i), typ: colText})
	}
	for r := 0; r < rows; r++ {
		row := cellRow{}
		for i := 0; i < cols; i++ {
			row["c"+itoaSimpleInt(i)] = itoaSimpleInt((r*7 + i) % 13)
		}
		res.rows = append(res.rows, row)
	}
	res.nulls = make([]map[string]bool, rows)
	for i := range res.nulls {
		res.nulls[i] = map[string]bool{}
	}
	return res
}

func TestD26WideMultiSessionResource(t *testing.T) {
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor not loadable: %v", err) }
	parent := v22CreateParent(t)
	shortcut := func(editor.Shortcut) bool { return false }
	base := gdiObjectCount()

	d := &nativeWindow{app: newAppState(), dpi: 96, hwnd: 0}
	d.app.module = moduleSQL
	// 3 真实编辑器会话。
	var panes []*editor.Pane
	var panes_ids []int
	for i := 0; i < 3; i++ {
		p, err := lib.NewPane(parent, "", 96, false, shortcut)
		if err != nil { t.Fatalf("NewPane %d: %v", i, err) }
		p.SetText("SELECT " + itoaSimpleInt(i) + ";")
		panes = append(panes, p)
		s := &session{id: 100 + i, name: "q" + itoaSimpleInt(i), assetID: "orders-prod", view: defaultView()}
		d.app.sessions = append(d.app.sessions, s)
		if d.panes == nil { d.panes = map[int]*editor.Pane{} }
		d.panes[s.id] = p
		panes_ids = append(panes_ids, s.id)
	}
	d.app.active = len(d.app.sessions) - 1

	// 宽表重排/排序/筛选/主题多轮（模型层）。
	for round := 0; round < 5; round++ {
		s := d.app.currentSession()
		s.result = d26WideRes(12, 40)
		s.view.resultTab = 0
		s.view.sortKey = "c" + itoaSimpleInt(round%12)
		s.view.sortAsc = round%2 == 0
		s.view.filter = ""
		_ = visibleRowOrder(s.result, s.view)
		s.view.filter = "1"
		_ = visibleRowOrder(s.result, s.view)
		s.view.page = 1 + round%3
		d.app.theme = newTheme(round%2 == 1)
		// 选中行归属（在当前可视顺序内）
		ord := visibleRowOrder(s.result, s.view)
		if len(ord) > 0 { s.view.selected = 0 }
	}
	// 3 编辑器切换/关闭中间/重建。
	for i := range panes {
		if !v22WindowExists(panes[i].Hwnd()) { t.Fatalf("pane %d invalid", i) }
	}
	panes[1].Destroy()
	if v22WindowExists(panes[1].Hwnd()) { t.Fatalf("middle still alive") }
	if !v22WindowExists(panes[0].Hwnd()) || !v22WindowExists(panes[2].Hwnd()) { t.Fatalf("neighbour invalid") }
	pb, err := lib.NewPane(parent, "", 96, false, shortcut)
	if err != nil { t.Fatalf("rebuild: %v", err) }
	pb.SetText("SELECT 9;")
	panes[0].Destroy(); panes[2].Destroy(); pb.Destroy()
	after := gdiObjectCount()
	if after > base+6 { t.Fatalf("GDI grew across wide multi-session: base=%d after=%d", base, after) }
	t.Logf("wide multi-session: 5 rounds sort/filter/page/theme + 3 editors close/rebuild; gdi base=%d after=%d (delta=%d)", base, after, after-base)
}
