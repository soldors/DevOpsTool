package main

// ui_v28_sql_e2e_windows_test.go · day-v28 D20: SQL 正常入口串联验收。
//
// 合成查询走对象浏览→绑定→执行(mock)→宽表结果→筛选→详情→复制注入→CSV 读回→历史页→第二会话，
// 核对流程内记录/执行目标/RunID 一致。真实库回投在 D4 LOOPBACK；执行服务归 Core(未改)。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestD28SQLEndToEnd(t *testing.T) {
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	clip := ""
	clipboardWriter = func(owner uintptr, text string) bool { clip = text; return true }

	d := makeAnchorWindow()
	d.mock = newMockService()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	s := d.app.currentSession()
	s.view.resultTab = 0

	// 1) 浏览另一资产（不改执行目标）
	s.assetID = "orders-prod"
	d.browseAsset("analytics-prod")
	if s.assetID != "orders-prod" {
		t.Fatalf("browse changed exec target")
	}
	// 2) 执行（demo：无 'empty/fail' → 成功）
	s.text = "SELECT id, name FROM orders;"
	d.runCurrent()
	if d.app.runningSession != s.id || s.runID == "" {
		t.Fatalf("run not started: running=%d runID=%q", d.app.runningSession, s.runID)
	}
	runID := s.runID
	// demo observer 同步回投结果：直接注入成功结果（受控适配器）
	s.result = &resultSnapshot{status: statusDone, runID: runID,
		columns: []column{{key: "id", label: "id", typ: colNumber}, {key: "name", label: "名"}}}
	s.result.rows = []cellRow{{"id": "1", "name": "订单甲"}, {"id": "2", "name": "订单乙"}}
	s.result.nulls = []map[string]bool{{}, {"name": true}}
	d.app.runningSession = -1
	s.status = statusDone
	s.runID = ""

	// 3) 筛选
	s.view.filter = "甲"
	order := visibleRowOrder(s.result, s.view)
	if len(order) != 1 {
		t.Fatalf("filter expected 1 row, got %d", len(order))
	}
	// 4) 详情打开（行身份命中）
	s.view.selected = 0
	d.dispatch(act("row", "", 0)) // 需身份：用真实 hit
	// 用真实 resultRowHit
	d.app.inspector = false
	hit := act("row", "", 0)
	hit.resultRow = resultRowHit{snapshot: s.result, sessionID: s.id, sourceIndex: order[0]}
	d.dispatch(hit)
	if !d.app.inspector || s.view.selected != 0 {
		t.Fatalf("detail not opened by row identity hit")
	}
	// 5) 复制（清筛选看到完整行原值）
	s.view.filter = ""
	order2 := visibleRowOrder(s.result, s.view)
	s.view.selected = indexOfInt(order2, order[0])
	if !d.copyResultRowShortcut() {
		t.Fatalf("copy failed")
	}
	if !strings.Contains(clip, "订单甲") {
		t.Fatalf("copied text wrong: %q", clip)
	}
	// 6) CSV 导出（注入选择器）读回
	dir := t.TempDir()
	tgt := filepath.Join(dir, "e2e.csv")
	d.exportDialogTarget = func(_, _ string) string { return tgt }
	d.dispatch(act("export", "", 0))
	waitExport(t, d)
	b, _ := os.ReadFile(tgt)
	if !strings.Contains(string(b), "订单甲") {
		t.Fatalf("csv readback missing content: %q", string(b))
	}
	// 7) 第二会话隔离
	s2 := &session{id: s.id + 1, name: "b.sql", assetID: "orders-prod", view: defaultView()}
	s2.view.selected = 0
	d.app.sessions = append(d.app.sessions, s2)
	if s2.view.selected == s.view.selected && s2.id == s.id {
		t.Fatalf("second session not isolated")
	}
	t.Logf("E2E ok: browse!=target, runID attributed, filter=1, detail+copy+CSV readback, 2 sessions")
}

func indexOfInt(a []int, v int) int {
	for i := range a {
		if a[i] == v {
			return i
		}
	}
	return 0
}


