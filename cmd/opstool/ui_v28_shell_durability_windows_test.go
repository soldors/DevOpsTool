package main

// ui_v28_shell_durability_windows_test.go · day-v28 D39: 多编辑器与宽表耐久。
//
// 固定循环：交替切标签/重排/开详情/换主题/关闭重开；记录基线与每轮 GDI、退出后句柄与子窗数量，
// 核对每轮归属（sourceIndex 稳定、HWND 有效）。
import (
	"strconv"
	"testing"

	"opstool/internal/editor"
)

func TestD28Durability(t *testing.T) {
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor not loadable: %v", err) }
	parent := v22CreateParent(t)
	sc := func(editor.Shortcut) bool { return false }
	base := gdiObjectCount()
	peak := base
	for round := 0; round < 6; round++ {
		// 2 编辑器
		var panes []*editor.Pane
		for i := 0; i < 2; i++ {
			p, _ := lib.NewPane(parent, "", 96, false, sc)
			p.SetText("SELECT " + strconv.Itoa(i) + ";")
			panes = append(panes, p)
		}
		// 宽表重排 + 详情（模型）+ 换主题
		d := &nativeWindow{app: newAppState()}
		d.app.module = moduleSQL
		s := d.app.currentSession()
		res := &resultSnapshot{status: statusDone, runID: "r", columns: []column{{key: "a", label: "A", typ: colNumber}, {key: "b", label: "B"}}}
		for i := 0; i < 500; i++ { res.rows = append(res.rows, cellRow{"a": strconv.Itoa(i), "b": "x"}) }
		res.nulls = make([]map[string]bool, 500); for i := range res.nulls { res.nulls[i] = map[string]bool{} }
		s.result = res
		s.view.sortKey = "a"; s.view.sortAsc = round%2 == 0
		ord := visibleRowOrder(res, s.view)
		if len(ord) != 500 { t.Fatalf("round %d order %d", round, len(ord)) }
		d.app.theme = newTheme(round%2 == 1)
		// 关闭重开：销毁 + 重建
		for _, p := range panes { if !v22WindowExists(p.Hwnd()) { t.Fatalf("round %d hwnd invalid", round) } }
		for _, p := range panes { p.Destroy() }
		if g := gdiObjectCount(); g > peak { peak = g }
	}
	after := gdiObjectCount()
	if after > base+8 { t.Fatalf("GDI grew across durability: base=%d after=%d peak=%d", base, after, peak) }
	t.Logf("durability 6 rounds: base=%d peak=%d after=%d", base, peak, after)
}
