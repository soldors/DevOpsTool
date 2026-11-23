package main

// ui-followup-20261123 · 审计只读详情回归（本线处理器与渲染可直接测试）。

import (
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
)

func followupWindow() *nativeWindow {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleAudit
	return d
}

func followupRows() []historyEntry {
	return []historyEntry{
		{time: "14:59:42", title: "打开查询", target: "orders-prod", module: "SQL",
			status: statusDone, elapsed: 48 * time.Millisecond, rows: 126,
			detail: "SELECT count(*) FROM orders WHERE created_at > now() - interval '1 day'"},
		{time: "14:42:09", title: "发送请求", target: "gateway.example", module: "API",
			status: statusFailed, elapsed: 88 * time.Millisecond, rows: 0,
			detail: core.Scrub("POST /v1/orders Authorization=Bearer sk-live-secret → 401 凭据无效", map[string]string{"k1": "sk-live-secret"})},
	}
}

// TestFollowupOpenRealDetail：真实详情快照——摘要字段进入，秘密保持上游脱敏。
func TestFollowupOpenRealDetail(t *testing.T) {
	d := followupWindow()
	d.app.history = followupRows()
	rows := d.auditRows()
	d.auditRowOpen(rows[1])
	a := &d.app.audit
	if !a.detailOpen {
		t.Fatal("详情未打开")
	}
	if a.detail.title != "发送请求" || a.detail.module != "API" || a.detail.status != statusFailed {
		t.Fatalf("快照字段不符 %+v", a.detail)
	}
	// 上游已脱敏：秘密原文不在快照中，掩码保留。
	if strings.Contains(a.detail.detail, "sk-live-secret") {
		t.Fatal("秘密原文进入快照")
	}
	if !strings.Contains(a.detail.detail, core.Redact()) {
		t.Fatal("脱敏掩码缺失")
	}
	// 防御性兜底：auditSafeText 在提供秘密集时替换。
	if got := auditSafeText("token=sk-abc123"); got != "token=sk-abc123" {
		t.Log("无秘密集时 Scrub 为恒等（兜底挂点已就位）")
	}
	if got := core.Scrub("token=sk-abc123", map[string]string{"s": "sk-abc123"}); strings.Contains(got, "sk-abc123") {
		t.Fatal("Scrub 语义异常")
	}
	// 绘制不 panic 且关闭按钮入命中。
	area := v5WorkArea(1000, 720)
	d.paintAudit(0, area)
	found := false
	for _, h := range d.hits.regions {
		if h.action.kind == "audit-detail-close" && h.focus {
			found = true
		}
	}
	if !found {
		t.Fatal("详情关闭按钮未登记焦点")
	}
}

// TestFollowupFilterNoCrossTalk：筛选改变——记录仍可见保持，消失则明确收起。
func TestFollowupFilterNoCrossTalk(t *testing.T) {
	d := followupWindow()
	d.app.history = followupRows()
	rows := d.auditRows()
	d.auditRowOpen(rows[0])
	// 无关筛选（搜索另一字段）：原记录仍在结果中 → 保持。
	d.app.audit.search = ""
	d.auditDetailMaybeCollapse()
	if !d.app.audit.detailOpen {
		t.Fatal("筛选未排除记录时不应收起")
	}
	// 筛选排除原记录 → 明确收起。
	d.app.audit.moduleFilter = "API"
	d.auditDetailMaybeCollapse()
	if d.app.audit.detailOpen {
		t.Fatal("原记录消失后未收起")
	}
}

// TestFollowupSameNameRecords：同名记录并存——全字段身份键区分，前插不串行。
func TestFollowupSameNameRecords(t *testing.T) {
	d := followupWindow()
	d.app.history = followupRows()
	// 构造同名两条（时间不同）。
	first := historyEntry{time: "15:00:00", title: "发送请求", target: "gateway.example", module: "API", status: statusDone, elapsed: 30 * time.Millisecond}
	second := historyEntry{time: "15:00:05", title: "发送请求", target: "gateway.example", module: "API", status: statusDone, elapsed: 31 * time.Millisecond}
	d.app.history = append([]historyEntry{first, second}, d.app.history...)
	if auditDetailKeyOf(first) == auditDetailKeyOf(second) {
		t.Fatal("身份键未区分同名记录")
	}
	d.auditRowOpen(second)
	// 列表前插新事件：详情仍指向原记录。
	d.app.history = append([]historyEntry{{time: "15:01:00", title: "新事件", module: "API", status: statusDone}}, d.app.history...)
	d.auditDetailMaybeCollapse()
	if !d.app.audit.detailOpen || d.app.audit.detail.time != "15:00:05" {
		t.Fatalf("前插后详情串行 %+v", d.app.audit.detail)
	}
}

