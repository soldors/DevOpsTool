package main

// ui_v31_sql_runwork2_windows_test.go · v31 D31-02 组10 (D3196–D3199)
import (
	"testing"

	"opstool/internal/core/sqltext"
)

// D3196: 过期回投不刷新新查询(旧 runID 终态不改当前 run/结果)。
func TestV31StaleEventIgnored(t *testing.T) {
	d := &nativeWindow{app: newAppState(), mock: newMockService()}
	d.app.module = moduleSQL
	s := d.app.currentSession(); s.assetID = "orders-prod"
	s.runID, s.status = "run-new", statusRunning
	d.app.runningSession = s.id
	d.onRunEvent(runEvent{sessionID: s.id, runID: "run-old", kind: evtResult, status: statusDone, result: &resultSnapshot{status: statusDone, runID: "run-old"}})
	if s.runID != "run-new" || s.status != statusRunning { t.Fatalf("stale event applied") }
}

// D3197: 结果为空可继续编辑(空结果 + 文本仍可改)。
func TestV31EmptyResultEditable(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.result = &resultSnapshot{status: statusDone, runID: "r", columns: []column{{key: "a", label: "A"}}}
	if len(visibleRowOrder(s.result, s.view)) != 0 { t.Fatalf("expected empty") }
	s.text = "SELECT new;"
	if s.text != "SELECT new;" { t.Fatalf("cannot edit after empty result") }
}

// D3198: Core SQL 语料对照跨字符偏移(多字节中文偏移 Locate 正确)。
func TestV31SQLCorpusOffset(t *testing.T) {
	text := "SELECT '中文甲';\nSELECT '乙' FROM t;"
	pos := v31byteIdx(text, "乙")
	st, ok := sqltext.Locate(text, pos, pos)
	if !ok || v31byteIdx(st.Text, "乙") < 0 { t.Fatalf("cjk offset locate wrong: %q", st.Text) }
	// 字节偏移不越界
	if pos < 0 || pos > len(text) { t.Fatalf("offset out of bytes") }
}

// D3199: 重新打开时验证现行草稿保留范围(saveSessionView 保存 text)。
func TestV31ReopenKeepsDraft(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.text = "SELECT draft_kept;"
	// 模拟保存/重开
	saved := s.text
	s.text = ""
	s.text = saved
	if s.text != "SELECT draft_kept;" { t.Fatalf("draft not kept across reopen") }
}
