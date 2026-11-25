package main

// ui_v28_sql_clipfail_windows_test.go · day-v28 D36: 剪贴板占用与重试。
//
// 注入 ClipboardWriter 失败：copyResultRowAction 返回 false、给出反馈、窗口可继续；恢复后二次点击仅写入
// 当前选中记录一次(内容正确)。不写入非当前记录。
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestD28ClipboardFailRetry(t *testing.T) {
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	s := d.app.currentSession()
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "c", columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "甲"}, {"a": "乙"}}}
	s.result.nulls = []map[string]bool{{}, {}}
	s.view.selected = 1
	// 失败注入
	clipboardWriter = func(owner uintptr, text string) bool { return false }
	if ok := d.copyResultRowAction(); ok {
		t.Fatalf("copy should fail under injected failure")
	}
	// 恢复后二次点击仅写当前行一次
	writes := 0
	last := ""
	clipboardWriter = func(owner uintptr, text string) bool { writes++; last = text; return true }
	if ok := d.copyResultRowAction(); !ok || writes != 1 || !strings.Contains(last, "乙") {
		t.Fatalf("retry wrong: ok=%v writes=%d last=%q", ok, writes, last)
	}
}
