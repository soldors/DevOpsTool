package main

// V606 · G321–G350 审计与本地 SQL 追踪记录闭环回归（GLM 本线直测）。

import (
	"os"
	"strings"
	"testing"
	"time"
)

func v6TAWindow() *nativeWindow {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleTrace
	return d
}

func v6TARows() []historyEntry {
	return []historyEntry{
		{time: "14:59:42", title: "订单状态核对.sql", target: "orders-prod", module: "SQL", status: statusDone, elapsed: 48 * time.Millisecond, rows: 126},
		{time: "14:42:09", title: "库存盘点.sql", target: "inventory-staging", module: "SQL", status: statusDone, elapsed: 31 * time.Millisecond, rows: 33},
		{time: "14:31:18", title: "订单明细.sql", target: "orders-prod", module: "SQL", status: statusCanceled, elapsed: 1900 * time.Millisecond, rows: 0},
	}
}

// TestV606G323TraceSelectionGap：trace-row 打开追踪详情（本线实现，替代通用 inspector 缺口）。
func TestV606G323TraceSelectionGap(t *testing.T) {
	d := v6TAWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = v6TARows()
	rows := d.traceRows()
	d.traceRowOpen(rows[0])
	a := &d.app.trace
	if !a.detailOpen || a.detail.title != "订单状态核对.sql" {
		t.Fatalf("详情未跟随选中 %+v", a.detail)
	}
	// 绘制：详情面板 + 关闭命中；语句正文不进入投影。
	area := v5WorkArea(1000, 720)
	d.paintTrace(0, area)
	found := false
	for _, h := range d.hits.regions {
		if h.action.kind == "trace-detail-close" && h.focus {
			found = true
		}
	}
	if !found {
		t.Fatal("追踪详情关闭按钮未登记焦点")
	}
}

// TestV606G327TraceDetailDefaults：缺省字段（零耗时/零行/空目标）投影路径。
func TestV606G327TraceDetailDefaults(t *testing.T) {
	d := v6TAWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = []historyEntry{{title: "缺省.sql", module: "SQL", status: statusRunning}}
	d.traceRowOpen(d.app.history[0])
	area := v5WorkArea(1000, 720)
	func() {
		defer func() {
			if err := recover(); err != nil {
				t.Fatalf("缺省绘制 panic: %v", err)
			}
		}()
		d.paintTrace(0, area)
	}()
}

// TestV606G329SameNameAndPrepend：同名记录与前插的归属保持。
func TestV606G329SameNameAndPrepend(t *testing.T) {
	d := v6TAWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = []historyEntry{
		{time: "15:00:00", title: "同名.sql", target: "t", module: "SQL", status: statusDone, elapsed: 10 * time.Millisecond},
		{time: "15:00:05", title: "同名.sql", target: "t", module: "SQL", status: statusDone, elapsed: 11 * time.Millisecond},
	}
	d.traceRowOpen(d.app.history[1])
	// 前插新记录：详情仍指向 15:00:05。
	d.app.history = append([]historyEntry{{time: "15:01:00", title: "新.sql", module: "SQL", status: statusDone}}, d.app.history...)
	d.paintTrace(0, v5WorkArea(1000, 720))
	if !d.app.trace.detailOpen || d.app.trace.detail.time != "15:00:05" {
		t.Fatalf("前插串行 %+v", d.app.trace.detail)
	}
}

