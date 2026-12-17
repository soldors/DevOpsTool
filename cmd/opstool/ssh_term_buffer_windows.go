package main

// ssh_term_buffer_windows.go · 终端行缓冲区（按光标原地写入）+ 按键 → PTY 字节映射。
//
// 旧实现把每个网络 chunk 直接 append 成新行：`root@host:~# ` 与 `ls` 分两包到达时
// 会各自成行（回显错行），且不支持 \r / \b / ESC[K 等原地语义。
// 这里以「行 × 列」光标模型写入既有 lines 切片，保持下游绘制/滚动兼容。

import (
	"strings"
	"unicode/utf8"
)

// sshTermFeedVT 把远端输出按原始顺序写入终端。
func sshTermFeedVT(sess *sshSession, output string) {
	if sess == nil {
		return
	}
	sess.termParser.onOSC = func(payload string) {
		if p := parseOSC7Path(payload); p != "" {
			sess.termCWD = p
		}
	}
	sess.termParser.feedVT(output, func(text string) {
		sshTermFeed(sess, text)
	}, func(params string, final byte) {
		sshTermApplyCSI(sess, params, final)
	}, func(ch byte) {
		sshTermESCDispatch(sess, ch)
	})
}

// sshTermFeed 把一段已洗净的终端文本按光标语义写入会话行缓冲。
func sshTermFeed(sess *sshSession, text string) {
	if sess == nil || text == "" {
		return
	}
	// 有网格时以网格为真源（颜色/宽字符/滚动区/备用屏），并同步文本投影。
	if sess.grid != nil {
		// 兼容：外部直接写 sess.curRow/curCol 时先把光标同步进网格。
		if sess.curRow != sess.grid.curRow || sess.curCol != sess.grid.curCol {
			sess.grid.curRow = min(max(0, sess.curRow), sess.grid.rows-1)
			sess.grid.curCol = min(max(0, sess.curCol), sess.grid.cols-1)
		}
		sshTermGridFeed(sess, text)
		return
	}
	for _, r := range text {
		switch r {
		case '\n':
			sess.curRow++
			sess.curCol = 0
			sshTermEnsureRow(sess, sess.curRow)
		case '\r':
			sess.curCol = 0
		case '\b':
			if sess.curCol > 0 {
				sess.curCol--
			}
		default:
			if r < 0x20 || r == 0x7f {
				continue
			}
			sshTermPutRuneV(sess, r)
		}
	}
}

// sshTermEnsureRow 保证第 row 行存在。
func sshTermEnsureRow(sess *sshSession, row int) {
	if row < 0 {
		return
	}
	for len(sess.lines) <= row {
		sess.lines = append(sess.lines, sshLine{"", ""})
	}
}

// sshTermPutRune 在当前光标处写入一个字符并右移光标。
func sshTermPutRune(sess *sshSession, r rune) {
	sshTermEnsureRow(sess, sess.curRow)
	row := []rune(sess.lines[sess.curRow].value)
	for len(row) < sess.curCol {
		row = append(row, ' ')
	}
	if sess.curCol < len(row) {
		row[sess.curCol] = r
	} else {
		row = append(row, r)
	}
	sess.lines[sess.curRow].value = string(row)
	sess.curCol++
}

// sshTermApplyCSI 处理少量「原地生效」的 CSI（清行/移动光标）。
// 返回 true 表示已消费（其余 CSI 已在解析阶段被吞掉）。
func sshTermApplyCSI(sess *sshSession, params string, final byte) {
	if sess == nil {
		return
	}
	if sess.grid != nil {
		sshTermVTDispatch(sess, params, final)
		return
	}
	if sshTermApplyCSIEx(sess, params, final) {
		return
	}
	switch final {
	case 'K': // ESC[nK 清行
		sshTermEnsureRow(sess, sess.curRow)
		row := []rune(sess.lines[sess.curRow].value)
		if len(row) > sess.curCol {
			row = row[:sess.curCol]
		}
		switch params {
		case "", "0":
			// 光标到行尾
		case "2":
			row = nil
		}
		sess.lines[sess.curRow].value = string(row)
	case 'A': // 上移
		if sess.curRow > 0 {
			sess.curRow--
		}
	case 'B': // 下移
		sess.curRow++
		sshTermEnsureRow(sess, sess.curRow)
	case 'C': // 右移
		sess.curCol++
	case 'D': // 左移
		if sess.curCol > 0 {
			sess.curCol--
		}
	}
}

