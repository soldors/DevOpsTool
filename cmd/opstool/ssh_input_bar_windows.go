package main

// ssh_input_bar_windows.go · 终端底部「辅助命令输入栏」的原生 EDIT。
//
// 旧实现为自绘文本：没有闪烁光标、无选区、IME 候选窗位置不准。
// 这里复用 createFlatEdit（真实 Win32 EDIT）承载输入，Enter 发送整行，
// ↑/↓ 回溯本地已发命令历史；切模块/开模态/失焦时隐藏，杜绝跨模块穿透。

import (
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
)

// sshInputOwners 记录宿主窗口到窗口对象，供输入栏 EDIT 子类回调反查。
var sshInputOwners sync.Map

func (d *nativeWindow) ensureSSHInputEdit() uintptr {
	if d.hwnd == 0 {
		return 0
	}
	s := &d.app.ssh
	if s.inputEdit != 0 && wapi.IsWindow(s.inputEdit) {
		return s.inputEdit
	}
	edit := d.createFlatEdit(d.hwnd, xcc.WS_(0x0044), flatEditUI) // ES_AUTOHSCROLL|ES_LEFT
	if edit == 0 {
		return 0
	}
	sshInputOwners.Store(d.hwnd, d)
	editSubclass.Call(edit, syscall.NewCallback(sshInputEditSubclass), 81, d.hwnd)
	s.inputEdit = edit
	s.inputCue = ""
	return edit
}

// sshHideInputEdit 隐藏底部输入栏（切模块/弹窗/失焦）。
func (d *nativeWindow) sshHideInputEdit() {
	if h := d.app.ssh.inputEdit; h != 0 {
		showWindowNative.Call(h, 0) // SW_HIDE
	}
}

// syncSSHInputEdit 每帧同步输入栏位置与显隐（rect 为输入框客户区）。
func (d *nativeWindow) syncSSHInputEdit(rect wapi.RECT, enabled bool) {
	s := &d.app.ssh
	if !enabled || d.hwnd == 0 || d.modal.open || blockedRect(rect) {
		d.sshHideInputEdit()
		return
	}
	h := d.ensureSSHInputEdit()
	if h == 0 {
		return
	}
	inner := d.flatSingleLineRect(rect, flatEditUI, 0)
	if blockedRect(inner) {
		d.sshHideInputEdit()
		return
	}
	cue := "输入命令…（Enter 发送）"
	if s.inputCue != cue {
		s.inputCue = cue
		setEditCue(h, cue)
	}
	// 文本以会话 input 为准（外部清空/历史切换后同步）。
	if sess := s.activeSession(); sess != nil {
		if got := nativeEditText(h); got != sess.input {
			wapi.SendMessageW(h, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(sess.input))))
		}
	}
	wapi.MoveWindow(h, inner.Left, inner.Top, inner.Right-inner.Left, inner.Bottom-inner.Top, true)
	showWindowNative.Call(h, 5) // SW_SHOW
}

// sshInputEditSubclass 处理 Enter 发送、↑/↓ 历史、Esc 回到终端直连。
func sshInputEditSubclass(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	var d *nativeWindow
	if v, ok := sshInputOwners.Load(ref); ok {
		d, _ = v.(*nativeWindow)
	}
	if d != nil {
		switch msg {
		case 0x0100: // WM_KEYDOWN
			switch wParam {
			case vkReturn:
				d.sshInputCommit()
				return 0
			case vkUp:
				d.sshInputHistoryPrev()
				return 0
			case vkDown:
				d.sshInputHistoryNext()
				return 0
			case vkEscape:
				d.sshTermFocusViewport(d.app.ssh.activeSession())
				return 0
			}
		case 0x0102, 0x0286, 0x0302, 0x0300, 0x0303: // 输入类消息：交给 EDIT 后回读
			ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
			if sess := d.app.ssh.activeSession(); sess != nil {
				sess.input = nativeEditText(hwnd)
			}
			return ret
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
}

// sshInputCommit 发送输入栏当前整行（并记入本地历史）。
func (d *nativeWindow) sshInputCommit() {
	s := &d.app.ssh
	sess := s.activeSession()
	if sess == nil {
		return
	}
	if h := s.inputEdit; h != 0 {
		sess.input = nativeEditText(h)
	}
	line := strings.TrimSpace(sess.input)
	if line == "" {
		return
	}
	if len(s.inputHist) == 0 || s.inputHist[len(s.inputHist)-1] != line {
		s.inputHist = append(s.inputHist, line)
		if len(s.inputHist) > 200 {
			s.inputHist = s.inputHist[len(s.inputHist)-200:]
		}
	}
	s.inputHistIdx = len(s.inputHist)
	d.sshRunInputLine(sess, line)
}

// sshInputHistoryPrev/Next 在本地历史中回溯。
func (d *nativeWindow) sshInputHistoryPrev() {
	s := &d.app.ssh
	if len(s.inputHist) == 0 {
		return
	}
	if s.inputHistIdx <= 0 || s.inputHistIdx > len(s.inputHist) {
		s.inputHistIdx = len(s.inputHist)
	}
	s.inputHistIdx--
	d.sshInputApplyHistory()
}

func (d *nativeWindow) sshInputHistoryNext() {
	s := &d.app.ssh
	if len(s.inputHist) == 0 {
		return
	}
	if s.inputHistIdx < len(s.inputHist)-1 {
		s.inputHistIdx++
	} else {
		s.inputHistIdx = len(s.inputHist)
	}
	d.sshInputApplyHistory()
}

// sshInputApplyHistory 把历史项写回 EDIT 与会话 input。
func (d *nativeWindow) sshInputApplyHistory() {
	s := &d.app.ssh
	sess := s.activeSession()
	if sess == nil {
		return
	}
	text := ""
	if s.inputHistIdx >= 0 && s.inputHistIdx < len(s.inputHist) {
		text = s.inputHist[s.inputHistIdx]
	}
	sess.input = text
	if h := s.inputEdit; h != 0 {
		wapi.SendMessageW(h, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(text))))
	}
	d.invalidate()
}
