package main

// ssh_term_vt_windows.go · 终端 VT 能力补全：宽字符列宽、光标寻址、清屏、行清。
//
// 目标是让 vim / htop 这类全屏程序的常见动作（定位光标、清屏、擦行、按显示列折行）
// 得到正确处理；不追求完整 VT100（滚动区、字符属性、鼠标上报等仍未实现）。

// sshTermRuneWidth 返回字符在终端中占用的显示列数（东亚宽字符 2 列，组合符 0 列）。
// 采用常用区间表实现，避免引入第三方依赖。
func sshTermRuneWidth(r rune) int {
	switch {
	case r == 0:
		return 0
	case r < 0x20 || r == 0x7f:
		return 0
	case r < 0x1100:
		return 1
	case r >= 0x1100 && r <= 0x115F: // Hangul Jamo 初声
		return 2
	case r == 0x2329 || r == 0x232A:
		return 2
	case r >= 0x2E80 && r <= 0xA4CF && r != 0x303F: // CJK 部首/假名/汉字
		return 2
	case r >= 0xAC00 && r <= 0xD7A3: // Hangul 音节
		return 2
	case r >= 0xF900 && r <= 0xFAFF: // CJK 兼容汉字
		return 2
	case r >= 0xFE10 && r <= 0xFE19: // 竖排标点
		return 2
	case r >= 0xFE30 && r <= 0xFE6F: // CJK 兼容形式
		return 2
	case r >= 0xFF00 && r <= 0xFF60: // 全角 ASCII
		return 2
	case r >= 0xFFE0 && r <= 0xFFE6:
		return 2
	case r >= 0x1F300 && r <= 0x1F64F: // Emoji
		return 2
	case r >= 0x1F900 && r <= 0x1F9FF:
		return 2
	case r >= 0x20000 && r <= 0x3FFFD: // CJK 扩展 B+
		return 2
	case r >= 0x0300 && r <= 0x036F: // 组合附加符
		return 0
	}
	return 1
}

// sshTermTextWidth 返回字符串的显示列数。
func sshTermTextWidth(s string) int {
	w := 0
	for _, r := range s {
		w += sshTermRuneWidth(r)
	}
	return w
}

// sshTermPutRune 在当前光标处写入一个字符并右移显示列。
// sshTermPutRuneV 按「显示列」写入：行仍以普通字符串存储（无占位符），
// 用累计列宽定位插入点，从而既保持列对齐又不破坏文本可读性。
func sshTermPutRuneV(sess *sshSession, r rune) {
	sshTermEnsureRow(sess, sess.curRow)
	row := []rune(sess.lines[sess.curRow].value)
	col := sess.curCol
	idx, w := 0, 0
	for idx < len(row) {
		rw := sshTermRuneWidth(row[idx])
		if w+rw > col {
			break
		}
		w += rw
		idx++
	}
	// 落在宽字符中间：把该字符整体清成空格，避免半字符错位。
	if idx < len(row) && w < col {
		row[idx] = ' '
		w++
		idx++
	}
	for w < col {
		if idx < len(row) {
			row[idx] = ' '
		} else {
			row = append(row, ' ')
		}
		idx++
		w++
	}
	if idx < len(row) {
		row[idx] = r
	} else {
		row = append(row, r)
	}
	sess.lines[sess.curRow].value = string(row)
	sess.curCol = col + max(1, sshTermRuneWidth(r))
}

// sshTermRenderRow 返回行文本（现在存储即为可显示字符串，保留该函数以兼容调用点）。
func sshTermRenderRow(row []rune) string { return string(row) }

// sshTermCSIParams 把 "12;34" 解析为整数列表（缺省按 def 填充）。
func sshTermCSIParams(params string, def int) []int {
	if params == "" {
		return []int{def}
	}
	var out []int
	cur := 0
	seen := false
	for _, ch := range params {
		if ch >= '0' && ch <= '9' {
			cur = cur*10 + int(ch-'0')
			seen = true
			continue
		}
		if ch == ';' {
			if !seen {
				cur = def
			}
			out = append(out, cur)
			cur, seen = 0, false
		}
	}
	if !seen {
		cur = def
	}
	out = append(out, cur)
	return out
}

