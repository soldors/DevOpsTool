package main

// D09/D10 · 原生结果表格：按可视区域按需绘制、列标题、行号、对齐、截断、
// 横向滚动、行选中、空结果 / 截断提示；筛选、排序、分页控件；执行历史表。

import (
	"fmt"
	"sort"
	"strings"

	"opstool/internal/core"
	coreview "opstool/internal/core/result"

	"github.com/twgh/xcgui/wapi"
)

const resultPageSize = 12
const resultTabHeight = 43

func resultBodyRect(r wapi.RECT, px func(int32) int32) wapi.RECT {
	return wapi.RECT{Left: r.Left, Top: r.Top + px(resultTabHeight) + 1, Right: r.Right - 1, Bottom: r.Bottom - 1}
}

func (d *nativeWindow) resultGridMetrics(body wapi.RECT) (tools, header, footer int32) {
	tools, header, footer = d.px(34), d.px(30), d.px(30)
	if body.Bottom-body.Top < tools+header+footer+d.px(tableRowHeight) {
		tools, header, footer = d.px(26), d.px(24), d.px(24)
	}
	return
}

func (d *nativeWindow) resultRowsPerPage(body wapi.RECT) int {
	tools, header, footer := d.resultGridMetrics(body)
	return max(1, min(resultPageSize, int((body.Bottom-body.Top-tools-header-footer)/d.px(tableRowHeight))))
}

func (d *nativeWindow) currentResultPageSize() int {
	return d.resultRowsPerPage(resultBodyRect(d.layout.results, d.px))
}

func (d *nativeWindow) paintGrid(dc uintptr, r wapi.RECT, s *session) {
	p, c, px := d.painter, d.painter.col(), d.px
	if s == nil || s.result == nil {
		drawEmptyState(dc, p, c, r, "等待运行查询", "运行当前语句，或选中一段 SQL 后按 F5 / Ctrl+Enter。")
		return
	}
	res := s.result
	if res.status != statusDone {
		title, detail := "未生成结果集", resultMessage(s)
		switch res.status {
		case statusRunning:
			title, detail = "正在运行查询", "结果将显示在这里，可通过「停止」取消。"
		case statusCanceling:
			title, detail = "正在取消查询", "等待本次查询结束。"
		case statusCanceled:
			title, detail = "本次查询已取消", "可以调整 SQL 后重新运行。"
		case statusTimeout:
			title = "查询超时"
		case statusFailed:
			title = "查询失败"
		}
		drawEmptyState(dc, p, c, r, title, detail)
		return
	}

	toolsH, headerH, pageH := d.resultGridMetrics(r)
	tools := box(r.Left, r.Top, r.Right-r.Left, toolsH)
	p.fillRect(dc, tools, c.Panel)
	// 摘要（N 行 · ms）已合并到面板头，此处仅保留筛选框。
	filterW := min(px(220), (tools.Right-tools.Left)/2)
	filterR := box(tools.Right-filterW-px(12), tools.Top+px(3), filterW, toolsH-px(6))
	p.roundRect(dc, filterR, px(radiusControl), c.Raised)
	p.roundFrame(dc, filterR, px(radiusControl), c.Border, 1)
	drawSearchGlyph(dc, p, box(filterR.Left+px(6), filterR.Top+(filterR.Bottom-filterR.Top-px(16))/2, px(16), px(16)), c.Muted)
	p.textLeft(dc, box(filterR.Left+px(28), filterR.Top, filterR.Right-filterR.Left-px(34), filterR.Bottom-filterR.Top), p.table, orDefaultColor(s.view.filter, c.Text, c.Muted), orDefault(s.view.filter+d.compositionText("filter"), "筛选结果…"))
	d.hits.addFocus(filterR, act("filter", "", 0), "筛选结果")
	p.hLine(dc, r.Left, tools.Bottom-1, r.Right-r.Left, c.Border)

	order := visibleRowOrder(res, s.view)
	tableBottom := r.Bottom - pageH
	if tableBottom < tools.Bottom+headerH {
		return
	}
	perPage := d.resultRowsPerPage(r)
	if old := s.view.gridPageSize; old > 0 && old != perPage && s.view.page > 1 {
		start := (s.view.page - 1) * old
		s.view.page = start/perPage + 1
	}
	s.view.gridPageSize = perPage
	pages := max(1, (len(order)+perPage-1)/perPage)
	s.view.page = max(1, min(s.view.page, pages))
	start := (s.view.page - 1) * perPage
	end := min(start+perPage, len(order))
	table := box(r.Left, tools.Bottom, r.Right-r.Left, tableBottom-tools.Bottom)
	if end > start && table.Bottom > table.Top+headerH {
		body := table
		body.Top += headerH
		d.hits.addFocus(body, act("result-grid", "", 0), "结果网格")
	}
	d.paintGridTable(dc, table, s, res, order[start:end], start, headerH)
	d.paintPagination(dc, box(r.Left, tableBottom, r.Right-r.Left, pageH), s.view.page, pages, start, end, len(order))
}

