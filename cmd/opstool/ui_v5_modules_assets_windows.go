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
	inv := &d.app.inventory
	p.fillRect(dc, r, c.SidebarSurface)
	p.vLine(dc, r.Right-1, r.Top, r.Bottom-r.Top, c.PaneDivider)

	searchR := box(r.Left+px(PaneContentPad), r.Top+px(10), r.Right-r.Left-px(2*PaneContentPad), px(v4SearchH))
	drawSearchField(dc, p, c, searchR, inv.search, "搜索名称、地址或驱动…")
	d.hits.addFocus(searchR, act("inv-search", "", 0), "搜索资产")

	y := searchR.Bottom + px(14)
	p.textLeft(dc, box(r.Left+px(14), y, r.Right-r.Left-px(28), px(20)), p.panelTitle, c.Text, "分类")
	y += px(26)
	for _, k := range []struct{ key, label string }{
		{"all", "全部类型"}, {"sql", "数据库"}, {"api", "API 集合"}, {"ssh", "SSH 主机"},
	} {
		count := 0
		for _, a := range d.app.assets {
			if k.key == "all" || kindKey(a.kind) == k.key {
				count++
			}
		}
		rowH := px(30)
		row := box(r.Left+px(8), y, r.Right-r.Left-px(16), rowH)
		if inv.kind == k.key {
			p.roundRect(dc, row, px(radiusControl), c.Selected)
			p.roundRect(dc, box(row.Left, row.Top+px(6), px(3), rowH-px(12)), px(2), c.Accent)
		} else if d.hoverIn(row) {
			p.roundRect(dc, row, px(4), c.Hover)
		}
		tc := c.Text
		if inv.kind != k.key {
			tc = c.Muted
		}
		p.textLeft(dc, box(row.Left+px(14), row.Top, row.Right-row.Left-px(52), rowH), p.body, tc, k.label)
		p.textRight(dc, box(row.Left+px(14), row.Top, row.Right-row.Left-px(14), rowH), p.tableMono, c.Muted, fmt.Sprintf("%d", count))
		d.hits.addFocus(row, act2("inv-kind-pick", k.key, ""), k.label)
		y += rowH
	}

	y += px(12)
	p.textLeft(dc, box(r.Left+px(14), y, r.Right-r.Left-px(28), px(20)), p.panelTitle, c.Text, "环境")
	y += px(26)
	for _, e := range []struct{ key, label string }{
		{"all", "全部环境"}, {"prod", "生产环境"}, {"test", "测试环境"},
	} {
		rowH := px(30)
		row := box(r.Left+px(8), y, r.Right-r.Left-px(16), rowH)
		if inv.env == e.key {
			p.roundRect(dc, row, px(radiusControl), c.Selected)
			p.roundRect(dc, box(row.Left, row.Top+px(6), px(3), rowH-px(12)), px(2), c.Accent)
		} else if d.hoverIn(row) {
			p.roundRect(dc, row, px(4), c.Hover)
		}
		tc := c.Text
		if inv.env != e.key {
			tc = c.Muted
		}
		p.textLeft(dc, box(row.Left+px(14), row.Top, row.Right-row.Left-px(24), rowH), p.body, tc, e.label)
		d.hits.addFocus(row, act2("inv-env-pick", e.key, ""), e.label)
		y += rowH
	}

	// 新建连接固定在侧栏底部（复用既有弹窗）。
	addR := box(r.Left+px(10), r.Bottom-px(42), r.Right-r.Left-px(20), px(32))
	p.roundRect(dc, addR, px(radiusControl), c.Primary)
	drawPlusGlyph(dc, p, box(addR.Left+px(12), addR.Top+px(9), px(14), px(14)), c.PrimaryText)
	p.textLeft(dc, box(addR.Left+px(34), addR.Top, addR.Right-addR.Left-px(40), addR.Bottom-addR.Top), p.bodyStrong, c.PrimaryText, "新建连接")
	d.hits.addFocus(addR, act("asset-new", "", 0), "新建连接")
}