// TestV606G330CloseAndFocusReturn：关闭回焦——原行（焦点链）→搜索→门槛。
func TestV606G330CloseAndFocusReturn(t *testing.T) {
	d := v6TAWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = v6TARows()
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintTrace(0, area)
	rows := d.traceRows()
	d.traceRowOpen(rows[1])
	d.hits.reset()
	d.paintTrace(0, area)
	// (a) 当前基线：trace-row 可焦点（N06 修复）→ 回原行。
	d.traceDetailClose(true)
	d.hits.reset()
	d.paintTrace(0, area) // 回焦在下一帧 paint 生效（与审计详情合并语义一致）
	if d.app.trace.detailOpen {
		t.Fatal("未关闭")
	}
	rowIdx, chain := -1, 0
	for i := range d.hits.regions {
		h := &d.hits.regions[i]
		if !h.focus {
			continue
		}
		if h.action.kind == "trace-row" && h.action.n == 1 && rowIdx < 0 {
			rowIdx = chain
		}
		chain++
	}
	if d.focusIndex != rowIdx {
		t.Fatalf("回焦 %d ≠ 原行 %d", d.focusIndex, rowIdx)
	}
	// (b) 原行被过滤掉 → 回搜索。
	d.traceRowOpen(rows[1])
	d.app.trace.search = "订单状态" // 只剩 rows[0]
	d.hits.reset()
	d.paintTrace(0, area)
	d.traceDetailClose(true)
	d.hits.reset()
	d.paintTrace(0, area)
	searchIdx, chain := -1, 0
	for i := range d.hits.regions {
		h := &d.hits.regions[i]
		if !h.focus {
			continue
		}
		if h.action.kind == "trace-search" && searchIdx < 0 {
			searchIdx = chain
		}
		chain++
	}
	if d.focusIndex != searchIdx {
		t.Fatalf("回焦 %d ≠ 搜索 %d", d.focusIndex, searchIdx)
	}
}

// TestV606G331FilterEmptyReset：筛选反馈、空态与重置路径。
func TestV606G331FilterEmptyReset(t *testing.T) {
	d := v6TAWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = v6TARows()
	area := v5WorkArea(1000, 720)
	d.app.trace.search = "zzz"
	d.paintTrace(0, area)
	d.app.trace.search = ""
	if rows := d.traceRows(); len(rows) != 3 {
		t.Fatalf("重置后 %d 行", len(rows))
	}
	// 门槛过滤。
	d.app.trace.threshold = 100
	if rows := d.traceRows(); len(rows) != 1 || rows[0].elapsed.Milliseconds() < 100 {
		t.Fatalf("门槛过滤 %d", len(rows))
	}
	d.app.trace.threshold = 0
}

// TestV606G334IndexOffset：筛选后行索引与 paintedRows 帧快照一致（坐标/索引偏移）。
func TestV606G334IndexOffset(t *testing.T) {
	d := v6TAWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = v6TARows()
	d.app.trace.threshold = 500 // 只剩 1900ms 一条
	area := v5WorkArea(1000, 720)
	d.paintTrace(0, area)
	// 命中中的行索引应指向筛选后列表（frame 快照）。
	d.traceRowOpenByIndex(0)
	if d.app.trace.detail.title != "订单明细.sql" {
		t.Fatalf("索引偏移 %+v", d.app.trace.detail)
	}
	// 预置 paintedRows 快照与点击解耦：paint 后列表变化，仍用帧内记录。
	d.paintTrace(0, area)
	frame := append([]historyEntry(nil), d.app.trace.paintedRows...)
	d.app.history = nil
	d.traceRowOpenByIndex(0)
	if d.app.trace.detail.title != frame[0].title {
		t.Fatal("帧快照失效")
	}
}

// TestV606G336PagerReachability：首屏外记录通过翻页可达（可见入口）。
func TestV606G336PagerReachability(t *testing.T) {
	d := v6TAWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = nil
	for i := 0; i < 40; i++ {
		d.app.history = append(d.app.history, historyEntry{
			time: "15:00", title: "sql-" + string(rune('A'+i%26)) + string(rune('0'+i/26)), target: "t", module: "SQL",
			status: statusDone, elapsed: time.Duration(i) * time.Millisecond,
		})
	}
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintTrace(0, area)
	hits := nightHits(d)
	if len(hits["trace-page-next"]) != 1 {
		t.Fatal("缺下一页入口")
	}
	// 翻页处理器：下一页 → 记录窗口后移。
	before := d.app.trace.paintedRows[0].title
	d.tracePageShift(1)
	d.hits.reset()
	d.paintTrace(0, area)
	if d.app.trace.paintedRows[0].title == before {
		t.Fatal("翻页未生效")
	}
	// 逐页 repaint 前进到尾页：下一页撤下、上一页出现。
	for guard := 0; guard < 100; guard++ {
		if len(nightHits(d)["trace-page-next"]) == 0 {
			break
		}
		d.tracePageShift(1)
		d.hits.reset()
		d.paintTrace(0, area)
	}
	if len(nightHits(d)["trace-page-next"]) != 0 || len(nightHits(d)["trace-page-prev"]) != 1 {
		t.Fatal("尾页翻页入口不符")
	}
}

