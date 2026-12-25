package main

// D09/D10 · 原生结果表格：按可视区域按需绘制、列标题、行号、对齐、截断、
// 横向滚动、行选中、空结果 / 截断提示；筛选、排序、分页控件；执行历史表。

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unsafe"

	"opstool/internal/core"
	coreview "opstool/internal/core/result"

	"github.com/twgh/xcgui/wapi"
)

const resultPageSize = 12
const resultTabHeight = 43

func resultBodyRect(r wapi.RECT, px func(int32) int32) wapi.RECT {
	return wapi.RECT{Left: r.Left, Top: r.Top + px(resultTabHeight) + HairlineWidth, Right: r.Right, Bottom: r.Bottom}
}

func (d *nativeWindow) resultGridMetrics(body wapi.RECT) (tools, header, footer int32) {
	// 筛选框移除后不再保留工具条高度：表头直接贴近面板顶栏。
	tools, header, footer = 0, d.px(30), d.px(30)
	if body.Bottom-body.Top < header+footer+d.preferenceRowHeight(tableRowHeight) {
		header, footer = d.px(24), d.px(24)
	}
	return
}

func (d *nativeWindow) resultRowsPerPage(body wapi.RECT) int {
	tools, header, footer := d.resultGridMetrics(body)
	return max(1, min(resultPageSize, int((body.Bottom-body.Top-tools-header-footer)/d.preferenceRowHeight(tableRowHeight))))
}

func (d *nativeWindow) currentResultPageSize() int {
	body := resultBodyRect(d.layout.results, d.px)
	if s := d.app.currentSession(); s != nil && s.result != nil && len(s.result.sets) > 1 {
		body.Top += d.px(28)
	}
	return d.resultRowsPerPage(body)
}

func (d *nativeWindow) paintGrid(dc uintptr, r wapi.RECT, s *session) {
	p, c, px := d.painter, d.painter.col(), d.px
	_ = px
	if s == nil || s.result == nil {
		if s != nil && s.running {
			drawEmptyState(dc, p, c, r, "正在执行查询", "执行完成后将在这里显示结果。")
			return
		}
		drawEmptyState(dc, p, c, r, "等待运行查询", "运行当前语句，或选中一段 SQL 后按 F5 / Ctrl+Enter。")
		return
	}
	if snap := editDisplaySnapshot(s); snap != nil {
		clone := *s
		clone.result = snap
		s = &clone
	}
	res := s.result.active()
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
		if (res.status == statusFailed || res.status == statusTimeout) && d.paintLongSQLError(dc, r, s, title, false) {
			return
		}
		drawEmptyState(dc, p, c, r, title, detail)
		return
	}
	_, headerH, pageH := d.resultGridMetrics(r)
	order := d.gridLayout.rowOrder(res, s.view)
	tableBottom := r.Bottom - pageH
	if tableBottom < r.Top+headerH {
		return
	}
	table := box(r.Left, r.Top, r.Right-r.Left, tableBottom-r.Top)
	d.paintGridTable(dc, table, s, res, order, headerH)
	// 虚拟滚动：所有已加载行在同一页内，底栏显示整体统计。
	d.paintPagination(dc, box(r.Left, tableBottom, r.Right-r.Left, pageH), 1, 1, 0, len(order), len(order), res.truncated, d.app.settings.MaxRows, res.message)
}

// visibleRows 应用筛选与排序，返回有序行集合（导出复用同一顺序）。
func visibleRows(res *resultSnapshot, v viewState) []cellRow {
	order := visibleRowOrder(res, v)
	rows := make([]cellRow, len(order))
	for i, idx := range order {
		if res.rows != nil {
			rows[i] = res.rows[idx]
		} else {
			rows[i] = make(cellRow, len(res.columns))
			for _, col := range res.columns {
				rows[i][col.key] = res.displayText(idx, col.key)
			}
		}
	}
	return rows
}

