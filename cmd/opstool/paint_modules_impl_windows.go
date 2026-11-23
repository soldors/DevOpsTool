package main

// D14–D19 · 各模块页面绘制实现。

import (
	"fmt"
	"slices"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

// ---------------- SQL 追踪（D15） ----------------

func (d *nativeWindow) paintTrace(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	// G-v5：去掉页头与说明带，单行工具条（搜索+耗时门槛+来源标注）。
	// N02/G126 · 窄窗省略优先级：来源标注 <624 先隐藏 → 搜索收缩（下限 120）→ 门槛保持。
	toolH := px(uiV4ToolbarH)
	tool := box(r.Left, r.Top, r.Right-r.Left, toolH)
	searchR, thR, labelR := traceToolbarRects(tool, px)
	drawSearchField(dc, p, c, searchR, d.app.trace.search, "搜索脚本或执行目标…")
	d.hits.addFocus(searchR, act("trace-search", "", 0), "搜索")
	thLabels := []int{0, 100, 500, 1000}
	thLabel := "全部"
	for _, t := range thLabels {
		if d.app.trace.threshold == t {
			thLabel = traceThresholdLabel(t)
		}
	}
	drawSelect(dc, p, c, thR, thLabel, false, d.hoverIn(thR))
	d.hits.addFocus(thR, act("trace-threshold", "", 0), "耗时门槛")
	// 数据来源标注（真实可用描述，非占位入口；窄窗按优先级隐藏）。
	if labelR.Right > labelR.Left {
		p.textRight(dc, labelR, p.status, c.Muted, "数据来源：本地执行记录")
	}
	y := tool.Bottom
	p.hLine(dc, r.Left, y, r.Right-r.Left, c.Border)

	rows := d.traceRows()
	// V606/G326-G339：详情（paintedRows 帧快照 + 结构相等身份）+ 分页切片。
	a := &d.app.trace
	a.paintedRows = rows
	if a.detailOpen && !slices.Contains(rows, a.detail) {
		a.detailOpen, a.restoreFocus = false, true
	}
	detR := box(r.Right, r.Top, 0, 0)
	tableW := r.Right - r.Left - px(40)
	cap := historyVisibleCap(box(r.Left+px(20), y, tableW, r.Bottom-y-px(16)), px)
	a.lastCap = cap
	page := a.page
	pages := (len(rows) + cap - 1) / cap
	if pages < 1 {
		pages = 1
	}
	if page >= pages {
		page = pages - 1
		a.page = page
	}
	if page > 0 {
		rows = rows[page*cap:]
	}
	if len(rows) > cap {
		rows = rows[:cap]
	}
	a.paintedRows = rows
	inner := box(r.Left+px(20), y, tableW, r.Bottom-y-px(16))
	if pages > 1 {
		inner = box(inner.Left, inner.Top, inner.Right-inner.Left, inner.Bottom-px(34))
	}
	if a.detailOpen {
		detR = d.traceDetailRect(r, px)
		if width := detR.Left - px(12) - inner.Left; width >= px(640) {
			inner = box(inner.Left, inner.Top, width, inner.Bottom-px(34))
			d.paintTraceTable(dc, inner, rows)
			d.paintTraceDetail(dc, detR, a.detail)
			d.restoreTraceFocus()
			return
		}
		d.paintTraceTable(dc, inner, rows)
		d.paintTraceDetail(dc, box(r.Left+px(20), y, r.Right-r.Left-px(40), r.Bottom-y-px(16)), a.detail)
		d.restoreTraceFocus()
		return
	}
	d.paintTraceTable(dc, inner, rows)
	d.drawHistoryPager(dc, box(r.Left+px(20), y, r.Right-r.Left-px(40), r.Bottom-y-px(16)), page, pages, "trace-page-prev", "trace-page-next")
	d.restoreTraceFocus()
}

func traceThresholdLabel(t int) string {
	switch t {
	case 100:
		return "≥ 100 ms"
	case 500:
		return "≥ 500 ms"
	case 1000:
		return "≥ 1 s"
	}
	return "全部"
}

func (d *nativeWindow) traceRows() []historyEntry {
	q := strings.ToLower(strings.TrimSpace(d.app.trace.search))
	var out []historyEntry
	for _, h := range d.app.history {
		if h.module != "SQL" {
			continue
		}
		if h.elapsed.Milliseconds() < int64(d.app.trace.threshold) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(h.title+" "+h.target), q) {
			continue
		}
		out = append(out, h)
	}
	return out
}