// paintAssetCards 绘制右侧资产卡片总览（紧凑两列起，窄面板自动单列）。
func (d *nativeWindow) paintAssetCards(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	rows := d.assetRowsFiltered()
	if len(rows) == 0 {
		drawEmptyState(dc, p, c, r, "没有匹配的资产", "调整搜索、分类或环境后再试。")
		return
	}
	cardW, cardH, gapX, gapY := min(px(300), r.Right-r.Left), px(104), px(12), px(12)
	cards, cols, visible, last := d.assetCardViewport(r, len(rows))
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
		col, row := i%cols, i/cols
		cardR := box(cards.Left+int32(col)*(cardW+gapX), cards.Top+int32(row)*(cardH+gapY), cardW, cardH)
		d.hits.add(cardR, act2("asset-select", a.id, ""), labelFor(a))
		sel := d.app.assetSelection == a.id
		if sel {
			p.roundRect(dc, cardR, px(radiusPanel), c.Selected)
			p.roundFrame(dc, cardR, px(radiusPanel), c.Accent, 1)
		} else {
			p.roundRect(dc, cardR, px(radiusPanel), c.Panel)
			p.roundFrame(dc, cardR, px(radiusPanel), c.Border, 1)
		}
		drawModuleGlyph(dc, p, box(cardR.Left+px(14), cardR.Top+px(14), px(16), px(16)), a.kind, c.Muted)
		p.textLeft(dc, box(cardR.Left+px(40), cardR.Top+px(10), cardW-px(130), px(22)), p.bodyStrong, c.Text, a.name)
		drawMiniBadge(dc, p, c, box(cardR.Left+cardW-px(84), cardR.Top+px(12), px(70), px(18)), a.env.label(), condU32(a.env == envProd, c.Warning, c.Accent))
		p.textLeft(dc, box(cardR.Left+px(40), cardR.Top+px(34), cardW-px(54), px(18)), p.code, c.Muted, a.driver)
		hostLine := a.host + ":" + a.port
		hostWidth := cardW - px(28)
		if a.readOnly {
			hostWidth -= px(62)
			drawMiniBadge(dc, p, c, box(cardR.Right-px(66), cardR.Top+px(55), px(52), px(18)), "只读", c.Success)
		}
		p.textLeft(dc, box(cardR.Left+px(14), cardR.Top+px(56), hostWidth, px(18)), p.code, c.Text, hostLine)
		detail := box(cardR.Left+cardW-px(152), cardR.Bottom-px(34), px(58), px(26))
		detailLabel := "详情"
		if d.live != nil {
			detailLabel = "编辑"
		}
		d.toolbarAction(dc, detail, detailLabel, true, d.hoverIn(detail))
		d.hits.addFocus(detail, act2("asset-detail", a.id, ""), detailLabel)
		open := box(detail.Right+px(6), cardR.Bottom-px(34), px(80), px(26))
		openLabel := "打开查询"
		if a.kind != moduleSQL {
			openLabel = "打开"
		}
		d.toolbarAction(dc, open, openLabel, true, d.hoverIn(open))
		d.hits.addFocus(open, act2("asset-open", a.id, ""), openLabel)
	}
}

func (d *nativeWindow) assetCardsRect(r wapi.RECT) wapi.RECT {
	r.Left += d.px(uiV5AssetsSidebar + 16)
	r.Right -= d.px(16)
	r.Top += d.px(16)
	return r
}

func (d *nativeWindow) paintAssetInspector(dc uintptr, r wapi.RECT) {
	a := d.app.assetFor(d.app.assetSelection)
	if a == nil {
		return
	}
	p, c, px := d.painter, d.painter.col(), d.px
	p.fillRect(dc, r, c.Panel)
	p.vLine(dc, r.Left, r.Top, r.Bottom-r.Top, c.Border)
	closeR := box(r.Right-px(38), r.Top+px(9), px(28), px(26))
	p.textLeft(dc, box(r.Left+px(14), r.Top, closeR.Left-r.Left-px(20), px(44)), p.panelTitle, c.Text, "资产详情")
	if d.hoverIn(closeR) {
		p.roundRect(dc, closeR, px(radiusControl), c.Hover)
	}
	drawCaptionIcon(dc, p, centeredSquare(closeR, px(16)), "close", c.Muted, false)
	d.hits.addFocus(closeR, act("asset-detail-close", "", 0), "关闭资产详情")
	p.hLine(dc, r.Left, r.Top+px(44), r.Right-r.Left, c.Border)
	y := r.Top + px(54)
	for _, item := range []struct{ label, value string }{
		{"名称", a.name},
		{"环境", a.env.label()},
		{"驱动", a.driver},
		{"地址", a.host + ":" + a.port},
		{"数据库", a.db},
	} {
		if item.value == "" {
			continue
		}
		p.textLeft(dc, box(r.Left+px(14), y, px(56), px(23)), p.table, c.Muted, item.label)
		p.textLeft(dc, box(r.Left+px(70), y, r.Right-r.Left-px(84), px(23)), p.table, c.Text, item.value)
		y += px(25)
	}
	if a.readOnly {
		drawMiniBadge(dc, p, c, box(r.Left+px(14), y+px(4), px(54), px(20)), "只读", c.Success)
	}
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
	cardW, cardH := px(300), px(104)
	gapX, gapY := px(12), px(12)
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
