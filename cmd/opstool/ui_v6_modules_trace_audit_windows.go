package main

// V606 · 追踪/审计记录闭环专用实现（GLM 本线）。
//
// 追踪只读详情：本地追踪字段投影（时间/脚本/目标/状态/耗时/行数），
// 只来自当前许可的元数据（G324/G328）——语句正文不在投影内，保持原有
// inspector 路径。身份键与打开时快照沿用审计详情模式；分页在现有历史
// 模型上提供首屏外记录的可达展示（可见翻页入口，G336/G337）。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

// ---- 追踪详情（元数据投影，语义与审计详情一致） ----

func (d *nativeWindow) traceRowOpen(h historyEntry) {
	a := &d.app.trace
	a.detail, a.detailOpen, a.restoreFocus = h, true, true
	d.invalidate()
}

// Use the records from the frame that registered the hit. A background event
// can prepend a record between that frame and the click.
func (d *nativeWindow) traceRowOpenByIndex(i int) {
	rows := d.app.trace.paintedRows
	if d.app.module == moduleTrace && i >= 0 && i < len(rows) {
		d.traceRowOpen(rows[i])
	}
}

func (d *nativeWindow) traceDetailClose(restore bool) {
	a := &d.app.trace
	a.detailOpen, a.restoreFocus = false, restore
	d.invalidate()
}

func (d *nativeWindow) restoreTraceFocus() {
	a := &d.app.trace
	if !a.restoreFocus {
		return
	}
	a.restoreFocus = false
	search, target := -1, -1
	n := d.hits.focusCount()
	for i := 0; i < n; i++ {
		hit, _ := d.hits.focusRect(i)
		switch hit.action.kind {
		case "trace-search":
			search = i
		case "trace-detail-close":
			if a.detailOpen {
				target = i
			}
		case "trace-row":
			index := hit.action.n
			if !a.detailOpen && target == -1 && index >= 0 && index < len(a.paintedRows) && a.paintedRows[index] == a.detail {
				target = i
			}
		}
	}
	if target < 0 {
		target = search
	}
	d.focusIndex = target
	if !a.detailOpen {
		a.detail = historyEntry{}
	}
}

func (d *nativeWindow) traceDetailRect(r wapi.RECT, px func(int32) int32) wapi.RECT {
	return auditDetailRect(r, px)
}

// paintTraceDetail 绘制追踪只读详情（元数据投影，不含语句正文）。
func (d *nativeWindow) paintTraceDetail(dc uintptr, r wapi.RECT, h historyEntry) {
	p, c, px := d.painter, d.painter.col(), d.px
	p.fillRect(dc, r, c.Rail)
	p.vLine(dc, r.Left, r.Top, r.Bottom-r.Top, c.Border)
	p.textLeft(dc, box(r.Left+px(14), r.Top+px(10), r.Right-r.Left-px(96), px(24)), p.panelTitle, c.Text, "追踪详情")
	closeR := box(r.Right-px(84), r.Top+px(8), px(70), px(26))
	drawSecondaryButton(dc, p, c, closeR, "关闭", true, d.hoverIn(closeR))
	d.hits.addFocus(closeR, act("trace-detail-close", "", 0), "关闭追踪详情")
	p.hLine(dc, r.Left, r.Top+px(40), r.Right-r.Left, c.Border)
	row := func(label, value string, mono bool, y int32) int32 {
		p.textLeft(dc, box(r.Left+px(14), y, px(64), px(24)), p.table, c.Muted, label)
		vc, font := c.Text, p.table
		if mono {
			font = p.tableMono
		}
		if value == "" {
			value, vc = "—", c.DisabledText
		}
		p.textLeft(dc, box(r.Left+px(82), y, r.Right-r.Left-px(96), px(24)), font, vc, value)
		return y + px(28)
	}
	y := r.Top + px(52)
	elapsed := "0 ms"
	if h.elapsed > 0 {
		elapsed = fmt.Sprintf("%d ms", h.elapsed.Milliseconds())
	}
	y = row("时间", h.time, true, y)
	y = row("脚本", h.title, false, y)
	y = row("目标", h.target, true, y)
	y = row("状态", h.status.label(), false, y)
	y = row("耗时", elapsed, true, y)
	y = row("行数", fmt.Sprintf("%d", h.rows), true, y)
	p.textLeft(dc, box(r.Left+px(14), y+px(4), r.Right-r.Left-px(28), px(18)), p.status, c.Muted,
		"本地执行记录 · 元数据投影（语句内容请在 SQL 会话中查看）")
}