func orDefaultColor(s string, nonEmpty, empty uint32) uint32 {
	if s == "" {
		return empty
	}
	return nonEmpty
}

// visibleRows 应用筛选与排序，返回有序行集合（导出复用同一顺序）。
func visibleRows(res *resultSnapshot, v viewState) []cellRow {
	order := visibleRowOrder(res, v)
	rows := make([]cellRow, len(order))
	for i, idx := range order {
		rows[i] = res.rows[idx]
	}
	return rows
}

func visibleRowOrder(res *resultSnapshot, v viewState) []int {
	if res == nil {
		return nil
	}
	filter := strings.ToLower(strings.TrimSpace(v.filter))
	order := make([]int, 0, len(res.rows))
	for i, row := range res.rows {
		if filter != "" {
			hit := false
			for _, col := range res.columns {
				if strings.Contains(strings.ToLower(row[col.key]), filter) {
					hit = true
					break
				}
			}
			if !hit {
				continue
			}
		}
		order = append(order, i)
	}
	for index, col := range res.columns {
		if col.key != v.sortKey {
			continue
		}
		sort.SliceStable(order, func(i, j int) bool {
			left, right := order[i], order[j]
			var cmp int
			if res.raw != nil {
				cmp = coreview.CompareCells(res.raw.Rows[left][index], res.raw.Rows[right][index], res.raw.Columns[index].TypeName)
			} else if col.typ == colNumber {
				cmp = coreview.CompareCells(displayNumericCell(res, left, col.key), displayNumericCell(res, right, col.key), "numeric")
			} else {
				cmp = strings.Compare(res.rows[left][col.key], res.rows[right][col.key])
			}
			if v.sortAsc {
				return cmp < 0
			}
			return cmp > 0
		})
		break
	}
	return order
}

func displayNumericCell(res *resultSnapshot, index int, key string) core.Cell {
	if res.isNull(index, key) {
		return core.Cell{}
	}
	text := strings.ReplaceAll(res.rows[index][key], ",", "")
	return core.Cell{Value: text, Text: text}
}

