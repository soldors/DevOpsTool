package main

// ui_v31_a11y_final_windows_test.go · v31 D31-04 组10 (D3296)
import (
	"testing"

	"opstool/internal/editor"
)

// D3296: 恢复后继续运行与复制(重建 pane 后 runCurrent 与 copy 正常)。
func TestV31RestoreContinueRunCopy(t *testing.T) {
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	clipboardWriter = func(owner uintptr, text string) bool { return true }
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor: %v", err) }
	parent := v22CreateParent(t)
	d := &nativeWindow{app: newAppState(), mock: newMockService(), dpi: 96, hwnd: 0}
	d.app.module = moduleSQL
	s := d.app.currentSession(); s.assetID = "orders-prod"
	p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	defer p.Destroy()
	p.SetText("SELECT 1;")
	d.panes = map[int]*editor.Pane{s.id: p}
	s.text = p.GetText()
	d.runCurrent()
	if d.app.runningSession != s.id { t.Fatalf("restore run failed") }
	// 复制(结果存在)
	s.result = &resultSnapshot{status: statusDone, runID: "r", columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "v"}}}
	s.result.nulls = []map[string]bool{{}}
	s.view.selected = 0
	if !d.copyResultRowShortcut() { t.Fatalf("restore copy failed") }
}
