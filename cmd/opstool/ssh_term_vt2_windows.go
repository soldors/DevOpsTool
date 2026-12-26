package main

// ssh_term_vt2_windows.go · 网格驱动：写入、滚动历史、备用屏幕、完整 CSI/ESC 处理。
//
// 主屏滚动出的整行进入 scrollback（上限 5000）；备用屏幕（?1049/?47/?1047）只保存
// 主屏快照，不累积历史，退出后主屏内容与光标完整还原。

import (
	"strconv"
	"strings"
)

const sshTermScrollbackMax = 5000

// termHistoryLine 保留滚动历史单元格样式（ANSI 16/256/TrueColor）与纯文本投影。
type termHistoryLine struct {
	cells []termCell
	text  string
}

// sshTermGridInit 初始化会话网格（按当前 PTY 行列）。
func sshTermGridInit(sess *sshSession) {
	if sess == nil {
		return
	}
	cols, rows := sess.cols, sess.rows
	if cols <= 0 {
		cols = 80
	}
	if rows <= 0 {
		rows = 24
	}
	sess.sgr = termSGR{}
	sess.grid = termGridNew(rows, cols, sess.sgr)
	sess.mainGrid = sess.grid
	sess.altGrid = nil
	clear(sess.scrollback)
	sess.scrollback = sess.scrollback[:0]
	sess.historyWrap = nil
	sess.historyStart = 0
	sess.scrollBack = 0
	sess.cursorVisible = true
}