// sshTermAppendSystemLine 追加一条系统提示行（不影响回显光标语义）。
func sshTermAppendSystemLine(sess *sshSession, text, tone string) {
	if sess == nil {
		return
	}
	if sess.curRow < 0 || sess.curRow >= len(sess.lines) {
		sess.lines = append(sess.lines, sshLine{text, tone})
		sess.curRow = len(sess.lines) - 1
		sess.curCol = utf8.RuneCountInString(text)
		return
	}
	// 当前行已有内容时另起一行，避免踩踏提示符。
	if sess.curCol > 0 {
		sess.lines = append(sess.lines, sshLine{text, tone})
		sess.curRow = len(sess.lines) - 1
		sess.curCol = utf8.RuneCountInString(text)
		return
	}
	sess.lines[sess.curRow] = sshLine{text, tone}
	sess.curCol = utf8.RuneCountInString(text)
}

// ---------- 按键 → PTY 字节 ----------

// sshTermKeyBytes 把虚拟键映射为发往远端 PTY 的字节；ok=false 表示不处理。
// 方向键/Home/End/Delete 使用标准 xterm 序列，保证远端历史与行内编辑可用。
func sshTermKeyBytes(vk uintptr, ctrl, shift, alt bool) ([]byte, bool) {
	if ctrl && shift && vk == 'V' { // Ctrl+Shift+V 由上层走粘贴
		return nil, false
	}
	if ctrl && !alt {
		if vk >= 'A' && vk <= 'Z' {
			return []byte{byte(vk - 'A' + 1)}, true
		}
		switch vk {
		case vkLeft:
			return []byte("\x1b[1;5D"), true
		case vkRight:
			return []byte("\x1b[1;5C"), true
		}
	}
	switch vk {
	case vkReturn:
		return []byte{'\r'}, true
	case vkBack:
		return []byte{0x7f}, true
	case vkTabKey:
		if shift {
			return []byte("\x1b[Z"), true
		}
		return []byte{'\t'}, true
	case vkEscape:
		return []byte{0x1b}, true
	case vkUp:
		return []byte{0x1b, '[', 'A'}, true
	case vkDown:
		return []byte{0x1b, '[', 'B'}, true
	case vkRight:
		return []byte{0x1b, '[', 'C'}, true
	case vkLeft:
		return []byte{0x1b, '[', 'D'}, true
	case vkHome:
		return []byte{0x1b, '[', 'H'}, true
	case vkEnd:
		return []byte{0x1b, '[', 'F'}, true
	case vkInsert:
		return []byte("\x1b[2~"), true
	case vkDelete:
		return []byte("\x1b[3~"), true
	case vkPageUp:
		return []byte("\x1b[5~"), true
	case vkPageDown:
		return []byte("\x1b[6~"), true
	}
	return nil, false
}

// sshTermPrintableBytes 把输入字符（含中文）编码为 UTF-8 字节。
func sshTermPrintableBytes(r rune) []byte {
	if r < 0x20 || r == 0x7f {
		return nil
	}
	var buf [4]byte
	n := utf8.EncodeRune(buf[:], r)
	return buf[:n]
}

// sshTermRowText 返回某行文本（越界返回空串）。
func sshTermRowText(sess *sshSession, row int) string {
	if sess == nil {
		return ""
	}
	if sess.grid != nil {
		return sess.grid.rowText(row)
	}
	if row < 0 || row >= len(sess.lines) {
		return ""
	}
	return sshTermRenderRow([]rune(sess.lines[row].value))
}

// sshTermTailText 返回最后一行以 prefix 开头的完整文本（供测试断言回显连贯性）。
func sshTermLastLine(sess *sshSession) string {
	if sess == nil {
		return ""
	}
	if sess.grid != nil {
		return sess.grid.rowText(sess.grid.curRow)
	}
	if len(sess.lines) == 0 {
		return ""
	}
	return sshTermRenderRow([]rune(sess.lines[len(sess.lines)-1].value))
}

// sshTermSoftWrap 把一行按可视列数切成多段（不添加省略号，保证内容完整）。
func sshTermSoftWrap(text string, cols int) []string {
	if cols <= 0 {
		return []string{text}
	}
	if sshTermTextWidth(text) <= cols {
		return []string{text}
	}
	var out []string
	var cur []rune
	width := 0
	for _, r := range text {
		w := sshTermRuneWidth(r)
		if width > 0 && width+w > cols {
			out = append(out, string(cur))
			cur, width = nil, 0
		}
		cur = append(cur, r)
		width += w
	}
	if len(cur) > 0 {
		out = append(out, string(cur))
	}
	return out
}

var _ = strings.TrimSpace