// ---- 分页（首屏外记录可达） ----

// historyVisibleCap 依据表格区域高度估算可视行数（与 paintHistoryTable 同式）。
func historyVisibleCap(r wapi.RECT, header, rowHeight int32) int {
	cap := int((r.Bottom - r.Top - header) / rowHeight)
	if cap < 1 {
		cap = 1
	}
	return cap
}

func historyPage(inner wapi.RECT, px func(int32) int32, rows []historyEntry, page int, rowHeight int32) (wapi.RECT, []historyEntry, int, int, int) {
	table := inner
	capacity := historyVisibleCap(table, px(30), rowHeight)
	if len(rows) > capacity {
		table.Bottom -= px(34)
		capacity = historyVisibleCap(table, px(30), rowHeight)
	}
	pages := max(1, (len(rows)+capacity-1)/capacity)
	page = min(max(0, page), pages-1)
	first := page * capacity
	return table, rows[first:min(len(rows), first+capacity)], page, pages, capacity
}

func (d *nativeWindow) tracePageShift(dir int) {
	a := &d.app.trace
	rows := d.traceRows()
	cap := a.lastCap
	if cap <= 0 {
		cap = 1
	}
	pages := (len(rows) + cap - 1) / cap
	if pages < 1 {
		pages = 1
	}
	next := a.page + dir
	if next < 0 {
		next = 0
	}
	if next > pages-1 {
		next = pages - 1
	}
	if next != a.page {
		a.page = next
		d.invalidate()
	}
}

func (d *nativeWindow) auditPageShift(dir int) {
	a := &d.app.audit
	rows := d.auditRows()
	cap := a.lastCap
	if cap <= 0 {
		cap = 1
	}
	pages := (len(rows) + cap - 1) / cap
	if pages < 1 {
		pages = 1
	}
	next := a.page + dir
	if next < 0 {
		next = 0
	}
	if next > pages-1 {
		next = pages - 1
	}
	if next != a.page {
		a.page = next
		d.invalidate()
	}
}

// drawHistoryPager 绘制可见翻页入口（多于可视行时出现）。
func (d *nativeWindow) drawHistoryPager(dc uintptr, r wapi.RECT, page, pages int, prevAct, nextAct string) {
	if pages <= 1 {
		return
	}
	p, c, px := d.painter, d.painter.col(), d.px
	prevR := box(r.Left, r.Bottom-px(30), px(64), px(26))
	drawSecondaryButton(dc, p, c, prevR, "上一页", page > 0, d.hoverIn(prevR))
	if page > 0 {
		d.hits.addFocus(prevR, act(prevAct, "", 0), "上一页")
	}
	nextR := box(r.Left+px(72), r.Bottom-px(30), px(64), px(26))
	drawSecondaryButton(dc, p, c, nextR, "下一页", page < pages-1, d.hoverIn(nextR))
	if page < pages-1 {
		d.hits.addFocus(nextR, act(nextAct, "", 0), "下一页")
	}
	p.textLeft(dc, box(nextR.Right+px(10), r.Bottom-px(26), px(120), px(20)), p.status, c.Muted,
		fmt.Sprintf("第 %d / %d 页", page+1, pages))
}

// historyFilterKey 计算筛选指纹（V706/G486：筛选变更 → 页码归零）。
func historyFilterKey(parts ...string) string {
	return strings.Join(parts, "")
}

// auditDetailPreview 长摘要的限长预览（R06 historyStatementPreview 语义：
// 首个非空行、按 rune 截断加 …，空 → 占位）。OpsTool 详情面板默认整块
// 展示；超过 limit 时改用预览避免超大绘制。
func auditDetailPreview(detail string, maxRunes int) string {
	for _, line := range strings.Split(detail, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		runes := []rune(line)
		if len(runes) > maxRunes {
			return string(runes[:maxRunes]) + "…"
		}
		return line
	}
	return "（空摘要）"
}
