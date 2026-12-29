package main

import (
	"fmt"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
	"opstool/internal/sqlstore"
)

type historyDetailModalState struct {
	modalText
	d                    *nativeWindow
	h                    explorerHistoryEntry
	connID, database     string
	copyR, openR, closeR gfx.Rect
}

func (d *nativeWindow) openHistoryDetailModal(s *session, idx int) bool {
	if s == nil || idx < 0 || idx >= len(s.explorer.hist) {
		return false
	}
	h := s.explorer.hist[idx]
	st := &historyDetailModalState{d: d, h: h, connID: firstNonEmpty(h.connID, s.assetID), database: firstNonEmpty(h.database, s.queryDatabase)}
	if !d.openWinUIModal(modalHistoryDetail, "执行历史详情", 580, 460, st, nil) {
		return false
	}
	d.modal.historyDetail = st
	return true
}

const (
	historyDetailCopy host.CommandID = iota + 1
	historyDetailOpen
	historyDetailClose
)

func (st *historyDetailModalState) Draw(f *host.Frame) {
	h, b, px, c := st.h, f.Bounds, f.Px, f.Theme
	x, y, right := b.Left+px(20), b.Top+px(10), b.Right-px(20)
	f.Text(dialogBox(x, y, right-x, px(24)), gfx.FontBody, c.Muted, "时间："+h.at.Format("2006-01-02 15:04:05"), gfx.AlignLeft)
	y += px(28)
	ink, bg := c.Danger, c.DangerBg
	switch h.status {
	case sqlstore.HistorySuccess:
		ink, bg = c.Success, c.SuccessBg
	case sqlstore.HistoryCanceled:
		ink, bg = c.Muted, c.NeutralBadge
	case sqlstore.HistoryBlockedRO:
		ink, bg = c.Warning, c.WarningBg
	}
	badge := dialogBox(x, y, px(82), px(22))
	widget.Panel(f, badge, px(10), bg, bg)
	f.Text(badge, gfx.FontSub, ink, historyStatusLabel(h.status), gfx.AlignCenter)
	f.Text(dialogBox(badge.Right+px(10), y, right-badge.Right-px(10), px(22)), gfx.FontBody, c.Muted, fmt.Sprintf("耗时：%d ms · 返回 %d 行", h.durationMs, h.rows), gfx.AlignLeft)
	y += px(26)
	f.Text(dialogBox(x, y, right-x, px(24)), gfx.FontBody, c.Muted, "连接："+firstNonEmpty(h.connName, st.connID, "—")+"   数据库："+firstNonEmpty(st.database, "—"), gfx.AlignLeft)
	y += px(26)
	if h.errorMsg != "" {
		f.Text(dialogBox(x, y, right-x, px(24)), gfx.FontBody, c.Danger, "错误："+h.errorMsg, gfx.AlignLeft)
		y += px(26)
	}
	body := gfx.Rect{Left: x, Top: y + px(6), Right: right, Bottom: b.Bottom - px(58)}
	widget.Panel(f, body, px(6), c.Border, c.Panel)
	st.draw(f, gfx.Rect{Left: x + px(10), Top: body.Top + px(8), Right: right - px(5), Bottom: body.Bottom - px(8)}, gfx.FontMono, h.sql)
	st.copyR, st.openR, st.closeR = dialogFooter(f, px(92), px(124))
	dialogButton(f, historyDetailCopy, st.copyR, "复制 SQL", 0)
	dialogButton(f, historyDetailOpen, st.openR, "在新标签打开", widget.Primary)
	dialogButton(f, historyDetailClose, st.closeR, "关闭", 0)
}

func (st *historyDetailModalState) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	d := st.d
	if d.modal.historyDetail != st {
		return
	}
	switch cmd {
	case historyDetailCopy:
		d.copyWithToast(st.h.sql, "已复制 SQL")
	case historyDetailOpen:
		d.closeModal()
		d.newExplorerQuery(firstNonEmpty(st.connID, d.app.currentSession().assetID), st.database, d.nextHistoryTabTitle(st.h), st.h.sql)
	case historyDetailClose:
		w.Close()
	}
}
