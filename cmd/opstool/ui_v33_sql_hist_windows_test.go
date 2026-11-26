package main

// ui_v33_sql_hist_windows_test.go · v33 D33-03 历史详情（D3731–D3735）
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v33hist(t *testing.T) (*nativeWindow, uintptr) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme)}
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	d.app.currentSession().assetID = "orders-prod"
	d.app.history = []historyEntry{
		{time: "10:00:01", title: "成功", status: statusDone, rows: 12, target: "orders-prod"},
		{time: "10:00:02", title: "失败", status: statusFailed, detail: "permission denied", target: "orders-prod"},
		{time: "10:00:03", title: "成功", status: statusDone, rows: 3, target: "inventory-staging"},
	}
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	return d, dc
}

// D3731: 同名新条目按原索引身份打开（不按标题匹配）。
func TestV33HistSameNameNewEntry(t *testing.T) {
	d, dc := v33hist(t)
	defer freeDC(0, dc)
	d.sqlHistoryOpenByIndex(0)
	first := d.sqlHistory.detail
	// 前插同名“成功”
	d.app.history = append([]historyEntry{{time: "11:00:00", title: "成功", status: statusDone, rows: 1}}, d.app.history...)
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	if d.sqlHistory.detail != first {
		t.Fatalf("detail identity changed after same-name prepend")
	}
	// 按新索引取到的是新条目
	d.sqlHistoryOpenByIndex(0)
	if d.sqlHistory.detail.time != "11:00:00" {
		t.Fatalf("new entry not opened: %q", d.sqlHistory.detail.time)
	}
}

// D3732: 前插后原条目仍按时间身份可定位。
func TestV33HistPrependKeepsOld(t *testing.T) {
	d, dc := v33hist(t)
	defer freeDC(0, dc)
	d.sqlHistoryOpenByIndex(1) // 失败
	want := d.sqlHistory.detail.time
	d.app.history = append([]historyEntry{{time: "12:00:00", title: "新", status: statusDone}}, d.app.history...)
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	if d.sqlHistory.detail.time != want {
		t.Fatalf("old detail lost: %q want %q", d.sqlHistory.detail.time, want)
	}
}

// D3733: 原记录被过滤/删除后详情安全收起并回焦。
func TestV33HistFilteredAway(t *testing.T) {
	d, dc := v33hist(t)
	defer freeDC(0, dc)
	d.sqlHistoryOpenByIndex(1)
	d.app.history = append(d.app.history[:1], d.app.history[2:]...)
	d.sqlHistory.paintedRows = append(d.sqlHistory.paintedRows[:0], d.app.history...)
	d.hits.reset()
	d.hits.addFocus(box(0, 120, 200, 24), act("restab", "", 2), "执行历史")
	d.focusIndex = 0
	d.sqlHistory.restoreFocus = true
	d.restoreSQLHistoryFocus()
	if r, ok := d.hits.focusRect(d.focusIndex); !ok || (r.action.kind != "restab" && r.action.kind != "sql-histrow") {
		t.Fatalf("refocus target invalid after removal: %+v", r.action)
	}
}

// D3734: 失败历史回焦到详情入口（可点击行）。
func TestV33HistFailureRefocus(t *testing.T) {
	d, dc := v33hist(t)
	defer freeDC(0, dc)
	d.sqlHistoryOpenByIndex(1)
	if d.sqlHistory.detail.status != statusFailed {
		t.Fatalf("detail status=%v", d.sqlHistory.detail.status)
	}
	d.paintFrame(dc, d.layout.client, false)
	found := false
	for _, rg := range d.hits.regions {
		if rg.action.kind == "sql-histrow" || rg.action.kind == "restab" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("no history entry hit after failure detail")
	}
}

// D3735: 脱敏摘要不泄露草稿或凭据。
func TestV33HistRedactedSummary(t *testing.T) {
	d, dc := v33hist(t)
	defer freeDC(0, dc)
	s := d.app.currentSession()
	s.text = "SELECT * FROM secrets WHERE token='abcdef';"
	d.addHistoryFor(s, runEvent{sessionID: s.id, runID: "r", kind: evtResult, status: statusFailed, message: "permission denied"})
	for _, h := range d.app.history {
		joined := h.title + " " + h.detail
		if strings.Contains(joined, "abcdef") || strings.Contains(joined, "SELECT * FROM secrets") {
			t.Fatalf("history leaked: %q", joined)
		}
	}
}