func (d *nativeWindow) paintGridTable(dc uintptr, r wapi.RECT, s *session, res *resultSnapshot, order []int, offset int, headerH int32) {
	p, c, px := d.painter, d.painter.col(), d.px
	if len(order) == 0 {
		if len(res.rows) == 0 {
			drawEmptyState(dc, p, c, r, "查询返回 0 行", "可以修改查询条件后重新运行。")
		} else {
			drawEmptyState(dc, p, c, r, "没有匹配的记录", "更换筛选词后再试。")
		}
		return
	}
	rowH := px(tableRowHeight)
	indexW := px(48)
	widths, totalW := d.resultColumnWidths(dc, res, r.Right-r.Left-indexW)
	s.view.gridScrollLimit = max(0, totalW+indexW-(r.Right-r.Left))
	s.view.gridScrollX = min(s.view.gridScrollX, s.view.gridScrollLimit)
	scrollX := s.view.gridScrollX
	if saved, _, _ := gdiSaveDC.Call(dc); saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
		defer gdiRestoreDC.Call(dc, saved)
	}

	header := box(r.Left, r.Top, r.Right-r.Left, headerH)
	headFrom, headTo := d.wsTableHeadColors()
	aaFillRectGradient(dc, header, headFrom, headTo)
	p.hLine(dc, r.Left, header.Bottom-1, r.Right-r.Left, c.Border)

	// 行号表头
	p.textLeft(dc, box(r.Left-scrollX+px(16), header.Top, indexW-px(18), headerH), p.tableHead, c.Muted, "#")

	colX := r.Left + indexW - scrollX
	for i, col := range res.columns {
		colRect := box(colX, header.Top, widths[i], headerH)
		if colRect.Right > r.Left && colRect.Left < r.Right {
			alignRight := col.typ == colNumber
			lab := col.label
			sorted := s.view.sortKey == col.key
			// 排序箭头独立绘制（不再拼进字符串），预留 14px 图标宽度。
			iconW := int32(0)
			if sorted {
				iconW = px(14) + px(4)
			}
			tr := box(maxI(colRect.Left, r.Left)+px(16), header.Top, minI(colRect.Right, r.Right)-maxI(colRect.Left, r.Left)-px(20)-iconW, headerH)
			if alignRight {
				p.textRight(dc, tr, p.tableHead, c.Muted, lab)
			} else {
				p.textLeft(dc, tr, p.tableHead, c.Muted, lab)
			}
			if sorted {
				ir := box(tr.Right+px(2), header.Top+(headerH-px(14))/2, px(14), px(14))
				iconSort(dc, p, ir, s.view.sortAsc, c.Muted)
			}
			colRect.Left, colRect.Right = max(colRect.Left, r.Left), min(colRect.Right, r.Right)
			d.hits.add(colRect, act("sort", col.key, 0), "排序 "+col.label)
		}
		colX += widths[i]
	}

	// 数据行（可视区域按需绘制，支持 10,000 行）
	bodyTop := header.Bottom
	for rowIdx, sourceRow := range order {
		abs := offset + rowIdx
		row := res.rows[sourceRow]
		y := bodyTop + int32(rowIdx)*rowH
		lineR := box(r.Left, y, r.Right-r.Left, rowH)
		if abs == s.view.selected {
			p.fillRect(dc, lineR, c.Selected)
		} else if d.hoverIn(lineR) {
			p.fillRect(dc, lineR, c.Hover)
		}
		// 行号
		p.textLeft(dc, box(r.Left-scrollX+px(16), y, indexW-px(18), rowH), p.tableMono, c.Muted, fmt.Sprintf("%d", abs+1))
		cx := r.Left + indexW - scrollX
		for i, col := range res.columns {
			cell := box(cx, y, widths[i], rowH)
			if cell.Right > r.Left && cell.Left < r.Right {
				vis := box(maxI(cell.Left, r.Left)+px(16), y, minI(cell.Right, r.Right)-maxI(cell.Left, r.Left)-px(20), rowH)
				val := row[col.key]
				// D56：NULL 用 Muted 色显式显示 "NULL"，与空串（空白）区分。
				if res.isNull(sourceRow, col.key) {
					p.textLeft(dc, vis, p.table, c.Muted, nullMarker)
					cx += widths[i]
					continue
				}
				switch col.typ {
				case colNumber:
					// 数值列：等宽右对齐 + cyan 着色（原型 cyan-text）。
					numColor := rgb(0x0E, 0x74, 0x90)
					if d.app.theme.dark {
						numColor = rgb(0x4D, 0xD0, 0xE1)
					}
					p.textRight(dc, vis, p.tableMono, numColor, formatNumber(val))
				case colBadge:
					d.drawStatusBadge(dc, p, c, vis, val)
				default:
					p.textLeft(dc, vis, p.resultValueFont(col), c.Text, val)
				}
			}
			cx += widths[i]
		}
		hit := act("row", "", abs)
		hit.resultRow = resultRowHit{snapshot: res, sessionID: s.id, sourceIndex: sourceRow}
		d.hits.add(lineR, hit, fmt.Sprintf("第 %d 行", abs+1))
		p.hLine(dc, r.Left, y+rowH-1, r.Right-r.Left, c.SoftBorder)
	}
	// 截断提示
	if res.truncated {
		note := box(r.Right-px(240), r.Bottom-px(24), px(228), px(20))
		p.roundRect(dc, note, px(10), c.WarningBg)
		p.textCenter(dc, note, p.status, c.Warning, fmt.Sprintf("预览上限，显示前 %d 行", res.eivedRows))
	}
}

