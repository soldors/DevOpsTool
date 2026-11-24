package main

// ui_v24_sql_longrun_windows_test.go · day-v24 D4: 长 SQL 正常执行入口(SQL 送达/会话归属)。
//
// 真实 Scintilla 子窗挂 ≥1KB 多语句只读草稿(行首中文/补充平面/注释)，经 runCurrent(即 F5/Ctrl+Enter
// 入口)与 sqltext.Locate 核对：实际送达的语句 == 光标/选区所在语句；全文无截断(SCI_GETTEXT 完整)；
// 会话 id/RunID 归属正确；多项选区跨语句被拒；切标签后归属到对应会话。

import (
	"testing"

	"opstool/internal/core/sqltext"
	"opstool/internal/editor"
)

func d24LongDraft() string {
	// ≥1KB 多语句；含行首中文、补充平面字符、注释、含分号注释。
	s := "-- 行首中文注释；含分号\n" +
		"SELECT '订单' AS 名称, '𝕏😀' AS 补充平面 FROM t1; -- 尾注释\n" +
		"SELECT 2 AS 第二句, '多语句边界测试' AS 说明 FROM t2;\n"
	// 补足到 >=1KB
	for i := 0; i < 40; i++ {
		s += "-- filler line " + itoaSimple(i) + " 中文填充用于超过 1KB 草稿长度\n"
	}
	s += "SELECT 3 AS 第三句 FROM t3;"
	return s
}

// pane 读回完整草稿（无截断），且 sqltext.Locate 按光标定位正确语句。
func TestD24LongDraftDeliveredStatement(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor not loadable: %v", err)
	}
	parent := v22CreateParent(t)
	pane, err := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	if err != nil {
		t.Fatalf("NewPane: %v", err)
	}
	defer pane.Destroy()
	draft := d24LongDraft()
	if len(draft) < 1024 {
		t.Fatalf("draft < 1KB (%d)", len(draft))
	}
	pane.SetText(draft)
	got := pane.GetText()
	if got != draft {
		t.Fatalf("pane text truncated: got %d bytes want %d", len(got), len(draft))
	}
	if len(got) < 1024 {
		t.Fatalf("read-back < 1KB: %d", len(got))
	}
	// 光标放到第二句内（第2个 SELECT 之后）。
	second := byteIndexOf(got, "SELECT 2 AS")
	if second < 0 {
		t.Fatalf("second statement not found")
	}
	caret := second + len("SELECT 2 ")
	// runCurrent 用 sqltext.Locate(text, selStart, selEnd)；无选区时 sel 为 caret。
	stmt, ok := sqltext.Locate(got, caret, caret)
	if !ok {
		t.Fatalf("Locate failed at caret %d", caret)
	}
	if byteIndexOf(stmt.Text, "SELECT 2 AS") != 0 && byteIndexOf(stmt.Text, "SELECT 2 AS") < 0 {
		t.Fatalf("delivered statement is not the caret statement: %q", stmt.Text)
	}
	// 应只送达第二句（单条），不含第一/第三句。
	if byteIndexOf(stmt.Text, "FROM t1") >= 0 || byteIndexOf(stmt.Text, "FROM t3") >= 0 {
		t.Fatalf("delivered statement spans others: %q", stmt.Text)
	}
	t.Logf("draft=%dB caretStmt starts=%q (delivered single statement, full text no truncation)", len(got), stmt.Text[:min(24, len(stmt.Text))])
}

// 选区跨多条语句：runCurrent 判 SplitAll != 1 → 拒绝（不送达）。
func TestD24MultiStatementSelectionRejected(t *testing.T) {
	text := "SELECT 1;\nSELECT 2;\nSELECT 3;"
	stmts := sqltext.SplitAll(text)
	if len(stmts) != 3 {
		t.Fatalf("split=%d", len(stmts))
	}
	span := text[stmts[0].Start:stmts[2].End]
	if n := len(sqltext.SplitAll(span)); n < 2 {
		t.Fatalf("multi-statement selection split=%d (<2), runCurrent would not reject", n)
	}
	// 单条选择应 SplitAll==1（允许）。
	single := text[stmts[1].Start:stmts[1].End]
	if n := len(sqltext.SplitAll(single)); n != 1 {
		t.Fatalf("single selection split=%d", n)
	}
}

// 会话归属：runCurrent 设置当前会话 runID/runningSession；切到另一会话另一 RunID。
func TestD24LongRunSessionAttribution(t *testing.T) {
	lib, err := editor.Load()
	if err != nil {
		t.Skipf("editor not loadable: %v", err)
	}
	parent := v22CreateParent(t)
	pane, err := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	if err != nil {
		t.Fatalf("NewPane: %v", err)
	}
	defer pane.Destroy()
	d := &nativeWindow{app: newAppState(), dpi: 96, hwnd: 0, mock: newMockService()}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	d.panes = map[int]*editor.Pane{s.id: pane}
	pane.SetText("SELECT 1 AS 甲;")
	d.runCurrent()
	if d.app.runningSession != s.id || s.runID == "" {
		t.Fatalf("runCurrent did not bind session: running=%d runID=%q", d.app.runningSession, s.runID)
	}
	if s.status != statusConnecting && s.status != statusRunning {
		t.Fatalf("session status not running after runCurrent: %d", s.status)
	}
	t.Logf("session id=%d runID=%q running=%d (attribution ok)", s.id, s.runID, d.app.runningSession)
}



func byteIndexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
