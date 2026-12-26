package main

import (
	"golang.org/x/sys/windows"
	"strings"
	"time"
	"unicode"
)

var sshDoubleClickTime = windows.NewLazySystemDLL("user32.dll").NewProc("GetDoubleClickTime")

func sshTermWordBounds(line string, col int) (int, int) {
	if col < 0 {
		return 0, 0
	}
	start, pos, prev := 0, 0, 0
	for _, r := range line {
		w := sshTermRuneWidth(r)
		if w == 0 {
			continue
		}
		class := 0
		switch {
		case unicode.IsSpace(r):
			class = 1
		case unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_-./:@", r):
			class = 2
		}
		if class == 0 || class != prev {
			if pos > col {
				return start, pos
			}
			start, prev = pos, class
		}
		pos += w
	}
	if col >= pos {
		return pos, pos
	}
	return start, pos
}

func sshTermLineBounds(line string) (int, int) {
	return 0, sshTermTextWidth(strings.TrimRightFunc(line, unicode.IsSpace))
}

func (d *nativeWindow) sshTermDoubleClick(x, y int32) bool {
	h, ok := d.hits.at(x, y)
	if !ok || h.action.kind != "ssh-term-focus" {
		return false
	}
	d.sshFocusTerminalPaneByHit(h.action.n)
	sess := d.sshFocusedPaneSession()
	if sess == nil || sess.status != sshConnected {
		return false
	}
	if d.sshTermMouseEnabled() && !shiftDown() {
		return d.sshTermMouseBegin(x, y, false, 0)
	}
	row, col, ok := d.sshTermCellAt(x, y, sess)
	if !ok || !d.sshTermFocusViewport(sess) {
		return false
	}
	a, b := sshTermWordBounds(sess.lines[row].value, col)
	d.sshSelectRange(row, a, b)
	sess.lastDblClickAt, sess.lastDblClickRow = time.Now(), row
	return true
}

func (d *nativeWindow) sshSelectRange(row, a, b int) {
	d.sshTermSelEnd()
	d.app.ssh.termSel = sshTermSelection{active: true, anchor: sshTermSelPos{row: row, col: a}, caret: sshTermSelPos{row: row, col: b}}
	d.invalidate()
}

// ssh_term_select_windows.go · 终端鼠标选区与复制/粘贴。
//
// 在终端正文区按下即开始选区（并顺带把焦点切到终端直连），拖动扩展，
// 抬起结束；Ctrl+C 有选区时复制文本、无选区时发 SIGINT；右键有选区复制、无选区粘贴。

// sshTermMetrics 由绘制阶段写入：把像素坐标映射到 (行, 显示列) 所需几何。
type sshTermMetrics struct {
	textX, textY int32
	charW, lineH int32
	cols, rows   int
	start        int // 首条可视软换行在 vis 列表中的下标
}

// sshTermCellAt 把客户区坐标映射为缓冲行列（行号为 sess.lines 下标）。
func (d *nativeWindow) sshTermCellAt(x, y int32, sess *sshSession) (row, col int, ok bool) {
	return d.sshTermCoordinates(x, y, sess, false)
}

// Mouse reports use viewport coordinates, while selections index the entire scrollback.
func (d *nativeWindow) sshTermCoordinates(x, y int32, sess *sshSession, viewport bool) (row, col int, ok bool) {
	if sess == nil {
		return 0, 0, false
	}
	s := &d.app.ssh
	m := s.termMetrics
	if s.splitActive() {
		pane := s.splitPaneIndexOfSession(sess.id)
		if pane < 0 {
			pane = d.sshSplitPaneAt(x, y)
		}
		if pane >= 0 && pane < len(s.splitMetrics) {
			m = s.splitMetrics[pane]
		}
	}
	if m.charW <= 0 || m.lineH <= 0 || m.cols <= 0 {
		return 0, 0, false
	}
	if m.textY <= y && y < m.textY+int32(m.rows)*m.lineH {
		visRow := int((y - m.textY) / m.lineH)
		col = int((x - m.textX) / m.charW)
		if col < 0 {
			col = 0
		}
		if col > m.cols {
			col = m.cols
		}
		if viewport {
			return visRow, min(col, m.cols-1), true
		}
		if sess.grid != nil {
			row = m.start + visRow
			return row, col, row < len(sess.lines)
		}
		index := m.start + visRow
		for i, line := range sess.lines {
			offset := 0
			for _, part := range sshTermSoftWrap(line.value, m.cols) {
				if index == 0 {
					return i, offset + col, true
				}
				index--
				offset += sshTermTextWidth(part)
			}
		}
	}
	return 0, 0, false
}

