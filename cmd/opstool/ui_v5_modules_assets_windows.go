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

// paintAssetsSidebar 绘制资产页左侧：面板标题 + 搜索 + 分类计数 + 分类感知新建。
//
// 「环境」分组已彻底移除（不再有 全部环境/生产环境/测试环境 节点）。
func (d *nativeWindow) paintAssetsSidebar(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	inv := &d.app.inventory
	p.fillRect(dc, r, c.SidebarSurface)
	p.vLine(dc, r.Right-1, r.Top, r.Bottom-r.Top, c.PaneDivider)

	// 面板标题 ▎资产 + 右侧刷新（与 SQL/API/SSH 同款）。
	headerH := px(40)
	bar := box(r.Left+px(14), r.Top+(headerH-px(11))/2, px(3), px(11))
	p.roundRect(dc, bar, px(2), c.Accent)
	p.textLeft(dc, box(bar.Right+px(8), r.Top, r.Right-bar.Right-px(56), headerH), p.panelTitle, c.Text, "资产")
	refresh := box(r.Right-px(38), r.Top+px(8), px(26), px(26))
	if d.hoverIn(refresh) {
		p.roundRect(dc, refresh, px(radiusControl), c.Hover)
	}
	drawRefreshGlyph(dc, p, centeredSquare(refresh, px(14)), c.Muted)
	d.hits.addFocus(refresh, act("inv-refresh", "", 0), "刷新资产")

	searchR := box(r.Left+px(PaneContentPad), r.Top+headerH, r.Right-r.Left-px(2*PaneContentPad), px(v4SearchH))
	drawSearchField(dc, p, c, searchR, inv.search, "搜索名称、地址或驱动…")
	d.hits.addFocus(searchR, act("inv-search", "", 0), "搜索资产")

	y := searchR.Bottom + px(12)
	p.textLeft(dc, box(r.Left+px(14), y, r.Right-r.Left-px(28), px(20)), p.panelTitle, c.Text, "分类")
	y += px(26)
	counts := d.inventoryCounts()
	for _, k := range []struct{ key, label, count string }{
		{"all", "全部资产", "all"}, {"sql", "数据库", "sql"},
		{"api", "API 集合", "api"}, {"ssh", "SSH 主机", "ssh"},
	} {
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
		p.textRight(dc, box(row.Left+px(14), row.Top, row.Right-row.Left-px(14), rowH), p.tableMono, c.Muted,
			itoa(counts[k.count]))
		d.hits.addFocus(row, act2("inv-kind-pick", k.key, ""), k.label)
		y += rowH
	}

	// 左下角状态栏摘要（随分类/搜索实时变化）。
	statusH := px(26)
	statusR := box(r.Left, r.Bottom-statusH, r.Right-r.Left, statusH)
	p.fillRect(dc, statusR, c.Rail)
	p.hLine(dc, statusR.Left, statusR.Top, statusR.Right-statusR.Left, c.Border)
	p.textLeft(dc, box(statusR.Left+px(12), statusR.Top, statusR.Right-statusR.Left-px(24), statusH),
		p.status, c.Muted, d.inventoryStatusSummary())

	// 新建按钮固定在状态栏上方，文案随分类变化。
	addR := box(r.Left+px(10), statusR.Top-px(44), r.Right-r.Left-px(20), px(32))
	p.roundRect(dc, addR, px(radiusControl), c.Primary)
	drawPlusGlyph(dc, p, box(addR.Left+px(12), addR.Top+px(9), px(14), px(14)), c.PrimaryText)
	p.textLeft(dc, box(addR.Left+px(34), addR.Top, addR.Right-addR.Left-px(40), addR.Bottom-addR.Top),
		p.bodyStrong, c.PrimaryText, d.inventoryNewLabel())
	d.hits.addFocus(addR, act("asset-new", "", 0), d.inventoryNewLabel())
}

