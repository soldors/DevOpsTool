package main

// G-v5 · 资产页原型还原：左侧搜索/分类/状态，右侧紧凑卡片总览。
//
// 数据全部来自既有 inventory/assets（无假在线数、无云/中间件占位分类）。
// 卡片复用既有 asset-select / asset-detail / asset-open 动作与连接弹窗；
// 分类和连接状态独立筛选。

import (
	"fmt"

	"github.com/twgh/xcgui/wapi"
)

// paintAssetsSidebar 绘制资产页左侧：搜索、分类、状态与新建资产。
func (d *nativeWindow) paintAssetsSidebar(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	p.fillRect(dc, r, c.SidebarSurface)

	header := box(r.Left, r.Top, r.Right-r.Left, px(40))
	bar := box(header.Left+px(14), header.Top+(px(40)-px(11))/2, px(3), px(11))
	aaFillRoundRect(dc, p, bar, px(2), c.Accent)
	p.textLeft(dc, box(bar.Right+px(8), header.Top, header.Right-bar.Right-px(20), px(40)), p.panelTitle, c.Text, "资产管理")
	p.hLine(dc, r.Left, header.Bottom-1, r.Right-r.Left, c.SoftBorder)
	searchR := box(r.Left+px(PaneContentPad), header.Bottom+px(10), r.Right-r.Left-px(2*PaneContentPad), px(v4SearchH))
	d.sidebarFilter.assetField = searchR
	d.hits.addFocus(searchR, act("inv-search", "", 0), "搜索资产")
	d.paintExplorerSearch(dc, searchR, d.ideSidePanel(), sidebarFilterAssets, "inv-search-clear")

	categories := r
	categories.Top = searchR.Bottom + px(14)
	categories.Bottom = r.Bottom - px(48)
	d.paintAssetFilters(dc, r, categories)

	// 新建连接固定在侧栏底部（复用既有弹窗）。
	addR := box(r.Left+px(PaneContentPad), r.Bottom-px(44), r.Right-r.Left-px(2*PaneContentPad), px(32))
	d.app.inventory.addBtnRect = addR
	label := d.assetsNewLabel()
	aaFillRoundRect(dc, p, addR, px(RadiusControl), c.Primary)
	x := addR.Left + max(px(8), (addR.Right-addR.Left-textWidth(dc, p.bodyStrong, label)-px(20))/2)
	drawPlusGlyph(dc, p, box(x, addR.Top+px(9), px(14), px(14)), c.PrimaryText)
	p.textLeft(dc, box(x+px(20), addR.Top, addR.Right-x-px(24), addR.Bottom-addR.Top), p.bodyStrong, c.PrimaryText, label)
	d.hits.addFocus(addR, act("asset-new", "", 0), label)
}

// clipAssetHits mirrors the GDI scissor for partially visible rows.
func (d *nativeWindow) clipAssetHits(first int, view wapi.RECT) {
	hits := d.hits.regions
	dst := hits[:first]
	for _, h := range hits[first:] {
		h.rect = intersectRect(view, h.rect)
		if assetRectValid(h.rect) {
			dst = append(dst, h)
		}
	}
	d.hits.regions = dst
}