// sshTermGridResize 调整网格尺寸并保留内容。
func sshTermGridResize(sess *sshSession, cols, rows int) {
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

// sshTermGridFeed 把文本写入网格（处理 CR/LF/BS/TAB、自动换行、滚动与历史）。
func sshTermGridFeed(sess *sshSession, text string) {
	if sess == nil || sess.grid == nil || text == "" {
		return
	}
	sshTermAdoptCursor(sess)
	g := sess.grid
	for _, r := range text {
		switch r {
		case '\n':
			g.wrapNext = false
			sshTermGridLineFeed(sess)
		case '\r':
			g.wrapNext = false
			g.curCol = 0
		case '\b':
			g.wrapNext = false
			if g.curCol > 0 {
				g.curCol--
			}
		case '\t':
			next := ((g.curCol / 8) + 1) * 8
			for g.curCol < next && g.curCol < g.cols {
				sshTermGridPut(sess, ' ')
			}
		default:
			if r < 0x20 || r == 0x7f {
				continue
			}
			sshTermGridPut(sess, r)
		}
	}
	sess.curRow, sess.curCol = g.curRow, g.curCol
	sshTermSyncLines(sess)
}

// sshTermGridPut 写入一个字符（含自动换行）。
func sshTermGridPut(sess *sshSession, r rune) {
	g := sess.grid
	w := max(1, sshTermRuneWidth(r))
	if g.wrapNext {
		g.wrapCols[g.curRow] = g.cols
		g.curCol = 0
		g.wrapNext = false
		sshTermGridLineFeed(sess)
	}
	if g.curCol+w > g.cols {
		g.wrapCols[g.curRow] = g.curCol
		g.curCol = 0
		sshTermGridLineFeed(sess)
	}
	next := g.putRune(g.curRow, g.curCol, r, w, sess.sgr)
	if next <= 0 {
		return
	}
	g.curCol = next
	if g.curCol >= g.cols {
		g.curCol = g.cols - 1
		g.wrapNext = true
	}
}

// sshTermGridLineFeed 换行；在滚动区底部时触发滚动并把整行推入历史。
func sshTermGridLineFeed(sess *sshSession) {
	g := sess.grid
	g.wrapNext = false
	if g.curRow == g.bottom && g.bottom == g.rows-1 {
		sshTermCaptureScrollLine(sess, 0)
	}
	if g.curRow == g.bottom {
		g.scrollUp(1, sess.sgr)
	} else if g.curRow < g.rows-1 {
		g.curRow++
	}
	g.curCol = 0
}

// sshTermCaptureScrollLine 把滚动区顶行推入历史（仅主屏）。
func sshTermCaptureScrollLine(sess *sshSession, row int) {
	if sess == nil || sess.grid == nil || sess.grid != sess.mainGrid {
		return
	}
	sshTermAppendHistoryCells(sess, sess.grid.cells[row], sess.grid.rowText(row), sess.grid.wrapCols[row])
}

func sshTermAppendHistory(sess *sshSession, text string) {
	cells := make([]termCell, 0, len([]rune(text)))
	for _, r := range text {
		cells = append(cells, termCell{ch: r, width: 1,
			fg: termColor{kind: termColorDefault}, bg: termColor{kind: termColorDefault}})
	}
	sshTermAppendHistoryCells(sess, cells, text)
}

// sshTermAppendHistoryCells 入队时裁剪行尾默认属性空格，控制滚动历史内存。
func sshTermAppendHistoryCells(sess *sshSession, cells []termCell, text string, widths ...int) {
	if strings.TrimSpace(text) == "" && len(sess.scrollback) == 0 {
		return
	}
	wrap := 0
	if len(widths) > 0 {
		wrap = widths[0]
	}
	trim := len(cells)
	for trim > 0 {
		c := cells[trim-1]
		if c.width == 0 {
			trim--
			continue
		}
		if c.ch == 0 || c.ch == ' ' {
			if c.fg.kind == termColorDefault && c.bg.kind == termColorDefault && c.attr == 0 {
				trim--
				continue
			}
		}
		break
	}
	line := termHistoryLine{text: text, cells: append([]termCell(nil), cells[:trim]...)}
	limit := sess.scrollbackMax
	if limit <= 0 {
		limit = sshTermScrollbackMax
	}
	if len(sess.scrollback) < limit {
		sess.historyWrap = append(sess.historyWrap, wrap)
		sess.scrollback = append(sess.scrollback, line)
		sess.historyStart = 0
		return
	}
	sess.historyWrap[sess.historyStart] = wrap
	sess.scrollback[sess.historyStart] = line
	sess.historyStart = (sess.historyStart + 1) % len(sess.scrollback)
}

func (sess *sshSession) historyLine(i int) string {
	return sess.scrollback[(sess.historyStart+i)%len(sess.scrollback)].text
}

func (sess *sshSession) historyCells(i int) []termCell {
	return sess.scrollback[(sess.historyStart+i)%len(sess.scrollback)].cells
}

// sshTermVTDispatch 处理 CSI 序列（含私有模式）。
func sshTermVTDispatch(sess *sshSession, params string, final byte) {
	if sess == nil || sess.grid == nil {
		return
	}
	sshTermAdoptCursor(sess)
	g := sess.grid
	if strings.HasPrefix(params, "?") {
		sshTermPrivateMode(sess, strings.TrimPrefix(params, "?"), final)
		return
	}
	nums := sshTermCSIParams(params, 1)
	first := nums[0]
	switch final {
	case 'm':
		sess.sgr = termApplySGR(sess.sgr, params)
	case 'H', 'f':
		row, col := 1, 1
		if len(nums) > 0 {
			row = max(1, nums[0])
		}
		if len(nums) > 1 {
			col = max(1, nums[1])
		}
		g.curRow = min(row-1, g.rows-1)
		g.curCol = min(col-1, g.cols-1)
		g.wrapNext = false
	case 'G':
		g.curCol = min(max(0, first-1), g.cols-1)
		g.wrapNext = false
	case 'd':
		g.curRow = min(max(0, first-1), g.rows-1)
		g.wrapNext = false
	case 'A':
		g.curRow = max(g.top, g.curRow-max(1, first))
		g.wrapNext = false
	case 'B':
		g.curRow = min(g.bottom, g.curRow+max(1, first))
		g.wrapNext = false
	case 'C':
		g.curCol = min(g.cols-1, g.curCol+max(1, first))
		g.wrapNext = false
	case 'D':
		g.curCol = max(0, g.curCol-max(1, first))
		g.wrapNext = false
	case 'J':
		sshTermEraseDisplay(sess, sshTermCSIParams(params, 0)[0])
	case 'K':
		sshTermEraseLine(sess, sshTermCSIParams(params, 0)[0])
	case 'L':
		g.insertLines(max(1, first), sess.sgr)
	case 'M':
		g.deleteLines(max(1, first), sess.sgr)
	case '@':
		g.insertChars(max(1, first), sess.sgr)
	case 'P':
		g.deleteChars(max(1, first), sess.sgr)
	case 'X':
		g.eraseChars(max(1, first), sess.sgr)
	case 'S':
		g.scrollUp(max(1, first), sess.sgr)
	case 'T':
		g.scrollDown(max(1, first), sess.sgr)
	case 'r': // DECSTBM
		top, bot := 1, g.rows
		if len(nums) > 0 && nums[0] > 0 {
			top = nums[0]
		}
		if len(nums) > 1 && nums[1] > 0 {
			bot = nums[1]
		}
		if top < 1 {
			top = 1
		}
		if bot > g.rows {
			bot = g.rows
		}
		if bot-top >= 1 {
			g.top, g.bottom = top-1, bot-1
			g.curRow, g.curCol = 0, 0
			g.wrapNext = false
		}
	case 's': // 保存光标
		g.saved = termGridCursor{row: g.curRow, col: g.curCol, valid: true, attr: sess.sgr}
	case 'u': // 恢复光标
		if g.saved.valid {
			g.curRow = min(g.saved.row, g.rows-1)
			g.curCol = min(g.saved.col, g.cols-1)
			sess.sgr = g.saved.attr
		}
	case 'h', 'l', 'n', 'c', 't', 'q': // 其它：忽略
	}
	sess.curRow, sess.curCol = g.curRow, g.curCol
	sshTermSyncLines(sess)
}

// sshTermEraseDisplay 处理 ESC[nJ（BCE：用当前背景色填充）。
func sshTermEraseDisplay(sess *sshSession, n int) {
	g := sess.grid
	switch n {
	case 2, 3:
		g.clearAll(sess.sgr)
	case 0:
		g.clearRow(g.curRow, g.curCol, g.cols, sess.sgr)
		for r := g.curRow + 1; r < g.rows; r++ {
			g.clearRow(r, 0, g.cols, sess.sgr)
		}
	case 1:
		for r := 0; r < g.curRow; r++ {
			g.clearRow(r, 0, g.cols, sess.sgr)
		}
		g.clearRow(g.curRow, 0, g.curCol+1, sess.sgr)
	}
}

// sshTermEraseLine 处理 ESC[nK（BCE）。
func sshTermEraseLine(sess *sshSession, n int) {
	g := sess.grid
	switch n {
	case 1:
		g.clearRow(g.curRow, 0, g.curCol+1, sess.sgr)
	case 2:
		g.clearRow(g.curRow, 0, g.cols, sess.sgr)
	default:
		g.clearRow(g.curRow, g.curCol, g.cols, sess.sgr)
	}
}

// sshTermESCDispatch 处理 ESC <单字节>（ESC D/M/E/7/8）。
func sshTermESCDispatch(sess *sshSession, ch byte) {
	if sess == nil || sess.grid == nil {
		return
	}
	g := sess.grid
	switch ch {
	case 'D': // Index：下移，必要时滚动
		if g.curRow == g.bottom {
			sshTermCaptureScrollLine(sess, 0)
			g.scrollUp(1, sess.sgr)
		} else if g.curRow < g.rows-1 {
			g.curRow++
		}
	case 'M': // Reverse Index：上移，必要时向下滚动
		if g.curRow == g.top {
			g.scrollDown(1, sess.sgr)
		} else if g.curRow > 0 {
			g.curRow--
		}
	case 'E': // Next Line
		g.curCol = 0
		if g.curRow == g.bottom {
			sshTermCaptureScrollLine(sess, 0)
			g.scrollUp(1, sess.sgr)
		} else if g.curRow < g.rows-1 {
			g.curRow++
		}
	case '7':
		g.saved = termGridCursor{row: g.curRow, col: g.curCol, valid: true, attr: sess.sgr}
	case '8':
		if g.saved.valid {
			g.curRow = min(g.saved.row, g.rows-1)
			g.curCol = min(g.saved.col, g.cols-1)
			sess.sgr = g.saved.attr
		}
	}
	sess.curRow, sess.curCol = g.curRow, g.curCol
	sshTermSyncLines(sess)
}

// sshTermPrivateMode 处理私有模式（?1049/?47/?1047 备用屏幕、?25 光标、鼠标上报）。
func sshTermPrivateMode(sess *sshSession, params string, final byte) {
	if sess == nil || sess.grid == nil || (final != 'h' && final != 'l') {
		return
	}
	set := final == 'h'
	for _, p := range strings.Split(params, ";") {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			continue
		}
		switch n {
		case 1049, 47, 1047:
			if set {
				sshTermEnterAltScreen(sess)
			} else {
				sshTermLeaveAltScreen(sess)
			}
		case 25:
			sess.cursorVisible = set
		case 1000:
			sess.mouseClick = set
		case 1002:
			sess.mouseDrag = set
		case 1006:
			sess.mouseSGR = set
		case 2004:
			// Bracketed Paste：记录远端开关状态，供粘贴管线包裹 200~/201~。
			sess.bracketedPaste = set
		}
	}
	sshTermSyncLines(sess)
}

