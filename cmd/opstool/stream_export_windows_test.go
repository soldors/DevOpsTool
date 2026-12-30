package main

// stream_export_windows_test.go · 全量流式导出 UI 层关键断言（无真实库）。

import (
	"testing"

	"opstool/internal/core/export"
)

// 写语句硬拦截：ValidateStreamExportSQL 已在 export 包测试；此处验证 UI 层用到的分派不误放行。
func TestStreamExportValidationBlocksWrite(t *testing.T) {
	if err := export.ValidateStreamExportSQL("DELETE FROM t", "postgres"); err == nil {
		t.Fatal("DELETE should be blocked")
	}
	if err := export.ValidateStreamExportSQL("SELECT 1; DROP TABLE t", "postgres"); err == nil {
		t.Fatal("multi-statement should be blocked")
	}
	if err := export.ValidateStreamExportSQL("SELECT * FROM t", "postgres"); err != nil {
		t.Fatalf("select should pass: %v", err)
	}
}

// commaInt 千分位。
func TestCommaInt(t *testing.T) {
	cases := map[int64]string{0: "0", 999: "999", 1000: "1,000", 128450: "128,450", 1234567: "1,234,567"}
	for n, want := range cases {
		if got := commaInt(n); got != want {
			t.Fatalf("commaInt(%d)=%q want %q", n, got, want)
		}
	}
}

// Per-Tab 隔离：streamExportValid 仅对发起标签 + 同一状态对象有效。
func TestStreamExportPerTabIsolation(t *testing.T) {
	d, _ := v4TestSession()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	a := d.app.currentSession()
	b := &session{id: a.id + 1, name: "B", view: defaultView()}
	d.app.sessions = append(d.app.sessions, b)
	st := &streamExportState{active: true, path: "x.csv"}
	a.streamExport = st
	// 对 A 有效。
	if !d.streamExportValid(a.id, st) {
		t.Fatal("should be valid for owning tab A")
	}
	// 对 B（不同 session）无效。
	if d.streamExportValid(b.id, st) {
		t.Fatal("must not be valid for tab B")
	}
	// 旧状态对象无效。
	if d.streamExportValid(a.id, &streamExportState{active: true}) {
		t.Fatal("stale state object must be invalid")
	}
}

// 结果截断判定。
func TestResultOverviewTruncated(t *testing.T) {
	s := &session{result: &resultSnapshot{truncated: true}}
	if !resultOverviewTruncated(s) {
		t.Fatal("should detect truncated")
	}
	s2 := &session{result: &resultSnapshot{truncated: false}}
	if resultOverviewTruncated(s2) {
		t.Fatal("should not be truncated")
	}
}