func (d *nativeWindow) paintTraceTable(dc uintptr, r wapi.RECT, rows []historyEntry) {
	p, c, px := d.painter, d.painter.col(), d.px
	if len(rows) == 0 {
		msg := "暂无匹配查询"
		detail := "调整搜索或耗时门槛后再试。"
		if len(d.app.history) == 0 {
			msg, detail = "暂无本地查询记录", "运行 SQL 查询后这里会出现记录。"
		}
		drawEmptyState(dc, p, c, r, msg, detail)
		return
	}
	headerH := px(30)
	rowH := px(tableRowHeight)
	p.fillRect(dc, box(r.Left, r.Top, r.Right-r.Left, headerH), c.Raised)
	headers := []struct {
		label string
		w     int32
		right bool
	}{{"时间", px(90), false}, {"脚本", 0, false}, {"目标", px(170), false}, {"状态", px(80), false}, {"耗时", px(80), true}, {"行数", px(70), true}}
	fixed := int32(0)
	for _, h := range headers {
		fixed += h.w
	}
	headers[1].w = (r.Right - r.Left) - fixed - px(24)
	if headers[1].w < px(140) {
		headers[1].w = px(140)
	}
	x := r.Left + px(12)
	for _, h := range headers {
		txt := box(x, r.Top, h.w-px(8), headerH)
		if h.right {
			p.textRight(dc, txt, p.tableHead, c.Muted, h.label)
		} else {
			p.textLeft(dc, txt, p.tableHead, c.Muted, h.label)
		}
		x += h.w
	}
	p.hLine(dc, r.Left, r.Top+headerH-1, r.Right-r.Left, c.Border)
	visible := int((r.Bottom - r.Top - headerH) / rowH)
	for i := 0; i < len(rows) && i < visible; i++ {
		h := rows[i]
		ry := r.Top + headerH + int32(i)*rowH
		lineR := box(r.Left, ry, r.Right-r.Left, rowH)
		if i == d.app.trace.selected {
			p.fillRect(dc, lineR, c.Selected)
		} else if d.hoverIn(lineR) {
			p.fillRect(dc, lineR, c.Hover)
		}
		vals := []struct {
			t     string
			font  uintptr
			color uint32
		}{
			{h.time, p.table, c.Muted}, {h.title, p.table, c.Text}, {h.target, p.code, c.Text},
			{h.status.label(), p.table, statusColor(c, h.status)}, {fmt.Sprintf("%d ms", h.elapsed.Milliseconds()), p.table, c.Text}, {fmt.Sprintf("%d", h.rows), p.table, c.Text},
		}
		x := r.Left + px(12)
		for j, hd := range headers {
			txt := box(x, ry, hd.w-px(8), rowH)
			if hd.right {
				p.textRight(dc, txt, vals[j].font, vals[j].color, vals[j].t)
			} else {
				p.textLeft(dc, txt, vals[j].font, vals[j].color, vals[j].t)
			}
			x += hd.w
		}
		d.hits.addFocus(lineR, act("trace-row", "", i), "追踪记录")
		p.hLine(dc, r.Left, ry+rowH-1, r.Right-r.Left, c.Border)
	}
}

// ---------------- 审计（D14） ----------------

func (d *nativeWindow) paintAudit(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	// G-v5：去掉页头，单行工具条（搜索+既有模块筛选）。
	// N02/G129 · 窄窗下搜索收缩（下限 160），模块筛选保持。
	toolH := px(uiV4ToolbarH)
	tool := box(r.Left, r.Top, r.Right-r.Left, toolH)
	searchR, modR := auditToolbarRects(tool, px)
	drawSearchField(dc, p, c, searchR, d.app.audit.search, "搜索操作或目标…")
	d.hits.addFocus(searchR, act("audit-search", "", 0), "搜索")
	drawSelect(dc, p, c, modR, d.app.audit.moduleFilter, false, d.hoverIn(modR))
	d.hits.addFocus(modR, act("audit-module", "", 0), "模块筛选")
	y := tool.Bottom
	p.hLine(dc, r.Left, y, r.Right-r.Left, c.Border)
	rows := d.auditRows()
	inner := box(r.Left+px(20), y+px(8), r.Right-r.Left-px(40), r.Bottom-y-px(16))
	a := &d.app.audit
	a.paintedRows = rows
	if a.detailOpen && !slices.Contains(rows, a.detail) {
		a.detailOpen, a.restoreFocus = false, true
	}
	// V606/G336：分页切片（详情打开时保持合并版布局语义）。
	cap := historyVisibleCap(inner, px)
	a.lastCap = cap
	page := a.page
	pages := (len(rows) + cap - 1) / cap
	if pages < 1 {
		pages = 1
	}
	if page >= pages {
		page = pages - 1
		a.page = page
	}
	if page > 0 {
		rows = rows[page*cap:]
	}
	if len(rows) > cap {
		rows = rows[:cap]
	}
	a.paintedRows = rows
	if pages > 1 {
		inner = box(inner.Left, inner.Top, inner.Right-inner.Left, inner.Bottom-px(34))
	}
	if a.detailOpen {
		detR := auditDetailRect(r, px)
		if width := detR.Left - px(12) - inner.Left; width >= px(640) {
			inner.Right = inner.Left + width
			d.paintHistoryTable(dc, inner, rows)
		} else {
			a.paintedRows = nil
			detR = inner
		}
		d.paintAuditDetail(dc, detR, a.detail)
		d.restoreAuditFocus()
		return
	}
	d.paintHistoryTable(dc, inner, rows)
	d.drawHistoryPager(dc, box(r.Left+px(20), y+px(8), r.Right-r.Left-px(40), r.Bottom-y-px(16)), page, pages, "audit-page-prev", "audit-page-next")
	d.restoreAuditFocus()
}

