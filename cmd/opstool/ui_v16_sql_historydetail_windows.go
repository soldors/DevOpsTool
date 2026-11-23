package main

// ui_v16_sql_historydetail_windows.go · night-v16 D1: SQL 执行历史详情（只读元数据）。
//
// 参考 DevTools R06。把 SQL 结果区历史行的“查看历史详情（模拟）”Toast 替换为可在结果详情区
// 展示当前选中记录的只读执行元数据（时间/目标/状态/耗时/行数/运行归属），复用既有状态与视觉
// 样式（对标 ui_followup_audit 的审计详情：paintedRows 帧快照 + 结构相等身份 + 关闭回焦）。
//
// 本文件为 SQL 历史详情的本线实现与状态。命中分发 "histrow"（非审计模块）在共享
// interaction_windows.go 里，需 Codex 接入两行最小 diff：
//   case "histrow": ... else { d.sqlHistoryOpenByIndex(a.n) }        // 替换 setToast("查看历史详情（模拟）")
//   case "hist-detail-close": d.sqlHistoryDetailClose(true)          // 新增关闭
//   （并把 "hist-detail-close" 加入动作分发白名单 interaction_windows.go:224/231 附近）
// 端到端真实点击在未接共享分发前标 PARTIAL；本文件的可运行实现由 sqlHistoryOpenByIndex 直接驱动测试。

import (
	"fmt"

	"github.com/twgh/xcgui/wapi"
)

// sqlHistoryState 是 SQL 结果历史详情的只读状态（帧快照 + 关闭回焦），与审计详情语义一致。
type sqlHistoryState struct {
	detailOpen   bool
	detail       historyEntry
	paintedRows  []historyEntry // 绘制历史表帧快照，用于前插后仍定位原记录
	restoreFocus bool
}

// sqlHistoryOpenByIndex 打开当前历史表帧中第 i 行的只读详情。使用绘制帧登记的行，
// 避免后台事件在“点击帧→处理”之间前插记录导致行错位（与 auditRowOpenByIndex 同语义）。
func (d *nativeWindow) sqlHistoryOpenByIndex(i int) bool {
	s := &d.sqlHistory
	rows := s.paintedRows
	if i < 0 || i >= len(rows) {
		return false
	}
	s.detail, s.detailOpen, s.restoreFocus = rows[i], true, true
	d.invalidate()
	return true
}

// sqlHistoryOpen 直接以一条记录打开（供内部/测试使用，等价于点中该记录行）。
func (d *nativeWindow) sqlHistoryOpen(h historyEntry) {
	s := &d.sqlHistory
	s.detail, s.detailOpen, s.restoreFocus = h, true, true
	d.invalidate()
}

// sqlHistoryDetailClose 关闭详情；restore 为真时标记回焦到原历史行。
func (d *nativeWindow) sqlHistoryDetailClose(restore bool) {
	s := &d.sqlHistory
	s.detailOpen, s.restoreFocus = false, restore
	d.invalidate()
}

// restoreSQLHistoryFocus 在关闭后把键盘焦点落回原历史行（结构相等身份匹配）。
func (d *nativeWindow) restoreSQLHistoryFocus() {
	s := &d.sqlHistory
	if !s.restoreFocus {
		return
	}
	s.restoreFocus = false
	target := -1
	n := d.hits.focusCount()
	for i := 0; i < n; i++ {
		hit, _ := d.hits.focusRect(i)
		if hit.action.kind == "histrow" {
			idx := hit.action.n
			if idx >= 0 && idx < len(s.paintedRows) && s.paintedRows[idx] == s.detail {
				target = i
				break
			}
		}
	}
	if target >= 0 {
		d.focusIndex = target
	}
}

// paintSQLHistoryDetail 绘制 SQL 执行历史只读详情（受限执行元数据，不含语句正文）。
func (d *nativeWindow) paintSQLHistoryDetail(dc uintptr, r wapi.RECT, h historyEntry) {
	p, c, px := d.painter, d.painter.col(), d.px
	p.fillRect(dc, r, c.Rail)
	p.vLine(dc, r.Left, r.Top, r.Bottom-r.Top, c.Border)
	p.textLeft(dc, box(r.Left+px(14), r.Top+px(10), r.Right-r.Left-px(96), px(24)), p.panelTitle, c.Text, "执行历史详情")
	closeR := box(r.Right-px(84), r.Top+px(8), px(70), px(26))
	drawSecondaryButton(dc, p, c, closeR, "关闭", true, d.hoverIn(closeR))
	d.hits.addFocus(closeR, act("hist-detail-close", "", 0), "关闭执行历史详情")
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
	rows := fmt.Sprintf("%d", h.rows)
	if h.rows == 0 {
		rows = "0（空结果）"
	}
	y = row("时间", h.time, true, y)
	y = row("目标", h.target, true, y)
	y = row("状态", h.status.label(), false, y)
	y = row("耗时", elapsed, true, y)
	y = row("行数", rows, true, y)
	y = row("归属", h.module, false, y)
	p.textLeft(dc, box(r.Left+px(14), y+px(4), r.Right-r.Left-px(28), px(18)), p.status, c.Muted,
		"只读执行元数据 · 语句正文请在 SQL 会话中查看")
}
