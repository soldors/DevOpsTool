package main

import (
	"fmt"

	"github.com/twgh/xcgui/wapi"
)

// sqlHistoryState 是 SQL 结果历史详情的只读状态（帧快照 + 关闭回焦），与审计详情语义一致。
type sqlHistoryState struct {
	detailOpen   bool
	detail       historyEntry
	paintedRows  []historyEntry
	restoreFocus bool
}

func (d *nativeWindow) sqlHistoryVisible() bool {
	s := d.app.currentSession()
	return d.app.module == moduleSQL && s.resultPaneExpanded() && s.view.resultTab == resultTabHistory
}

// sqlHistoryOpenByIndex 打开当前历史表帧中第 i 行的只读详情。使用绘制帧登记的行，
// 避免后台事件在“点击帧→处理”之间前插记录导致行错位（与 auditRowOpenByIndex 同语义）。
func (d *nativeWindow) sqlHistoryOpenByIndex(i int) bool {
	s := &d.sqlHistory
	rows := s.paintedRows
	if i < 0 || i >= len(rows) {
		return false
	}
	d.sqlHistoryOpen(rows[i])
	return true
}

// sqlHistoryOpen 直接以一条记录打开（供内部/测试使用，等价于点中该记录行）。
func (d *nativeWindow) sqlHistoryOpen(h historyEntry) {
	s := &d.sqlHistory
	s.detail, s.detailOpen, s.restoreFocus = h, true, false
	d.focusAfterPaint = act("hist-detail-close", "", 0)
	d.invalidate()
}

// sqlHistoryDetailClose 关闭详情；restore 为真时标记回焦到原历史行。
func (d *nativeWindow) sqlHistoryDetailClose(restore bool) {
	s := &d.sqlHistory
	s.detailOpen, s.restoreFocus = false, restore
	d.focusAfterPaint = action{}
	d.invalidate()
}

// restoreSQLHistoryFocus 在关闭后把键盘焦点落回原历史行（结构相等身份匹配）。
func (d *nativeWindow) restoreSQLHistoryFocus() {
	s := &d.sqlHistory
	if !s.restoreFocus {
		return
	}
	s.restoreFocus = false
	fallback := -1
	for i := 0; i < d.hits.focusCount(); i++ {
		hit, _ := d.hits.focusRect(i)
		if hit.action == act("restab", "", resultTabHistory) {
			fallback = i
		}
		if hit.action.kind == "sql-histrow" {
			idx := hit.action.n
			if idx >= 0 && idx < len(s.paintedRows) && s.paintedRows[idx] == s.detail {
				d.focusIndex = i
				return
			}
		}
	}
	if fallback >= 0 {
		d.focusIndex = fallback
	}
}

// paintSQLHistoryDetail 绘制 SQL 执行历史只读详情（受限执行元数据，不含语句正文）。
func (d *nativeWindow) paintSQLHistoryDetail(dc uintptr, r wapi.RECT, h historyEntry) {
	p, c, px := d.painter, d.painter.col(), d.px
	p.fillRect(dc, r, c.Rail)
	p.vLine(dc, r.Left, r.Top, r.Bottom-r.Top, c.Border)
	closeR := box(r.Right-px(80), r.Top+px(5), px(68), px(26))
	p.textLeft(dc, box(r.Left+px(12), r.Top+px(6), closeR.Left-r.Left-px(20), px(24)), p.panelTitle, c.Text, "执行历史详情")
	drawSecondaryButton(dc, p, c, closeR, "关闭", true, d.hoverIn(closeR))
	d.hits.addFocus(closeR, act("hist-detail-close", "", 0), "关闭执行历史详情")
	p.hLine(dc, r.Left, r.Top+px(36), r.Right-r.Left, c.Border)

	elapsed, rows := "—", "—"
	if h.elapsed > 0 {
		elapsed = fmt.Sprintf("%d ms", h.elapsed.Milliseconds())
	}
	if h.status == statusDone {
		rows = fmt.Sprintf("%d", h.rows)
	}
	fields := [...]struct{ label, value string }{
		{"时间", h.time}, {"状态", h.status.label()},
		{"目标", h.target}, {"耗时", elapsed},
		{"模块", h.module}, {"行数", rows},
	}
	width := (r.Right - r.Left - px(24)) / 2
	top := r.Top + px(40)
	rowH := min(px(28), (r.Bottom-top)/3)
	for i, field := range fields {
		x, y := r.Left+px(12)+int32(i%2)*width, top+int32(i/2)*rowH
		p.textLeft(dc, box(x, y, px(40), rowH), p.table, c.Muted, field.label)
		p.textLeft(dc, box(x+px(42), y, width-px(48), rowH), p.table, c.Text, orDefault(field.value, "—"))
	}
}