type resultDataKey struct {
	rows                                   *cellRow
	nulls                                  *map[string]bool
	columns                                *column
	raw                                    *core.ResultSnapshot
	rawData                                *core.Row
	rowCount, rawRows, colCount, nullCount int
	revision                               uint64
}

func (r *resultSnapshot) dataKey() resultDataKey {
	k := resultDataKey{rows: unsafe.SliceData(r.rows), nulls: unsafe.SliceData(r.nulls), columns: unsafe.SliceData(r.columns),
		raw: r.raw, rowCount: r.rowCount(), colCount: len(r.columns), nullCount: len(r.nulls), revision: r.revision}
	if r.raw != nil {
		k.rawData = unsafe.SliceData(r.raw.Rows)
		k.rawRows = len(r.raw.Rows)
	}
	return k
}

// Tiny mutable demo grids can be edited directly without a revision bump.
// Keep an exact, bounded copy. Live query snapshots are immutable after publication.
type resultSampleCell struct {
	col  column
	text string
	null bool
}

func (r *resultSnapshot) sampleMatches(sample []resultSampleCell) bool {
	for i, c := range sample {
		col := r.columns[i%len(r.columns)]
		text, null := cellOriginal(r, i/len(r.columns), col.key)
		if c.col != col || c.text != text || c.null != null {
			return false
		}
	}
	return true
}
func (r *resultSnapshot) sampleCells() []resultSampleCell {
	if len(r.columns) == 0 || r.rowCount() > 32/len(r.columns) {
		return nil
	}
	cells := make([]resultSampleCell, r.rowCount()*len(r.columns))
	for i := range cells {
		col := r.columns[i%len(r.columns)]
		text, null := cellOriginal(r, i/len(r.columns), col.key)
		cells[i] = resultSampleCell{col, text, null}
	}
	return cells
}

type resultOrderCache struct {
	key                    resultDataKey
	input, filter, sortKey string
	sortAsc                bool
	order                  []int
	sample                 []resultSampleCell
}

// All view slices are borrowed read-only. Cap them so append cannot overwrite cached data.
func visibleRowOrder(res *resultSnapshot, v viewState) []int {
	if res == nil {
		return nil
	}
	c := &res.orderCache
	key := res.dataKey()
	input := strings.TrimSpace(v.filter)
	filter := c.filter
	if input != c.input {
		filter = strings.ToLower(input)
	}
	if c.order != nil && c.key == key && c.filter == filter && c.sortKey == v.sortKey && c.sortAsc == v.sortAsc && res.sampleMatches(c.sample) {
		c.input = input
		return c.order
	}
	order := buildVisibleRowOrder(res, v, filter)
	*c = resultOrderCache{key: key, input: input, filter: filter, sortKey: v.sortKey, sortAsc: v.sortAsc, order: order[:len(order):len(order)], sample: res.sampleCells()}
	return c.order
}

