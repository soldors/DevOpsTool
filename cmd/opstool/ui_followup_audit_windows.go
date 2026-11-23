package main

// ui-followup-20261123 · 审计记录只读详情（本线专用文件）。
//
// 语义：
//   - 打开：auditRowOpen(h) 以「打开时快照 + 全字段稳定身份键」记录详情；
//     仅承接 historyEntry 已脱敏摘要（时间/模块/操作/目标/结果/耗时/摘要），
//     凭据、请求头、终端内容与原始载荷不在该结构内，留在受保护数据边界。
//   - 跟随：paintAudit 每帧按身份键在当前 auditRows() 重解析；
//     记录仍在（筛选变化/前插/同名并存）→ 保持显示原记录；
//     原记录消失 → 明确收起。
//   - 关闭：auditDetailClose(focusRestore bool)；优先回原行（行进入焦点链后），
//     原行不可见/未注册焦点时回搜索框，再次回退模块筛选。
//
// 接线方案见 reports/glm/ui-followup-20261123/FINAL.md（audit-row-open /
// audit-detail-close 的输入、归属、焦点登记、Enter/Esc 与回焦）。

import (
	"fmt"
	"time"

	"opstool/internal/core"

	"github.com/twgh/xcgui/wapi"
)

// auditDetailKeyOf 返回记录的全字段稳定身份键（同名并存也可区分）。
func auditDetailKeyOf(h historyEntry) string {
	return fmt.Sprintf("%s|%s|%s|%s|%d|%s|%d", h.time, h.module, h.title, h.target, int(h.status), h.elapsed, h.rows)
}

// auditSafeText 对将进入详情的文本做防御性脱敏（上游已脱敏，此处兜底）。
func auditSafeText(text string) string {
	return core.Scrub(text)
}

// auditRowOpen 以快照打开详情（鼠标点击行 / 行 Enter 的统一入口）。
func (d *nativeWindow) auditRowOpen(h historyEntry) {
	snap := h
	snap.detail = auditSafeText(h.detail)
	snap.title = auditSafeText(h.title)
	snap.target = auditSafeText(h.target)
	a := &d.app.audit
	a.detail = snap
	a.detailKey = auditDetailKeyOf(h)
	a.detailOpen = true
	d.invalidate()
}

// auditRowOpenByIndex 按 auditRows() 当前索引打开（paint_grid 行命中的 i）。
// 越界或模块不符时为 no-op（SQL 执行历史沿用原路径）。
func (d *nativeWindow) auditRowOpenByIndex(i int) {
	if d.app.module != moduleAudit {
		return
	}
	rows := d.auditRows()
	if i < 0 || i >= len(rows) {
		return
	}
	d.auditRowOpen(rows[i])
}

// auditDetailResolve 在当前筛选结果中按身份键重解析详情记录。
func (d *nativeWindow) auditDetailResolve() (historyEntry, bool) {
	a := &d.app.audit
	if !a.detailOpen {
		return historyEntry{}, false
	}
	for _, h := range d.auditRows() {
		if auditDetailKeyOf(h) == a.detailKey {
			return h, true
		}
	}
	return historyEntry{}, false
}

// auditDetailMaybeCollapse 原记录从当前筛选结果消失时明确收起。
func (d *nativeWindow) auditDetailMaybeCollapse() {
	if _, ok := d.auditDetailResolve(); !ok {
		d.app.audit.detailOpen = false
	}
}

// auditDetailClose 关闭详情；focusRestore=true 时按「原行 → 搜索 → 模块筛选」回焦。
// 回焦实现在本线（共享 onKeyDown 只需一行调用，接线方案见报告）。
func (d *nativeWindow) auditDetailClose(focusRestore bool) {
	key := d.app.audit.detailKey
	d.app.audit.detailOpen = false
	if !focusRestore {
		d.invalidate()
		return
	}
	rowRegion, searchRegion, modRegion := -1, -1, -1
	chain := 0
	for i := range d.hits.regions {
		h := &d.hits.regions[i]
		if !h.focus {
			continue
		}
		switch {
		case h.action.kind == "histrow":
			if n := indexInRows(d.auditRows(), h.action.n); n >= 0 && auditDetailKeyOf(d.auditRows()[n]) == key && rowRegion < 0 {
				rowRegion = chain
			}
		case h.action.kind == "audit-search":
			if searchRegion < 0 {
				searchRegion = chain
			}
		case h.action.kind == "audit-module":
			if modRegion < 0 {
				modRegion = chain
			}
		}
		chain++
	}
	switch {
	case rowRegion >= 0 && d.hits.focusCount() > rowRegion:
		d.focusIndex = rowRegion
	case searchRegion >= 0:
		d.focusIndex = searchRegion
	case modRegion >= 0:
		d.focusIndex = modRegion
	default:
		if n := d.hits.focusCount(); n > 0 {
			d.focusIndex %= n
		}
	}
	d.invalidate()
}

