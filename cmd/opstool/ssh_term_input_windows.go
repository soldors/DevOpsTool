package main

// ssh_term_input_windows.go · 终端「真终端」直连输入。
//
// 终端视口获得焦点后，按键直接写远端 PTY（UTF-8），并在远端光标处显示/闪烁终端光标；
// 中文经 WM_CHAR/IME 提交后同样实时写入，并用 ImmSetCompositionWindow 把候选窗
// 锚定到终端光标，避免候选框飞到屏幕右下角。

import (
	"unicode/utf16"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

var (
	sshTermCaretCreate = user32.NewProc("CreateCaret")
	sshTermCaretSet    = user32.NewProc("SetCaretPos")
	sshTermCaretShow   = user32.NewProc("ShowCaret")
	sshTermCaretHide   = user32.NewProc("HideCaret")
	sshTermCaretFree   = user32.NewProc("DestroyCaret")
)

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
	if d.app.module != moduleSSH || s.termFocus == 0 || d.app.api.authModal {
		return false
	}
	sess := s.activeSession()
	return sess != nil && sess.id == s.termFocus && sess.status == sshConnected
}

// sshTermFocusViewport 点击终端正文：把焦点切到终端直连模式。
func (d *nativeWindow) sshTermFocusViewport(sess *sshSession) bool {
	if sess == nil || sess.status != sshConnected {
		return false
	}
	d.app.ssh.termFocus = sess.id
	d.app.ssh.inputFocus = 0
	d.sshHideInputEdit()
	d.sshTermCaretSync()
	d.invalidate()
	return true
}

// sshTermBlurViewport 焦点交给底部输入栏或其它控件。
func (d *nativeWindow) sshTermBlurViewport() {
	d.app.ssh.termFocus = 0
	d.sshTermCaretDestroy()
}

// sshTestWriteHook 测试注入：替代真实 PTY 写入。
var sshTestWriteHook func(data []byte) bool

func (d *nativeWindow) sshWriteTermBytes(data []byte) bool {
	sess := d.app.ssh.activeSession()
	if sess == nil || sess.status != sshConnected || len(data) == 0 {
		return false
	}
	if sshTestWriteHook != nil {
		return sshTestWriteHook(data)
	}
	if d.sshLive == nil {
		// 演示模式：本地回显，保持交互可感知。
		sshTermFeed(sess, string(data))
		d.invalidate()
		return true
	}
	if err := d.sshLive.writeInput(sess.id, data); err != nil {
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
	if ctrl && shift && vk == 'V' { // Ctrl+Shift+V：粘贴
		if text := clipboardTextReader(d.hwnd); text != "" {
			d.sshWriteTermBytes([]byte(text))
		}
		return true
	}
	if ctrl && !shift && vk == 'C' { // 有选区复制，否则发送 SIGINT
		if sel := d.sshTermSelectedText(); sel != "" {
			clipboardWriter(d.hwnd, sel)
			return true
		}
	}
	data, ok := sshTermKeyBytes(vk, ctrl, shift, alt)
	if !ok {
		return false
	}
	return d.sshWriteTermBytes(data)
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
	d.sshTermCaretsAnchor()
	return d.sshWriteTermBytes(data)
}

// sshTermSelectedText 返回终端选区文本（暂未实现鼠标选区时为空）。
func (d *nativeWindow) sshTermSelectedText() string { return "" }

// ---------- 终端光标 ----------

// sshTermCaretGeometry 由绘制阶段写入：终端光标的客户区矩形。
func (d *nativeWindow) sshTermCaretSync() {
	if d.hwnd == 0 {
		return
	}
	if !d.sshTermFocused() || blockedRect(d.app.ssh.termCaret) {
		d.sshTermCaretDestroy()
		return
	}
	c := d.app.ssh.termCaret
	w, h := c.Right-c.Left, c.Bottom-c.Top
	if d.app.ssh.termCaretNative == c {
		return
	}
	d.sshTermCaretDestroy()
	if created, _, _ := sshTermCaretCreate.Call(d.hwnd, 0, uintptr(w), uintptr(h)); created == 0 {
		return
	}
	d.app.ssh.termCaretNative = c
	if moved, _, _ := sshTermCaretSet.Call(uintptr(c.Left), uintptr(c.Top)); moved == 0 {
		d.sshTermCaretDestroy()
		return
	}
	sshTermCaretShow.Call(d.hwnd)
}

// sshTermCaretDestroy 释放系统光标。
func (d *nativeWindow) sshTermCaretDestroy() {
	if d.app.ssh.termCaretNative != (wapi.RECT{}) {
		sshTermCaretFree.Call()
		d.app.ssh.termCaretNative = wapi.RECT{}
	}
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
var clipboardTextReader = func(owner uintptr) string { return getClipboardText(owner) }

// getClipboardText 读取剪贴板中的 Unicode 文本。
// 先取 GlobalSize 确定长度，再用 RtlMoveMemory 拷入 Go 缓冲（避免 uintptr→Pointer 转换）。
func getClipboardText(owner uintptr) string {
	if opened, _, _ := procOpenClipboard.Call(owner); opened == 0 {
		return ""
	}
	defer procCloseClipboard.Call()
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

// syncSSHTerminalSize 按当前视口列/行同步远端 PTY（避免远端按 80 列硬折行）。
func (d *nativeWindow) syncSSHTerminalSize(sess *sshSession) {
	if sess == nil {
		return
	}
	cols, rows := d.app.ssh.termCols, d.app.ssh.termRows
	if cols <= 0 || rows <= 0 {
		return
	}
	if sess.cols == cols && sess.rows == rows {
		return
	}
	sess.cols, sess.rows = cols, rows
	if d.sshLive != nil {
		d.sshLive.resize(sess.id, cols, rows)
	}
}
