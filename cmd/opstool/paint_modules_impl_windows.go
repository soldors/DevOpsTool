package main

// D14–D19 · 各模块页面绘制实现。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

// ---------------- SQL 追踪（D15） ----------------

func (d *nativeWindow) paintTrace(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	y := d.moduleContext(dc, r, "SQL 追踪", "本地查询记录 · 数据来源：本地执行事件")
	// 工具栏：搜索 + 耗时门槛
	toolH := px(uiV4ToolbarH)
	tool := box(r.Left, y, r.Right-r.Left, toolH)
	searchR := box(r.Left+px(uiV4ContextPadX), y+px(uiV4ControlY), px(300), px(uiV4ControlH))
	drawSearchField(dc, p, c, searchR, d.app.trace.search, "搜索脚本或执行目标…")
	d.hits.addFocus(searchR, act("trace-search", "", 0), "搜索")
	p.textLeft(dc, box(r.Left+px(336), y+px(14), px(40), px(20)), p.table, c.Muted, "耗时")
	thR := box(r.Left+px(376), y+px(10), px(120), px(28))
	thLabels := []int{0, 100, 500, 1000}
	thLabel := "全部"
	for _, t := range thLabels {
		if d.app.trace.threshold == t {
			thLabel = traceThresholdLabel(t)
		}
	}
	drawSelect(dc, p, c, thR, thLabel, false, d.hoverIn(thR))
	d.hits.addFocus(thR, act("trace-threshold", "", 0), "耗时门槛")
	y = tool.Bottom
	p.hLine(dc, r.Left, y, r.Right-r.Left, c.Border)

	// 数据来源说明条
	noteH := px(30)
	p.fillRect(dc, box(r.Left, y, r.Right-r.Left, noteH), c.Raised)
	p.textLeft(dc, box(r.Left+px(20), y, r.Right-r.Left-px(40), noteH), p.status, c.Muted, "本地执行事件 · 模拟适配器提供，未连接服务端追踪数据源")
	y += noteH
	rows := d.traceRows()
	inner := box(r.Left+px(20), y, r.Right-r.Left-px(40), r.Bottom-y-px(16))
	d.paintTraceTable(dc, inner, rows)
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
		d.hits.add(lineR, act("trace-row", "", i), "追踪记录")
		p.hLine(dc, r.Left, ry+rowH-1, r.Right-r.Left, c.Border)
	}
}

// ---------------- 审计（D14） ----------------

func (d *nativeWindow) paintAudit(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	y := d.moduleContext(dc, r, "操作审计", "查询、请求和终端会话的操作记录")
	// 工具栏
	searchR := box(r.Left+px(uiV4ContextPadX), y+px(uiV4ControlY), px(320), px(uiV4ControlH))
	drawSearchField(dc, p, c, searchR, d.app.audit.search, "搜索操作或目标…")
	d.hits.addFocus(searchR, act("audit-search", "", 0), "搜索")
	p.textLeft(dc, box(r.Left+px(356), y+px(14), px(40), px(20)), p.table, c.Muted, "模块")
	modR := box(r.Left+px(396), y+px(10), px(120), px(28))
	drawSelect(dc, p, c, modR, d.app.audit.moduleFilter, false, d.hoverIn(modR))
	d.hits.addFocus(modR, act("audit-module", "", 0), "模块筛选")
	y += px(uiV4ToolbarH)
	p.hLine(dc, r.Left, y, r.Right-r.Left, c.Border)
	rows := d.auditRows()
	inner := box(r.Left+px(20), y+px(8), r.Right-r.Left-px(40), r.Bottom-y-px(16))
	d.paintHistoryTable(dc, inner, rows)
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
	p, c, px := d.painter, d.painter.col(), d.px
	y := d.moduleContext(dc, r, "资产管理", "数据库连接、API 集合与 SSH 主机")
	inv := &d.app.inventory
	searchR := box(r.Left+px(uiV4ContextPadX), y+px(uiV4ControlY), px(300), px(uiV4ControlH))
	drawSearchField(dc, p, c, searchR, inv.search, "搜索名称、地址或驱动…")
	d.hits.addFocus(searchR, act("inv-search", "", 0), "搜索资产")
	p.textLeft(dc, box(r.Left+px(336), y+px(14), px(32), px(20)), p.table, c.Muted, "类型")
	kindR := box(r.Left+px(372), y+px(10), px(120), px(28))
	kindLabel := map[string]string{"all": "全部类型", "sql": "数据库", "api": "API 集合", "ssh": "SSH 主机"}[inv.kind]
	drawSelect(dc, p, c, kindR, kindLabel, false, d.hoverIn(kindR))
	d.hits.addFocus(kindR, act("inv-kind", "", 0), "类型筛选")
	p.textLeft(dc, box(r.Left+px(508), y+px(14), px(32), px(20)), p.table, c.Muted, "环境")
	envR := box(r.Left+px(544), y+px(10), px(120), px(28))
	envLabel := map[string]string{"all": "全部环境", "prod": "生产环境", "test": "测试环境"}[inv.env]
	drawSelect(dc, p, c, envR, envLabel, false, d.hoverIn(envR))
	d.hits.addFocus(envR, act("inv-env", "", 0), "环境筛选")
	// 新建连接
	addR := box(r.Right-px(120), y+px(10), px(100), px(28))
	p.roundRect(dc, addR, px(radiusControl), c.Primary)
	drawPlusGlyph(dc, p, box(addR.Left+px(12), addR.Top+px(7), px(14), px(14)), c.PrimaryText)
	p.textLeft(dc, box(addR.Left+px(34), addR.Top, addR.Right-addR.Left-px(40), addR.Bottom-addR.Top), p.bodyStrong, c.PrimaryText, "新建连接")
	d.hits.addFocus(addR, act("asset-new", "", 0), "新建连接")
	y += px(uiV4ToolbarH)
	p.hLine(dc, r.Left, y, r.Right-r.Left, c.Border)
	d.paintAssetTable(dc, box(r.Left+px(20), y+px(8), r.Right-r.Left-px(40), r.Bottom-y-px(16)))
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