// sshTermSelBegin 终端正文按下：开始选区并聚焦终端。
func (d *nativeWindow) sshTermSelBegin(x, y int32) bool {
	s := &d.app.ssh
	if s.splitActive() {
		if pane := d.sshSplitPaneAt(x, y); pane >= 0 && pane != s.splitFocusSafe() {
			d.sshFocusPane(pane)
		}
	}
	sess := d.sshFocusedPaneSession()
	if sess == nil || sess.status != sshConnected {
		return false
	}
	row, col, ok := d.sshTermCellAt(x, y, sess)
	if !ok {
		return false
	}
	d.sshTermFocusViewport(sess)
	if last := sess.lastDblClickAt; !last.IsZero() {
		sess.lastDblClickAt = time.Time{}
		ms, _, _ := sshDoubleClickTime.Call()
		if row == sess.lastDblClickRow && time.Since(last) <= time.Duration(ms)*time.Millisecond {
			a, b := sshTermLineBounds(sess.lines[row].value)
			d.sshSelectRange(row, a, b)
			return true
		}
	}
	pos := sshTermSelPos{row: row, col: col}
	d.app.ssh.termSel = sshTermSelection{active: true, anchor: pos, caret: pos}
	d.app.ssh.selDragging = true
	procSetCapture.Call(d.hwnd)
	d.invalidate()
	return true
}

// sshTermSelDrag 拖动扩展选区。
func (d *nativeWindow) sshTermSelDrag(x, y int32) bool {
	if !d.app.ssh.selDragging {
		return false
	}
	sess := d.sshFocusedPaneSession()
	row, col, ok := d.sshTermCellAt(x, y, sess)
	if !ok {
		return false
	}
	d.app.ssh.termSel.caret = sshTermSelPos{row: row, col: col}
	d.invalidate()
	return true
}

// sshTermSelEnd 抬起：结束拖动（选区保留供复制）。
func (d *nativeWindow) sshTermSelEnd() bool {
	if !d.app.ssh.selDragging {
		return false
	}
	d.app.ssh.selDragging = false
	procReleaseCapture.Call()
	d.invalidate()
	return true
}

// sshTermSelectedText 返回当前选区文本（供 Ctrl+C 复制）。
func (d *nativeWindow) sshTermSelectedText() string {
	sess := d.sshFocusedPaneSession()
	return sshTermSelText(sess, d.app.ssh.termSel)
}

// sshTermClearSelection 清除选区。
func (d *nativeWindow) sshTermClearSelection() {
	d.app.ssh.termSel = sshTermSelection{}
	d.app.ssh.selDragging = false
	d.invalidate()
}

// sshTermRightClick 终端右键：有选区复制，否则粘贴。
func (d *nativeWindow) sshTermRightClick(x, y int32) bool {
	if s := &d.app.ssh; s.splitActive() {
		if pane := d.sshSplitPaneAt(x, y); pane >= 0 && pane != s.splitFocusSafe() {
			d.sshFocusPane(pane)
		}
	}
	sess := d.sshFocusedPaneSession()
	if sess == nil {
		return false
	}
	if sel := d.sshTermSelectedText(); sel != "" {
		clipboardWriter(d.hwnd, sel)
		d.setToast("已复制选区")
		return true
	}
	if text := clipboardTextReader(d.hwnd); text != "" {
		d.sshTermFocusViewport(sess)
		return d.sshTermPasteText(text)
	}
	return false
}

// sshTermSelectionSpans 返回某缓冲行的选区列区间（无交集返回 false）。
func sshTermSelectionSpans(sel sshTermSelection, row int) (int, int, bool) {
	if !sel.active {
		return 0, 0, false
	}
	a, b := sel.normalized()
	if row < a.row || row > b.row {
		return 0, 0, false
	}
	from := 0
	if row == a.row {
		from = a.col
	}
	to := 1 << 30
	if row == b.row {
		to = b.col
	}
	if to <= from {
		return 0, 0, false
	}
	return from, to, true
}
