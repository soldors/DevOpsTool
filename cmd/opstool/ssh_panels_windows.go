package main

// ssh_panels_windows.go · SSH 主机侧栏与 SFTP 面板的可拖动宽度（阶段二·2）。

import "github.com/twgh/xcgui/wapi"

const (
	sshSideMin = sidebarCompact
	sshSideMax = 420
	sshSftpMin = 220
	sshSftpMax = 520
)

// sshSidebarWidth 返回主机侧栏逻辑宽度（默认 uiV4SidebarSSH；拖动值钳位）。
func (d *nativeWindow) sshSidebarWidth(body wapi.RECT) int32 {
	return d.ideBrowserWidth(body, d.app.ssh.sideW)
}

func (d *nativeWindow) ideBrowserWidth(body wapi.RECT, w int32) int32 {
	px := d.px
	total := d.unpx(body.Right - body.Left)
	maxW := min(sshSideMax, total-2*sshSideMin)
	if maxW < sshSideMin {
		maxW = sshSideMin
	}

	if w <= 0 {
		w = d.ideSidebarDefaultWidth(body)
	}
	w = min(max(w, sshSideMin), maxW)
	return px(w)
}

// sshSftpWidth 返回 SFTP 面板逻辑宽度（默认 300；拖动值钳位，窄窗保留终端可用宽度）。
func (d *nativeWindow) sshSftpWidth(term wapi.RECT) int32 {
	px := d.px
	total := d.unpx(term.Right - term.Left)
	// 终端至少保留 320。
	maxW := min(sshSftpMax, total-320)
	if maxW < sshSftpMin {
		maxW = max(200, total/2)
	}
	w := d.app.ssh.sftpW
	if w <= 0 {
		w = 300
	}
	w = min(max(w, sshSftpMin), maxW)
	return px(w)
}

// sshSftpWidthFromCursor 依据拖动光标 x 计算 SFTP 面板逻辑宽度（面板右缘钉在主区右内缩）。
func (d *nativeWindow) sshSftpWidthFromCursor(x int32) int32 {
	term := d.sshTerminalRectForPanel()
	// 面板右缘 = term.Right；宽度 = 右缘 - 光标 x。
	rightEdge := term.Right
	w := d.unpx(rightEdge - x)
	if w < sshSftpMin {
		w = sshSftpMin
	}
	if w > sshSftpMax {
		w = sshSftpMax
	}
	return w
}

// sshTerminalBody is the section below the SSH tabs and toolbar.
func (d *nativeWindow) sshTerminalBody(main wapi.RECT) wapi.RECT {
	top := main.Top + d.px(sessionBarHeight) + d.px(44)
	if d.sshBroadcastBarVisible() {
		top += d.px(sshBroadcastBarHeight)
	}
	return box(main.Left, top, main.Right-main.Left, main.Bottom-top)
}

func (d *nativeWindow) sshTerminalRectForPanel() wapi.RECT {
	_, main := d.sshCards(d.layout.workArea)
	// 远程监控条占据终端正文区顶部；面板拖拽与 PTY 同步都使用扣除后的正文矩形。
	return d.sshTerminalContentRect(d.sshTerminalBody(main), d.app.ssh.activeSession())
}

func (d *nativeWindow) sshSFTPRect(term wapi.RECT) wapi.RECT {
	width := d.sshSftpWidth(term)
	return box(term.Right-width, term.Top, width, term.Bottom-term.Top)
}

func (d *nativeWindow) sshTerminalViewport(term wapi.RECT, sess *sshSession) wapi.RECT {
	right := term.Right
	if sess.sftpOpen {
		right = d.sshSFTPRect(term).Left
	}
	return box(term.Left, term.Top, right-term.Left, term.Bottom-term.Top)
}

func (d *nativeWindow) sshViewportMetrics(dc uintptr, viewport wapi.RECT, font uintptr) sshTermMetrics {
	px := d.px
	width := textWidth(dc, font, "M")
	if width <= 0 {
		width = px(8)
	}
	line := px(d.preferences().SSHSize + 9)
	return sshTermMetrics{
		textX: viewport.Left + px(14), textY: viewport.Top + px(10),
		charW: width, lineH: line,
		cols: int(max(0, viewport.Right-viewport.Left-2*px(14)) / width),
		rows: int(max(0, viewport.Bottom-viewport.Top-2*px(10)) / line),
	}
}

// sshTestResizeHook 测试注入：记录每个窗格会话的 PTY resize 调用。
var sshTestResizeHook func(sessionID, cols, rows int)

// syncSSHActivePTY uses the same rectangle and measured font as the painter.
// 分屏时逐窗格同步各自会话；单窗时沿用原路径。
func (d *nativeWindow) syncSSHActivePTY() {
	s := &d.app.ssh
	if d.app.module != moduleSSH || s.downloadsOpen || blockedRect(d.layout.workArea) {
		return
	}
	term := d.sshTerminalRectForPanel()
	type target struct {
		sess *sshSession
		rect wapi.RECT
	}
	var targets []target
	if s.splitActive() {
		sessions := d.sshSplitCurrentPaneSessions()
		rects := d.sshSplitRects(term)
		for i, sess := range sessions {
			if i >= len(rects) {
				break
			}
			rectsPane := d.sshPaneViewport(rects[i], sess, i)
			targets = append(targets, target{sess: sess, rect: rectsPane})
		}
	} else {
		sess := s.activeSession()
		if sess == nil {
			return
		}
		targets = append(targets, target{sess: sess, rect: d.sshTerminalViewport(term, sess)})
	}
	if len(targets) == 0 {
		return
	}
	dc := acquireDC(d.hwnd)
	defer freeDC(d.hwnd, dc)
	font := d.sshTerminalFont()
	for _, t := range targets {
		if t.sess == nil {
			continue
		}
		d.applySSHViewportSize(t.sess, d.sshViewportMetrics(dc, t.rect, font))
	}
}

func (d *nativeWindow) applySSHViewportSize(sess *sshSession, metrics sshTermMetrics) {
	if metrics.cols < 1 || metrics.rows < 1 {
		return
	}
	changed := sess.cols != metrics.cols || sess.rows != metrics.rows
	sess.cols, sess.rows = metrics.cols, metrics.rows
	if sess.grid != nil && (sess.grid.cols != metrics.cols || sess.grid.rows != metrics.rows) {
		sshTermGridResize(sess, metrics.cols, metrics.rows)
		if d.app.ssh.find.open {
			d.app.ssh.find.dirty = true
		}
	}
	if changed && sess.status == sshConnected {
		if sshTestResizeHook != nil {
			sshTestResizeHook(sess.id, sess.cols, sess.rows)
		} else if d.sshLive != nil {
			d.sshLive.resize(sess.id, sess.cols, sess.rows)
		}
	}
}

// sshHostBadgeText 返回主机列表徽标文案：私钥认证 KEY，其余 SSH。
func sshHostBadgeText(h sshHost) string {
	if h.authKind == sshAuthKey {
		return "KEY"
	}
	return "SSH"
}