// TestV606G338AppendPolicy：追加记录时页面位置、详情与焦点策略。
func TestV606G338AppendPolicy(t *testing.T) {
	d := v6TAWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = nil
	for i := 0; i < 30; i++ {
		d.app.history = append(d.app.history, historyEntry{time: "15:00", title: "t-" + string(rune('0'+i)), target: "t", module: "SQL", status: statusDone, elapsed: time.Duration(i) * time.Millisecond})
	}
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintTrace(0, area)
	d.tracePageShift(1) // 到第 2 页
	pageBefore := d.app.trace.page
	// 尾部追加：页位置不变，详情（若打开）保持。
	d.app.history = append(d.app.history, historyEntry{time: "15:09", title: "tail", target: "t", module: "SQL", status: statusDone})
	d.hits.reset()
	d.paintTrace(0, area)
	if d.app.trace.page != pageBefore {
		t.Fatal("追加改变了页位置")
	}
	// 详情打开 + 追加：保持。
	rows := d.traceRows()
	d.traceRowOpen(rows[0])
	d.app.history = append(d.app.history, historyEntry{time: "15:10", title: "tail2", target: "t", module: "SQL", status: statusDone})
	d.hits.reset()
	d.paintTrace(0, area)
	if !d.app.trace.detailOpen || d.app.trace.detail.title != rows[0].title {
		t.Fatal("追加破坏详情")
	}
}

// TestV606G339FilterPageClamp：筛选变化后当前页夹取与详情边界。
func TestV606G339FilterPageClamp(t *testing.T) {
	d := v6TAWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = nil
	for i := 0; i < 40; i++ {
		d.app.history = append(d.app.history, historyEntry{time: "15:00", title: "s-" + string(rune('A'+i%26)), target: "t", module: "SQL", status: statusDone})
	}
	area := v5WorkArea(1000, 720)
	d.hits.reset()
	d.paintTrace(0, area)
	d.tracePageShift(3)
	// 筛选到很少记录：页夹取回 0。
	d.app.trace.search = "s-A"
	d.hits.reset()
	d.paintTrace(0, area)
	if d.app.trace.page != 0 {
		t.Fatalf("页未夹取 %d", d.app.trace.page)
	}
	// 审计同样夹取（筛选到 1 条 → 唯一页）。
	d.app.module = moduleAudit
	d.app.history = append(d.app.history, historyEntry{title: "audit-only", target: "t", module: "审计", status: statusDone})
	d.app.audit.search = "audit-only"
	d.app.audit.page = 5
	d.hits.reset()
	d.paintAudit(0, area)
	if d.app.audit.page != 0 {
		t.Fatalf("审计页未夹取 %d", d.app.audit.page)
	}
}

// TestV606G342NoCredentialsInDetail：追踪/审计详情不引入凭据或原始载荷。
func TestV606G342NoCredentialsInDetail(t *testing.T) {
	// 追踪详情投影 = 元数据（无语句正文/无头/无载荷）——结构级保证。
	d := v6TAWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.history = []historyEntry{{title: "x.sql", target: "t", module: "SQL", status: statusDone, detail: "SELECT * FROM secrets"}}
	d.traceRowOpen(d.app.history[0])
	if d.app.trace.detail.detail != "SELECT * FROM secrets" {
		t.Fatal("意外改写")
	}
	// 投影显示层不含语句：paintTraceDetail 不绘制 h.detail（源码级断言）。
	src, err := os.ReadFile("ui_v6_modules_trace_audit_windows.go")
	if err != nil {
		t.Skip("源码不可读")
	}
	if strings.Contains(string(src), "row(\"摘要\"") || strings.Contains(string(src), `h.detail)`) {
		if !strings.Contains(string(src), "语句内容请在 SQL 会话中查看") {
			t.Fatal("追踪详情疑似展示语句正文")
		}
	}
}
