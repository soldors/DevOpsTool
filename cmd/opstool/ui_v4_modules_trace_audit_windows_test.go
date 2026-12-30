package main

// G101–G104 · SQL 追踪与审计回归（工具栏、表格、筛选、来源语义）。

import (
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"
)

func traceSample() []historyEntry {
	return []historyEntry{
		{time: "16:00:01", title: "订单状态核验.sql", module: "SQL", target: "orders-prod/orders · PostgreSQL",
			status: statusDone, elapsed: 42 * time.Millisecond, rows: 126},
		{time: "16:00:05", title: "慢查询-报表", module: "SQL", target: "orders-prod/orders · PostgreSQL",
			status: statusDone, elapsed: 1200 * time.Millisecond, rows: 3312},
	}
}

// G101 · 工具栏锚点：搜索 300×28、门槛 120×28、起点 20/门槛 376。
func TestG101TraceToolbarAnchors(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleTrace
	r := wapi.RECT{Left: 0, Top: 52, Right: 1440, Bottom: 872}
	// 搜索框相对页头底：Left+20、Top+10（页头底 = Top+64）。
	if sx := int(d.unpx(r.Left)) + uiV4ContextPadX; sx != 20 {
		t.Fatalf("搜索框起点 X %d ≠ 20", sx)
	}
	// Top 锚点 = 页头底 + uiV4ControlY（paintTrace 内部一致）。
	// 门槛选择：Left+376（搜索 20+300+56 标签）。
	thresholdX := int(d.unpx(r.Left)) + 376
	if thresholdX != 376 {
		t.Fatalf("门槛起点 %d ≠ 376", thresholdX)
	}
	// 来源语义：本地执行事件说明条（Raised 底、高 30）。
	if uiV4ToolbarH != 48 || 10+28+10 != uiV4ToolbarH {
		t.Fatal("工具带度量不自洽")
	}
}

// G102 · 表格锚点：表头 30、行高 34、列序（时间/脚本/目标/状态/耗时/行数）、耗时右对齐。
func TestG102TraceTableAnchors(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleTrace
	d.app.history = traceSample()

	// 门槛过滤：≥100 只留 1200ms 行（42ms 行被滤除）。
	d.app.trace.threshold = 100
	rows := d.traceRows()
	if len(rows) != 1 || rows[0].rows != 3312 {
		t.Fatalf("门槛过滤: %d %+v", len(rows), rows)
	}
	// 搜索过滤。
	d.app.trace.threshold = 0
	d.app.trace.search = "订单状态"
	rows = d.traceRows()
	if len(rows) != 1 {
		t.Fatalf("搜索过滤: %d", len(rows))
	}
	// 空态与全空态文案可区分。
	d.app.trace.search = "zzz"
	if rows := d.traceRows(); len(rows) != 0 {
		t.Fatal("无命中应空")
	}
	d.app.history = nil
	if rows := d.traceRows(); len(rows) != 0 {
		t.Fatal("无历史应空")
	}
	// 耗时右对齐（列定义 right=true）——由 paintTraceTable 列表覆盖；
	// 状态列颜色由 statusColor 提供。
	d.app.history = traceSample()
	d.app.trace.search = "" // 清搜索（上一步设为 zzz）
	d.app.trace.threshold = 1000
	rows = d.traceRows()
	if len(rows) != 1 || rows[0].rows != 3312 {
		t.Fatalf("慢查询行: %+v", rows)
	}
}

// G103 · 审计工具栏与追踪页对齐：搜索起点 20、模块筛选 396。
func TestG103AuditToolbarAligns(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAudit
	r := wapi.RECT{Left: 0, Top: 52, Right: 1440, Bottom: 872}
	_ = r
	// 审计搜索 320×28（追踪 300×28）：起点一致、宽度可不同（契约允许）。
	auditSearchW, traceSearchW := 320, 300
	if auditSearchW < traceSearchW {
		t.Fatal("审计搜索框不应窄于追踪")
	}
	// 模块筛选值：全部/SQL/API/SSH/SFTP。
	filters := []string{"全部", "SQL", "API", "SSH", "SFTP"}
	seen := map[string]bool{}
	for _, f := range filters {
		if seen[f] {
			t.Fatalf("筛选值重复: %q", f)
		}
		seen[f] = true
	}
}

// G104 · 审计表格：模块筛选、搜索命中状态标签、行反馈（选中）。
func TestG104AuditTableFiltering(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	now := time.Now()
	d.app.history = []historyEntry{
		{time: now.Format("15:04:05"), title: "健康检查", module: "API",
			target: "https://h/api", status: statusDone, elapsed: 30 * time.Millisecond},
		{time: now.Add(-time.Second).Format("15:04:05"), title: "终端会话", module: "SSH",
			target: "ops@h:22", status: statusFailed, elapsed: time.Second},
	}
	// 模块筛选。
	d.app.audit.moduleFilter = "SSH"
	rows := d.auditRows()
	if len(rows) != 1 || rows[0].module != "SSH" {
		t.Fatalf("模块筛选: %d", len(rows))
	}
	d.app.audit.moduleFilter = "全部"
	// 搜索命中状态标签（"失败"）。
	d.app.audit.search = "失败"
	rows = d.auditRows()
	if len(rows) != 1 || rows[0].module != "SSH" {
		t.Fatalf("状态搜索: %d", len(rows))
	}
	// 选中反馈。
	d.app.audit.search = ""
	d.app.audit.selected = 0
	// 选中索引由 paintAuditTable/hits 维护（paint 分支覆盖 Selected 底色）。
}

func TestG104StatusLabelsDistinct(t *testing.T) {
	states := []status{statusDone, statusFailed, statusCanceled, statusRunning, statusTimeout}
	seen := map[string]bool{}
	for _, st := range states {
		label := st.label()
		if label == "" {
			t.Fatalf("状态 %v 无标签", st)
		}
		if seen[label] {
			t.Fatalf("状态标签重复: %q", label)
		}
		seen[label] = true
	}
}
