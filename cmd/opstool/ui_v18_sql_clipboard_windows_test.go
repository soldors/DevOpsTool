package main

// ui_v18_sql_clipboard_windows_test.go · day-v18 D4: 系统剪贴板真实读回（合成值）。
//
// 原生剪贴板测试只在非交互窗口站读回合成值，外部交互桌面无法读取该窗口站的剪贴板。
// 真实 IME 组合输入需交互前台（本机 IME=微软拼音），见 RESULT 的 IME 链 PARTIAL。

import (
	"os"
	"testing"
)

func requireSystemClipboardTest(t *testing.T) {
	t.Helper()
	if os.Getenv("OPSTOOL_TEST_SYSTEM_CLIPBOARD") != "1" {
		t.Skip("use scripts/run-test-hidden.ps1 -NativeClipboard for the isolated Win32 clipboard")
	}
	if isolatedClipboard != nil {
		t.Fatal("native test unexpectedly using memory clipboard")
	}
}

func TestD4SetClipboardSynthetic(t *testing.T) {
	requireSystemClipboardTest(t)
	// 合成测试值：中文 + 换行 + 引号，非真实业务数据。
	val := "夜测合成值行1\t中文,值\n第二行 \"q\""
	if !setClipboardText(0, val) {
		t.Fatalf("setClipboardText failed")
	}
	if got := getClipboardText(0); got != val {
		t.Fatalf("clipboard readback: %q", got)
	}
}

// 复制结果行路径：选中行→copyResultRowAction 走 setClipboardText（真实剪贴板写）。
func TestD4CopyResultRowWritesClipboard(t *testing.T) {
	requireSystemClipboardTest(t)
	d := &nativeWindow{app: newAppState(), hwnd: 0}
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "d4",
		columns: []column{{key: "a", label: "名称"}, {key: "b", label: "值"}},
		rows:    []cellRow{{"a": "合成中文", "b": "42"}}}
	s.view.selected = 0
	if !d.copyResultRowAction() {
		t.Fatalf("copyResultRowAction returned false")
	}
	t.Logf("copied row to clipboard")
}
