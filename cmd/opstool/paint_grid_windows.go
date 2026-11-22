package main

// D09/D10 · 原生结果表格：按可视区域按需绘制、列标题、行号、对齐、截断、
// 横向滚动、行选中、空结果 / 截断提示；筛选、排序、分页控件；执行历史表。

import (
	"fmt"
	"sort"
	"strings"

	coreview "opstool/internal/core/result"

	"github.com/twgh/xcgui/wapi"
)

const resultPageSize = 12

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

	// 顶部工具：记录数 / 耗时 / 筛选框
	toolsH := px(34)
	tools := box(r.Left, r.Top, r.Right-r.Left, toolsH)
	p.fillRect(dc, tools, c.Panel)
	drawCheckGlyph(dc, p, box(tools.Left+px(12), tools.Top+px(10), px(13), px(13)), c.Success)
	p.textLeft(dc, box(tools.Left+px(30), tools.Top, px(160), toolsH), p.table, c.Text, fmt.Sprintf("%d 条记录", res.eivedRows))
	p.textLeft(dc, box(tools.Left+px(136), tools.Top, px(120), toolsH), p.table, c.Muted, fmt.Sprintf("·  %d ms", res.elapsed.Milliseconds()))
	// 筛选框
	filterR := box(tools.Right-px(212), tools.Top+px(4), px(200), px(26))
	p.roundRect(dc, filterR, px(radiusControl), c.Raised)
	p.roundFrame(dc, filterR, px(radiusControl), c.Border, 1)
	drawSearchGlyph(dc, p, box(filterR.Left+px(6), filterR.Top+px(5), px(16), px(16)), c.Muted)
	p.textLeft(dc, box(filterR.Left+px(28), filterR.Top, filterR.Right-filterR.Left-px(34), filterR.Bottom-filterR.Top), p.table, orDefaultColor(s.view.filter, c.Text, c.Muted), orDefault(s.view.filter, "筛选结果…"))
	d.hits.addFocus(filterR, act("filter", "", 0), "筛选结果")
	p.hLine(dc, r.Left, tools.Bottom-1, r.Right-r.Left, c.Border)

	rows := visibleRows(res, s.view)
	headerH := px(30)
	tableTop := tools.Bottom
	// 分页条在底部
	pageH := px(30)
	tableBottom := r.Bottom - pageH
	if tableBottom < tableTop+headerH {
		tableBottom = tableTop + headerH
	}
	d.paintGridTable(dc, box(r.Left, tableTop, r.Right-r.Left, tableBottom-tableTop), s, res, rows)
	d.paintPagination(dc, box(r.Left, tableBottom, r.Right-r.Left, pageH), s, len(rows))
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
			a, b := res.rows[left][col.key], res.rows[right][col.key]
			var cmp int
			if res.raw != nil {
				cmp = coreview.CompareCells(res.raw.Rows[left][index], res.raw.Rows[right][index], res.raw.Columns[index].TypeName)
			} else if col.typ == colNumber {
				x, y := parseFloat(a), parseFloat(b)
				if x < y {
					cmp = -1
				} else if x > y {
					cmp = 1
				}
			} else {
				cmp = strings.Compare(a, b)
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

func parseFloat(s string) float64 {
	var f float64
	fmt.Sscanf(strings.ReplaceAll(s, ",", ""), "%f", &f)
	return f
}

func (d *nativeWindow) paintGridTable(dc uintptr, r wapi.RECT, s *session, res *resultSnapshot, rows []cellRow) {
	p, c, px := d.painter, d.painter.col(), d.px
	if len(rows) == 0 {
		if len(res.rows) == 0 {
			drawEmptyState(dc, p, c, r, "查询返回 0 行", "可以修改查询条件后重新运行。")
		} else {
			drawEmptyState(dc, p, c, r, "没有匹配的记录", "更换筛选词后再试。")
		}
		return
	}
	headerH := px(30)
	rowH := px(tableRowHeight)

	// 列宽：行号列 + 各列按内容估算的最小固定宽
	indexW := px(48)
	widths := make([]int32, len(res.columns))
	for i, col := range res.columns {
		w := textWidth(dc, p.tableHead, col.label) + px(28)
		if w < px(110) {
			w = px(110)
		}
		widths[i] = w
	}
	totalW := indexW
	for _, w := range widths {
		totalW += w
	}
	scrollX := d.app.gridScrollX
	if scrollX < 0 {
		scrollX = 0
	}
	if maxX := totalW - (r.Right - r.Left); maxX > 0 {
		if scrollX > maxX {
			scrollX = maxX
		}
	} else {
		scrollX = 0
	}
	d.app.gridScrollX = scrollX

	header := box(r.Left, r.Top, r.Right-r.Left, headerH)
	p.fillRect(dc, header, c.Raised)
	p.hLine(dc, r.Left, header.Bottom-1, r.Right-r.Left, c.Border)

	// 行号表头
	p.textLeft(dc, box(r.Left-scrollX+px(10), header.Top, indexW, headerH), p.tableHead, c.Muted, "#")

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
			tr := box(maxI(colRect.Left, r.Left)+px(10), header.Top, minI(colRect.Right, r.Right)-maxI(colRect.Left, r.Left)-px(14)-iconW, headerH)
			if alignRight {
				p.textRight(dc, tr, p.tableHead, c.Muted, lab)
			} else {
				p.textLeft(dc, tr, p.tableHead, c.Muted, lab)
			}
			if sorted {
				ir := box(tr.Right+px(2), header.Top+(headerH-px(14))/2, px(14), px(14))
				iconSort(dc, p, ir, s.view.sortAsc, c.Muted)
			}
			d.hits.add(colRect, act("sort", col.key, 0), "排序 "+col.label)
		}
		colX += widths[i]
	}

	// 数据行（可视区域按需绘制，支持 10,000 行）
	bodyTop := header.Bottom
	visibleRowsN := int((r.Bottom - bodyTop) / rowH)
	page := s.view.page
	if page < 1 {
		page = 1
	}
	totalPages := maxInt(1, (len(rows)+resultPageSize-1)/resultPageSize)
	if page > totalPages {
		page = totalPages
	}
	offset := (page - 1) * resultPageSize
	if visibleRowsN > len(rows)-offset {
		visibleRowsN = len(rows) - offset
	}
	for rowIdx := 0; rowIdx < visibleRowsN; rowIdx++ {
		abs := offset + rowIdx
		row := rows[abs]
		y := bodyTop + int32(rowIdx)*rowH
		lineR := box(r.Left, y, r.Right-r.Left, rowH)
		if abs == s.view.selected {
			p.fillRect(dc, lineR, c.Selected)
		} else if d.hoverIn(lineR) {
			p.fillRect(dc, lineR, c.Hover)
		}
		// 行号
		p.textLeft(dc, box(r.Left+px(10), y, indexW, rowH), p.table, c.Muted, fmt.Sprintf("%d", abs+1))
		cx := r.Left + indexW - scrollX
		for i, col := range res.columns {
			cell := box(cx, y, widths[i], rowH)
			if cell.Right > r.Left && cell.Left < r.Right {
				vis := box(maxI(cell.Left, r.Left)+px(10), y, minI(cell.Right, r.Right)-maxI(cell.Left, r.Left)-px(14), rowH)
				val := row[col.key]
				// D56：NULL 用 Muted 色显式显示 "NULL"，与空串（空白）区分。
				if res.isNull(abs, col.key) {
					p.textLeft(dc, vis, p.table, c.Muted, nullMarker)
					cx += widths[i]
					continue
				}
				switch col.typ {
				case colNumber:
					p.textRight(dc, vis, p.table, c.Text, formatNumber(val))
				case colBadge:
					drawStatusBadge(dc, p, c, vis, val)
				default:
					p.textLeft(dc, vis, p.table, c.Text, val)
				}
			}
			cx += widths[i]
		}
		d.hits.add(lineR, act("row", "", abs), fmt.Sprintf("第 %d 行", abs+1))
		p.hLine(dc, r.Left, y+rowH-1, r.Right-r.Left, c.SoftBorder)
	}
	// 截断提示
	if res.truncated {
		note := box(r.Right-px(240), r.Bottom-px(24), px(228), px(20))
		p.roundRect(dc, note, px(10), c.WarningBg)
		p.textCenter(dc, note, p.status, c.Warning, fmt.Sprintf("预览上限，显示前 %d 行", res.eivedRows))
	}
}

