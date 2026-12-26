package main

import (
	"strings"
)

type sshReflowSrcRow struct {
	cells   []termCell
	wrap    int
	isMain  bool
	mainRow int
}

type sshReflowOutRow struct {
	cells []termCell
	wrap  int
}

func sshTermHistoryWrapAt(sess *sshSession, i int) int {
	if sess == nil || i < 0 || i >= len(sess.scrollback) || len(sess.historyWrap) != len(sess.scrollback) {
		return 0
	}
	return sess.historyWrap[(sess.historyStart+i)%len(sess.historyWrap)]
}

func sshTermCellsText(cells []termCell) string {
	var b strings.Builder
	for _, c := range cells {
		if c.width == 0 {
			continue
		}
		b.WriteRune(c.ch)
	}
	return strings.TrimRight(b.String(), " ")
}

func sshTermUsedCols(cells []termCell) int {
	used := len(cells)
	for used > 0 {
		c := cells[used-1]
		if c.width == 0 {
			break // wide-character continuation belongs to its lead
		}
		if (c.ch == 0 || c.ch == ' ') && c.fg.kind == termColorDefault && c.bg.kind == termColorDefault && c.attr == 0 {
			used--
			continue
		}
		break
	}
	return used
}

func sshTermGlyphCount(cells []termCell, uptoCol int) int {
	n := 0
	uptoCol = min(uptoCol, len(cells))
	for i := 0; i < uptoCol; i++ {
		if cells[i].width > 0 {
			n++
		}
	}
	return n
}

func sshTermGridLastUsedRow(g *termGrid) int {
	if g == nil {
		return 0
	}
	last := max(0, min(g.curRow, g.rows-1))
	for r := g.rows - 1; r >= 0; r-- {
		if g.wrapCols[r] > 0 || strings.TrimSpace(g.rowText(r)) != "" {
			if r > last {
				last = r
			}
			break
		}
	}
	return last
}

func sshTermAppendReflowRow(dst []sshReflowOutRow, cells []termCell, wrap int, newCols int) []sshReflowOutRow {
	return append(dst, sshReflowOutRow{cells: cells, wrap: wrap})
}

// sshTermReflowSplit 按新列宽重新切分逻辑行，保留宽度、颜色、样式与宽字符。
// 返回的 newCursorCol 是给定 cursorOffset 在新物理行中的列；未命中时 -1。
func sshTermReflowSplit(logical []termCell, newCols int, cursorOffset int, sgr termSGR) (rows []sshReflowOutRow, cursorRow, cursorCol int) {
	cursorRow, cursorCol = -1, -1
	blank := func() []termCell {
		row := make([]termCell, newCols)
		for i := range row {
			row[i] = termBlankCell(sgr.fg, sgr.bg, sgr.attr)
		}
		return row
	}
	row := blank()
	col := 0
	glyphOffset := 0
	for i := 0; i < len(logical); {
		c := logical[i]
		if c.width == 0 {
			i++
			continue
		}
		w := int(c.width)
		if w < 1 {
			w = 1
		}
		if col+w > newCols {
			// 剩余列不足：整枚宽字符推到下一物理行。
			rows = sshTermAppendReflowRow(rows, row, col, newCols)
			row, col = blank(), 0
		}
		row[col] = c
		if w == 2 && col+1 < newCols {
			if i+1 < len(logical) && logical[i+1].width == 0 {
				row[col+1] = logical[i+1]
			} else {
				row[col+1] = termCell{ch: 0, width: 0, fg: c.fg, bg: c.bg, attr: c.attr}
			}
		}
		col += w
		if cursorOffset == glyphOffset {
			cursorRow, cursorCol = len(rows), col-w
		} else if cursorOffset == glyphOffset+1 {
			// cursor immediately after this glyph
			cursorRow, cursorCol = len(rows), col
		}
		glyphOffset++
		i++
		if w == 2 && i < len(logical) && logical[i].width == 0 {
			i++
		}
		if col >= newCols && i < len(logical) {
			rows = sshTermAppendReflowRow(rows, row, col, newCols)
			row, col = blank(), 0
		}
	}
	rows = sshTermAppendReflowRow(rows, row, 0, newCols)
	if cursorOffset == glyphOffset && cursorRow < 0 {
		cursorRow, cursorCol = len(rows)-1, col
	}
	return rows, cursorRow, cursorCol
}

