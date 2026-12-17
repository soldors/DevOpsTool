package main

// ssh_term_cursor_windows.go · 纯自绘锐利终端光标（不使用 CreateCaret）。
//
// 旧实现同时用系统 Caret + 自绘底块：两层叠画导致发糊，且系统 Caret 挂在主窗口
// HWND 上，切到 SQL/API 等模块后仍残留黑块（跨模块穿透）。
// 现在只做单层自绘：2px 竖线（整数像素对齐、不透明），仅当「模块=SSH + 会话已连接 +
// 终端视口聚焦 + 远端未 ?25l 隐藏」时绘制，并按 530ms 定时器闪烁。

import (
	"time"

	"github.com/twgh/xcgui/wapi"
)

const sshCursorBlinkInterval = 530 * time.Millisecond

// sshCursorShouldShow 严格守卫：是否应绘制终端光标。
func (d *nativeWindow) sshCursorShouldShow() bool {
	if !d.sshTermFocused() {
		return false
	}
	if d.ready && d.hwnd != 0 {
		if focused, _, _ := uiaNativeFocus.Call(); focused != d.hwnd {
			return false
		}
	}
	sess := d.app.ssh.activeSession()
	return sess.cursorVisible && sess.scrollBack == 0
}

// sshCursorVisibleNow 结合闪烁相位判断当前这一拍是否可见。
func (d *nativeWindow) sshCursorVisibleNow() bool {
	if !d.sshCursorShouldShow() {
		return false
	}
	return d.app.ssh.cursorOn
}

// paintTermCursor 按设置绘制块状/竖线/下划线光标；失焦但已连接时画空心框。
func (d *nativeWindow) paintTermCursor(dc uintptr, rect wapi.RECT, color uint32) {
	if rect.Right <= rect.Left || rect.Bottom <= rect.Top {
		return
	}
	style := d.app.settings.SSHCursorStyle
	focused := d.sshTermFocused()
	if !focused {
		d.painter.stroke(dc, rect.Left+1, rect.Top+1, rect.Right-1, rect.Bottom-1, color)
		return
	}
	switch style {
	case "bar":
		r := rect
		r.Right = min(r.Right, r.Left+max(1, d.px(2)))
		d.painter.fillRect(dc, r, color)
	case "underline":
		r := rect
		r.Top = max(r.Top, r.Bottom-max(1, d.px(2)))
		d.painter.fillRect(dc, r, color)
	default:
		d.painter.fillRect(dc, rect, color)
	}
}

// armSSHCursorBlink 启动/保持光标闪烁定时器（只在需要时运行，避免空转）。
func (d *nativeWindow) armSSHCursorBlink() {
	if !d.sshCursorShouldShow() {
		d.stopSSHCursorBlink()
		return
	}
	if d.sshCursorTimer != nil {
		return
	}
	var scheduled *time.Timer
	scheduled = time.AfterFunc(sshCursorBlinkInterval, func() {
		d.postToUI(func() {
			if d.sshCursorTimer != scheduled {
				return
			}
			d.sshCursorTimer = nil
			if !d.sshCursorShouldShow() {
				d.app.ssh.cursorOn = true
				return
			}
			d.app.ssh.cursorOn = !d.app.ssh.cursorOn
			d.invalidate()
			d.armSSHCursorBlink()
		})
	})
	d.sshCursorTimer = scheduled
}

func (d *nativeWindow) resetSSHCursorBlink() {
	if !d.sshTermFocused() {
		return
	}
	d.stopSSHCursorBlink()
	if d.ready {
		d.armSSHCursorBlink()
	}
}

// stopSSHCursorBlink 停止闪烁并复位为常亮（下次聚焦立即可见）。
func (d *nativeWindow) stopSSHCursorBlink() {
	if d.sshCursorTimer != nil {
		d.sshCursorTimer.Stop()
		d.sshCursorTimer = nil
	}
	d.app.ssh.cursorOn = true
}
