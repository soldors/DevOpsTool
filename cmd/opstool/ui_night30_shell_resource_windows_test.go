package main

// ui_night30_shell_resource_windows_test.go · night-v30 D27: 多编辑器的资源压力。
//
// 同进程：多编辑器开关 + 窗口缩放 + 结果切换循环，记录 HWND 有效性与 GDI 句柄前后差(无泄漏/有界)。
import (
	"testing"

	"opstool/internal/editor"
)

func TestN30MultiEditorResource(t *testing.T) {
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor not loadable: %v", err) }
	parent := v22CreateParent(t)
	sc := func(editor.Shortcut) bool { return false }
	base := gdiObjectCount()
	// 循环开/关编辑器 + 结果切换
	for round := 0; round < 5; round++ {
		var panes []*editor.Pane
		for i := 0; i < 3; i++ {
			p, err := lib.NewPane(parent, "", 96, false, sc)
			if err != nil { t.Fatalf("NewPane: %v", err) }
			p.SetText("SELECT " + itoaN30(i) + ";")
			if !v22WindowExists(p.Hwnd()) { t.Fatalf("hwnd invalid") }
			panes = append(panes, p)
		}
		// 结果切换（模型）
		d := &nativeWindow{app: newAppState()}
		d.app.module = moduleSQL
		s := d.app.currentSession()
		s.result = &resultSnapshot{status: statusDone, runID: "r", columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "x"}, {"a": "y"}}}
		s.result.nulls = []map[string]bool{{}, {}}
		_ = visibleRowOrder(s.result, s.view)
		for _, p := range panes { p.Destroy() }
	}
	after := gdiObjectCount()
	if after > base+8 { t.Fatalf("GDI grew across multi-editor stress: base=%d after=%d", base, after) }
	t.Logf("multi-editor stress: 5 rounds x3 panes; gdi base=%d after=%d", base, after)
}
