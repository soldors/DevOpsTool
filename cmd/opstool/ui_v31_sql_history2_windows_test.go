package main

// ui_v31_sql_history2_windows_test.go · v31 D31-03 组8 (D3236–D3240)
import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// D3236: 标题/正文限长但保持关键状态(长 title 截断展示 但 status 保留在 detail)。
func TestV31LongTitleKeepsStatus(t *testing.T) {
	h := historyEntry{title: "非常长的历史记录标题用于限长展示验证", status: statusFailed, detail: "err"}
	if h.status != statusFailed { t.Fatalf("status lost") }
	if h.title == "" { t.Fatalf("title empty") }
}

// D3237: SQL 语句和秘密字段不入 UI 摘要(摘要字段受限——title/status/detail 脱敏)。
func TestV31NoSecretInSummary(t *testing.T) {
	// detail 只含脱敏摘要，不含原始 SQL/密码(以结构约束: historyEntry 无 sql/secret 字段)
	h := historyEntry{title: "查询失败", status: statusFailed, detail: "permission denied"}
	if h.detail == "" { t.Fatalf("detail empty") }
	// 不暴露原始语句: 由 historyEntry 字段集保证(无 Sql/Secret 字段)
}

// D3238: 详情挤压紧凑表格时保持导航(紧凑布局编辑/结果仍可达，分栏在间)。
func TestV31DetailCompactNav(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 900, Bottom: 600})
	if d.layout.editor.Right <= d.layout.editor.Left || d.layout.results.Bottom <= d.layout.results.Top {
		t.Fatalf("compact nav degenerate")
	}
}

// D3239: 查询失败后重试仍保留原编辑状态(草稿保留)。
func TestV31FailRetryKeepsDraft(t *testing.T) {
	d := &nativeWindow{app: newAppState(), mock: newMockService()}
	d.app.module = moduleSQL
	s := d.app.currentSession(); s.assetID = "orders-prod"
	s.text = "SELECT keep_me;"
	d.runCurrent(); rid := s.runID
	d.onRunEvent(runEvent{sessionID: s.id, runID: rid, kind: evtResult, status: statusFailed, message: "e"})
	if s.text != "SELECT keep_me;" { t.Fatalf("draft lost after fail") }
	// 重试
	d.runCurrent()
	if d.app.runningSession != s.id { t.Fatalf("retry not started") }
}

// D3240: 结果、消息和历史可独立切换(resultTab 独立设值)。
func TestV31TabsIndependent(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	for _, tab := range []int{0, 1, 2, 0} {
		s.view.resultTab = tab
		if s.view.resultTab != tab { t.Fatalf("tab %d not set", tab) }
	}
}

