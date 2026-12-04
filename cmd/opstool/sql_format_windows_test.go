package main

// SQL 编辑器 v4：格式化入口、行号栏宽度、EOL/编码读数的原生验收。

import (
	"strings"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

// TestSQLFormatCurrentSQLAndUndo 工具带格式化对真实 Scintilla 缓冲区生效，且一次撤销还原。
func TestSQLFormatCurrentSQLAndUndo(t *testing.T) {
	d, s, pane := completionTestWindow(t)
	pane.SetText("select id, name from users where id = 1")
	pane.SetCaret(7)
	d.formatCurrentSQL()
	got := pane.GetText()
	if got != "SELECT id, name\nFROM users\nWHERE id = 1" {
		t.Fatalf("formatted text=%q", got)
	}
	pane.Undo()
	if back := pane.GetText(); back != "select id, name from users where id = 1" {
		t.Fatalf("single undo did not restore original: %q", back)
	}
	if s == nil || d.panes[s.id] != pane {
		t.Fatal("pane ownership changed")
	}
}

// TestSQLFormatSelectionOnly 有选区时只改选区，其余内容逐字保留。
func TestSQLFormatSelectionOnly(t *testing.T) {
	d, _, pane := completionTestWindow(t)
	const head = "-- 头部注释，不得改动\n"
	const tail = "\n-- 尾部注释，不得改动\n"
	body := "select 1\n"
	script := head + body + tail
	pane.SetText(script)
	start := len(head)
	pane.SetSelection(start+len(body), start)
	d.formatCurrentSQL()
	if got := pane.GetText(); got != head+"SELECT 1\n"+tail {
		t.Fatalf("selection format leaked outside range: %q", got)
	}
	if anchor, caret := pane.SelectionEndpoints(); anchor != start+len(body) || caret != start {
		t.Fatalf("reverse selection not preserved: %d, %d", anchor, caret)
	}
}

// TestSQLFormatUnsupportedKeepsText 不闭合结构保留原文并提示。
func TestSQLFormatUnsupportedKeepsText(t *testing.T) {
	d, _, pane := completionTestWindow(t)
	const broken = "select 'unterminated"
	pane.SetText(broken)
	d.formatCurrentSQL()
	if got := pane.GetText(); got != broken {
		t.Fatalf("unsupported syntax modified text: %q", got)
	}
	if !strings.Contains(d.app.toast, "保留原文") {
		t.Fatalf("missing hint: %q", d.app.toast)
	}
}

// TestSQLLineNumberGutterGrowsForTenThousandLines 行号栏容纳万行且不裁切。
func TestSQLLineNumberGutterGrowsForTenThousandLines(t *testing.T) {
	_, _, pane := completionTestWindow(t)
	pane.SetText("select 1")
	small := pane.MarginWidth()
	var b strings.Builder
	for i := 0; i < 12000; i++ {
		b.WriteString("select 1;\n")
	}
	pane.SetText(b.String())
	large := pane.MarginWidth()
	if large <= small {
		t.Fatalf("gutter did not grow: %d -> %d", small, large)
	}
	if large < 40 {
		t.Fatalf("gutter too narrow for 5-digit lines: %d", large)
	}
	if large > 120 {
		t.Fatalf("gutter unexpectedly wide: %d", large)
	}
}

// TestSQLEOLAndEncodingReadouts 状态栏读数来自真实编辑器（CRLF/LF 与编码）。
func TestSQLEOLAndEncodingReadouts(t *testing.T) {
	_, _, pane := completionTestWindow(t)
	pane.SetText("select 1\r\nselect 2\r\n")
	if pane.LineCount() != 3 {
		t.Fatalf("line count=%d", pane.LineCount())
	}
	if mode := pane.EOLMode(); mode != 0 {
		t.Fatalf("unexpected EOL mode %d", mode)
	}
	if pane.Encoding() != 65001 {
		t.Fatalf("unexpected encoding %d", pane.Encoding())
	}
	pane.SetText("select 1\nselect 2\n")
	if mode := pane.EOLMode(); mode != 2 {
		t.Fatalf("LF should remain the editor's insertion mode, got %d", mode)
	}
}

func TestSQLEditorAutoIndentsNativeEnter(t *testing.T) {
	_, _, pane := completionTestWindow(t)
	const first = "  SELECT 1"
	// 高负载下 Scintilla 偶发延迟应用文档内容与键盘消息：先把前置文本落到
	// 文档里（有界重试），再在同一时间窗内重试回车。断言仍是严格文本相等，
	// 真实回归（换行丢失缩进）会立刻以 got 值失败。
	applyDeadline := time.Now().Add(time.Second)
	pane.SetText(first)
	for pane.GetText() != first && time.Now().Before(applyDeadline) {
		pane.SetText(first)
		time.Sleep(2 * time.Millisecond)
	}
	if got := pane.GetText(); got != first {
		t.Fatalf("precondition: editor text=%q want %q", got, first)
	}
	pane.SetCaret(len(first))

	deadline := time.Now().Add(time.Second)
	var got string
	for {
		wapi.SendMessageW(pane.Hwnd(), 0x0100, 0x0d, 1) // WM_KEYDOWN, VK_RETURN
		got = pane.GetText()
		if got == first+"\n  " {
			break
		}
		// 已经被处理但结果不对：真实回归，立即失败（不靠重试掩盖）。
		if got != first {
			t.Fatalf("newline lost the current indentation: %q", got)
		}
		if time.Now().After(deadline) {
			t.Fatalf("editor did not process the Enter key: %q", got)
		}
		time.Sleep(2 * time.Millisecond)
	}
}