func sshTermReflowMain(sess *sshSession, newCols, newRows int) {
	if sess == nil || sess.mainGrid == nil || newCols < 1 || newRows < 1 {
		return
	}
	main := sess.mainGrid
	if newCols == main.cols {
		sshTermGridResizeLegacy(sess, newCols, newRows)
		return
	}
	histLen := len(sess.scrollback)
	start := max(0, histLen-2000)
	for start > 0 && sshTermHistoryWrapAt(sess, start-1) > 0 {
		start--
	}
	var src []sshReflowSrcRow
	for i := start; i < histLen; i++ {
		cells := append([]termCell(nil), sess.historyCells(i)...)
		src = append(src, sshReflowSrcRow{cells: cells, wrap: sshTermHistoryWrapAt(sess, i), mainRow: -1})
	}
	last := sshTermGridLastUsedRow(main)
	for r := 0; r <= last && r < main.rows; r++ {
		cells := append([]termCell(nil), main.cells[r]...)
		src = append(src, sshReflowSrcRow{cells: cells, wrap: main.wrapCols[r], isMain: true, mainRow: r})
	}
	if len(src) == 0 {
		return
	}
	var out []sshReflowOutRow
	cursorOutRow, cursorOutCol := -1, -1
	for i := 0; i < len(src); {
		j := i + 1
		for j < len(src) && src[j-1].wrap > 0 {
			j++
		}
		group := src[i:j]
		var logical []termCell
		cursorOffset := -1
		for k, row := range group {
			used := row.wrap
			if used <= 0 || used > len(row.cells) {
				used = sshTermUsedCols(row.cells)
			}
			if used > len(row.cells) {
				used = len(row.cells)
			}
			if row.isMain && row.mainRow == main.curRow {
				before := 0
				for m := 0; m < k; m++ {
					uu := group[m].wrap
					if uu <= 0 || uu > len(group[m].cells) {
						uu = sshTermUsedCols(group[m].cells)
					}
					before += sshTermGlyphCount(group[m].cells, uu)
				}
				cursorOffset = before + sshTermGlyphCount(row.cells, min(main.curCol, used))
			}
			logical = append(logical, row.cells[:used]...)
		}
		rows, cr, cc := sshTermReflowSplit(logical, newCols, cursorOffset, sess.sgr)
		if cursorOffset >= 0 {
			cursorOutRow = len(out) + cr
			cursorOutCol = cc
		}
		out = append(out, rows...)
		i = j
	}
	if len(out) == 0 {
		return
	}
	overflow := max(0, len(out)-newRows)
	// Prefix before the reflow window is retained verbatim.
	prefix := make([]termHistoryLine, 0, start)
	prefixWrap := make([]int, 0, start)
	for i := 0; i < start; i++ {
		prefix = append(prefix, termHistoryLine{text: sess.historyLine(i), cells: append([]termCell(nil), sess.historyCells(i)...)})
		prefixWrap = append(prefixWrap, sshTermHistoryWrapAt(sess, i))
	}
	lim := sess.scrollbackMax
	if lim <= 0 {
		lim = sshTermScrollbackMax
	}
	for i := 0; i < overflow; i++ {
		prefix = append(prefix, termHistoryLine{text: sshTermCellsText(out[i].cells), cells: append([]termCell(nil), out[i].cells...)})
		prefixWrap = append(prefixWrap, out[i].wrap)
	}
	if len(prefix) > lim {
		cut := len(prefix) - lim
		prefix = prefix[cut:]
		prefixWrap = prefixWrap[cut:]
	}
	sess.scrollback = prefix
	sess.historyWrap = prefixWrap
	sess.historyStart = 0
	ng := termGridNew(newRows, newCols, sess.sgr)
	for r := 0; r < newRows; r++ {
		k := overflow + r
		if k >= 0 && k < len(out) {
			copy(ng.cells[r], out[k].cells)
			ng.wrapCols[r] = out[k].wrap
		}
	}
	ng.curRow = cursorOutRow - overflow
	ng.curCol = cursorOutCol
	if ng.curRow < 0 || ng.curRow >= newRows {
		ng.curRow = min(max(0, ng.curRow), newRows-1)
	}
	if ng.curCol < 0 {
		ng.curCol = 0
	}
	if ng.curCol >= newCols {
		ng.curCol = newCols - 1
	}
	sess.mainGrid = ng
	sess.grid = ng
	sess.curRow, sess.curCol = ng.curRow, ng.curCol
	sess.scrollBack = min(max(0, sess.scrollBack), len(sess.scrollback))
	sess.altGrid = nil
	sshTermSyncLines(sess)
}

// sshTermGridResizeLegacy 是原有按左上角裁剪的 resize（备用屏/同列高变沿用）。
func sshTermGridResizeLegacy(sess *sshSession, cols, rows int) {
	if sess == nil || sess.grid == nil || cols <= 0 || rows <= 0 {
		return
	}
	if main := sess.mainGrid; main != nil {
		for i := 0; i < main.curRow-rows+1; i++ {
			sshTermAppendHistoryCells(sess, main.cells[i], main.rowText(i), main.wrapCols[i])
		}
		if main != sess.grid {
			main.resize(rows, cols, sess.sgr)
		}
	}
	sess.grid.resize(rows, cols, sess.sgr)
	sess.curRow, sess.curCol = sess.grid.curRow, sess.grid.curCol
	sess.scrollBack = min(sess.scrollBack, len(sess.scrollback))
	sshTermSyncLines(sess)
}
