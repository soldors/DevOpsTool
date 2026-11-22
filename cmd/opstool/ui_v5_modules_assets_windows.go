package main

// G-v5 · 资产页原型还原：左侧搜索/分类（真实类型与环境），右侧紧凑卡片总览。
//
// 数据全部来自既有 inventory/assets（无假在线数、无云/中间件占位分类）。
// 卡片复用既有 asset-select / asset-detail / asset-open 动作与连接弹窗；
// 分类行引入两个新动作（inv-kind-pick / inv-env-pick），dispatch 建议见
// reports/glm/v5/INTEGRATION.md。

import (
	"fmt"

	"github.com/twgh/xcgui/wapi"
)

// paintAssetsSidebar 绘制资产页左侧：搜索、分类、环境与新建连接。
func (d *nativeWindow) paintAssetsSidebar(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	inv := &d.app.inventory
	p.fillRect(dc, r, c.Rail)
	p.vLine(dc, r.Right-1, r.Top, r.Bottom-r.Top, c.Border)

	searchR := box(r.Left+px(10), r.Top+px(10), r.Right-r.Left-px(20), px(28))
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
	cardW, cardH, gapX, gapY := px(300), px(104), px(12), px(12)
	cols, rowsVisible := assetCardGrid(r, px)
	shown := len(rows)
	if maxCards := int(cols * rowsVisible); shown > maxCards {
		shown = maxCards
		// 截断说明：真实状态（与既有表格「仅显示可视行」一致）。
		p.textRight(dc, box(r.Left, r.Top, r.Right-r.Left, px(18)), p.status, c.Muted,
			fmt.Sprintf("共 %d 项，当前显示前 %d 项；缩小筛选范围查看其余资产", len(rows), shown))
		top := r.Top + px(24)
		h := r.Bottom - top
		if h < cardH {
			h = cardH
		}
		r = box(r.Left, top, r.Right-r.Left, h)
	}
	// N06/G189：同名资产焦点标签去歧义（同名后缀 #序号）。
	nameCount := map[string]int{}
	for _, a := range rows[:shown] {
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
	for i := 0; i < shown; i++ {
		a := rows[i]
		col := i % int(cols)
		row := i / int(cols)
		cardR := box(r.Left+int32(col)*(cardW+gapX), r.Top+int32(row)*(cardH+gapY), cardW, cardH)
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
		p.textLeft(dc, box(cardR.Left+px(14), cardR.Top+px(56), cardW-px(28), px(18)), p.code, c.Text, hostLine)
		if a.readOnly {
			drawMiniBadge(dc, p, c, box(cardR.Left+px(14)+textWidth(dc, p.code, hostLine)+px(10), cardR.Top+px(55), px(52), px(18)), "只读", c.Success)
		}
		detail := box(cardR.Left+cardW-px(152), cardR.Bottom-px(34), px(58), px(26))
		detailLabel := "详情"
		if d.live != nil {
			detailLabel = "编辑"
		}
		drawSecondaryButton(dc, p, c, detail, detailLabel, true, d.hoverIn(detail))
		d.hits.addFocus(detail, act2("asset-detail", a.id, ""), detailLabel)
		open := box(detail.Right+px(6), cardR.Bottom-px(34), px(80), px(26))
		openLabel := "打开查询"
		if a.kind != moduleSQL {
			openLabel = "打开"
		}
		drawSecondaryButton(dc, p, c, open, openLabel, true, d.hoverIn(open))
		d.hits.addFocus(open, act2("asset-open", a.id, ""), openLabel)
		d.hits.add(cardR, act2("asset-select", a.id, ""), labelFor(a))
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
