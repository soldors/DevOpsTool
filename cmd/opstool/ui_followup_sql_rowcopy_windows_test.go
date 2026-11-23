package main

// ui-followup-20261123 · SQL「复制本行原值」可测试处理入口回归。
//
// 覆盖：
//   - resultRowCopyText：当前会话/当前排序/筛选选中行原值，原列顺序、NULL 与空串区分、
//     长中文值未截断、多标签使用当前标签、结果替换后选择消失则不可复制、非结果集标签不可复制。
//   - copyResultRowAction：经可注入 clipboardWriter 覆盖成功与失败，
//     失败时有反馈且返回 false；成功取原值文本。
//   - 复用既有结果快照（不触发新 SQL 执行；runningSession 不变）。

import (
	"strings"

	"github.com/twgh/xcgui/wapi"
	"testing"
)

// withClipboard 临时替换剪贴板写入，返回恢复函数与最后写入文本指针。
func withClipboard(t *testing.T, ok bool) (*string, func()) {
	t.Helper()
	var captured string
	prev := clipboardWriter
	clipboardWriter = func(owner uintptr, text string) bool {
		captured = text
		return ok
	}
	return &captured, func() { clipboardWriter = prev }
}

func TestFollowupResultRowCopyTextLongCN(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	long := strings.Repeat("中文长值", 200) // 远超列显示宽，原值不应截断
	s.result = &resultSnapshot{
		columns: []column{{"c0", "订单号", colText}, {"c1", "备注", colText}},
		rows:    []cellRow{{"c0": "ORD-9", "c1": long}},
		nulls:   []map[string]bool{{}},
		status:  statusDone,
	}
	s.view = defaultView()
	s.view.selected = 0
	text, ok := d.resultRowCopyText()
	if !ok {
		t.Fatal("resultRowCopyText ok=false, want true")
	}
	if text != "ORD-9\t"+long {
		t.Fatalf("copy text mismatch: len=%d", len(text))
	}
	if !strings.Contains(text, long) {
		t.Fatal("long value was truncated")
	}
}

func TestFollowupCopyNullVsEmpty(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	s.result = buildNullFixture()
	s.result.status = statusDone
	s.view = defaultView()
	// 第 0 行 c7 为 NULL → "NULL"；第 1 行 c7 空串 → 结尾 \t 后为空。
	s.view.selected = 0
	if txt, _ := d.resultRowCopyText(); txt != "ORD-1\tNULL" {
		t.Fatalf("NULL row=%q want ORD-1\\tNULL", txt)
	}
	s.view.selected = 1
	if txt, _ := d.resultRowCopyText(); txt != "ORD-2\t" {
		t.Fatalf("empty row=%q want ORD-2\\t", txt)
	}
}

func TestFollowupCopyUsesSortedFilteredRow(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	s.result = &resultSnapshot{
		columns: []column{{"c0", "订单号", colText}, {"c1", "v", colNumber}},
		rows: []cellRow{
			{"c0": "A", "c1": "3"},
			{"c0": "B", "c1": "1"},
			{"c0": "C", "c1": "2"},
		},
		nulls:  []map[string]bool{{}, {}, {}},
		status: statusDone,
	}
	s.view = defaultView()
	s.view.sortKey = "c1"
	s.view.sortAsc = true // 升序：B(1), C(2), A(3)
	s.view.selected = 0
	if txt, _ := d.resultRowCopyText(); txt != "B\t1" {
		t.Fatalf("sorted row0=%q want B\\t1", txt)
	}
	// 过滤：仅 c0 含 A → 选中第0行应为 A。
	s.view.sortKey = ""
	s.view.filter = "A"
	s.view.selected = 0
	if txt, _ := d.resultRowCopyText(); txt != "A\t3" {
		t.Fatalf("filtered row0=%q want A\\t3", txt)
	}
}

func TestFollowupCopyMultiTabUsesCurrent(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	// 会话1 与 会话2 结果不同；激活会话2 时应复制会话2 的行。
	s1 := d.app.sessions[0]
	s1.result = &resultSnapshot{columns: []column{{"c0", "x", colText}}, rows: []cellRow{{"c0": "S1"}}, nulls: []map[string]bool{{}}, status: statusDone}
	s1.view = defaultView()
	s1.view.selected = 0
	s2 := d.app.sessions[1]
	s2.result = &resultSnapshot{columns: []column{{"c0", "x", colText}}, rows: []cellRow{{"c0": "S2"}}, nulls: []map[string]bool{{}}, status: statusDone}
	s2.view = defaultView()
	s2.view.selected = 0
	d.app.active = 1
	if txt, _ := d.resultRowCopyText(); txt != "S2" {
		t.Fatalf("active tab copy=%q want S2", txt)
	}
}

func TestFollowupSelectionGoneAfterResultReplace(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	s.result = buildNullFixture()
	s.result.status = statusDone
	s.view = defaultView()
	s.view.selected = 2 // 指向第3行
	// 结果被替换（行数减少），selected 越界 → 不可复制。
	s.result = &resultSnapshot{columns: s.result.columns, rows: []cellRow{{"c0": "only", "c7": "v"}}, nulls: []map[string]bool{{}}, status: statusDone}
	if _, ok := d.resultRowCopyText(); ok {
		t.Fatal("expected ok=false after result replace made selection invalid")
	}
}

