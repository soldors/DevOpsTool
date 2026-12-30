package main

// V1006 · G1061–G1110 审计与追踪检索、详情及系统剪贴板终验。

import (
	"strings"
	"testing"
)

// TestV1006G1061CopySummaryWired：audit-copy-summary 已接线（dispatch + handler）。
func TestV1006G1061CopySummaryWired(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.paintHover = &hoverState{}
	d.app.module = moduleAudit
	d.app.history = []historyEntry{{time: "10:00", title: "查询", target: "t", module: "SQL", status: statusDone, elapsed: 5000000, detail: "SELECT 1"}}
	area := v5WorkArea(1000, 720)
	d.auditRowOpen(d.app.history[0])
	d.paintAudit(0, area)
	var captured string
	saved := clipboardWriter
	clipboardWriter = func(owner uintptr, text string) bool { captured = text; return true }
	defer func() { clipboardWriter = saved }()
	if !d.auditCopySummary() {
		t.Fatal("复制失败")
	}
	if !strings.Contains(captured, "10:00") {
		t.Fatal("复制不含时间")
	}
	t.Logf("captured=%q", captured)
}

// TestV1006G1065PreviewLimit：长摘要限长预览路径。
func TestV1006G1065PreviewLimit(t *testing.T) {
	long := strings.Repeat("长", 500)
	got := auditDetailPreview(long, 100)
	if len([]rune(got)) != 101 || !strings.HasSuffix(got, "…") {
		t.Fatalf("预览未限长 %d", len([]rune(got)))
	}
	if got := auditDetailPreview("第一行\n第二行", 100); got != "第一行" {
		t.Fatalf("首行提取 %q", got)
	}
}

// TestV1006G1070FilterPageReset：筛选指纹变更→页码归零（终验）。
func TestV1006G1070FilterPageReset(t *testing.T) {
	d := v7TA()
	defer p17ReleaseWindowGDI(d, d.painter)
	v7Seed500(d)
	area := v5WorkArea(1000, 720)
	d.paintTrace(0, area)
	d.tracePageShift(2)
	if d.app.trace.page != 2 {
		t.Fatal("翻页失败")
	}
	d.app.trace.search = "脚本-001"
	d.paintTrace(0, area)
	if d.app.trace.page != 0 {
		t.Fatalf("筛选变更页未归零 %d", d.app.trace.page)
	}
}
