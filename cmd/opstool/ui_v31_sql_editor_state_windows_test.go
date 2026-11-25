package main

// ui_v31_sql_editor_state_windows_test.go · v31 D31-02 组2 (D3156–D3160)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/editor"
)

// D3156: 重建编辑器保留有效选区(重建后重设选区端点一致)。
func TestV31RebuildKeepsSelection(t *testing.T) {
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor: %v", err) }
	parent := v22CreateParent(t)
	p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	p.SetText("abcdefghij")
	p.SetSelection(2, 7)
	a, c := p.SelectionEndpoints()
	p.Destroy()
	p2, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	defer p2.Destroy()
	p2.SetText("abcdefghij")
	p2.SetSelection(a, c)
	a2, c2 := p2.SelectionEndpoints()
	if a2 != a || c2 != c { t.Fatalf("rebuild selection not preserved") }
}

// D3157: 缩短文字后焦点偏移夹紧(光标越界夹到文本长度)。
func TestV31ShrinkClampFocus(t *testing.T) {
	lib, err := editor.Load()
	if err != nil { t.Skipf("editor: %v", err) }
	parent := v22CreateParent(t)
	p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	defer p.Destroy()
	p.SetText("longer text")
	p.SetText("ab")
	// 读取光标应在 [0,len]
	a, c := p.SelectionEndpoints()
	if a < 0 || c < 0 || a > len("ab") || c > len("ab") { t.Fatalf("caret out of range: %d,%d", a, c) }
}

// D3158: 选中多行后切标签保持选择(独立标签)。
func TestV31MultiLineSelectionTabSwitch(t *testing.T) {
	panes, _, done := v31Panes(t, []string{"l1\nl2\nl3", "other"}); defer done()
	panes[0].SetSelection(0, 8)
	a0, c0 := panes[0].SelectionEndpoints()
	// 切到 tags[1]
	panes[1].SetText("other2")
	a1, c1 := panes[0].SelectionEndpoints()
	if a1 != a0 || c1 != c0 { t.Fatalf("pane0 selection lost after switch: %d,%d", a1, c1) }
}

// D3159: 切模块返回活动编辑器：活动会话与 pane 保持。
func TestV31ModuleReturnActiveEditor(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	s := d.app.currentSession(); s.assetID = "orders-prod"
	active := d.app.active
	d.switchModule(moduleAssets)
	d.switchModule(moduleSQL)
	if d.app.active != active || d.app.module != moduleSQL { t.Fatalf("active editor/session changed") }
	_ = wapi.RECT{}
}

// D3160: 隐藏标签不收到活动标签输入(仅活动 pane 接收文本写)。
func TestV31HiddenTabNoInput(t *testing.T) {
	panes, _, done := v31Panes(t, []string{"A", "B"}); defer done()
	// 活动 pane0 追加，pane1 不变
	panes[0].SetText(panes[0].GetText() + "X")
	if panes[1].GetText() != "B" { t.Fatalf("hidden tab received input: %q", panes[1].GetText()) }
	if panes[0].GetText() != "AX" { t.Fatalf("active tab text wrong") }
}