func (p nativePainter) resultValueFont(col column) uintptr {
	if col.typ == colNumber || strings.HasSuffix(col.key, "_id") || col.key == "id" || strings.HasSuffix(col.key, "_at") {
		return p.tableMono
	}
	return p.table
}

func (d *nativeWindow) resultColumnWidths(dc uintptr, res *resultSnapshot, available int32) ([]int32, int32) {
	p, px := d.painter, d.px
	widths := make([]int32, len(res.columns))
	total := int32(0)
	stretch := 0
	for i, col := range res.columns {
		w := max(px(110), textWidth(dc, p.tableHead, col.label)+px(44))
		font := p.resultValueFont(col)
		for _, row := range res.rows[:min(len(res.rows), resultPageSize)] {
			value, _, _ := strings.Cut(row[col.key], "\n")
			if col.typ == colNumber {
				value = formatNumber(value)
			}
			w = max(w, min(px(248), textWidth(dc, font, truncateStr(value, 44))+px(28)))
		}
		widths[i] = w
		total += w
		if col.typ == colText {
			stretch++
		}
	}
	if stretch == 0 || total >= available {
		return widths, total
	}
	spare := available - total
	for i, col := range res.columns {
		if col.typ == colText {
			extra := spare / int32(stretch)
			widths[i] += extra
			spare -= extra
			stretch--
		}
	}
	return widths, available
}

func formatNumber(s string) string {
	if s == "" {
		return s
	}
	// D4：仅对整数部分加千分位，**保留原始小数位**（不 parseFloat、不强制两位、不四舍五入），
	// 避免 DECIMAL/大整数/极小负数被 float64 与 %.2f 破坏精度（如 0.123456→0.12、
	// 9999999999999999999.5→1e19、-0.001→-0.00）。非数值文本（如时间）原样返回。
	if !isNumericLiteral(s) {
		return s
	}
	return withThousands(s)
}

// isNumericLiteral 报告 s 是否为纯十进制数字字面量（可选符号、数字与单个小数点，可含前置负号）。
func isNumericLiteral(s string) bool {
	if s == "" {
		return false
	}
	i := 0
	if s[0] == '-' || s[0] == '+' {
		i++
	}
	digits, dot := 0, 0
	for ; i < len(s); i++ {
		c := s[i]
		if c >= '0' && c <= '9' {
			digits++
		} else if c == '.' {
			dot++
			if dot > 1 {
				return false
			}
		} else {
			return false
		}
	}
	return digits > 0
}

