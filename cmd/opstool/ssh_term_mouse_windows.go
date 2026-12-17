package main

// ssh_term_mouse_windows.go · xterm 鼠标上报（?1000 / ?1002 / ?1006）与本地选区共存。
//
// 远端开启上报时：左/中/右键、拖动、滚轮编码为 SGR（\x1b[<b;col;rowM/m）写入 PTY；
// 按住 Shift 强制走本地选区与复制粘贴（逃生舱）；收到 ?1000l 后恢复正常本地拖选。

import (
	"strconv"
)

// sshTermMouseEnabled 报告远端是否要求鼠标上报。
func (d *nativeWindow) sshTermMouseEnabled() bool {
	sess := d.sshFocusedPaneSession()
	return sess != nil && (sess.mouseClick || sess.mouseDrag)
}

// sshTermMouseReport 把一次鼠标事件编码并写入 PTY。
// btn: 0=左,1=中,2=右,32+..=拖动,64/65=滚轮上下。release 表示抬起（SGR 用 'm'）。
func (d *nativeWindow) sshTermMouseReport(btn, col, row int, release bool) bool {
	sess := d.sshFocusedPaneSession()
	if sess == nil || sess.status != sshConnected || !d.sshTermMouseEnabled() {
		return false
	}
	col = max(1, col)
	row = max(1, row)
	var seq string
	if sess.mouseSGR {
		term := "M"
		if release {
			term = "m"
		}
		seq = "\x1b[<" + strconv.Itoa(btn) + ";" + strconv.Itoa(col) + ";" + strconv.Itoa(row) + term
	} else {
		// X10 编码：ESC [ M Cb Cx Cy（各加 32，坐标 1-based）
		seq = "\x1b[M" + string(rune(32+btn)) + string(rune(32+col)) + string(rune(32+row))
	}
	return d.sshWriteTermBytes([]byte(seq))
}

// sshTermMouseBegin 处理终端按下：上报或本地选区（Shift 强制本地）。
func (d *nativeWindow) sshTermMouseBegin(x, y int32, shift bool, button int) bool {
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
	if ok && d.sshTermMouseEnabled() && !shift {
		// 上报表内坐标（1-based）；记录按压态以便抬起发送 release。
		d.sshTermMouseReport(button, col+1, row+1, false)
		d.app.ssh.mouseReporting = true
		d.sshTermFocusViewport(sess)
		return true
	}
	return d.sshTermSelBegin(x, y)
}

// sshTermMouseDragHandler 拖动：上报移动或扩展本地选区。
func (d *nativeWindow) sshTermMouseDragHandler(x, y int32, shift bool) bool {
	sess := d.sshFocusedPaneSession()
	if sess == nil {
		return false
	}
	if d.app.ssh.mouseReporting && d.sshTermMouseEnabled() && !shift {
		if row, col, ok := d.sshTermCellAt(x, y, sess); ok {
			d.sshTermMouseReport(32, col+1, row+1, false)
			return true
		}
		return false
	}
	return d.sshTermSelDrag(x, y)
}

// sshTermMouseEnd 抬起：上报释放或结束本地选区。
func (d *nativeWindow) sshTermMouseEnd(x, y int32, button int) bool {
	sess := d.sshFocusedPaneSession()
	if d.app.ssh.mouseReporting {
		d.app.ssh.mouseReporting = false
		if sess != nil && d.sshTermMouseEnabled() {
			row, col := 1, 1
			if r, c, ok := d.sshTermCellAt(x, y, sess); ok {
				row, col = r+1, c+1
			}
			d.sshTermMouseReport(button, col, row, true)
		}
		return true
	}
	return d.sshTermSelEnd()
}

// sshTermMouseWheel 滚轮：远端上报优先，否则回看滚动历史。
func (d *nativeWindow) sshTermMouseWheel(x, y int32, delta int16, shift bool) bool {
	s := &d.app.ssh
	pane := -1
	sess := s.activeSession()
	view := s.termView
	if s.splitActive() {
		pane = d.sshSplitPaneAt(x, y)
		if pane >= 0 && pane < len(s.splitPanes) {
			sess = d.sshSessionByID(s.splitPanes[pane])
			if pane < len(s.splitViews) {
				view = s.splitViews[pane]
			}
		} else {
			sess = nil
		}
	}
	if sess == nil || sess.status != sshConnected {
		return false
	}
	if !inside(view, x, y) {
		return false
	}
	if (sess.mouseClick || sess.mouseDrag) && !shift {
		if s.splitActive() && pane >= 0 && pane != s.splitFocusSafe() {
			d.sshFocusPane(pane)
		}
		btn := 64
		if delta < 0 {
			btn = 65
		}
		row, col, ok := d.sshTermCellAt(x, y, sess)
		if ok {
			d.sshTermMouseReport(btn, col+1, row+1, false)
			return true
		}
	}
	step := int(-delta) / 120
	if step == 0 {
		if delta > 0 {
			step = 1
		} else {
			step = -1
		}
	}
	steps := max(1, absInt(step))
	sess.scrollBack = max(0, min(len(sess.scrollback), sess.scrollBack+steps))
	d.invalidate()
	return true
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// sshTermSnapToBottom 新输出/按键时贴底（清掉历史回看偏移）。
func (d *nativeWindow) sshTermSnapToBottom() {
	if sess := d.sshFocusedPaneSession(); sess != nil && sess.scrollBack != 0 {
		sess.scrollBack = 0
	}
}
