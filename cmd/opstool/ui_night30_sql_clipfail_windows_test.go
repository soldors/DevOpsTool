package main

// ui_night30_sql_clipfail_windows_test.go · night-v30 D41: 剪贴板失败与重新复制。
//
// 注入 clipboardWriter 失败：窗口可继续操作、反馈准确(不崩溃)；恢复后仅复制当前选中行一次(内容正确)。
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestN30ClipboardFailRetry(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	s := d.app.currentSession()
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "c", columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "行一"}, {"a": "行二"}}}
	s.result.nulls = []map[string]bool{{}, {}}
	s.view.selected = 1
	// 失败注入
	old := clipboardWriter
	clipboardWriter = func(owner uintptr, text string) bool { return false }
	ok := d.copyResultRowAction()
	if ok { t.Fatalf("copy should fail under injected failure") }
	// 恢复后仅复制当前选中行(行二)一次
	writes := 0
	last := ""
	clipboardWriter = func(owner uintptr, text string) bool { writes++; last = text; return true }
	ok = d.copyResultRowAction()
	if !ok || writes != 1 || !strings.Contains(last, "行二") {
		t.Fatalf("retry copy wrong: ok=%v writes=%d last=%q", ok, writes, last)
	}
	clipboardWriter = old
}