func buildVisibleRowOrder(res *resultSnapshot, v viewState, filter string) []int {
	order := make([]int, 0, res.rowCount())
	for i := 0; i < res.rowCount(); i++ {
		if filter != "" {
			hit := false
			for _, col := range res.columns {
				if strings.Contains(strings.ToLower(res.displayText(i, col.key)), filter) {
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

func (d *nativeWindow) paintGridTable(dc uintptr, r wapi.RECT, s *session, res *resultSnapshot, order []int, headerH int32) {
	p, c, px := d.painter, d.painter.col(), d.px
	if len(order) == 0 {
		if res.rowCount() == 0 {
			drawEmptyState(dc, p, c, r, "查询返回 0 行", "可以修改查询条件后重新运行。")
		} else {
			drawEmptyState(dc, p, c, r, "没有匹配的记录", "更换筛选词后再试。")
		}
		return
	}
	rowH := d.preferenceRowHeight(tableRowHeight)
	indexW := int32(calcRowNumColWidth(res.rowCount(), float64(d.dpi)/96))
	bar := px(10)
	dataLeft := r.Left + indexW
	dataRight := r.Right - bar
	dataTop := r.Top + headerH
	dataBottom := r.Bottom - bar
	body := box(dataLeft, dataTop, max(1, dataRight-dataLeft), max(1, dataBottom-dataTop))
	widths, colOffsets, contentW := d.gridLayout.columnGeometry(d, dc, res, body.Right-body.Left)
	if s.view.gridVBar == nil {
		s.view.gridVBar = &SlimScrollBarCore{Vertical: true, DPI: d.dpi}
	}
	if s.view.gridHBar == nil {
		s.view.gridHBar = &SlimScrollBarCore{Vertical: false, DPI: d.dpi}
	}
	s.view.gridVBar.DPI, s.view.gridHBar.DPI = d.dpi, d.dpi
	contentH := int64(len(order)) * int64(rowH)
	s.view.gridVBar.SetMetrics(int64(body.Bottom-body.Top), contentH, int64(s.view.gridScrollY))
	s.view.gridHBar.SetMetrics(int64(body.Right-body.Left), int64(contentW), int64(s.view.gridScrollX))
	s.view.gridScrollY = int32(s.view.gridVBar.Pos)
	s.view.gridScrollX = int32(s.view.gridHBar.Pos)
	s.view.gridScrollYLimit = int32(s.view.gridVBar.MaxPos)
	s.view.gridScrollLimit = int32(s.view.gridHBar.MaxPos)
	vTrack := box(r.Right-bar, dataTop, bar, max(0, dataBottom-dataTop))
	hTrack := box(r.Left, r.Bottom-bar, max(0, dataRight-r.Left), bar)
	corner := box(r.Right-bar, r.Bottom-bar, bar, bar)
	s.view.gridVBar.SetTrack(vTrack)
	s.view.gridHBar.SetTrack(hTrack)
	scrollX, scrollY := s.view.gridScrollX, s.view.gridScrollY
	firstCol, lastCol := visibleColumnRange(colOffsets, int64(scrollX), int64(body.Right-body.Left))

	if saved, _, _ := gdiSaveDC.Call(dc); saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
		defer gdiRestoreDC.Call(dc, saved)
	}

	// 冻结表头。
	header := box(r.Left, r.Top, r.Right-r.Left, headerH)
	headFrom, headTo := d.wsTableHeadColors()
	aaFillRectGradient(dc, header, headFrom, headTo)
	drawCrispHLine(p, dc, r.Left, header.Bottom-1, r.Right-r.Left, c.BorderStrong)
	p.textLeft(dc, box(r.Left+px(16), header.Top, indexW-px(20), headerH), p.tableHead, c.Muted, "#")
	for i := firstCol; i < lastCol && i < len(res.columns); i++ {
		col := res.columns[i]
		colRect := box(body.Left-scrollX+int32(colOffsets[i]), header.Top, widths[i], headerH)
		if colRect.Right > r.Left+indexW && colRect.Left < body.Right {
			alignRight := col.typ == colNumber
			tr := box(max(colRect.Left, r.Left+indexW)+px(16), header.Top,
				min(colRect.Right, body.Right)-max(colRect.Left, r.Left+indexW)-px(20), headerH)
			if alignRight {
				p.textRight(dc, tr, p.tableHead, c.Muted, col.label)
			} else {
				p.textLeft(dc, tr, p.tableHead, c.Muted, col.label)
			}
			d.hits.add(box(max(colRect.Left, r.Left+indexW), header.Top,
				min(colRect.Right, body.Right)-max(colRect.Left, r.Left+indexW), headerH),
				act("grid-col", col.key, 0), "选择整列 "+col.label)
			// 列宽拖拽热区（右边界 5px）。
			edge := box(colRect.Right-px(3), header.Top, px(6), headerH)
			if edge.Right > body.Right {
				edge.Right = body.Right
			}
			if edge.Right > edge.Left {
				d.hits.add(edge, act("col-resize", col.key, 0), "调整列宽（双击自适应）")
			}
		}
	}
	drawCrispVLine(p, dc, r.Left+indexW-1, header.Top, dataBottom-header.Top, c.Border)

	// 选中范围（可见位置索引）。
	r0, r1, c0, c1, hasSel := selectionBounds(s, len(order))

	first := int(scrollY) / int(rowH)
	y := body.Top - int32(int(scrollY)%int(rowH))
	for i := first; i < len(order) && y < body.Bottom; i++ {
		row := order[i]
		identity := resultRowIdentity(res, s.id, row)
		lineR := box(r.Left, y, body.Right-r.Left, rowH)
		dataLine := box(dataLeft, y, max(0, body.Right-dataLeft), rowH)
		inRowSel := hasSel && s.view.selMode != selCell && i >= r0 && i <= r1
		if inRowSel {
			p.fillRect(dc, dataLine, c.Selected)
		} else if d.hoverIn(lineR) {
			p.fillRect(dc, dataLine, c.Hover)
		} else if i%2 == 1 {
			// 克制斑马纹：偶数行使用 GridStripe 极浅底色；选中/悬停行优先覆盖。
			p.fillRect(dc, dataLine, c.GridStripe)
		}
		// 冻结行号列：独立 EditorGutter 槽底 + 选中行左侧 2px 强调竖条。
		p.fillRect(dc, box(r.Left, y, indexW-1, rowH), c.EditorGutter)
		if hasSel && i >= r0 && i <= r1 {
			p.fillRect(dc, box(r.Left, y, max(1, px(2)), rowH), c.Accent)
		}
		p.textRight(dc, box(r.Left+px(8), y, indexW-px(16), rowH), p.tableMono, c.Muted, fmt.Sprintf("%d", row+1))
		for ci := firstCol; ci < lastCol && ci < len(res.columns); ci++ {
			col := res.columns[ci]
			cell := box(body.Left-scrollX+int32(colOffsets[ci]), y, widths[ci], rowH)
			if cell.Right > body.Left && cell.Left < body.Right {
				if cell.Left > body.Left {
					drawCrispVLine(p, dc, cell.Left, y, rowH, c.SoftBorder)
				}
				vis := box(max(cell.Left, body.Left)+px(16), y,
					min(cell.Right, body.Right)-max(cell.Left, body.Left)-px(20), rowH)
				// 选区底色必须先画，避免覆盖文字。
				inCellSel := hasSel && (s.view.selMode == selCell || s.view.selMode == selRange) &&
					i >= r0 && i <= r1 && ci >= c0 && ci <= c1
				if inCellSel {
					bg := blendColor(c.Panel, c.Accent, 0.06)
					if s.view.selMode == selCell {
						bg = blendColor(c.Panel, c.Accent, 0.08)
					}
					p.fillRect(dc, cell, bg)
				}
				if s.editTable != nil {
					d.paintEditRowDecoration(dc, s, i, ci, lineR, cell)
				}
				val, isNull := cellOriginal(res, row, col.key)
				if s.gridEdit != nil && s.gridEdit.result == res {
					if draft, ok := s.gridEdit.changes[gridEditCell{row, ci}]; ok {
						val, isNull = draft.text, draft.null
						p.fillRect(dc, intersectRect(cell, body), blendColor(c.Panel, c.Accent, 0.20))
					}
				}
				if isNull {
					// 紧凑圆角 NULL 小标签：与空字符串一眼区分。
					const nullLabel = "NULL"
					tw := textWidth(dc, p.tableMono, nullLabel)
					pillW := min(max(0, vis.Right-vis.Left), tw+px(12))
					if pillW > 0 {
						pillH := min(vis.Bottom-vis.Top-px(4), px(18))
						pill := box(vis.Left, vis.Top+(vis.Bottom-vis.Top-pillH)/2, pillW, pillH)
						aaFillRoundRect(dc, p, pill, px(4), c.NullBadgeBg)
						p.textCenter(dc, pill, p.tableMono, c.Text3, nullLabel)
					}
				} else {
					switch col.typ {
					case colNumber:
						numColor := lightWorkspace.Cyan
						if d.app.theme.dark {
							numColor = darkWorkspace.Cyan
						}
						p.textRight(dc, vis, p.tableMono, numColor, formatNumber(val))
					case colBadge:
						d.drawStatusBadge(dc, p, c, vis, val)
					default:
						ink := c.Text
						if strings.EqualFold(col.key, "__OPSTOOL_ROWID__") {
							ink = c.Muted
						}
						p.textLeft(dc, vis, p.resultValueFont(col), ink, val)
					}
				}
				if s.editTable != nil {
					if orig, _, deleted, conflict := editRowDecoration(s, i); conflict {
						p.roundFrame(dc, cell, d.px(2), themeEditInvalidOutline, 2)
					} else if deleted && orig >= 0 {
						drawCrispHLine(p, dc, cell.Left+d.px(14), (cell.Top+cell.Bottom)/2,
							max(0, cell.Right-cell.Left-d.px(20)), blendColor(c.Text, themeEditRemovedStrike, 0.55))
					}
				}
				cellHit := box(max(cell.Left, body.Left), cell.Top,
					min(cell.Right, body.Right)-max(cell.Left, body.Left), rowH)
				cellAction := action{kind: "cell", a: col.key, n: i, resultRow: identity}
				if hasSel && s.view.selMode == selCell && i == r0 && ci == c0 {
					d.hits.addFocus(cellHit, cellAction, col.label)
				} else {
					d.hits.add(cellHit, cellAction, col.label)
				}
				if inCellSel {
					line := blendColor(c.Panel, c.Accent, 0.55)
					if i == r0 {
						drawCrispHLine(p, dc, cell.Left, cell.Top, cell.Right-cell.Left, line)
					}
					if i == r1 {
						drawCrispHLine(p, dc, cell.Left, cell.Bottom-2, cell.Right-cell.Left, line)
						drawCrispHLine(p, dc, cell.Left, cell.Bottom-1, cell.Right-cell.Left, line)
					}
					if ci == c0 {
						drawCrispVLine(p, dc, cell.Left, cell.Top, cell.Bottom-cell.Top, line)
					}
					if ci == c1 {
						drawCrispVLine(p, dc, cell.Right-1, cell.Top, cell.Bottom-cell.Top, line)
					}
					if s.view.selMode == selCell || (i == s.view.selRow && ci == s.view.selCol) {
						p.roundFrame(dc, cell, d.px(2), c.Accent, 1)
					}
				}
			}
		}
		d.hits.addFocus(box(r.Left, y, indexW, rowH), action{kind: "grid-row", n: i, resultRow: identity}, fmt.Sprintf("第 %d 行", row+1))
		drawCrispHLine(p, dc, r.Left, y+rowH-1, body.Right-r.Left, c.SoftBorder)
		y += rowH
	}

	// 统一 SlimScrollBarCore：轨道始终占位，不改变表格布局。
	s.view.gridVBar.Draw(p, dc, c.Panel, d.app.theme.dark)
	s.view.gridHBar.Draw(p, dc, c.Panel, d.app.theme.dark)
	p.fillRect(dc, corner, c.Panel)
	s.view.gridVTrack, s.view.gridVThumb = s.view.gridVBar.Track, s.view.gridVBar.Thumb
	s.view.gridHTrack, s.view.gridHThumb = s.view.gridHBar.Track, s.view.gridHBar.Thumb
	d.hits.add(vTrack, act("grid-vscroll-page", "", 0), "纵向翻页")
	d.hits.add(hTrack, act("grid-hscroll-page", "", 0), "横向翻页")
	if s.view.gridVBar.Visible {
		d.hits.addFocus(s.view.gridVBar.Thumb, act("grid-vscroll", "", 0), "纵向滚动")
	}
	if s.view.gridHBar.Visible {
		d.hits.addFocus(s.view.gridHBar.Thumb, act("grid-hscroll", "", 0), "横向滚动")
	}
}
func (p nativePainter) resultValueFont(col column) uintptr {
	if col.typ == colNumber || strings.HasSuffix(col.key, "_id") || col.key == "id" || strings.HasSuffix(col.key, "_at") {
		return p.tableMono
	}
	return p.table
}

type resultWidthKey struct {
	data              resultDataKey
	dpi               int32
	table, head, mono uintptr
	rendering         FontRenderingMode
}
type resultWidthCache struct {
	key                  resultWidthKey
	sample               []resultSampleCell
	baseWidths, expanded []int32
	total, available     int32
	stretch              int
}

func (d *nativeWindow) resultColumnWidths(dc uintptr, res *resultSnapshot, available int32) ([]int32, int32) {
	p := d.painter
	key := resultWidthKey{data: res.dataKey(), dpi: d.dpi, table: p.table, head: p.tableHead, mono: p.tableMono}
	if d.app != nil {
		key.rendering = d.app.settings.FontRendering
	}
	c := &res.colWidthCache
	if c.baseWidths == nil || c.key != key || !res.sampleMatches(c.sample) {
		base, total, stretch := d.measureResultColumns(dc, res)
		*c = resultWidthCache{key: key, sample: res.sampleCells(), baseWidths: base, total: total, stretch: stretch}
	}
	if c.stretch == 0 || c.total >= available {
		return c.baseWidths, c.total
	}
	if c.expanded != nil && c.available == available {
		return c.expanded, available
	}
	widths := slices.Clone(c.baseWidths)
	stretch, spare := c.stretch, available-c.total
	for i, col := range res.columns {
		if col.typ == colText {
			extra := spare / int32(stretch)
			widths[i] += extra
			spare -= extra
			stretch--
		}
	}
	c.expanded, c.available = widths[:len(widths):len(widths)], available
	return c.expanded, available
}

func (d *nativeWindow) measureResultColumns(dc uintptr, res *resultSnapshot) ([]int32, int32, int) {
	p, px := d.painter, d.px
	widths := make([]int32, len(res.columns))
	total := int32(0)
	stretch := 0
	for i, col := range res.columns {
		w := max(px(110), textWidth(dc, p.tableHead, col.label)+px(44))
		font := p.resultValueFont(col)
		for row := 0; row < min(res.rowCount(), resultPageSize); row++ {
			value, _, _ := strings.Cut(res.displayText(row, col.key), "\n")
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
	return widths, total, stretch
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

func resultFooterSummary(total int, truncated bool, maxRows int, reason ...string) (string, string) {
	if !truncated {
		return fmt.Sprintf("共 %s 行 · 已全部加载 · 虚拟滚动", commaInt(int64(total))), ""
	}
	shown := total
	if maxRows > 0 && total > maxRows {
		shown = maxRows
	}
	byteLimit := maxRows > 0 && total < maxRows
	if len(reason) > 0 && reason[0] != "" {
		low := strings.ToLower(reason[0])
		for _, kw := range []string{"字节", "byte", "内存上限", "内存/字节"} {
			if strings.Contains(low, strings.ToLower(kw)) {
				byteLimit = true
				break
			}
		}
	}
	if byteLimit {
		return fmt.Sprintf("已加载 %s 行（达到单次内存/字节上限）· 虚拟滚动", commaInt(int64(shown))), "按字节上限截断"
	}
	return fmt.Sprintf("已加载 %s 行（达到展示上限）· 虚拟滚动", commaInt(int64(shown))),
		fmt.Sprintf("达上限截断 · 上限 %s 行", commaInt(int64(shown)))
}

func (d *nativeWindow) paintPagination(dc uintptr, r wapi.RECT, page, pages, start, end, total int, truncated bool, maxRows int, reason ...string) {
	p, c, px := d.painter, d.painter.col(), d.px
	p.fillRect(dc, r, c.Panel)
	drawCrispHLine(p, dc, r.Left, r.Top, r.Right-r.Left, c.Border)
	first := start + 1
	if start == end {
		first = 0
	}
	_ = first
	summary, badge := resultFooterSummary(total, truncated, maxRows, reason...)
	rightW := int32(px(170))
	leftW := r.Right - r.Left - rightW - px(16)
	badgeW := int32(0)
	if badge != "" {
		badgeW = textWidth(dc, p.status, badge) + px(18)
	}
	summaryW := leftW - badgeW
	if badgeW > 0 {
		summaryW -= px(8)
	}
	if summaryW < px(80) {
		summaryW = max(px(40), leftW-px(8))
		badgeW = 0
	}
	p.textLeft(dc, box(r.Left+px(16), r.Top, summaryW, r.Bottom-r.Top), p.status, c.Muted, summary)
	if badgeW > 0 {
		br := box(r.Left+px(16)+summaryW+px(8), r.Top+(r.Bottom-r.Top-px(20))/2, badgeW, px(20))
		// 高对比度琥珀徽章：浅色=浅琥珀底+深棕字；暗色=深琥珀底+亮琥珀字。
		// 严禁前景/背景同色（那会得到"无字色块"）。
		amberBg, amberFg := themeLimitBadgeBg, themeLimitBadgeInk
		if d.app.theme.dark {
			amberBg, amberFg = themeLimitBadgeDarkBg, themeLimitBadgeDarkInk
		}
		aaFillRoundRect(dc, p, br, px(10), amberBg)
		aaStrokeRoundRect(dc, p, br, px(10), amberFg, 1)
		p.textCenter(dc, br, p.status, amberFg, badge)
		d.hits.addFocus(br, act("result-trunc-hint", "", 0), "请使用 TOP / LIMIT 或 WHERE 缩小范围")
	}
	// 右侧：只读保护 / 自动提交状态。
	rightLabel, rightColor := "只读保护：开启", c.Success
	if sess := d.app.currentSession(); sess != nil {
		policy := d.readOnlyPolicyForSession(sess)
		if policy == PolicyWritable && d.app.settings.ReadOnlyPolicy == ReadOnlyProtectionOff {
			rightLabel, rightColor = "应用只读保护：关闭", c.Warning
		} else if ast := d.app.assetFor(sess.assetID); ast != nil && !ast.readOnly && policy == PolicyWritable {
			if sess.autoCommit {
				rightLabel, rightColor = "自动提交：开启", c.Success
			} else {
				rightLabel, rightColor = "自动提交：关闭", c.Warning
			}
		}
	}
	p.textRight(dc, box(r.Right-px(170), r.Top, px(154), r.Bottom-r.Top), p.table, rightColor, rightLabel)
	if pages <= 1 {
		return
	}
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

// paintHistoryTable 绘制执行 / 审计历史表。
func (d *nativeWindow) paintHistoryTable(dc uintptr, r wapi.RECT, rows []historyEntry) {
	p, c, px := d.painter, d.painter.col(), d.px
	if len(rows) == 0 {
		drawEmptyState(dc, p, c, r, "暂无记录", "调整筛选条件后再试。")
		return
	}
	headerH := px(30)
	rowH := d.preferenceRowHeight(tableRowHeight)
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
	drawCrispHLine(p, dc, r.Left, header.Bottom-1, r.Right-r.Left, c.BorderStrong)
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
		drawCrispHLine(p, dc, r.Left, y+rowH-1, r.Right-r.Left, c.SoftBorder)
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