func indexInRows(rows []historyEntry, i int) int {
	if i >= 0 && i < len(rows) {
		return i
	}
	return -1
}

// auditDetailRect 计算详情面板矩形（右侧整高列，窄窗收窄）。
func auditDetailRect(r wapi.RECT, px func(int32) int32) wapi.RECT {
	w := r.Right - r.Left
	dw := px(320)
	if max := w / 3; dw > max {
		dw = max
	}
	if dw < px(200) {
		dw = px(200)
	}
	return box(r.Right-dw, r.Top, dw, r.Bottom-r.Top)
}

// paintAuditDetail 绘制只读详情面板（浅/深主题共用令牌）。
func (d *nativeWindow) paintAuditDetail(dc uintptr, r wapi.RECT, h historyEntry) {
	p, c, px := d.painter, d.painter.col(), d.px
	p.fillRect(dc, r, c.Rail)
	p.vLine(dc, r.Left, r.Top, r.Bottom-r.Top, c.Border)
	p.textLeft(dc, box(r.Left+px(14), r.Top+px(10), r.Right-r.Left-px(96), px(24)), p.panelTitle, c.Text, "审计详情")
	// 关闭按钮（audit-detail-close；Esc 同义，接线见报告）。
	closeR := box(r.Right-px(84), r.Top+px(8), px(70), px(26))
	drawSecondaryButton(dc, p, c, closeR, "关闭", true, d.hoverIn(closeR))
	d.hits.addFocus(closeR, act("audit-detail-close", "", 0), "关闭审计详情")
	p.hLine(dc, r.Left, r.Top+px(40), r.Right-r.Left, c.Border)

	row := func(label, value string, mono bool, y int32) int32 {
		p.textLeft(dc, box(r.Left+px(14), y, px(64), px(24)), p.table, c.Muted, label)
		vc := c.Text
		font := p.table
		if mono {
			font = p.tableMono
		}
		if value == "" {
			value = "—"
			vc = c.DisabledText
		}
		p.textLeft(dc, box(r.Left+px(82), y, r.Right-r.Left-px(96), px(24)), font, vc, value)
		return y + px(28)
	}
	y := r.Top + px(52)
	y = row("时间", h.time, true, y)
	y = row("模块", h.module, false, y)
	y = row("操作", h.title, false, y)
	y = row("目标", h.target, true, y)
	y = row("结果", h.status.label(), false, y)
	elapsed := "0 ms"
	if h.elapsed > 0 {
		elapsed = fmtDuration(h.elapsed)
	}
	y = row("耗时", elapsed, true, y)
	if h.rows > 0 {
		y = row("行数", fmtInt(h.rows), true, y)
	}
	if y+px(10) < r.Bottom-px(16) {
		p.hLine(dc, r.Left+px(14), y, r.Right-r.Left-px(28), c.SoftBorder)
		y += px(8)
		p.textLeft(dc, box(r.Left+px(14), y, r.Right-r.Left-px(28), px(18)), p.tableHead, c.Muted, "摘要（已脱敏）")
		y += px(22)
		drawCodeBlock(d, dc, p, c, box(r.Left+px(14), y, r.Right-r.Left-px(28), r.Bottom-y-px(12)), h.detail)
	}
}

func fmtDuration(dur time.Duration) string {
	return fmt.Sprintf("%d ms", dur.Milliseconds())
}

func fmtInt(n int) string {
	return fmt.Sprintf("%d", n)
}