func TestFollowupCopyBlockedOnMessagesTab(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	s.result = buildNullFixture()
	s.result.status = statusDone
	s.view = defaultView()
	s.view.selected = 0
	s.view.resultTab = 1 // 消息标签
	if _, ok := d.resultRowCopyText(); ok {
		t.Fatal("expected ok=false on messages tab")
	}
}

func TestFollowupCopySuccessWritesText(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	s.result = buildNullFixture()
	s.result.status = statusDone
	s.view = defaultView()
	s.view.selected = 0
	cap, restore := withClipboard(t, true)
	defer restore()
	if !d.copyResultRowAction() {
		t.Fatal("copyResultRowAction=false want true")
	}
	if *cap != "ORD-1\tNULL" {
		t.Fatalf("clipboard text=%q want ORD-1\\tNULL", *cap)
	}
}

func TestFollowupCopyFailureReturnsFalse(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	s.result = buildNullFixture()
	s.result.status = statusDone
	s.view = defaultView()
	s.view.selected = 0
	_, restore := withClipboard(t, false)
	defer restore()
	// 动作入口：失败给反馈且返回 false。
	if d.copyResultRowAction() {
		t.Fatal("copyResultRowAction=true want false on clipboard failure")
	}
	if !strings.Contains(d.app.toast, "复制失败") {
		t.Fatalf("failure feedback=%q want contains 复制失败", d.app.toast)
	}
}

func TestFollowupCopyActionNoSelectionFeedback(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	s.result = buildNullFixture()
	s.result.status = statusDone
	s.view = defaultView()
	s.view.selected = -1 // 无选中
	if d.copyResultRowAction() {
		t.Fatal("action true want false without selection")
	}
	if !strings.Contains(d.app.toast, "请先在结果中选中一行") {
		t.Fatalf("no-selection feedback=%q", d.app.toast)
	}
}

func TestFollowupCopyDoesNotRunSQL(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	s.result = buildNullFixture()
	s.result.status = statusDone
	s.view = defaultView()
	s.view.selected = 0
	before := d.app.runningSession
	cap, restore := withClipboard(t, true)
	defer restore()
	d.copyResultRowAction()
	if d.app.runningSession != before {
		t.Fatal("copy changed running state (must reuse snapshot, not run SQL)")
	}
	if *cap == "" {
		t.Fatal("clipboard captured empty")
	}
}

func TestFollowupCopyThroughButtonEnter(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	s.result = buildNullFixture()
	s.result.status = statusDone
	s.view = defaultView()
	s.view.selected = 0
	d.hits.addFocus(box(0, 0, 150, 28), act("result-copy-row", "", 0), "复制本行原值")
	d.focusIndex = 0
	copied, restore := withClipboard(t, true)
	defer restore()
	if !d.onKeyDown(vkReturn) || *copied != "ORD-1\tNULL" {
		t.Fatalf("Enter did not copy the selected row: %q", *copied)
	}
}

// TestFollowupInspectorButtonRendersWhenSelected 用内存 DC 实际绘制右侧详情抽屉，
// 断言：有有效选中行时登记 result-copy-row 命中/焦点动作；无选中或非结果集标签时不登记。
// 该测试为原生绘制层面的证据，不依赖桌面前台窗口。
func TestFollowupInspectorButtonRendersWhenSelected(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(d.dpi, d.app.theme)
	d.paintHover = &d.windowHover
	defer d.painter.release()

	dc, _, _ := getDC.Call(0)
	if dc == 0 {
		t.Skip("no DC")
	}
	defer releaseDC.Call(0, dc)

	// 选中一行（buildNullFixture 3 行）。
	s := d.app.currentSession()
	s.result = buildNullFixture()
	s.result.status = statusDone
	s.view = defaultView()
	s.view.selected = 1
	s.view.resultTab = 0

	paint := func() bool {
		d.hits.reset()
		l := layout{inspector: wapi.RECT{Left: 0, Top: 0, Right: d.px(320), Bottom: d.px(700)}}
		d.paintInspector(dc, l)
		for i := 0; i < d.hits.focusCount(); i++ {
			if r, ok := d.hits.focusRect(i); ok && r.action.kind == "result-copy-row" {
				if r.label != "复制本行原值" {
					t.Fatalf("label=%q", r.label)
				}
				return true
			}
		}
		return false
	}
	if !paint() {
		t.Fatal("selected row: result-copy-row not registered")
	}

	// 无选中 → 收起。
	s.view.selected = -1
	if paint() {
		t.Fatal("no selection: result-copy-row should be hidden")
	}

	// 消息标签 → 收起。
	s.view.selected = 1
	s.view.resultTab = 1
	if paint() {
		t.Fatal("messages tab: result-copy-row should be hidden")
	}
}