// sshTermEnterAltScreen 保存主屏并切到清空的备用屏。
func sshTermEnterAltScreen(sess *sshSession) {
	if sess == nil || sess.grid == nil || sess.grid != sess.mainGrid || sess.altGrid != nil {
		return
	}
	sess.mainGrid = sess.grid.snapshot()
	alt := termGridNew(sess.grid.rows, sess.grid.cols, sess.sgr)
	alt.top, alt.bottom = 0, alt.rows-1
	sess.altGrid = alt
	sess.grid = alt
	sess.scrollBack = 0
	sshTermSyncLines(sess)
}

// sshTermLeaveAltScreen 销毁备用屏并完整恢复主屏（内容、光标、滚动区）。
func sshTermLeaveAltScreen(sess *sshSession) {
	if sess == nil || sess.grid == nil || sess.altGrid == nil {
		return
	}
	sess.grid = sess.mainGrid
	sess.altGrid = nil
	sess.curRow, sess.curCol = sess.grid.curRow, sess.grid.curCol
	sshTermSyncLines(sess)
}

// sshTermSyncLines 把网格（含历史尾部）投影为 sess.lines，供既有文本断言与输入栏使用。
func sshTermSyncLines(sess *sshSession) {
	if sess == nil || sess.grid == nil {
		return
	}
	n := len(sess.scrollback) + sess.grid.rows
	out := sess.lines[:0]
	if cap(out) < n {
		out = make([]sshLine, 0, min(sshTermScrollbackMax+sess.grid.rows, n+n/2))
	} else if len(sess.lines) > n {
		clear(sess.lines[n:])
	}
	for i := range sess.scrollback {
		text := sess.historyLine(i)
		out = append(out, sshLine{text, ""})
	}
	for r := 0; r < sess.grid.rows; r++ {
		out = append(out, sshLine{sess.grid.rowText(r), ""})
	}
	if len(out) > sshTermScrollbackMax+sess.grid.rows {
		out = out[len(out)-(sshTermScrollbackMax+sess.grid.rows):]
	}
	sess.lines = out
}