// paintAssetCards 绘制右侧资产卡片总览（真实聚合：数据库 / API 集合 / SSH 主机）。
func (d *nativeWindow) paintAssetCards(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	rows := d.inventoryRows()
	if len(rows) == 0 {
		drawEmptyState(dc, p, c, r, "没有匹配的资产", "调整搜索或分类后再试。")
		return
	}
	cardW, cardH, gapX, gapY := min(px(300), r.Right-r.Left), px(112), px(12), px(12)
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
	for i, e := range rows[first:end] {
		col, row := i%cols, i/cols
		cardR := box(cards.Left+int32(col)*(cardW+gapX), cards.Top+int32(row)*(cardH+gapY), cardW, cardH)
		sel := d.app.inventory.selID == e.id
		if sel {
			p.roundRect(dc, cardR, px(radiusPanel), c.Selected)
			p.roundFrame(dc, cardR, px(radiusPanel), c.Accent, 1)
		} else {
			p.roundRect(dc, cardR, px(radiusPanel), c.Panel)
			p.roundFrame(dc, cardR, px(radiusPanel), c.Border, 1)
		}
		// 徽标（实底圆角，复用统一 driverBadge/API/SSH 文案）。
		badge := box(cardR.Left+px(14), cardR.Top+px(14), px(24), px(24))
		aaFillRoundRect(dc, p, badge, px(RadiusControl), d.driverBadgeFill())
		p.textCenter(dc, badge, p.badge, themeWhite, e.badge)
		p.textLeft(dc, box(badge.Right+px(10), cardR.Top+px(12), cardW-px(120), px(22)), p.bodyStrong, c.Text, e.name)
		// 真实状态：数据库/SSH 显示已连接/未连接；API 显示请求数摘要。
		statusR := box(cardR.Right-px(96), cardR.Top+px(14), px(82), px(18))
		switch e.kind {
		case invKindAPI:
			drawMiniBadge(dc, p, c, statusR, e.note, c.Accent)
		default:
			ink := c.Muted
			if e.status == "已连接" {
				ink = c.Success
			}
			p.textRight(dc, statusR, p.status, ink, e.status)
		}
		sub := e.sub
		if e.kind == invKindDB && e.driver != "" {
			sub = e.driver + " · " + e.sub
		} else if e.kind == invKindSSH && e.user != "" {
			sub = e.user + "@" + e.sub
		}
		p.textLeft(dc, box(cardR.Left+px(14), cardR.Top+px(46), cardW-px(28), px(18)), p.code, c.Muted, sub)
		if e.readOnly {
			drawMiniBadge(dc, p, c, box(cardR.Left+px(14), cardR.Top+px(68), px(52), px(18)), "只读", c.Success)
		}
		// 底部动作：编辑 + 主操作 + ··· 更多。
		more := box(cardR.Right-px(34), cardR.Bottom-px(34), px(24), px(26))
		edit := box(more.Left-px(6)-px(58), cardR.Bottom-px(34), px(58), px(26))
		open := box(edit.Left-px(6)-px(84), cardR.Bottom-px(34), px(84), px(26))
		d.toolbarAction(dc, edit, "编辑", true, d.hoverIn(edit))
		d.hits.addFocus(edit, act2("asset-edit", e.id, ""), "编辑")
		openLabel := "打开查询"
		if e.kind == invKindSSH {
			openLabel = "打开终端"
		} else if e.kind == invKindAPI {
			openLabel = "打开集合"
		}
		d.toolbarAction(dc, open, openLabel, true, d.hoverIn(open))
		d.hits.addFocus(open, act2("asset-open", e.kind+":"+e.id, ""), openLabel)
		if d.hoverIn(cardR) || sel {
			p.roundRect(dc, more, px(radiusControl), c.Hover)
			for k := int32(-1); k <= 1; k++ {
				aaCircleFill(dc, more.Left+px(12)+k*px(4), (more.Top+more.Bottom)/2, px(1), c.Muted)
			}
			d.hits.add(more, act2("asset-more", e.kind+":"+e.id, ""), e.name+" 更多")
		}
		d.hits.add(cardR, act2("asset-select", e.kind+":"+e.id, ""), e.name)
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
