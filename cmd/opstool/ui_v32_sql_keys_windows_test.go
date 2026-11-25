package main

// ui_v32_sql_keys_windows_test.go · v32 D32-02 键盘与辅助输入 (D3431–D3435)
import (
	"testing"
	"unicode/utf8"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
)

// D3431: Ctrl+C 输入焦点与结果行复制隔离。
func TestV32CtrlCIsolatedFromInputFocus(t *testing.T) {
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	writes := 0
	clipboardWriter = func(owner uintptr, text string) bool { writes++; return true }
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "r", columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "甲"}}}
	s.result.nulls = []map[string]bool{{}}
	s.view.selected = 0
	// 输入焦点：Ctrl+C 不复制结果行
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 24), act("sql-obj-search", "", 0), "搜索")
	d.focusIndex = 0
	if d.copyResultRowShortcut() {
		t.Fatalf("Ctrl+C copied while input focused")
	}
	if writes != 0 {
		t.Fatalf("clipboard written under input focus: %d", writes)
	}
	// 网格焦点：可以复制
	d.hits.reset()
	d.hits.addFocus(insideBox(d.layout.results), act("result-grid", "", 0), "结果")
	d.focusIndex = 0
	if !d.copyResultRowShortcut() {
		t.Fatalf("Ctrl+C did not copy on grid focus")
	}
	if writes != 1 {
		t.Fatalf("expected 1 write got %d", writes)
	}
}

// D3432: UTF-16 代理对、全角字符、连续退格后的字节完整。
func TestV32SurrogateFullwidthBackspace(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor: %v", err)
	}
	parent := v22CreateParent(t)
	p, _ := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	defer p.Destroy()
	text := "订单𝕏😀（）"
	if !utf8.ValidString(text) {
		t.Fatalf("fixture invalid")
	}
	p.SetText(text)
	if p.GetText() != text {
		t.Fatalf("roundtrip lost: %q", p.GetText())
	}
	// 连续退格：每次删除一个 rune，始终保持合法 UTF-8
	cur := text
	for i := 0; i < 4; i++ {
		_, size := utf8.DecodeLastRuneInString(cur)
		cur = cur[:len(cur)-size]
		p.SetText(cur)
		got := p.GetText()
		if !utf8.ValidString(got) {
			t.Fatalf("backspace %d produced invalid utf8: %q", i, got)
		}
		if got != cur {
			t.Fatalf("backspace %d mismatch: %q want %q", i, got, cur)
		}
	}
	// 代理对提交：imeCompose commit 原样保留
	_, committed := imeCompose("", "𝕏", "commit")
	if committed != "𝕏" {
		t.Fatalf("surrogate commit corrupted: %q", committed)
	}
}

// D3435: 焦点转移后 Esc/Enter/方向键作用于实际控件。
func TestV32KeysActOnFocusedControl(t *testing.T) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "r", columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "1"}, {"a": "2"}}}
	s.result.nulls = []map[string]bool{{}, {}}
	s.view.selected = -1
	// 1) 查找输入焦点 + Esc 关闭查找
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 24), act("sql-find-input", "", 0), "查找")
	d.focusIndex = 0
	d.find.open = true
	d.onKeyDown(vkEscape)
	if d.find.open {
		t.Fatalf("Esc on find input did not close find")
	}
	// 2) 网格焦点 + 方向键移动选中
	d.hits.reset()
	d.hits.addFocus(insideBox(d.layout.results), act("result-grid", "", 0), "结果")
	d.focusIndex = 0
	d.onKeyDown(vkDown)
	if s.view.selected != 0 {
		t.Fatalf("Down on grid did not select first row: %d", s.view.selected)
	}
	d.onKeyDown(vkDown)
	if s.view.selected != 1 {
		t.Fatalf("Down twice -> %d want 1", s.view.selected)
	}
	// 3) Enter 作用于当前焦点控件（结果复制按钮 → 写剪贴板一次）
	copied := 0
	clipboardWriter = func(owner uintptr, text string) bool { copied++; return true }
	d.hits.reset()
	d.hits.addFocus(insideBox(d.layout.results), act("result-copy-row", "", 0), "复制")
	d.focusIndex = 0
	d.onKeyDown(vkReturn)
	if copied != 1 {
		t.Fatalf("Enter on focused copy control wrote %d times", copied)
	}
	// 4) 搜索焦点 + 方向键不移动结果行
	d.closeInspector()
	before := s.view.selected
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 200, 24), act("sql-obj-search", "", 0), "搜索")
	d.focusIndex = 0
	d.onKeyDown(vkDown)
	if s.view.selected != before {
		t.Fatalf("Down on search moved result row: %d -> %d", before, s.view.selected)
	}
}


func insideBox(r wapi.RECT) wapi.RECT {
	return wapi.RECT{Left: r.Left + 4, Top: r.Top + 4, Right: r.Left + 84, Bottom: r.Top + 24}
}

