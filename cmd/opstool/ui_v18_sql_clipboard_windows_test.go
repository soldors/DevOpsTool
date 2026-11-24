package main

// ui_v18_sql_clipboard_windows_test.go · day-v18 D4: 系统剪贴板真实读回（合成值）。
//
// 用既有 setClipboardText(CF_UNICODETEXT) 写入合成测试值（含中文/换行），随后由另一独立 PowerShell
// 进程 Get-Clipboard 读回核对。真实剪贴板由系统拥有，测试进程退出后仍可被独立进程读取。
// 真实 IME 组合输入需交互前台（本机 IME=微软拼音），见 RESULT 的 IME 链 PARTIAL。

import (
	"os"
	"testing"
)

func requireSystemClipboardTest(t *testing.T) {
	t.Helper()
	if os.Getenv("OPSTOOL_TEST_SYSTEM_CLIPBOARD") != "1" {
		t.Skip("requires an isolated desktop and OPSTOOL_TEST_SYSTEM_CLIPBOARD=1")
	}
}

func TestD4SetClipboardSynthetic(t *testing.T) {
	requireSystemClipboardTest(t)
	// 合成测试值：中文 + 换行 + 引号，非真实业务数据。
	val := "夜测合成值行1\t中文,值\n第二行 \"q\""
	if !setClipboardText(0, val) {
		t.Fatalf("setClipboardText failed")
	}
	t.Logf("clipboard set: %q", val)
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
