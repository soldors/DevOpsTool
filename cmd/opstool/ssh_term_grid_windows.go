package main

// ssh_term_grid_windows.go · 终端 2D 单元格网格、SGR 颜色/属性、滚动区、
// 备用屏幕与滚动历史。
//
// 网格是「真终端」的渲染真源：每格记录字符、显示宽度、前景/背景色与属性位；
// 覆写宽字符任意一半会清理另一半占位，避免半个中文残影。滚动历史只累积主屏。

import (
	"strconv"
	"strings"
)

// ---------- 颜色与属性 ----------

type termColorKind uint8

const (
	termColorDefault termColorKind = iota
	termColorIdx16                 // 16 色（0-15）
	termColorIdx256                // 256 色（0-255）
	termColorRGB                   // 24-bit
)

type termColor struct {
	kind    termColorKind
	idx     uint8
	r, g, b uint8
}

func termDefaultColor() termColor { return termColor{} }
func termIdx16(i int) termColor   { return termColor{kind: termColorIdx16, idx: uint8(i & 0x0f)} }
func termIdx256(i int) termColor  { return termColor{kind: termColorIdx256, idx: uint8(i)} }
func termRGB(r, g, b int) termColor {
	return termColor{kind: termColorRGB, r: uint8(r), g: uint8(g), b: uint8(b)}
}

type termAttr uint16

const (
	termAttrBold termAttr = 1 << iota
	termAttrDim
	termAttrItalic
	termAttrUnderline
	termAttrReverse
	termAttrHidden
	termAttrStrike
)

// termCell 是一个终端单元格（宽字符的续格 width=0）。
type termCell struct {
	ch    rune
	width uint8 // 0=宽字符续格，1=窄字符，2=宽字符
	fg    termColor
	bg    termColor
	attr  termAttr
}

func termBlankCell(fg termColor, bg termColor, attr termAttr) termCell {
	return termCell{ch: ' ', width: 1, fg: fg, bg: bg, attr: attr}
}

// ---------- 网格 ----------

type termGrid struct {
	rows, cols     int
	cells          [][]termCell
	curRow, curCol int
	top, bottom    int // 滚动区（0-based，含端点）
	wrapNext       bool
	wrapCols       []int // 非零表示自动折到下一行，记录有效显示列数
	saved          termGridCursor
	savedAttr      termSGR
	scrollTopAttr  termSGR
}

type termGridCursor struct {
	row, col int
	valid    bool
	attr     termSGR
}

// termSGR 是当前激活的图形属性（SGR 状态机）。
type termSGR struct {
	fg, bg termColor
	attr   termAttr
}

func termGridNew(rows, cols int, attr termSGR) *termGrid {
	if rows < 1 {
		rows = 1
	}
	if cols < 1 {
		cols = 1
	}
	g := &termGrid{rows: rows, cols: cols, top: 0, bottom: rows - 1}
	g.wrapCols = make([]int, rows)
	g.cells = make([][]termCell, rows)
	for r := range g.cells {
		row := make([]termCell, cols)
		for c := range row {
			row[c] = termBlankCell(attr.fg, attr.bg, attr.attr)
		}
		g.cells[r] = row
	}
	return g
}

// resize 调整网格尺寸（保留左上内容，新增格用 attr）。
func (g *termGrid) resize(rows, cols int, attr termSGR) {
	if rows < 1 || cols < 1 {
		return
	}
	if rows == g.rows && cols == g.cols {
		return
	}
	first := max(0, g.curRow-rows+1)
	cells := make([][]termCell, rows)
	for r := 0; r < rows; r++ {
		row := make([]termCell, cols)
		for c := 0; c < cols; c++ {
			if r+first < g.rows && c < g.cols {
				row[c] = g.cells[r+first][c]
			} else {
				row[c] = termBlankCell(attr.fg, attr.bg, attr.attr)
			}
		}
		cells[r] = row
	}
	wrap := make([]int, rows)
	copy(wrap, g.wrapCols[first:])
	for i, w := range wrap {
		if w > cols {
			wrap[i] = 0
		}
	}
	g.wrapCols = wrap
	g.cells, g.rows, g.cols = cells, rows, cols
	g.top, g.bottom = 0, rows-1
	g.curRow -= first
	g.curCol = min(g.curCol, cols-1)
	g.wrapNext = false
	if g.saved.valid {
		g.saved.row = min(max(0, g.saved.row-first), rows-1)
		g.saved.col = min(g.saved.col, cols-1)
	}
}

// clearAll 清空并回到原点（继承当前属性，BCE）。
func (g *termGrid) clearAll(attr termSGR) {
	for r := 0; r < g.rows; r++ {
		for c := 0; c < g.cols; c++ {
			g.cells[r][c] = termBlankCell(attr.fg, attr.bg, attr.attr)
		}
	}
	clear(g.wrapCols)
	g.curRow, g.curCol, g.wrapNext = 0, 0, false
}

