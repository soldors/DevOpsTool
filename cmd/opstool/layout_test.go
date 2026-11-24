package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func parseFloat(s string) float64 {
	var f float64
	fmt.Sscanf(strings.ReplaceAll(s, ",", ""), "%f", &f)
	return f
}

func TestVisibleRowsFilterSort(t *testing.T) {
	res := &resultSnapshot{columns: orderColumns(), rows: orderRows()}
	v := viewState{}
	all := visibleRows(res, v)
	if len(all) != 126 {
		t.Fatalf("want 126 rows, got %d", len(all))
	}
	// 过滤：客户 北辰商贸（应 14 行）
	v.filter = "北辰商贸"
	f := visibleRows(res, v)
	if len(f) == 0 || len(f) >= 126 {
		t.Fatalf("filter produced %d rows", len(f))
	}
	for _, r := range f {
		if r["customer_name"] != "北辰商贸" {
			t.Fatalf("filter leak: %v", r)
		}
	}
	// 排序：金额升序 — 检查单调不减
	v = viewState{sortKey: "total_amount", sortAsc: true}
	s := visibleRows(res, v)
	for i := 1; i < len(s); i++ {
		if parseFloat(s[i-1]["total_amount"]) > parseFloat(s[i]["total_amount"]) {
			t.Fatalf("ascending sort violated at %d", i)
		}
	}
	// 降序
	v.sortAsc = false
	d := visibleRows(res, v)
	for i := 1; i < len(d); i++ {
		if parseFloat(d[i-1]["total_amount"]) < parseFloat(d[i]["total_amount"]) {
			t.Fatalf("descending sort violated at %d", i)
		}
	}
}

func TestWriteCSVPreservesDestinationOnCancel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "查询结果.csv")
	if err := os.WriteFile(path, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	cols := []column{{key: "name", label: "名称"}}
	rows := []cellRow{{"name": "中文,值"}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := writeCSV(ctx, path, cols, rows); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled export error = %v", err)
	}
	if contents, err := os.ReadFile(path); err != nil || string(contents) != "existing" {
		t.Fatalf("destination after cancel = %q, %v", contents, err)
	}
	if err := writeCSV(context.Background(), path, cols, rows); err != nil {
		t.Fatal(err)
	}
	const want = "\ufeff名称\r\n\"中文,值\"\r\n"
	if contents, err := os.ReadFile(path); err != nil || string(contents) != want {
		t.Fatalf("export = %q, %v", contents, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("temporary files remain: %v, %v", files, err)
	}
}

func TestCSVEscaping(t *testing.T) {
	cases := map[string]string{
		"a,b":          `"a,b"`,
		`he said "hi"`: `"he said ""hi"""`,
		"line1\nline2": "\"line1\nline2\"",
		"=SUM(A1)":     "'=SUM(A1)",
		"+1":           "'+1",
		"普通":           "普通",
	}
	for in, want := range cases {
		if got := csvEscape(in); got != want {
			t.Errorf("csvEscape(%q)=%q want %q", in, got, want)
		}
	}
}

func TestLayoutCompactThreshold(t *testing.T) {
	d := &nativeWindow{dpi: 96}
	d.app = newAppState()
	d.app.module = moduleSQL
	// 1200 逻辑宽 -> 非紧凑
	l := d.computeLayout(rectOf(1200, 800))
	if l.compact {
		t.Fatalf("1200x800 should not be compact")
	}
	// 900 逻辑宽 -> 紧凑
	l = d.computeLayout(rectOf(900, 700))
	if !l.compact {
		t.Fatalf("900x700 should be compact")
	}
	if got := l.sidebar.Right - l.sidebar.Left; got != sidebarCompact {
		t.Fatalf("compact sidebar width = %d, want %d", got, sidebarCompact)
	}
}

func TestRunEventsKeepCancellationAndIgnoreDuplicateTerminal(t *testing.T) {
	app := newAppState()
	app.module = moduleAPI
	d := &nativeWindow{app: app}
	s := app.sessions[0]
	s.status = statusCanceling
	s.runID = "active"
	app.runningSession = s.id
	previousCount := len(app.history)

	d.onRunEvent(runEvent{sessionID: s.id, runID: "active", kind: evtStatus, status: statusRunning})
	if s.status != statusCanceling {
		t.Fatalf("late running event changed cancel state to %v", s.status)
	}
	d.onRunEvent(runEvent{sessionID: s.id, runID: "old", kind: evtResult, status: statusDone})
	if s.runID != "active" || app.runningSession != s.id {
		t.Fatal("old query released the active run")
	}
	terminal := runEvent{sessionID: s.id, runID: "active", kind: evtResult, status: statusCanceled}
	d.onRunEvent(terminal)
	d.onRunEvent(terminal)
	if s.status != statusCanceled || s.runID != "" || app.runningSession != -1 {
		t.Fatalf("canceled query did not release the slot: %v, %q, %d", s.status, s.runID, app.runningSession)
	}
	if len(app.history) != previousCount+1 {
		t.Fatal("duplicate terminal event changed history")
	}
}

// rectOf 构造客户区矩形。
func rectOf(w, h int32) wapi.RECT {
	return wapi.RECT{Right: w, Bottom: h}
}
