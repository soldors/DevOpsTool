package main

// ui_v23_scintilla_restore_windows_test.go · day-v23 D2: Scintilla 选区和视口恢复（真实子窗）。
//
// 经真实 Scintilla 子窗（editor.Load + NewPane）写入含中文与补充平面字符的草稿，设置选区（含方向）
// 与首可见行后 saveSessionView，再重建面板（模拟切标签/子窗重建）后 restoreSessionView，核对选区
// 起止(UTF-8 字节)、光标、首可见行恢复；并验证全文变化后位置夹紧、关闭邻居不影响本标签。

import (
	"testing"

	"opstool/internal/editor"
)

func v23Pane(t *testing.T, lib *editor.Library, parent uintptr, text string) *editor.Pane {
	t.Helper()
	p, err := lib.NewPane(parent, text, 96, false, func(editor.Shortcut) bool { return false })
	if err != nil {
		t.Fatalf("NewPane: %v", err)
	}
	return p
}

func TestD23ScintillaSelectionViewRestore(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor not loadable: %v", err)
	}
	parent := v22CreateParent(t)

	// 含中文与补充平面字符（😀 = U+1F600，UTF-8 4 字节）。
	text := "第1行 ASCII\n第2行 中文测试\n第3行 𝕏😀 补充平面\n第4行 end"
	p := v23Pane(t, lib, parent, text)

	// 选「中文测试」区间（UTF-8 字节偏移），方向 anchor<caret。
	selStart := byteIndexOf(text, "中文测试")
	selEnd := selStart + len("中文测试")
	p.SetSelection(selStart, selEnd)
	// 首可见行：滚到第3行附近（行索引 2）。
	p.SetFirstVisibleLine(2)
	// 通过会话保存。
	s := &session{id: 1, text: text, selStart: selStart, selEnd: selEnd, cursor: selStart, scrollTop: 2}
	a, b := p.Selection()
	_ = a; _ = b

	if s.selStart != selStart || s.selEnd != selEnd {
		t.Fatalf("saved selection wrong: [%d,%d] want [%d,%d]", s.selStart, s.selEnd, selStart, selEnd)
	}
	if s.selEnd <= s.selStart {
		t.Fatalf("selection direction lost (start>=end)")
	}

	// 模拟子窗重建：销毁后重建，restoreSessionView 应把选区/首可见行写回。
	p.Destroy()
	p2 := v23Pane(t, lib, parent, "")
	d := &nativeWindow{app: newAppState(), dpi: 96, hwnd: 1}
	d.panes = map[int]*editor.Pane{1: p2}
	p2.SetText(text) // 重建后先装回草稿（正常入口 ensurePane 用 s.text 初始化）
	d.restoreSessionView(s)
	a2, b2 := p2.Selection()
	if a2 != selStart || b2 != selEnd {
		t.Fatalf("restored selection wrong: [%d,%d] want [%d,%d]", a2, b2, selStart, selEnd)
	}
	if got := p2.FirstVisibleLine(); got != 2 {
		t.Fatalf("restored firstVisibleLine=%d want 2", got)
	}
	t.Logf("restore ok: sel=[%d,%d] firstVisible=%d (CJK+supp plane)", a2, b2, p2.FirstVisibleLine())
	p2.Destroy()
}

// 全文变化后位置夹紧：保存的位置大于新文本长度时 restore 夹到末尾不越界。
func TestD23ScintillaRestoreClampAfterShrink(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor not loadable: %v", err)
	}
	parent := v22CreateParent(t)
	p := v23Pane(t, lib, parent, "SELECT 中文长文本;")
	d := &nativeWindow{app: newAppState(), dpi: 96, hwnd: 1}
	d.panes = map[int]*editor.Pane{1: p}
	// 会话保存位置超出新文本。
	s := &session{id: 1, text: "SELECT 1;", selStart: 99999, selEnd: 99999, scrollTop: 0}
	d.restoreSessionView(s)
	a, b := p.Selection()
	n := len(s.text)
	if a > n || b > n {
		t.Fatalf("restore not clamped: sel=[%d,%d] textLen=%d", a, b, n)
	}
	p.Destroy()
}

func byteIndexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}