func (d *nativeWindow) auditRows() []historyEntry {
	q := strings.ToLower(strings.TrimSpace(d.app.audit.search))
	var out []historyEntry
	for _, h := range d.app.history {
		if d.app.audit.moduleFilter != "全部" && d.app.audit.moduleFilter != h.module {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(h.title+" "+h.target+" "+h.status.label()), q) {
			continue
		}
		out = append(out, h)
	}
	return out
}

// ---------------- 资产（D12） ----------------

func (d *nativeWindow) paintAssets(dc uintptr, r wapi.RECT) {
	px := d.px
	// G-v5：原型还原——左侧搜索/分类，右侧资产卡片总览；
	// 页头与重复「类型/环境」标签删除，假在线数/占位分类/导出均不加。
	sideW := px(uiV5AssetsSidebar)
	side := box(r.Left, r.Top, sideW, r.Bottom-r.Top)
	d.paintAssetsSidebar(dc, side)
	d.paintAssetCards(dc, d.assetCardsRect(r))
}

func (d *nativeWindow) assetRowsFiltered() []asset {
	inv := d.app.inventory
	q := strings.ToLower(strings.TrimSpace(inv.search))
	var out []asset
	for _, a := range d.app.assets {
		if inv.kind != "all" && kindKey(a.kind) != inv.kind {
			continue
		}
		if inv.env != "all" && envKey(a.env) != inv.env {
			continue
		}
		blob := strings.ToLower(a.name + " " + a.host + " " + a.driver + " " + a.db)
		if q != "" && !strings.Contains(blob, q) {
			continue
		}
		out = append(out, a)
	}
	return out
}

func kindKey(m module) string {
	switch m {
	case moduleSQL:
		return "sql"
	case moduleAPI:
		return "api"
	case moduleSSH:
		return "ssh"
	}
	return "sql"
}
func envKey(e environment) string {
	if e == envProd {
		return "prod"
	}
	return "test"
}

