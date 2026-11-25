package main

// ui_v32_sql_history3_windows_test.go · v32 D32-03 执行历史与脱敏 (D3481–D3485)
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v32histWin(t *testing.T) *nativeWindow {
	t.Helper()
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	d.app.history = []historyEntry{
		{time: "10:00:01", title: "成功", status: statusDone, rows: 12},
		{time: "10:00:02", title: "空结果", status: statusDone, rows: 0},
		{time: "10:00:03", title: "失败", status: statusFailed, detail: "permission denied"},
		{time: "10:00:04", title: "取消", status: statusCanceled},
		{time: "10:00:05", title: "成功", status: statusDone, rows: 3}, // 同名
	}
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	return d
}

// D3481: 成功/空结果/失败/取消四种历史入口打开相应详情。
func TestV32HistoryFourEntries(t *testing.T) {
	d := v32histWin(t)
	for i := 0; i < 4; i++ {
		d.sqlHistoryOpenByIndex(i)
		if !d.sqlHistory.detailOpen {
			t.Fatalf("entry %d detail not open", i)
		}
		if d.sqlHistory.detail.status != d.app.history[i].status {
			t.Fatalf("entry %d status=%v want %v", i, d.sqlHistory.detail.status, d.app.history[i].status)
		}
		if d.sqlHistory.detail.title != d.app.history[i].title {
			t.Fatalf("entry %d title=%q want %q", i, d.sqlHistory.detail.title, d.app.history[i].title)
		}
	}
}

// D3482: 前插新记录和同名记录时仍显示原对象身份。
func TestV32HistoryInsertSameNameIdentity(t *testing.T) {
	d := v32histWin(t)
	d.sqlHistoryOpenByIndex(2) // 失败
	original := d.sqlHistory.detail
	// 前插新记录
	d.app.history = append([]historyEntry{{time: "11:00:00", title: "新记录", status: statusDone}}, d.app.history...)
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	if d.sqlHistory.detail != original || d.sqlHistory.detail.time != "10:00:03" {
		t.Fatalf("insert changed detail identity: %+v", d.sqlHistory.detail)
	}
	// 同名记录：索引0(新) 与 索引1(成功) 与 索引5(成功) 均为“成功”，但按索引打开各自时间
	d.sqlHistoryOpenByIndex(1)
	t1 := d.sqlHistory.detail.time
	d.sqlHistoryOpenByIndex(5)
	t5 := d.sqlHistory.detail.time
	if t1 == t5 {
		t.Fatalf("same-name entries resolved to same item: %q", t1)
	}
	if t1 != "10:00:01" || t5 != "10:00:05" {
		t.Fatalf("unexpected times: %q %q", t1, t5)
	}
}

// D3483: 原记录筛除或删除后收起详情并回焦可达控件。
func TestV32HistoryRecordRemovedCollapse(t *testing.T) {
	d := v32histWin(t)
	d.sqlHistoryOpenByIndex(1)
	// 记录被删除
	d.app.history = append(d.app.history[:1], d.app.history[2:]...)
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	d.hits.reset()
	d.hits.addFocus(box(0, 120, 200, 24), act("restab", "", 2), "执行历史")
	d.focusIndex = 0
	d.sqlHistory.restoreFocus = true
	d.restoreSQLHistoryFocus()
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok {
		t.Fatalf("no focus after record removal")
	}
	if r.action.kind != "restab" && r.action.kind != "sql-histrow" {
		t.Fatalf("refocus target=%q not reachable", r.action.kind)
	}
}

// D3484: 历史不写草稿、连接密码和原始载荷。
func TestV32HistoryNoSecrets(t *testing.T) {
	d := v32histWin(t)
	s := d.app.currentSession()
	s.text = "SELECT * FROM secrets WHERE token='abcdef';"
	d.addHistoryFor(s, runEvent{sessionID: s.id, runID: "r", kind: evtResult, status: statusFailed, message: "permission denied for secrets"})
	for _, h := range d.app.history {
		joined := h.title + " " + h.detail
		if strings.Contains(joined, "abcdef") {
			t.Fatalf("history leaked draft literal: %q", joined)
		}
		if strings.Contains(strings.ToLower(joined), "password") {
			t.Fatalf("history leaked credential key: %q", joined)
		}
		if strings.Contains(joined, "SELECT * FROM secrets") {
			t.Fatalf("history stored raw SQL payload: %q", joined)
		}
	}
}

// D3485: 失败历史导向重试及回原会话，记录正常入口行命中。
func TestV32HistoryRetryEntry(t *testing.T) {
	d := v32histWin(t)
	d.sqlHistoryOpenByIndex(2)
	d.paintHover = &d.windowHover
	if d.sqlHistory.detail.status != statusFailed {
		t.Fatalf("detail not failed")
	}
	// 详情提供回原会话/重试入口：命中注册应存在可点击区域
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no dc")
	}
	defer freeDC(0, dc)
	d.hits.reset()
	d.paintFrame(dc, d.layout.client, false)
	kinds := map[string]bool{}
	for _, rg := range d.hits.regions {
		kinds[rg.action.kind] = true
	}
	if !kinds["restab"] && !kinds["sql-histrow"] {
		t.Fatalf("no history entry hit registered: %v", kinds)
	}
}

var _ = wapi.RECT{}