// sshTermApplyCSIEx 处理光标寻址/清屏类 CSI（在 sshTermApplyCSI 之上扩展）。
// 返回 true 表示已消费。
func sshTermApplyCSIEx(sess *sshSession, params string, final byte) bool {
	if sess == nil {
		return false
	}
	if sess.grid != nil {
		sshTermVTDispatch(sess, params, final)
		return true
	}
	switch final {
	case 'H', 'f': // 光标定位 ESC[row;colH（1-based）
		p := sshTermCSIParams(params, 1)
		row, col := 1, 1
		if len(p) > 0 {
			row = max(1, p[0])
		}
		if len(p) > 1 {
			col = max(1, p[1])
		}
		sess.curRow = row - 1
		sess.curCol = col - 1
		sshTermEnsureRow(sess, sess.curRow)
		return true
	case 'J': // 清屏 ESC[nJ
		p := sshTermCSIParams(params, 0)
		switch p[0] {
		case 2, 3: // 全屏清除
			sess.lines = sess.lines[:0]
			sess.curRow, sess.curCol = 0, 0
			sshTermEnsureRow(sess, 0)
		case 0: // 光标到屏尾
			sshTermEnsureRow(sess, sess.curRow)
			row := []rune(sess.lines[sess.curRow].value)
			if len(row) > sess.curCol {
				row = row[:sess.curCol]
			}
			sess.lines[sess.curRow].value = string(row)
			sess.lines = sess.lines[:sess.curRow+1]
		case 1: // 屏首到光标
			for i := 0; i < sess.curRow && i < len(sess.lines); i++ {
				sess.lines[i].value = ""
			}
			sshTermEnsureRow(sess, sess.curRow)
			row := []rune(sess.lines[sess.curRow].value)
			for i := 0; i <= sess.curCol && i < len(row); i++ {
				row[i] = ' '
			}
			sess.lines[sess.curRow].value = string(row)
		}
		return true
	case 'K': // 擦行 ESC[nK（0/1/2）
		p := sshTermCSIParams(params, 0)
		sshTermEnsureRow(sess, sess.curRow)
		row := []rune(sess.lines[sess.curRow].value)
		switch p[0] {
		case 1:
			for i := 0; i <= sess.curCol && i < len(row); i++ {
				row[i] = ' '
			}
		case 2:
			row = nil
		default:
			if len(row) > sess.curCol {
				row = row[:sess.curCol]
			}
		}
		sess.lines[sess.curRow].value = string(row)
		return true
	case 'A':
		n := sshTermCSIParams(params, 1)[0]
		sess.curRow = max(0, sess.curRow-n)
		return true
	case 'B':
		n := sshTermCSIParams(params, 1)[0]
		sess.curRow += n
		sshTermEnsureRow(sess, sess.curRow)
		return true
	case 'C':
		n := sshTermCSIParams(params, 1)[0]
		sess.curCol += n
		return true
	case 'D':
		n := sshTermCSIParams(params, 1)[0]
		sess.curCol = max(0, sess.curCol-n)
		return true
	case 'G': // 绝对列
		n := sshTermCSIParams(params, 1)[0]
		sess.curCol = max(0, n-1)
		return true
	case 'd': // 绝对行
		n := sshTermCSIParams(params, 1)[0]
		sess.curRow = max(0, n-1)
		sshTermEnsureRow(sess, sess.curRow)
		return true
	case 'm', 'h', 'l', 'r', 's', 'u', 't': // 颜色/模式等：忽略（已由解析层吞掉）
		return true
	}
	return false
}

// ---------- 终端选区（鼠标拖选 → 复制） ----------

// sshTermSelPos 表示选区端点（行、显示列）。
type sshTermSelPos struct {
	row, col int
}

// sshTermSelection 是当前终端选区（anchor 为按下点，cursor 为拖动点）。
type sshTermSelection struct {
	active        bool
	anchor, caret sshTermSelPos
}

// normalized 返回按阅读顺序排列的起点/终点。
func (s sshTermSelection) normalized() (sshTermSelPos, sshTermSelPos) {
	a, b := s.anchor, s.caret
	if b.row < a.row || (b.row == a.row && b.col < a.col) {
		a, b = b, a
	}
	return a, b
}

// sshTermSelText 取出选区文本（逐行拼接，行尾换行）。
func sshTermSelText(sess *sshSession, sel sshTermSelection) string {
	if sess == nil || !sel.active {
		return ""
	}
	a, b := sel.normalized()
	if a.row == b.row && a.col == b.col {
		return ""
	}
	var out []byte
	for row := a.row; row <= b.row && row < len(sess.lines); row++ {
		if row < 0 {
			continue
		}
		line := sess.lines[row].value
		from, to := 0, sshTermTextWidth(line)
		if row == a.row {
			from = a.col
		}
		if row == b.row {
			to = b.col
		}
		out = append(out, []byte(sshTermSliceColumns(line, from, to))...)
		if row != b.row {
			out = append(out, '\n')
		}
	}
	return string(out)
}

// sshTermSliceColumns 按显示列切片（把宽字符视为占两列）。
func sshTermSliceColumns(line string, from, to int) string {
	if from < 0 {
		from = 0
	}
	if to <= from {
		return ""
	}
	var b []rune
	col := 0
	for _, r := range line {
		w := sshTermRuneWidth(r)
		if w == 0 {
			continue
		}
		start, end := col, col+w
		if end <= from {
			col = end
			continue
		}
		if start >= to {
			break
		}
		b = append(b, r)
		col = end
	}
	return string(b)
}