func (d *nativeWindow) paintAssetFilters(dc uintptr, side, view wapi.RECT) {
	inv, p, px := &d.app.inventory, d.painter, d.px
	c := p.col()
	inv.side = side
	step := px(buttonHeight) + px(space4)
	section := px(24) + px(space4)
	inv.sideMax = max(0, 2*section+6*step+px(12)-assetRectH(view))
	inv.sideScroll = min(inv.sideMax, inv.sideScroll)
	first := len(d.hits.regions)
	saved := clipToRect(dc, view)
	r := view
	r.Top -= inv.sideScroll
	r.Bottom = r.Top + section + 4*step
	d.paintAssetCategories(dc, r)
	online := 0
	for _, a := range d.app.assets {
		if d.assetConnected(a) {
			online++
		}
	}
	y := r.Bottom + px(12)
	p.textLeft(dc, box(r.Left+px(12), y, assetRectWidth(r)-px(24), px(24)), p.panelTitle, c.Text, "状态")
	y += section
	for _, it := range []struct {
		key, label string
		count      int
		dot        uint32
	}{{"online", "已连接", online, c.Success}, {"offline", "未连接", len(d.app.assets) - online, c.DisabledText}} {
		b := box(r.Left+px(8), y, assetRectWidth(r)-px(16), px(buttonHeight))
		y += step
		if inv.status == it.key {
			aaFillRoundRect(dc, p, b, px(6), c.Selected)
			aaFillRoundRect(dc, p, box(b.Left, b.Top+px(6), px(3), assetRectH(b)-px(12)), px(2), c.Accent)
		} else if d.hoverIn(b) {
			aaFillRoundRect(dc, p, b, px(6), c.Hover)
		}
		aaCircleFill(dc, b.Left+px(19), (b.Top+b.Bottom)/2, px(3), it.dot)
		p.textLeft(dc, box(b.Left+px(36), b.Top, assetRectWidth(b)-px(96), assetRectH(b)), p.body, c.Text, it.label)
		p.textCenter(dc, box(b.Right-px(48), b.Top, px(36), assetRectH(b)), p.status, c.Muted, fmt.Sprint(it.count))
		d.hits.addFocus(b, act2("inv-status-pick", it.key, ""), it.label)
	}
	restoreClip(dc, saved)
	d.clipAssetHits(first, view)
}

type assetGroup struct {
	kind  module
	items []asset
	top   int32
}

