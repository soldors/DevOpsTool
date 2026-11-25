package main

// ui_v31_sql_runwork_windows_test.go · v31 D31-02 只读执行 组9 (D3191–D3195)
import (
	"testing"

	"opstool/internal/core/sqltext"
)

func v31run() *nativeWindow {
	d := &nativeWindow{app: newAppState(), mock: newMockService()}
	d.app.module = moduleSQL
	s := d.app.currentSession(); s.assetID = "orders-prod"
	return d
}

// D3191: F5 执行当前语句：绑定目标保持。
func TestV31F5KeepsTarget(t *testing.T) {
	d := v31run(); s := d.app.currentSession()
	s.text = "SELECT 1;"
	d.runCurrent()
	if s.assetID != "orders-prod" { t.Fatalf("target changed: %q", s.assetID) }
	if d.app.runningSession != s.id { t.Fatalf("not running") }
}

// D3192: Ctrl+Enter 执行正反向选区(反向选区定位到同一语句)。
func TestV31CtrlEnterReverseSel(t *testing.T) {
	text := "SELECT a FROM x; SELECT b FROM y;"
	b := v31byteIdx(text, "SELECT b")
	st, ok := sqltext.Locate(text, b+8, b) // 反向端点(归一化后仍定位 SELECT b)
	if !ok || v31byteIdx(st.Text, "SELECT b") < 0 { t.Fatalf("reverse selection statement wrong: %q", st.Text) }
}

// D3193: 失败后保留编辑器与结果视图(失败终态不清草稿与旧结果)。
func TestV31FailKeepsView(t *testing.T) {
	d := v31run(); s := d.app.currentSession()
	s.text = "SELECT fail;"
	s.result = &resultSnapshot{status: statusDone, runID: "old", columns: []column{{key: "a", label: "A"}}, rows: []cellRow{{"a": "v"}}}
	d.runCurrent(); rid := s.runID
	d.onRunEvent(runEvent{sessionID: s.id, runID: rid, kind: evtResult, status: statusFailed, message: "err"})
	if s.text != "SELECT fail;" { t.Fatalf("draft lost after fail") }
	if s.result == nil { t.Fatalf("old result cleared after fail") }
}

// D3194: 取消运行时切标签：终态归原会话。
func TestV31CancelSwitchAttribution(t *testing.T) {
	d := v31run(); s := d.app.currentSession()
	s.text = "SELECT 1;"
	d.runCurrent(); rid := s.runID
	// 新建会话切换
	s2 := &session{id: s.id + 1, name: "b", assetID: "orders-prod", view: defaultView()}
	d.app.sessions = append(d.app.sessions, s2); d.app.active = len(d.app.sessions) - 1
	d.onRunEvent(runEvent{sessionID: s.id, runID: rid, kind: evtResult, status: statusCanceled})
	if s.status != statusCanceled { t.Fatalf("cancel not attributed to original session") }
	if s2.status == statusCanceled { t.Fatalf("other session got cancel") }
}

// D3195: 只读提示与生产目标绑定独立(browse≠assetID; readOnly 标志)。
func TestV31ReadonlyProdIndependent(t *testing.T) {
	d := v31run(); s := d.app.currentSession()
	d.browseAsset("analytics-prod")
	if s.assetID != "orders-prod" { t.Fatalf("browse changed bind") }
	a := d.app.assetFor("orders-prod")
	if a == nil || !a.readOnly { t.Fatalf("readonly flag missing") }
}

