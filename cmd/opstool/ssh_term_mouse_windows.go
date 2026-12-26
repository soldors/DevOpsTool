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
	if button == 0 && ctrlDown() && d.sshTermOpenURLAt(x, y, sess) {
		return true
	}
	row, col, ok := d.sshTermCoordinates(x, y, sess, true)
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
		if row, col, ok := d.sshTermCoordinates(x, y, sess, true); ok {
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
			if r, c, ok := d.sshTermCoordinates(x, y, sess, true); ok {
				row, col = r+1, c+1
			}
			d.sshTermMouseReport(button, col, row, true)
		}
		return true
	}
	return d.sshTermSelEnd()
}