func formatNumber(s string) string {
	f := parseFloat(s)
	if s == "" {
		return s
	}
	// 金额两位小数 + 千分位（简单实现）
	if strings.Contains(s, ".") {
		return withThousands(fmt.Sprintf("%.2f", f))
	}
	return s
}

func withThousands(s string) string {
	neg := strings.HasPrefix(s, "-")
	if neg {
		s = s[1:]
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
	out := b.String() + frac
	if neg {
		out = "-" + out
	}
	return out
}

func drawStatusBadge(dc uintptr, p nativePainter, c colorToken, r wapi.RECT, val string) {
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
	bw := w + 16
	br := box(r.Left, r.Top+(r.Bottom-r.Top-18)/2, bw, 18)
	p.roundRect(dc, br, 9, bg)
	p.textCenter(dc, br, p.table, fg, val)
}

func (d *nativeWindow) paintPagination(dc uintptr, r wapi.RECT, s *session, total int) {
	p, c, px := d.painter, d.painter.col(), d.px
	p.fillRect(dc, r, c.Panel)
	p.hLine(dc, r.Left, r.Top, r.Right-r.Left, c.Border)
	page := s.view.page
	if page < 1 {
		page = 1
	}
	pages := maxInt(1, (total+resultPageSize-1)/resultPageSize)
	if page > pages {
		page = pages
	}
	offset := (page - 1) * resultPageSize
	shown := minInt(resultPageSize, total-offset)
	start := offset + 1
	if shown <= 0 {
		start = 0
	}
	p.textLeft(dc, box(r.Left+px(14), r.Top, px(220), r.Bottom-r.Top), p.table, c.Muted, fmt.Sprintf("%d–%d / %d 行", start, offset+shown, total))
	// 上/下一页
	nextW := px(28)
	prevR := box(r.Right-px(120), r.Top+px(3), nextW, px(24))
	nextR := box(r.Right-px(36), r.Top+px(3), nextW, px(24))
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
	d.hits.add(prevR, act("page", "", -1), "上一页")
	d.hits.add(nextR, act("page", "", 1), "下一页")
}

func drawCheckGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	p.fillRect(dc, r, 0) // no-op
	p.roundRect(dc, r, 7, color)
	// 白色对勾
	p.stroke(dc, r.Left+3, r.Top+7, r.Left+6, r.Bottom-4, 0xFFFFFF)
	p.stroke(dc, r.Left+6, r.Bottom-4, r.Right-3, r.Top+4, 0xFFFFFF)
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
	p.fillRect(dc, header, c.Raised)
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
		d.hits.add(lineR, act("histrow", "", i), "历史 "+row.title)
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

