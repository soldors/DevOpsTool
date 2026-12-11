package main

// ssh_panels_windows.go · SSH 主机侧栏与 SFTP 面板的可拖动宽度（阶段二·2）。

import "github.com/twgh/xcgui/wapi"

const (
	sshSideMin = 160
	sshSideMax = 420
	sshSftpMin = 220
	sshSftpMax = 520
)

// sshSidebarWidth 返回主机侧栏逻辑宽度（默认 uiV4SidebarSSH；拖动值钳位）。
func (d *nativeWindow) sshSidebarWidth(body wapi.RECT) int32 {
	px := d.px
	total := d.unpx(body.Right - body.Left)
	maxW := min(sshSideMax, total-2*sshSideMin)
	if maxW < sshSideMin {
		maxW = sshSideMin
	}
	w := d.app.ssh.sideW
	if w <= 0 {
		w = uiV4SidebarSSH
		if total < 900 {
			w = sidebarCompact
		}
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
	// 面板右缘 = term.Right - px(12)；宽度 = 右缘 - 光标x - px(12)。
	rightEdge := term.Right - d.px(12)
	w := d.unpx(rightEdge - x - d.px(12))
	if w < sshSftpMin {
		w = sshSftpMin
	}
	if w > sshSftpMax {
		w = sshSftpMax
	}
	return w
}

// sshTerminalRectForPanel 复算当前 SSH 终端区（与 paintSSHMain 一致），用于拖动换算。
func (d *nativeWindow) sshTerminalRectForPanel() wapi.RECT {
	_, main := d.sshCards(d.layout.workArea)
	tabH := d.px(38)
	content := box(main.Left, main.Top+tabH, main.Right-main.Left, main.Bottom-(main.Top+tabH))
	return box(content.Left, content.Top+d.px(44), content.Right-content.Left,
		content.Bottom-(content.Top+d.px(44)))
}

// syncSSHActivePTY 依据当前终端区尺寸重算活动会话的列/行并下发远端 PTY resize。
func (d *nativeWindow) syncSSHActivePTY() {
	sess := d.app.ssh.activeSession()
	if sess == nil || sess.status != sshConnected || d.sshLive == nil {
		return
	}
	term := d.sshTerminalRectForPanel()
	sftpW := int32(0)
	if sess.sftpOpen {
		sftpW = d.sshSftpWidth(term) + d.px(24)
	}
	termW := term.Right - term.Left - d.px(28) - sftpW
	termH := term.Bottom - term.Top - d.px(28)
	cw := d.sshCharWidth(sess)
	cols, rows := 80, 24
	if cw > 0 && termW > 0 {
		cols = int(termW / cw)
	}
	if lh := d.sshLineHeight(sess); lh > 0 && termH > 0 {
		rows = int(termH / lh)
	}
	if cols < 20 {
		cols = 20
	}
	if rows < 6 {
		rows = 6
	}
	if cols != sess.cols || rows != sess.rows {
		sess.cols, sess.rows = cols, rows
		d.sshLive.resize(sess.id, cols, rows)
	}
}

// sshLineHeight 返回终端行高（逻辑像素缩放，与 paintTerminal 一致）。
func (d *nativeWindow) sshLineHeight(sess *sshSession) int32 {
	prefs := d.preferences()
	return d.px(prefs.SSHSize + 9)
}

// sshCharWidth 返回等宽字体平均字符宽度估算（用于列数换算）。
func (d *nativeWindow) sshCharWidth(sess *sshSession) int32 {
	prefs := d.preferences()
	// 等宽字体字符宽度约 0.6 倍字号；按 DPI 缩放。
	return d.px((prefs.SSHSize*6 + 5) / 10)
}

// sshHostBadgeText 返回主机列表徽标文案：私钥认证 KEY，其余 SSH。
func sshHostBadgeText(h sshHost) string {
	if h.authKind == sshAuthKey {
		return "KEY"
	}
	return "SSH"
}