func (d *nativeWindow) paintAssetCards(dc uintptr, r wapi.RECT) {
	p, px, inv := d.painter, d.px, &d.app.inventory
	c := p.col()
	rows := d.assetRowsFiltered()
	key := historyFilterKey(inv.search, inv.kind, inv.status, inv.env)
	if inv.filterKey != key {
		inv.scroll, inv.filterKey = 0, key
	}
	title := "全部类型"
	online := 0
	for _, a := range rows {
		if d.assetConnected(a) {
			online++
		}
	}
	for _, def := range assetCategoryDefs() {
		if def.key == inv.kind {
			title = def.label
		}
	}
	bar := box(r.Left, r.Top-px(16), assetRectWidth(r), px(40))
	// 40px 独立顶栏底色条：与左侧「资产管理」页头等高对齐，避免文字跨白/灰拼缝。
	headerBg := box(bar.Left-px(16), bar.Top, assetRectWidth(bar)+2*px(16), px(40))
	p.fillRect(dc, headerBg, c.Panel)
	p.hLine(dc, headerBg.Left, headerBg.Bottom-1, assetRectWidth(headerBg), c.SoftBorder)
	if inv.search != "" || inv.status != "" {
		b := box(bar.Right-px(78), bar.Top+px(6), px(78), px(28))
		d.toolbarAction(dc, b, "重置筛选", true, d.hoverIn(b))
		d.hits.addFocus(b, act("asset-filter-reset", "", 0), "重置筛选")
		bar.Right = b.Left
	}
	p.textLeft(dc, bar, p.panelTitle, c.Text, fmt.Sprintf("%s · %d 项 · 已连接 %d", title, len(rows), online))
	r.Top = bar.Bottom + px(8)
	inv.viewport = r
	if len(rows) == 0 {
		inv.scroll, inv.scrollMax = 0, 0
		drawEmptyState(dc, p, c, r, "没有匹配的资产", "调整搜索、分类或状态后再试。")
		return
	}
	n, _ := assetCardGrid(r, px)
	gap, height := px(assetTileGap), px(assetTileHeight)
	usable := max(0, assetRectWidth(r)-(n-1)*gap)
	width, extra := usable/n, usable%n
	groups := []assetGroup{{kind: moduleSQL}, {kind: moduleAPI}, {kind: moduleSSH}}
	names := map[string]int{}
	for _, a := range rows {
		names[a.name]++
		for i := range groups {
			if groups[i].kind == a.kind {
				groups[i].items = append(groups[i].items, a)
				break
			}
		}
	}
	grouped := inv.kind == "all"
	header := px(36)
	y := int32(0)
	for i, g := range groups {
		if len(g.items) == 0 {
			continue
		}
		if grouped {
			y += header
		} else {
			y += px(8)
		}
		groups[i].top = y
		y += (int32(len(g.items)) + n - 1) / n * (height + gap)
	}
	inv.scrollMax = max(0, y-assetRectH(r))
	inv.scroll = min(inv.scroll, inv.scrollMax)
	first := len(d.hits.regions)
	saved := clipToRect(dc, r)
	seen := map[string]int{}
	for _, g := range groups {
		if len(g.items) == 0 {
			continue
		}
		top := r.Top + g.top - inv.scroll
		if grouped {
			b := box(r.Left, top-header, assetRectWidth(r), header)
			label := assetKindLabel(g.kind)
			if g.kind == moduleSQL {
				label = "数据库"
			}
			label += fmt.Sprintf(" (%d)", len(g.items))
			drawModuleGlyph(dc, p, box(b.Left, b.Top+px(10), px(16), px(16)), g.kind, c.Muted)
			b.Left += px(22)
			p.textLeft(dc, b, p.bodyStrong, c.Text, label)
			x := b.Left + textWidth(dc, p.bodyStrong, label) + px(14)
			if x < b.Right {
				p.hLine(dc, x, b.Top+header/2, b.Right-x, c.SoftBorder)
			}
		}
		for i, a := range g.items {
			seen[a.name]++
			col, row := int32(i)%n, int32(i)/n
			y := top + row*(height+gap)
			if y+height <= r.Top || y >= r.Bottom {
				continue
			}
			x := r.Left + col*(width+gap) + min(col, extra)
			b := box(x, y, width+condI32(col < extra, 1, 0), height)
			label := a.name
			if names[a.name] > 1 {
				label = fmt.Sprintf("%s #%d", label, seen[a.name])
			}
			d.hits.add(b, act2("asset-select", a.id, ""), label)
			d.paintAssetTile(dc, b, a)
		}
	}
	restoreClip(dc, saved)
	d.clipAssetHits(first, r)
	if inv.scrollMax > 0 {
		h := assetRectH(r)
		total := h + inv.scrollMax
		thumb := max(px(22), int32(int64(h)*int64(h)/int64(total)))
		y := r.Top + int32(int64(h-thumb)*int64(inv.scroll)/int64(inv.scrollMax))
		x := r.Right + px(4)
		aaFillRoundRect(dc, p, box(x+px(2), y, px(4), thumb), px(2), c.DisabledText)
		if inv.scroll > 0 {
			d.hits.addFocus(box(x, r.Top, px(8), max(1, y-r.Top)), act("asset-page", "", -1), "上一屏资产")
		}
		if inv.scroll < inv.scrollMax {
			d.hits.addFocus(box(x, y+thumb, px(8), max(1, r.Bottom-y-thumb)), act("asset-page", "", 1), "下一屏资产")
		}
	}
}

func (d *nativeWindow) assetCardsRect(r wapi.RECT) wapi.RECT {
	r.Left += d.assetsSidebarWidth(r) + d.px(16)
	r.Right -= d.px(16)
	r.Top += d.px(16)
	return r
}

func (d *nativeWindow) scrollAssets(delta int32) {
	inv := &d.app.inventory
	inv.scroll = min(inv.scrollMax, max(0, inv.scroll+delta))
	d.invalidate()
}

func (d *nativeWindow) moveAssetRows(delta int) {
	step := max(d.px(40), assetRectH(d.app.inventory.viewport)-d.px(assetTileHeight))
	d.scrollAssets(int32(delta) * step)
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
