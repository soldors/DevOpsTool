package main

// G-v5 · 资产页原型还原：左侧搜索/分类（真实类型与环境），右侧紧凑卡片总览。
//
// 数据全部来自既有 inventory/assets（无假在线数、无云/中间件占位分类）。
// 卡片复用既有 asset-select / asset-detail / asset-open 动作与连接弹窗；
// 分类行由 inv-kind-pick / inv-env-pick 直接设置。

import (
	"fmt"

	"github.com/twgh/xcgui/wapi"
)

// paintAssetsSidebar 绘制资产页左侧：搜索、分类、环境与新建连接。
func (d *nativeWindow) paintAssetsSidebar(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	p.fillRect(dc, r, c.SidebarSurface)

	searchR := box(r.Left+px(PaneContentPad), r.Top+px(10), r.Right-r.Left-px(2*PaneContentPad), px(v4SearchH))
	d.sidebarFilter.assetField = searchR
	d.hits.addFocus(searchR, act("inv-search", "", 0), "搜索资产")
	d.paintExplorerSearch(dc, searchR, d.ideSidePanel(), sidebarFilterAssets, "inv-search-clear")

	categories := r
	categories.Top = searchR.Bottom + px(14)
	categories.Bottom = r.Bottom - px(48)
	d.paintAssetCategories(dc, categories)

	// 新建连接固定在侧栏底部（复用既有弹窗）。
	addR := box(r.Left+px(PaneContentPad), r.Bottom-px(44), r.Right-r.Left-px(2*PaneContentPad), px(32))
	label := d.assetsNewLabel()
	aaFillRoundRect(dc, p, addR, px(RadiusControl), c.Primary)
	x := addR.Left + max(px(8), (addR.Right-addR.Left-textWidth(dc, p.bodyStrong, label)-px(20))/2)
	drawPlusGlyph(dc, p, box(x, addR.Top+px(9), px(14), px(14)), c.PrimaryText)
	p.textLeft(dc, box(x+px(20), addR.Top, addR.Right-x-px(24), addR.Bottom-addR.Top), p.bodyStrong, c.PrimaryText, label)
	d.hits.addFocus(addR, act("asset-new", "", 0), label)
}

// paintAssetCards 绘制右侧资产卡片总览（紧凑两列起，窄面板自动单列）。
func (d *nativeWindow) paintAssetCards(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	rows := d.assetRowsFiltered()
	if len(rows) == 0 {
		drawEmptyState(dc, p, c, r, "没有匹配的资产", "调整搜索、分类或环境后再试。")
		return
	}
	cardH, gap := px(assetTileHeight), px(assetTileGap)
	cards, cols, visible, last := d.assetCardViewport(r, len(rows))
	// 300 是换列阈值。按可用物理像素均分整行，余数分给前几列，末行沿用同一列宽。
	n := int32(cols)
	usable := max(0, cards.Right-cards.Left-(n-1)*gap)
	width, extra := usable/n, usable%n
	startRow := min(d.app.inventory.cardRow, last)
	d.app.inventory.cardRow = startRow
	first := startRow * cols
	end := min(len(rows), first+cols*visible)
	if last > 0 {
		p.textLeft(dc, box(r.Left, r.Top, r.Right-r.Left-px(68), px(24)), p.status, c.Muted,
			fmt.Sprintf("%d–%d / %d 项", first+1, end, len(rows)))
		for i, control := range []struct {
			label, glyph string
			enabled      bool
			delta        int
		}{
			{"上一屏资产", "‹", startRow > 0, -visible},
			{"下一屏资产", "›", startRow < last, visible},
		} {
			page := box(r.Right-px(60)+int32(i)*px(32), r.Top, px(28), px(24))
			d.toolbarAction(dc, page, control.glyph, control.enabled, d.hoverIn(page))
			if control.enabled {
				d.hits.addFocus(page, act("asset-page", "", control.delta), control.label)
			}
		}
	}
	// N06/G189：同名资产焦点标签去歧义（同名后缀 #序号）。
	nameCount := map[string]int{}
	for _, a := range rows[first:end] {
		nameCount[a.name]++
	}
	nameSeen := map[string]int{}
	labelFor := func(a asset) string {
		if nameCount[a.name] > 1 {
			nameSeen[a.name]++
			return fmt.Sprintf("%s #%d", a.name, nameSeen[a.name])
		}
		return a.name
	}
	for i, a := range rows[first:end] {
		col, row := int32(i%cols), int32(i/cols)
		x := cards.Left + col*(width+gap) + min(col, extra)
		cardW := width
		if col < extra {
			cardW++
		}
		cardR := box(x, cards.Top+row*(cardH+gap), cardW, cardH)
		d.hits.add(cardR, act2("asset-select", a.id, ""), labelFor(a))
		d.paintAssetTile(dc, cardR, a)
	}
}

func (d *nativeWindow) assetCardsRect(r wapi.RECT) wapi.RECT {
	r.Left += d.assetsSidebarWidth(r) + d.px(16)
	r.Right -= d.px(16)
	r.Top += d.px(16)
	return r
}

func (d *nativeWindow) assetCardViewport(r wapi.RECT, count int) (cards wapi.RECT, cols, visible, last int) {
	cards = r
	c, v := assetCardGrid(r, d.px)
	if count > int(c*v) {
		cards.Top += d.px(26)
		c, v = assetCardGrid(cards, d.px)
	}
	cols, visible = int(c), int(v)
	last = max(0, (count+cols-1)/cols-visible)
	return
}

func (d *nativeWindow) moveAssetRows(delta int) {
	r := d.assetCardsRect(d.layout.workArea)
	_, _, _, last := d.assetCardViewport(r, len(d.assetRowsFiltered()))
	inv := &d.app.inventory
	row := min(last, max(0, inv.cardRow+delta))
	if row != inv.cardRow {
		inv.cardRow = row
		invalidateRegion(d.hwnd, &r)
	}
}

// assetCardGrid 计算卡片网格列数与可视行数（紧凑宽度自动单列）。
func assetCardGrid(r wapi.RECT, px func(int32) int32) (cols, rowsVisible int32) {
	cardW, cardH := px(assetTileWidth), px(assetTileHeight)
	gapX, gapY := px(assetTileGap), px(assetTileGap)
	cols = (r.Right - r.Left + gapX) / (cardW + gapX)
	if cols < 1 {
		cols = 1
	}
	rowsVisible = (r.Bottom - r.Top + gapY) / (cardH + gapY)
	if rowsVisible < 1 {
		rowsVisible = 1
	}
	return
}