func withThousands(s string) string {
	sign := ""
	if strings.HasPrefix(s, "-") || strings.HasPrefix(s, "+") {
		sign, s = s[:1], s[1:]
	}
	intPart, frac := s, ""
	if i := strings.IndexByte(s, '.'); i >= 0 {
		intPart, frac = s[:i], s[i:]
	}
	var b strings.Builder
	n := len(intPart)
	for i := 0; i < n; i++ {
		if i > 0 && (n-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteByte(intPart[i])
	}
	return sign + b.String() + frac
}

func (d *nativeWindow) drawStatusBadge(dc uintptr, p nativePainter, c colorToken, r wapi.RECT, val string) {
	fg, bg := c.Muted, c.Raised
	switch val {
	case "已支付", "已完成":
		fg, bg = c.Success, c.SuccessBg
	case "待支付":
		fg, bg = c.Warning, c.WarningBg
	case "已退款":
		fg, bg = c.Muted, c.Raised
	case "已发货":
		fg, bg = c.Accent, c.Selected
	}
	w, _ := textSize(dc, p.table, val)
	h := d.px(18)
	bw := min(r.Right-r.Left, w+d.px(16))
	if bw <= 0 {
		return
	}
	br := box(r.Left, r.Top+(r.Bottom-r.Top-h)/2, bw, h)
	p.roundRect(dc, br, h/2, bg)
	p.textCenter(dc, br, p.table, fg, val)
}

func (d *nativeWindow) paintPagination(dc uintptr, r wapi.RECT, page, pages, start, end, total int) {
	p, c, px := d.painter, d.painter.col(), d.px
	p.fillRect(dc, r, c.Panel)
	p.hLine(dc, r.Left, r.Top, r.Right-r.Left, c.Border)
	first := start + 1
	if start == end {
		first = 0
	}
	_ = first
	summary := fmt.Sprintf("共 %d 行 · 第 %d 页 / 共 %d 页 · 每页 %d 行", total, page, pages, resultPageSize)
	p.textLeft(dc, box(r.Left+px(16), r.Top, r.Right-r.Left-px(360), r.Bottom-r.Top), p.tableMono, c.Muted, summary)
	// 右侧：只读保护 / 自动提交状态。
	rightLabel, rightColor := "只读保护：开启", c.Success
	if sess := d.app.currentSession(); sess != nil {
		if ast := d.app.assetFor(sess.assetID); ast != nil && !ast.readOnly {
			if sess.autoCommit {
				rightLabel, rightColor = "自动提交：开启", c.Success
			} else {
				rightLabel, rightColor = "自动提交：关闭", c.Warning
			}
		}
	}
	p.textRight(dc, box(r.Right-px(170), r.Top, px(154), r.Bottom-r.Top), p.table, rightColor, rightLabel)
	// 上/下一页
	nextW := px(28)
	prevR := box(r.Right-px(260), r.Top, nextW, r.Bottom-r.Top)
	nextR := box(r.Right-px(180), r.Top, nextW, r.Bottom-r.Top)
	pageLbl := box(prevR.Right, r.Top, nextR.Left-prevR.Right, r.Bottom-r.Top)
	if page > 1 {
		if d.hoverIn(prevR) {
			p.roundRect(dc, prevR, px(4), c.Hover)
		}
		drawChevron(dc, p, (prevR.Left+prevR.Right)/2, (prevR.Top+prevR.Bottom)/2, px(4), false, c.Muted)
	}
	if page < pages {
		if d.hoverIn(nextR) {
			p.roundRect(dc, nextR, px(4), c.Hover)
		}
		drawChevron(dc, p, (nextR.Left+nextR.Right)/2, (nextR.Top+nextR.Bottom)/2, px(4), true, c.Muted)
	}
	p.textCenter(dc, pageLbl, p.table, c.Text, fmt.Sprintf("%d / %d", page, pages))
	if page > 1 {
		d.hits.addFocus(prevR, act("page", "", -1), "上一页")
	}
	if page < pages {
		d.hits.addFocus(nextR, act("page", "", 1), "下一页")
	}
}

func drawCheckGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.paintIcon(dc, r, shapeSuccessBadge, color, func(dc uintptr, r wapi.RECT, ink uint32) {
		p.roundRect(dc, r, newIcon(p, r).size/4, ink)
	})
	p.paintIcon(dc, r, shapeSuccessCheck, 0xffffff, func(dc uintptr, r wapi.RECT, ink uint32) {
		newIcon(p, r).path(dc, p, ink, iconPoint{5, 12}, iconPoint{10, 17}, iconPoint{19, 8})
	})
}

