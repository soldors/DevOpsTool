package main

// stream_export_ui_windows.go · 结果区导出双模式入口与进度徽章绘制。

import (
	"fmt"
	"sync/atomic"

	"github.com/twgh/xcgui/wapi"
)

// exportDual 是结果区「导出 CSV」按钮的统一入口：
// 未截断时直接导出内存结果；已截断时弹出双模式紧凑菜单。
func (d *nativeWindow) exportDual() {
	s := d.app.currentSession()
	if s == nil || s.result == nil || s.result.status != statusDone || s.view.resultTab != resultTabResults {
		return
	}
	if s.streamExport != nil && s.streamExport.active {
		// 导出中：点按钮即取消。
		d.streamExportCancel(s)
		return
	}
	// 截断或下拉：弹双模式菜单（用结果区导出按钮屏幕矩形定位）。
	if s.result.active().truncated || resultOverviewTruncated(s) {
		trigger := d.exportButtonScreenRect()
		d.openToolPopupAt("export-menu", trigger)
		return
	}
	d.exportCSV()
}

func resultOverviewTruncated(s *session) bool {
	if s == nil || s.result == nil {
		return false
	}
	ar := s.result.active()
	if ar.raw != nil {
		return ar.raw.Truncated
	}
	return ar.truncated
}

// exportButtonScreenRect 返回结果区导出按钮的屏幕坐标矩形（供下拉定位）。
func (d *nativeWindow) exportButtonScreenRect() wapi.RECT {
	r := d.layout.results
	px := d.px
	local := box(r.Right-px(112), r.Top+px(7), px(100), px(28))
	var origin wapi.POINT
	wapi.ClientToScreen(d.hwnd, &origin)
	return wapi.RECT{
		Left: origin.X + local.Left, Top: origin.Y + local.Bottom,
		Right: origin.X + local.Right, Bottom: origin.Y + local.Bottom,
	}
}

// paintStreamBadge 在结果区底栏右侧绘制流式导出进度徽章（每 200ms 节流刷新）。
func (d *nativeWindow) paintStreamBadge(dc uintptr, r wapi.RECT, s *session) bool {
	if s == nil || s.streamExport == nil || !s.streamExport.active {
		return false
	}
	st := s.streamExport
	_, pal, px := d.painter, d.ws(), d.px
	p := d.painter
	mb := float64(atomic.LoadInt64(&st.bytes)) / 1024.0 / 1024.0
	label := fmt.Sprintf("流式导出中 · 已写 %s 行 · %.1f MB", commaInt(atomic.LoadInt64(&st.rows)), mb)
	labW := textWidth(dc, p.status, label)
	const cancelW = 52
	totalW := labW + px(cancelW) + px(28)
	x := r.Right - totalW - px(12)
	if x < r.Left+px(200) {
		x = r.Left + px(200)
	}
	badge := box(x, r.Bottom-px(30), totalW, px(24))
	aaFillRoundRect(dc, p, badge, px(6), blendColor(pal.Surface, pal.Accent, 0.12))
	p.textLeft(dc, box(badge.Left+px(10), badge.Top, labW, badge.Bottom-badge.Top), p.status, pal.Accent, label)
	cancelR := box(badge.Right-px(cancelW)-px(6), badge.Top+px(3), px(cancelW), px(18))
	aaFillRoundRect(dc, p, cancelR, px(4), pal.Surface)
	aaStrokeRoundRect(dc, p, cancelR, px(4), pal.BorderStrong, 1)
	p.textCenter(dc, cancelR, p.status, pal.Text2, "取消")
	d.hits.addFocus(cancelR, act("stream-export-cancel", "", 0), "取消全量导出")
	return true
}