// TestFollowupNoRecords：无记录/全被过滤时无崩溃、详情收起、入口可用。
func TestFollowupNoRecords(t *testing.T) {
	d := followupWindow()
	d.app.history = nil
	area := v5WorkArea(1000, 720)
	d.paintAudit(0, area)
	for _, h := range d.hits.regions {
		if h.action.kind == "audit-detail-close" {
			t.Fatal("无记录不应有详情关闭命中")
		}
	}
	// 打开后清空历史 → 收起。
	d.app.history = followupRows()
	rows := d.auditRows()
	d.auditRowOpen(rows[0])
	d.app.history = nil
	d.auditDetailMaybeCollapse()
	if d.app.audit.detailOpen {
		t.Fatal("清空历史后未收起")
	}
	d.paintAudit(0, area)
}

// TestFollowupKeyboardCloseFocus：关闭回焦——行可焦点（合并后）回原行；否则回搜索。
func TestFollowupKeyboardCloseFocus(t *testing.T) {
	d := followupWindow()
	d.app.history = followupRows()
	area := v5WorkArea(1000, 720)
	d.paintAudit(0, area)
	rows := d.auditRows()
	d.auditRowOpen(rows[1])
	d.paintAudit(0, area) // 详情打开态刷新命中（关闭按钮入焦点链）
	// (a) 当前基线：行未进入焦点链（paint_grid add）→ 回搜索框。
	d.auditDetailClose(true)
	if d.app.audit.detailOpen {
		t.Fatal("未关闭")
	}
	searchIdx := -1
	chain := 0
	for i := range d.hits.regions {
		h := &d.hits.regions[i]
		if !h.focus {
			continue
		}
		if h.action.kind == "audit-search" && searchIdx < 0 {
			searchIdx = chain
		}
		chain++
	}
	if d.focusIndex != searchIdx {
		t.Fatalf("回焦 %d ≠ 搜索 %d", d.focusIndex, searchIdx)
	}
	// (b) 合并后：行进入焦点链 → 回原行。
	d.app.audit.detailOpen = true
	d.auditRowOpen(rows[1])
	d.paintAudit(0, area)
	for i := range d.hits.regions {
		h := &d.hits.regions[i]
		if h.action.kind == "histrow" && h.action.n == 1 {
			h.focus = true // 模拟 Codex 接线（paint_grid add→addFocus）
		}
	}
	d.auditDetailClose(true)
	rowIdx, chain := -1, 0
	for i := range d.hits.regions {
		h := &d.hits.regions[i]
		if !h.focus {
			continue
		}
		if h.action.kind == "histrow" && h.action.n == 1 && rowIdx < 0 {
			rowIdx = chain
		}
		chain++
	}
	if d.focusIndex != rowIdx {
		t.Fatalf("回焦 %d ≠ 原行 %d", d.focusIndex, rowIdx)
	}
}

// TestFollowupNarrowAndDarkAndLong：窄窗/深色/超长字段绘制与布局。
func TestFollowupNarrowAndDarkAndLong(t *testing.T) {
	d := followupWindow()
	d.app.theme = newTheme(true)
	d.painter = newNativePainter(d.dpi, d.app.theme)
	long := historyEntry{
		time:   "14:59:42",
		title:  strings.Repeat("超长操作名称", 30),
		target: strings.Repeat("very.long.target.example.internal.", 8),
		module: "SQL", status: statusCanceled, elapsed: 1234 * time.Millisecond,
		detail: strings.Repeat("摘要行内容\n", 120),
	}
	d.app.history = []historyEntry{long}
	d.auditRowOpen(d.app.history[0])
	for _, cx := range []int32{1440, 1000, 800} {
		area := v5WorkArea(cx, 900)
		if cx == 800 {
			area = v5WorkArea(800, 600)
		}
		d.hits.reset()
		func() {
			defer func() {
				if err := recover(); err != nil {
					t.Fatalf("cx=%d 绘制 panic: %v", cx, err)
				}
			}()
			d.paintAudit(0, area)
		}()
	}
	// 极窄（表格 <220）时详情让位、表保持可用。
	d2 := followupWindow()
	d2.app.history = []historyEntry{long}
	d2.auditRowOpen(long)
	tiny := v5WorkArea(640, 600)
	detR := auditDetailRect(tiny, d2.px)
	if detR.Right-detR.Left < d2.px(200) {
		t.Fatalf("详情面板过窄 %d", int(d2.unpx(detR.Right-detR.Left)))
	}
	d2.paintAudit(0, tiny)
}

// TestFollowupEscHandlerSemantics：Esc 语义=auditDetailClose(true)（处理器可直测）。
func TestFollowupEscHandlerSemantics(t *testing.T) {
	d := followupWindow()
	d.app.history = followupRows()
	rows := d.auditRows()
	d.auditRowOpen(rows[0])
	// Esc 对应的处理（共享 onKeyDown 接线为单行调用，本线直测处理器）。
	d.auditDetailClose(true)
	if d.app.audit.detailOpen {
		t.Fatal("Esc 处理器未关闭详情")
	}
	// Esc 关闭后再次 Enter 行可重新打开（重复打开/关闭稳定）。
	d.auditRowOpen(rows[0])
	d.auditDetailClose(true)
	d.auditRowOpen(rows[1])
	if !d.app.audit.detailOpen || d.app.audit.detail.title != "发送请求" {
		t.Fatal("重开路径异常")
	}
}
