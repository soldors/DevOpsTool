package main

// ssh_term_input_windows.go · 终端「真终端」直连输入。
//
// 终端视口获得焦点后，按键直接写远端 PTY（UTF-8），并在远端光标处显示/闪烁终端光标；
// 中文经 WM_CHAR/IME 提交后同样实时写入，并用 ImmSetCompositionWindow 把候选窗
// 锚定到终端光标，避免候选框飞到屏幕右下角。

import (
	"opstool/internal/core"
	"unicode/utf16"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

var ()

// composeForm 对应 Win32 COMPOSITIONFORM（仅用到前若干字段）。
type composeForm struct {
	style  uint32
	pt     wapi.POINT
	left   int32
	top    int32
	right  int32
	bottom int32
}

const cfsPoint = 0x0002

// sshTermFocused 报告终端视口是否持有输入焦点。
func (d *nativeWindow) sshTermFocused() bool {
	s := &d.app.ssh
	if d.app.module != moduleSSH || s.termFocus == 0 || s.downloadsOpen ||
		d.modal.open || d.settingsDlg.open || d.toolPopup.open || s.prompt.open || s.hostForm.open {
		return false
	}
	sess := d.sshFocusedPaneSession()
	return sess != nil && sess.id == s.termFocus && sess.status == sshConnected
}

// sshTermFocusViewport 点击终端正文：把焦点切到终端直连模式。
func (d *nativeWindow) sshTermFocusViewport(sess *sshSession) bool {
	s := &d.app.ssh
	if d.app.module != moduleSSH || sess == nil || sess.status != sshConnected ||
		s.downloadsOpen || d.modal.open || d.settingsDlg.open {
		return false
	}
	if s.splitActive() {
		if idx := s.splitPaneIndexOfSession(sess.id); idx >= 0 {
			s.splitFocus = idx
			if si := d.sshSessionIndexByID(sess.id); si >= 0 {
				s.active = si
			}
		} else if sess != s.activeSession() {
			return false
		}
	} else if sess != s.activeSession() {
		return false
	}
	if s.termFocus != sess.id {
		d.cancelInputComposition()
		d.stopSSHCursorBlink()
		d.sshTermClearSelection()
	}
	s.termFocus = sess.id
	d.textTargetKind = ""
	if d.ready {
		if d.hwnd != 0 && d.active {
			wapi.SetFocus(d.hwnd)
		}
		d.armSSHCursorBlink()
	}
	d.invalidate()
	return true
}

// sshTermBlurViewport 将键盘交还给工作区其它控件。
func (d *nativeWindow) sshTermBlurViewport() {
	if d.app.ssh.termFocus != 0 {
		d.app.ssh.termFocus = 0
		d.cancelInputComposition()
		d.stopSSHCursorBlink()
		d.invalidate()
	}
}

// sshTestWriteHook 测试注入：替代真实 PTY 写入。
var sshTestWriteHook func(data []byte) bool

// sshTestWriteSessionHook 测试注入：按目标会话 ID 替代真实 PTY 写入（广播/分屏用）。
var sshTestWriteSessionHook func(sessionID int, data []byte) bool

func (d *nativeWindow) sshWriteTermBytes(data []byte) bool {
	sess := d.sshFocusedPaneSession()
	if sess == nil || sess.status != sshConnected || len(data) == 0 {
		return false
	}
	ok := d.sshWriteToSession(sess, data)
	if ok {
		d.sshBroadcastMirrorKeys(sess, data)
	}
	return ok
}

// sshWriteToSession 向指定会话写入（分屏/广播复用；单次只影响该会话）。
func (d *nativeWindow) sshWriteToSession(sess *sshSession, data []byte) bool {
	if sess == nil || sess.status != sshConnected || len(data) == 0 {
		return false
	}
	// P2-4：ZMODEM 协议占线期间终端键盘输入不写入远端。
	if sshZmodemTransportActive(sess) {
		return false
	}
	if sess.scrollBack != 0 {
		sess.scrollBack = 0
	}
	if d.sshTermFocused() && d.app.ssh.termFocus == sess.id {
		d.resetSSHCursorBlink()
		d.invalidate()
	}
	if sshTestWriteSessionHook != nil {
		return sshTestWriteSessionHook(sess.id, data)
	}
	if sshTestWriteHook != nil {
		return sshTestWriteHook(data)
	}
	if d.sshLive == nil {
		// 演示模式：本地回显，保持交互可感知（与真实输出共用过滤/录制入口）。
		d.sshFeedOutputToTerminal(sess, data)
		d.invalidate()
		return true
	}
	backend, ok := d.sshLive.sessions.Get(core.SSHID(sess.sshID))
	if !ok {
		d.setToast("终端连接已失效")
		return false
	}
	pin := pinSSH(sess)
	if err := backend.QueueInput(data, func(err error) {
		if err != nil {
			d.postToUI(func() {
				if pin.resolve(d) != nil {
					d.setToast("终端写入失败：" + sshErrText(err))
				}
			})
		}
	}); err != nil {
		d.setToast("终端写入失败：" + sshErrText(err))
		return false
	}
	return true
}

// sshHandleTermKey 终端直连模式下的按键处理；返回是否消费。
func (d *nativeWindow) sshHandleTermKey(vk uintptr, ctrl, shift, alt bool) bool {
	if !d.sshTermFocused() {
		return false
	}
	if ctrl && shift && vk == 'F' { // Ctrl+Shift+F：打开终端内容查找
		return d.sshTermFindOpen()
	}
	if ctrl && shift && vk == 'V' { // Ctrl+Shift+V：安全粘贴管线（多行确认 + Bracketed Paste）
		d.sshTermPasteClipboard()
		return true
	}
	if ctrl && !shift && vk == 'C' { // 有选区复制，否则发送 SIGINT
		if sel := d.sshTermSelectedText(); sel != "" {
			target := d.inputTarget()
			d.copyForInput(sel, func() {
				if d.inputTarget() == target && d.sshTermSelectedText() == sel {
					d.sshTermClearSelection()
				}
				d.setToast("已复制选区")
			})
			return true
		}
	}
	data, ok := sshTermKeyBytes(vk, ctrl, shift, alt)
	if !ok {
		return false
	}
	d.sshWriteTermBytes(data)
	return true
}

// sshHandleTermChar 终端直连模式下的字符输入（含 IME 提交）。
func (d *nativeWindow) sshHandleTermChar(r rune) bool {
	if !d.sshTermFocused() {
		return false
	}
	data := sshTermPrintableBytes(r)
	if len(data) == 0 {
		return false
	}
	return d.applyTextToFocus(string(data))
}

// sshTermCaretsAnchor 把 IME 候选窗锚定到终端光标（避免候选框跑到屏幕右下角）。
func (d *nativeWindow) sshTermCaretsAnchor() {
	if d.hwnd == 0 {
		return
	}
	c := d.app.ssh.termCaret
	if blockedRect(c) {
		return
	}
	ctx, _, _ := procImmGetContext.Call(d.hwnd)
	if ctx == 0 {
		return
	}
	defer procImmReleaseContext.Call(d.hwnd, ctx)
	cf := composeForm{style: cfsPoint, pt: wapi.POINT{X: c.Left, Y: c.Top}}
	procImmSetCompositionWindow.Call(ctx, uintptr(unsafe.Pointer(&cf)))
}

// clipboardTextReader 读取系统剪贴板文本（可注入，便于测试）。
var clipboardTextReader func(owner uintptr) string

// getClipboardText 读取剪贴板中的 Unicode 文本。
// 先取 GlobalSize 确定长度，再用 RtlMoveMemory 拷入 Go 缓冲（避免 uintptr→Pointer 转换）。
func getClipboardText(owner uintptr) string {
	if !openTextClipboard(owner) {
		return ""
	}
	defer closeTextClipboard()
	return readOpenClipboard()
}
func readOpenClipboard() string {
	if isolatedClipboard != nil {
		return isolatedClipboard.text
	}
	h, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return ""
	}
	size, _, _ := procGlobalSize.Call(h)
	if size < 2 || size > 1<<20 {
		return ""
	}
	ptr, _, _ := procGlobalLock.Call(h)
	if ptr == 0 {
		return ""
	}
	defer procGlobalUnlock.Call(h)
	chars := int(size / 2)
	buf := make([]uint16, chars)
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), ptr, uintptr(chars*2))
	for i, c := range buf {
		if c == 0 {
			buf = buf[:i]
			break
		}
	}
	return string(utf16.Decode(buf))
}