func (d *nativeWindow) paintAssetTable(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	rows := d.assetRowsFiltered()
	if len(rows) == 0 {
		drawEmptyState(dc, p, c, r, "没有匹配的资产", "调整筛选后再试。")
		return
	}
	headerH := px(30)
	rowH := px(tableRowHeight)
	headers := []struct {
		label string
		w     int32
	}{{"名称", 0}, {"类型", px(92)}, {"环境", px(86)}, {"主机", px(150)}, {"权限", px(58)}, {"操作", px(160)}}
	fixed := int32(0)
	for _, h := range headers[1:] {
		fixed += h.w
	}
	headers[0].w = (r.Right - r.Left) - fixed - px(24)
	if headers[0].w < px(105) {
		headers[3].w = max(px(58), headers[3].w-px(105)+headers[0].w)
		headers[0].w = px(105)
	}
	p.fillRect(dc, box(r.Left, r.Top, r.Right-r.Left, headerH), c.Raised)
	x := r.Left + px(12)
	for _, h := range headers {
		p.textLeft(dc, box(x, r.Top, h.w-px(8), headerH), p.tableHead, c.Muted, h.label)
		x += h.w
	}
	p.hLine(dc, r.Left, r.Top+headerH-1, r.Right-r.Left, c.Border)
	visible := int((r.Bottom - r.Top - headerH) / rowH)
	for i := 0; i < len(rows) && i < visible; i++ {
		a := rows[i]
		ry := r.Top + headerH + int32(i)*rowH
		lineR := box(r.Left, ry, r.Right-r.Left, rowH)
		d.hits.add(lineR, act2("asset-select", a.id, ""), a.name)
		if d.app.assetSelection == a.id {
			p.fillRect(dc, lineR, c.Selected)
		} else if d.hoverIn(lineR) {
			p.fillRect(dc, lineR, c.Hover)
		}
		x := r.Left + px(12)
		p.textLeft(dc, box(x, ry, headers[0].w-px(8), rowH), p.body, c.Text, a.name)
		x += headers[0].w
		p.textLeft(dc, box(x, ry, headers[1].w-px(8), rowH), p.table, c.Text, a.driver)
		x += headers[1].w
		drawMiniBadge(dc, p, c, box(x, ry+(rowH-18)/2, px(70), 18), a.env.label(), condU32(a.env == envProd, c.Warning, c.Accent))
		x += headers[2].w
		p.textLeft(dc, box(x, ry, headers[3].w-px(8), rowH), p.code, c.Text, a.host+":"+a.port)
		x += headers[3].w
		if a.readOnly {
			drawMiniBadge(dc, p, c, box(x, ry+(rowH-18)/2, px(52), 18), "只读", c.Success)
		}
		x += headers[4].w
		detail := box(r.Right-px(152), ry+px(4), px(58), px(26))
		detailLabel := "详情"
		if d.live != nil {
			detailLabel = "编辑"
		}
		drawSecondaryButton(dc, p, c, detail, detailLabel, true, d.hoverIn(detail))
		d.hits.addFocus(detail, act2("asset-detail", a.id, ""), detailLabel)
		open := box(detail.Right+px(6), ry+px(4), px(80), px(26))
		label := "打开查询"
		if a.kind != moduleSQL {
			label = "打开"
		}
		drawSecondaryButton(dc, p, c, open, label, true, d.hoverIn(open))
		d.hits.addFocus(open, act2("asset-open", a.id, ""), label)
		p.hLine(dc, r.Left, ry+rowH-1, r.Right-r.Left, c.Border)
	}
}

func condU32(b bool, x, y uint32) uint32 {
	if b {
		return x
	}
	return y
}

func drawSearchField(dc uintptr, p nativePainter, c colorToken, r wapi.RECT, value, placeholder string) {
	p.roundRect(dc, r, px8(p), c.Canvas)
	p.roundFrame(dc, r, px8(p), c.Border, 1)
	drawSearchGlyph(dc, p, box(r.Left+px(6), r.Top+(r.Bottom-r.Top-px(16))/2, px(16), px(16)), c.Muted)
	txt := value
	col := c.Text
	if txt == "" {
		txt, col = placeholder, c.Muted
	}
	p.textLeft(dc, box(r.Left+px(28), r.Top, r.Right-r.Left-px(34), r.Bottom-r.Top), p.table, col, txt)
}

// traceToolbarRects 计算追踪单行工具条矩形（N02/G126 省略优先级）。
// 宽度 <624 逻辑像素先隐藏右侧来源标注；搜索收缩下限 120；耗时门槛 120 固定。
func traceToolbarRects(tool wapi.RECT, px func(int32) int32) (searchR, thR, labelR wapi.RECT) {
	w := tool.Right - tool.Left
	top := tool.Top + px(uiV4ControlY)
	h := px(uiV4ControlH)
	thW := px(120)
	labelW := px(200)
	pad := px(uiV4ContextPadX)
	labelR = box(tool.Right-px(20)-labelW, tool.Top+px(14), labelW, px(20))
	if w < px(624) {
		labelR = box(tool.Right, tool.Top, 0, 0)
	}
	searchW := w - pad - px(12) - thW - px(20)
	if searchW > px(300) {
		searchW = px(300)
	}
	if searchW < px(120) {
		searchW = px(120)
	}
	searchR = box(tool.Left+pad, top, searchW, h)
	thR = box(searchR.Right+px(12), top, thW, h)
	return
}

// auditToolbarRects 计算审计单行工具条矩形（N02/G129 搜索收缩下限 160）。
func auditToolbarRects(tool wapi.RECT, px func(int32) int32) (searchR, modR wapi.RECT) {
	w := tool.Right - tool.Left
	top := tool.Top + px(uiV4ControlY)
	h := px(uiV4ControlH)
	pad := px(uiV4ContextPadX)
	searchW := w - pad - px(12) - px(120) - px(20)
	if searchW > px(320) {
		searchW = px(320)
	}
	if searchW < px(160) {
		searchW = px(160)
	}
	searchR = box(tool.Left+pad, top, searchW, h)
	modR = box(searchR.Right+px(12), top, px(120), h)
	return
}

func historyPageRows(rows []historyEntry, cap int) []historyEntry {
	if len(rows) > cap {
		return rows[:cap]
	}
	return rows
}
