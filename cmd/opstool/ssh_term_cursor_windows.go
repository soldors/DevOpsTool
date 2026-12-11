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
	s := &d.app.ssh
	if d.app.module != moduleSSH {
		return false
	}
	if d.modal.open {
		return false
	}
	sess := s.activeSession()
	if sess == nil || sess.status != sshConnected {
		return false
	}
	if s.termFocus != sess.id {
		return false
	}
	if !sess.cursorVisible { // 远端 ESC[?25l
		return false
	}
	// 光标矩形由绘制层计算；此处只做逻辑守卫（不依赖上一帧是否已绘制）。
	return true
}

// sshCursorVisibleNow 结合闪烁相位判断当前这一拍是否可见。
func (d *nativeWindow) sshCursorVisibleNow() bool {
	if !d.sshCursorShouldShow() {
		return false
	}
	return d.app.ssh.cursorOn
}

// paintTermCursor 单层绘制锐利光标（实心块状 + 2px 左缘竖线强调），整数像素对齐。
func (d *nativeWindow) paintTermCursor(dc uintptr, rect wapi.RECT, fg, bg uint32) {
	if rect.Right <= rect.Left || rect.Bottom <= rect.Top {
		return
	}
	p, px := d.painter, d.px
	// 整数对齐，避免亚像素模糊。
	r := wapi.RECT{
		Left:   rect.Left,
		Top:    rect.Top,
		Right:  rect.Left + max(px(2), rect.Right-rect.Left),
		Bottom: rect.Bottom,
	}
	// 单层、不透明：块状用前景色画 2px 竖线；其余位置不叠半透明。
	if w := r.Right - r.Left; w <= px(2) {
		p.fillRect(dc, r, fg)
		return
	}
	// 块状光标：背景提亮（实心，不透明）后画 2px 前景竖线，保证清晰锐利。
	p.fillRect(dc, r, bg)
	p.fillRect(dc, box(r.Left, r.Top, px(2), r.Bottom-r.Top), fg)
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
	d.app.ssh.cursorOn = true
	d.sshCursorTimer = time.AfterFunc(sshCursorBlinkInterval, func() {
		d.postToUI(func() {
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
}

// stopSSHCursorBlink 停止闪烁并复位为常亮（下次聚焦立即可见）。
func (d *nativeWindow) stopSSHCursorBlink() {
	if d.sshCursorTimer != nil {
		d.sshCursorTimer.Stop()
		d.sshCursorTimer = nil
	}
	d.app.ssh.cursorOn = true
}