// clearRow 用当前属性擦除一行区间 [c0,c1)。
func (g *termGrid) clearRow(row, c0, c1 int, attr termSGR) {
	if row < 0 || row >= g.rows {
		return
	}
	c0 = max(0, c0)
	c1 = min(g.cols, c1)
	if c1 >= g.wrapCols[row] {
		g.wrapCols[row] = 0
	}
	for c := c0; c < c1; c++ {
		g.cells[row][c] = termBlankCell(attr.fg, attr.bg, attr.attr)
	}
}

// putRune 在指定位置写入字符并处理宽字符占位（返回占用列数）。
func (g *termGrid) putRune(row, col int, r rune, w int, sgr termSGR) int {
	if row < 0 || row >= g.rows || col < 0 || col >= g.cols || w <= 0 {
		return 0
	}
	if col+w > g.cols {
		return 0
	}
	// 清理被覆盖的原宽字符的另一半。
	g.clearHalfAt(row, col)
	if w == 2 {
		g.clearHalfAt(row, col+1)
	}
	g.cells[row][col] = termCell{ch: r, width: uint8(w), fg: sgr.fg, bg: sgr.bg, attr: sgr.attr}
	if w == 2 {
		g.cells[row][col+1] = termCell{ch: 0, width: 0, fg: sgr.fg, bg: sgr.bg, attr: sgr.attr}
	}
	return col + w
}

// clearHalfAt 若该列是宽字符续格，则把前一个宽字符整体清成空白。
func (g *termGrid) clearHalfAt(row, col int) {
	if row < 0 || row >= g.rows || col < 0 || col >= g.cols {
		return
	}
	cell := g.cells[row][col]
	if cell.width == 0 && col > 0 {
		g.cells[row][col-1] = termBlankCell(cell.fg, cell.bg, cell.attr)
		g.cells[row][col] = termBlankCell(cell.fg, cell.bg, cell.attr)
	}
}

// scrollUp 在滚动区内向上滚动 n 行（行内容丢弃，底部补空白）。
func (g *termGrid) scrollUp(n int, attr termSGR) {
	if n <= 0 {
		return
	}
	top, bot := g.top, g.bottom
	if top < 0 {
		top = 0
	}
	if bot >= g.rows {
		bot = g.rows - 1
	}
	if top >= bot {
		return
	}
	if n > bot-top+1 {
		n = bot - top + 1
	}
	for i := 0; i < n; i++ {
		for r := top; r < bot; r++ {
			g.wrapCols[r] = g.wrapCols[r+1]
			g.cells[r] = g.cells[r+1]
		}
		row := make([]termCell, g.cols)
		for c := range row {
			row[c] = termBlankCell(attr.fg, attr.bg, attr.attr)
		}
		g.wrapCols[bot] = 0
		g.cells[bot] = row
	}
}

// scrollDown 在滚动区内向下滚动 n 行（顶部补空白）。
func (g *termGrid) scrollDown(n int, attr termSGR) {
	if n <= 0 {
		return
	}
	top, bot := g.top, g.bottom
	if top < 0 {
		top = 0
	}
	if bot >= g.rows {
		bot = g.rows - 1
	}
	if top >= bot {
		return
	}
	if n > bot-top+1 {
		n = bot - top + 1
	}
	for i := 0; i < n; i++ {
		for r := bot; r > top; r-- {
			g.wrapCols[r] = g.wrapCols[r-1]
			g.cells[r] = g.cells[r-1]
		}
		row := make([]termCell, g.cols)
		for c := range row {
			row[c] = termBlankCell(attr.fg, attr.bg, attr.attr)
		}
		g.wrapCols[top] = 0
		g.cells[top] = row
	}
}

// insertLines 在滚动区内从光标行起插入 n 空行。
func (g *termGrid) insertLines(n int, attr termSGR) {
	if n <= 0 || g.curRow < g.top || g.curRow > g.bottom {
		return
	}
	for i := 0; i < n; i++ {
		for r := g.bottom; r > g.curRow; r-- {
			g.wrapCols[r] = g.wrapCols[r-1]
			g.cells[r] = g.cells[r-1]
		}
		row := make([]termCell, g.cols)
		for c := range row {
			row[c] = termBlankCell(attr.fg, attr.bg, attr.attr)
		}
		g.wrapCols[g.curRow] = 0
		g.cells[g.curRow] = row
	}
	g.curCol = 0
}

// deleteLines 在滚动区内从光标行起删除 n 行，底部补空行。
func (g *termGrid) deleteLines(n int, attr termSGR) {
	if n <= 0 || g.curRow < g.top || g.curRow > g.bottom {
		return
	}
	for i := 0; i < n; i++ {
		for r := g.curRow; r < g.bottom; r++ {
			g.wrapCols[r] = g.wrapCols[r+1]
			g.cells[r] = g.cells[r+1]
		}
		row := make([]termCell, g.cols)
		for c := range row {
			row[c] = termBlankCell(attr.fg, attr.bg, attr.attr)
		}
		g.wrapCols[g.bottom] = 0
		g.cells[g.bottom] = row
	}
	g.curCol = 0
}