func sshTermViewStart(sess *sshSession, visibleRows int) int {
	total := len(sess.scrollback) + sess.grid.rows
	return max(0, total-visibleRows-max(0, sess.scrollBack))
}

// sshTermViewRows 返回考虑滚动偏移后的可视行（网格行，可能含历史）。
func sshTermViewRows(sess *sshSession, visibleRows int) ([]termCellRow, int) {
	if sess == nil || sess.grid == nil {
		return nil, 0
	}
	g := sess.grid
	start := sshTermViewStart(sess, visibleRows)
	rows := make([]termCellRow, 0, visibleRows)
	for i := 0; i < visibleRows; i++ {
		abs := start + i
		if abs < len(sess.scrollback) {
			rows = append(rows, termCellRow{text: sess.historyLine(abs), cells: sess.historyCells(abs), history: true, abs: abs})
			continue
		}
		gr := abs - len(sess.scrollback)
		if gr < 0 || gr >= g.rows {
			rows = append(rows, termCellRow{})
			continue
		}
		rows = append(rows, termCellRow{cells: g.cells[gr], row: gr, abs: abs})
	}
	return rows, start
}

// termCellRow 是可视行：历史行为纯文本，网格行为带颜色单元格。
type termCellRow struct {
	text    string
	cells   []termCell
	row     int
	history bool
	abs     int // 逻辑绝对行号（历史行 0 起；备用屏时仅 grid 行）
}

// sshTermAdoptCursor 兼容旧调用：外部直接写 sess.curRow/curCol 时采纳到网格。
func sshTermAdoptCursor(sess *sshSession) {
	if sess == nil || sess.grid == nil {
		return
	}
	g := sess.grid
	if sess.curRow != g.curRow || sess.curCol != g.curCol {
		g.curRow = min(max(0, sess.curRow), g.rows-1)
		g.curCol = min(max(0, sess.curCol), g.cols-1)
	}
}
