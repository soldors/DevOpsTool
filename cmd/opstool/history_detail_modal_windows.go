package main

// 执行历史详情弹窗（modalHistoryDetail）：从左侧历史右键「查看详情」打开。
// 统一 ModalDialogFrame，完整 SQL 可滚动，支持复制 SQL 与在新标签打开。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

type historyDetailModalState struct {
	h         explorerHistoryEntry
	connID    string
	database  string
	scroll    int32
	maxScroll int32
	copyR     wapi.RECT
	openR     wapi.RECT
	closeR    wapi.RECT
	scrollBar SlimScrollBarCore
}

type historyDetailModalLayout struct {
	width, height        int32
	body                 wapi.RECT
	footerTop            int32
	copyR, openR, closeR wapi.RECT
}

func (d *nativeWindow) historyDetailModalLayout() historyDetailModalLayout {
	w, h := d.modal.width, d.modal.height
	if w == 0 || h == 0 {
		w, h = d.px(580), d.px(460)
	}
	px := d.px
	l := historyDetailModalLayout{width: w, height: h}
	l.footerTop = h - px(58)
	l.body = box(px(24), px(180), w-px(48), l.footerTop-px(12)-px(180))
	l.copyR = box(px(24), l.footerTop+px(14), px(92), px(30))
	l.openR = box(l.copyR.Right+px(8), l.footerTop+px(14), px(118), px(30))
	l.closeR = box(w-px(24)-px(72), l.footerTop+px(14), px(72), px(30))
	return l
}

func (d *nativeWindow) openHistoryDetailModal(s *session, idx int) bool {
	if s == nil || idx < 0 || idx >= len(s.explorer.hist) {
		return false
	}
	h := s.explorer.hist[idx]
	st := &historyDetailModalState{
		h: h, connID: firstNonEmpty(h.connID, s.assetID), database: firstNonEmpty(h.database, s.queryDatabase),
		scrollBar: SlimScrollBarCore{Vertical: true, DPI: d.dpi},
	}
	return d.openModalFrame(modalHistoryDetail, "执行历史详情", d.px(580), d.px(460), func() {
		d.modal.historyDetail = st
	})
}

func (d *nativeWindow) historyDetailWheel(delta int32) {
	st := d.modal.historyDetail
	if st == nil {
		return
	}
	step := int32(d.px(64))
	if delta > 0 {
		step = -step
	}
	next := min(st.maxScroll, max(0, st.scroll+step))
	if next != st.scroll {
		st.scroll = next
		invalidatePopup(d.modal.hwnd, nil)
	}
}

func (d *nativeWindow) historyDetailModalClick(x, y int32) bool {
	st := d.modal.historyDetail
	if st == nil {
		return false
	}
	l := d.historyDetailModalLayout()
	if inside(l.copyR, x, y) {
		d.copyWithToast(st.h.sql, "已复制 SQL")
		return true
	}
	if inside(l.openR, x, y) {
		h, asset, db := st.h, st.connID, st.database
		d.closeModal()
		d.newExplorerQuery(firstNonEmpty(asset, d.app.currentSession().assetID), db, d.nextHistoryTabTitle(h), h.sql)
		return true
	}
	if inside(l.closeR, x, y) {
		d.closeModal()
		return true
	}
	return false
}

func (d *nativeWindow) paintHistoryDetailModal(dc uintptr, r wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	c := d.painter.col()
	st := d.modal.historyDetail
	if st == nil {
		return
	}
	st.scrollBar.SetDPI(d.dpi)
	l := d.historyDetailModalLayout()
	h := st.h
	p.textLeft(dc, box(px(24), px(14), r.Right-px(60), px(30)), p.panelTitle, pal.Text, "执行历史详情")
	p.textLeft(dc, box(px(24), px(56), r.Right-px(48), px(22)), p.status, pal.Text2,
		"时间："+h.at.Format("2006-01-02 15:04:05"))
	badge := box(px(24), px(82), px(82), px(22))
	drawMiniBadge(dc, p, c, badge, historyStatusLabel(h.status), historyStatusColor(h.status, d.v4Panel()))
	p.textLeft(dc, box(px(116), px(83), r.Right-px(140), px(22)), p.status, pal.Text2,
		fmt.Sprintf("耗时：%d ms · 返回 %d 行", h.durationMs, h.rows))
	p.textLeft(dc, box(px(24), px(110), r.Right-px(48), px(22)), p.status, pal.Text2,
		"连接："+firstNonEmpty(h.connName, h.connID, "—")+"   数据库："+firstNonEmpty(h.database, "—"))
	if h.errorMsg != "" {
		p.textLeft(dc, box(px(24), px(136), r.Right-px(48), px(22)), p.status, c.Danger, "错误："+h.errorMsg)
	}
	p.hLine(dc, px(24), px(166), r.Right-px(48), c.SoftBorder)

	view := l.body
	// 代码区：每行 px(18)，内容高度驱动 SlimScrollBarCore。
	sql := strings.ReplaceAll(h.sql, "\r\n", "\n")
	lines := strings.Split(sql, "\n")
	lineH := px(18)
	st.maxScroll = max(0, int32(len(lines))*lineH-(view.Bottom-view.Top))
	st.scroll = min(st.scroll, st.maxScroll)
	st.scrollBar.SetMetrics(int64(view.Bottom-view.Top), int64(len(lines))*int64(lineH), int64(st.scroll))
	st.scrollBar.SetTrack(box(r.Right-px(16), view.Top, px(10), view.Bottom-view.Top))
	st.scrollBar.Draw(p, dc, c.CardSurface, d.app.theme.dark)
	aaFillRoundRect(dc, p, view, px(6), c.CardSurface)
	saved, _, _ := gdiSaveDC.Call(dc)
	if saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(view.Left+px(8)), uintptr(view.Top+px(6)), uintptr(view.Right-px(16)), uintptr(view.Bottom-px(6)))
	}
	y := view.Top + px(6) - st.scroll
	for _, line := range lines {
		p.textLeft(dc, box(view.Left+px(8), y, view.Right-view.Left-px(30), lineH), p.code, pal.Text, line)
		y += lineH
	}
	if saved != 0 {
		gdiRestoreDC.Call(dc, saved)
	}
	p.hLine(dc, px(24), l.footerTop, r.Right-px(48), c.SoftBorder)
	for _, it := range []struct {
		r       wapi.RECT
		text    string
		primary bool
	}{{l.copyR, "复制 SQL", false}, {l.openR, "在新标签打开", false}, {l.closeR, "关闭", true}} {
		if it.primary {
			aaFillRoundRect(dc, p, it.r, px(5), c.Primary)
			p.textCenter(dc, it.r, p.bodyStrong, c.PrimaryText, it.text)
		} else {
			aaFillRoundRect(dc, p, it.r, px(5), pal.Surface2)
			aaStrokeRoundRect(dc, p, it.r, px(5), pal.Border, 1)
			p.textCenter(dc, it.r, p.status, pal.Text2, it.text)
		}
	}
}