// paintHistoryTable 绘制执行 / 审计历史表。
func (d *nativeWindow) paintHistoryTable(dc uintptr, r wapi.RECT, rows []historyEntry) {
	p, c, px := d.painter, d.painter.col(), d.px
	if len(rows) == 0 {
		drawEmptyState(dc, p, c, r, "暂无记录", "调整筛选条件后再试。")
		return
	}
	headerH := px(30)
	rowH := px(tableRowHeight)
	cols := []struct {
		label string
		w     int32
		right bool
	}{
		{"时间", px(90), false}, {"模块", px(64), false}, {"操作", 0, false},
		{"目标", px(170), false}, {"结果", px(80), false}, {"耗时", px(80), true},
	}
	header := box(r.Left, r.Top, r.Right-r.Left, headerH)
	headFrom, headTo := d.wsTableHeadColors()
	aaFillRectGradient(dc, header, headFrom, headTo)
	p.hLine(dc, r.Left, header.Bottom-1, r.Right-r.Left, c.Border)
	// 操作列占剩余
	fixed := int32(0)
	for _, cl := range cols {
		fixed += cl.w
	}
	opW := (r.Right - r.Left) - fixed - px(20)
	if opW < px(140) {
		opW = px(140)
	}
	x := r.Left + px(12)
	wbuf := make([]int32, len(cols))
	for i, cl := range cols {
		wbuf[i] = cl.w
		if i == 2 {
			wbuf[i] = opW
		}
		txt := box(x, header.Top, wbuf[i]-px(8), headerH)
		if cl.right {
			p.textRight(dc, txt, p.tableHead, c.Muted, cl.label)
		} else {
			p.textLeft(dc, txt, p.tableHead, c.Muted, cl.label)
		}
		x += wbuf[i]
	}
	visible := int((r.Bottom - header.Bottom) / rowH)
	for i := 0; i < len(rows) && i < visible; i++ {
		row := rows[i]
		y := header.Bottom + int32(i)*rowH
		lineR := box(r.Left, y, r.Right-r.Left, rowH)
		if d.hoverIn(lineR) {
			p.fillRect(dc, lineR, c.Hover)
		}
		cells := []struct {
			text  string
			font  uintptr
			color uint32
		}{
			{row.time, p.table, c.Muted}, {row.module, p.table, c.Text}, {row.title, p.table, c.Text},
			{row.target, p.code, c.Text}, {row.status.label(), p.table, statusColor(c, row.status)}, {fmt.Sprintf("%d ms", row.elapsed.Milliseconds()), p.table, c.Text},
		}
		x := r.Left + px(12)
		for j, cl := range cols {
			txt := box(x, y, wbuf[j]-px(8), rowH)
			if cl.right {
				p.textRight(dc, txt, cells[j].font, cells[j].color, cells[j].text)
			} else {
				p.textLeft(dc, txt, cells[j].font, cells[j].color, cells[j].text)
			}
			x += wbuf[j]
		}
		if d.app.module == moduleAudit {
			d.hits.addFocus(lineR, act("histrow", "", i), "查看审计详情 "+row.title)
		} else {
			d.hits.addFocus(lineR, act("sql-histrow", "", i), "查看执行历史详情 "+row.title)
		}
		p.hLine(dc, r.Left, y+rowH-1, r.Right-r.Left, c.SoftBorder)
	}
}

func statusColor(c colorToken, s status) uint32 {
	switch s {
	case statusDone:
		return c.Success
	case statusFailed, statusTimeout:
		return c.Danger
	case statusCanceled, statusCanceling:
		return c.Warning
	case statusRunning, statusConnecting:
		return c.Accent
	}
	return c.Muted
}

func maxI(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}
func minI(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
