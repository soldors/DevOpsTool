package main

import (
	"slices"
	"time"

	"github.com/twgh/xcgui/wapi"
)

// 缓存当前结果的静态几何与行顺序。滚动只更新视口，排序、筛选、快照和字体变化会各自使缓存失效。
type resultGridLayout struct {
	snapshot *resultSnapshot
	view     resultGridOrder
	order    []int

	columnsMeasured bool
	available, dpi  int32
	fonts           [3]uintptr
	widths          []int32
	offsets         []int64
	contentWidth    int32
}

type resultGridOrder struct {
	filter, sortKey string
	sortAsc         bool
}

func (g *resultGridLayout) useSnapshot(res *resultSnapshot) {
	if g.snapshot != res {
		*g = resultGridLayout{snapshot: res}
	}
}

func (g *resultGridLayout) rowOrder(res *resultSnapshot, v viewState) []int {
	g.useSnapshot(res)
	view := resultGridOrder{v.filter, v.sortKey, v.sortAsc}
	if g.order == nil || g.view != view {
		g.view = view
		g.order = visibleRowOrder(res, v)
	}
	return g.order
}

func (g *resultGridLayout) columnGeometry(d *nativeWindow, dc uintptr, res *resultSnapshot, available int32) ([]int32, []int64, int32) {
	g.useSnapshot(res)
	p := d.painter
	fonts := [3]uintptr{p.tableHead, p.table, p.tableMono}
	if !g.columnsMeasured || g.available != available || g.dpi != d.dpi || g.fonts != fonts {
		g.columnsMeasured = true
		g.available, g.dpi, g.fonts = available, d.dpi, fonts
		g.widths, g.contentWidth = d.resultColumnWidths(dc, res, available)
		g.offsets = make([]int64, len(g.widths)+1)
		for i, width := range g.widths {
			g.offsets[i+1] = g.offsets[i] + int64(width)
		}
	}
	return g.widths, g.offsets, g.contentWidth
}

type resultGridPaint struct {
	body                 wapi.RECT
	session              *session
	snapshot             *resultSnapshot
	firstHit, endHit     int
	firstHover, endHover int
}

func (d *nativeWindow) canPaintScrolledGrid() bool {
	frame := d.gridPaint
	s := d.app.currentSession()
	return d.app.module == moduleSQL && s != nil && s == frame.session && s.result != nil &&
		s.result == frame.snapshot && s.view.resultTab == resultTabResults && s.resultPaneExpanded() &&
		frame.body.Right > frame.body.Left && frame.body.Bottom > frame.body.Top &&
		frame.endHit <= len(d.hits.regions) && frame.endHover <= len(d.windowHover.regions) &&
		(d.app.toast == "" || d.app.toastVisible(time.Now()))
}

// paintScrolledGrid redraws only the table in the existing frame buffer and
// replaces its slice of the hit registry without changing the surrounding UI.
func (d *nativeWindow) paintScrolledGrid(dc uintptr) bool {
	if !d.canPaintScrolledGrid() {
		return false
	}
	save, _, _ := gdiSaveDC.Call(dc)
	if save == 0 {
		return false
	}
	defer gdiRestoreDC.Call(dc, save)

	frame := &d.gridPaint
	body := frame.body
	gdiIntersectClipRect.Call(dc, uintptr(body.Left), uintptr(body.Top), uintptr(body.Right), uintptr(body.Bottom))
	restoreRound := clipRoundRect(dc, d.layout.results, d.px(10))
	gdiIntersectClipRect.Call(dc, uintptr(body.Left), uintptr(body.Top), uintptr(body.Right), uintptr(body.Bottom))
	d.painter.fillRect(dc, body, d.painter.col().Canvas)

	target := d.focusTargetForPaint()
	wholeFrame := d.hits
	d.hits = d.gridPaintHits
	d.hits.reset()
	wholeHover := d.paintHover
	gridHover := *wholeHover
	gridHover.regions = d.gridPaintHover[:0]
	d.paintHover = &gridHover
	d.paintGrid(dc, body, frame.session)
	d.paintHover = wholeHover
	d.gridPaintHover = gridHover.regions
	wholeHover.regions = slices.Replace(wholeHover.regions, frame.firstHover, frame.endHover, gridHover.regions...)
	frame.endHover = frame.firstHover + len(gridHover.regions)
	d.gridPaintHits = d.hits
	d.hits.regions = slices.Replace(wholeFrame.regions, frame.firstHit, frame.endHit, d.gridPaintHits.regions...)
	frame.endHit = frame.firstHit + len(d.gridPaintHits.regions)
	d.gridPaintHits.reset()
	restoreRound()

	// Match full-frame layer order for the parts overlapping the grid.
	aaStrokeRoundRect(dc, d.painter, d.layout.results, d.px(10), d.ws().Border, 1)
	d.paintToast(dc, d.layout)
	d.restorePaintedFocus(target)
	d.clampFocusIndex()
	if d.keyboardFocus {
		d.paintFocusRing(dc)
	}
	return true
}
