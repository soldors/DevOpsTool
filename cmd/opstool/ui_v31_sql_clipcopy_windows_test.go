package main

// ui_v31_sql_clipcopy_windows_test.go · v31 D31-03 组4 (D3216–D3220)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v31cc() (*nativeWindow, *session) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession(); s.assetID = "orders-prod"; s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "r", columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "甲"}, {"a": "乙"}}}
	s.result.nulls = []map[string]bool{{}, {}}
	s.view.selected = 0
	return d, s
}

// D3216: Ctrl+C 与输入焦点不冲突(输入焦点时 copyResultRowShortcut 返回 false)。
func TestV31CtrlCInputNoConflict(t *testing.T) {
	d, _ := v31cc()
	d.hits.reset(); d.hits.addFocus(box(0, 0, 120, 20), act("filter", "", 0), "筛选"); d.focusIndex = len(d.hits.regions) - 1
	if d.copyResultRowShortcut() { t.Fatalf("ctrl+c should not copy under input focus") }
}

// D3217: 剪贴板失败反馈和重试(copyResultRowAction 失败 false，恢复写一次)。
func TestV31ClipFailRetry(t *testing.T) {
	old := clipboardWriter; defer func() { clipboardWriter = old }()
	d, _ := v31cc()
	clipboardWriter = func(owner uintptr, text string) bool { return false }
	if d.copyResultRowAction() { t.Fatalf("should fail") }
	writes := 0
	clipboardWriter = func(owner uintptr, text string) bool { writes++; return true }
	if !d.copyResultRowAction() || writes != 1 { t.Fatalf("retry wrong writes=%d", writes) }
}

// D3219: 关闭详情后回到来源行或网格(focusAfterPaint 对象/搜索)。
func TestV31DetailCloseRefocus(t *testing.T) {
	d, s := v31cc()
	s.object, s.objectAsset = "sales.orders", "orders-prod"
	d.app.inspector = true
	d.closeInspector()
	if d.focusAfterPaint.kind != "object" { t.Fatalf("close detail no refocus") }
}

// D3220: 确认复制未触发查询任务(runningSession 不变 -1)。
func TestV31CopyNoQuery(t *testing.T) {
	old := clipboardWriter; defer func() { clipboardWriter = old }()
	clipboardWriter = func(owner uintptr, text string) bool { return true }
	d, _ := v31cc()
	before := d.app.runningSession
	d.copyResultRowAction()
	if d.app.runningSession != before || d.app.runningSession != -1 { t.Fatalf("copy triggered query") }
}