// insertChars 在光标行插入 n 个空白（右移，超出丢弃）。
func (g *termGrid) insertChars(n int, attr termSGR) {
	if n <= 0 || g.curRow < 0 || g.curRow >= g.rows {
		return
	}
	row := g.cells[g.curRow]
	for i := 0; i < n; i++ {
		for c := g.cols - 1; c > g.curCol; c-- {
			row[c] = row[c-1]
		}
		row[g.curCol] = termBlankCell(attr.fg, attr.bg, attr.attr)
	}
	g.wrapCols[g.curRow] = 0
	g.cells[g.curRow] = row
}

// deleteChars 在光标行删除 n 个字符（左移，右端补空白）。
func (g *termGrid) deleteChars(n int, attr termSGR) {
	if n <= 0 || g.curRow < 0 || g.curRow >= g.rows {
		return
	}
	row := g.cells[g.curRow]
	for i := 0; i < n; i++ {
		for c := g.curCol; c < g.cols-1; c++ {
			row[c] = row[c+1]
		}
		row[g.cols-1] = termBlankCell(attr.fg, attr.bg, attr.attr)
	}
	g.wrapCols[g.curRow] = 0
	g.cells[g.curRow] = row
}

// eraseChars 原地擦除 n 个字符（不移动）。
func (g *termGrid) eraseChars(n int, attr termSGR) {
	if n <= 0 {
		return
	}
	g.clearRow(g.curRow, g.curCol, g.curCol+n, attr)
}

// rowText 渲染一行文本（跳过宽字符续格，去掉尾部空白）。
func (g *termGrid) rowText(row int) string {
	if row < 0 || row >= g.rows {
		return ""
	}
	var b strings.Builder
	for _, cell := range g.cells[row] {
		if cell.width == 0 {
			continue
		}
		b.WriteRune(cell.ch)
	}
	return strings.TrimRight(b.String(), " ")
}

// snapshot 深拷贝网格（备用屏幕切换时保存主屏）。
func (g *termGrid) snapshot() *termGrid {
	cp := *g
	cp.wrapCols = append([]int(nil), g.wrapCols...)
	cp.cells = make([][]termCell, g.rows)
	for r := range g.cells {
		cp.cells[r] = append([]termCell(nil), g.cells[r]...)
	}
	return &cp
}

// ---------- SGR 解析 ----------

// termApplySGR 解析 `ESC[...m` 参数并更新当前属性。
func termApplySGR(cur termSGR, params string) termSGR {
	nums := termSGRParams(params)
	if len(nums) == 0 {
		return termSGR{}
	}
	for i := 0; i < len(nums); i++ {
		n := nums[i]
		switch {
		case n == 0:
			cur = termSGR{}
		case n == 1:
			cur.attr |= termAttrBold
		case n == 2:
			cur.attr |= termAttrDim
		case n == 3:
			cur.attr |= termAttrItalic
		case n == 4:
			cur.attr |= termAttrUnderline
		case n == 7:
			cur.attr |= termAttrReverse
		case n == 8:
			cur.attr |= termAttrHidden
		case n == 9:
			cur.attr |= termAttrStrike
		case n == 22:
			cur.attr &^= termAttrBold | termAttrDim
		case n == 23:
			cur.attr &^= termAttrItalic
		case n == 24:
			cur.attr &^= termAttrUnderline
		case n == 27:
			cur.attr &^= termAttrReverse
		case n == 28:
			cur.attr &^= termAttrHidden
		case n == 29:
			cur.attr &^= termAttrStrike
		case n >= 30 && n <= 37:
			cur.fg = termIdx16(n - 30)
		case n >= 90 && n <= 97:
			cur.fg = termIdx16(n - 90 + 8)
		case n == 39:
			cur.fg = termDefaultColor()
		case n >= 40 && n <= 47:
			cur.bg = termIdx16(n - 40)
		case n >= 100 && n <= 107:
			cur.bg = termIdx16(n - 100 + 8)
		case n == 49:
			cur.bg = termDefaultColor()
		case n == 38 || n == 48:
			// 38/48 扩展色：支持 `;5;n` 与 `;2;r;g;b`（以及冒号子参数形式）。
			if i+1 >= len(nums) {
				continue
			}
			switch nums[i+1] {
			case 5:
				if i+2 < len(nums) {
					col := termIdx256(nums[i+2])
					if n == 38 {
						cur.fg = col
					} else {
						cur.bg = col
					}
					i += 2
				}
			case 2:
				if i+4 < len(nums) {
					col := termRGB(nums[i+2], nums[i+3], nums[i+4])
					if n == 38 {
						cur.fg = col
					} else {
						cur.bg = col
					}
					i += 4
				}
			}
		}
	}
	return cur
}

// termSGRParams 解析 SGR 参数，兼容 `;` 与 `:` 两种分隔形式。
func termSGRParams(params string) []int {
	if strings.TrimSpace(params) == "" {
		return nil
	}
	params = strings.ReplaceAll(params, ":", ";")
	parts := strings.Split(params, ";")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			out = append(out, 0)
			continue
		}
		n, err := strconv.Atoi(p)
		if err != nil {
			continue
		}
		out = append(out, n)
	}
	return out
}
