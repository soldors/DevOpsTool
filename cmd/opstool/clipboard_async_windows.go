package main

import (
	"runtime"
	"sync"
	"time"

	"opstool/internal/editor"
)

// Set once at the start of automated checks. A separate desktop in the
// interactive window station still shares the user's Windows clipboard.
// Keep acquisition separate so contention tests exercise the real retry loop.
var isolatedClipboard *memoryClipboard

func useCheckClipboard() {
	isolatedClipboard = &memoryClipboard{}
	editor.UseCheckClipboard(func() string { return getClipboardText(0) }, func(text string) bool {
		return setClipboardText(0, text)
	})
}

type memoryClipboard struct {
	sync.Mutex
	text string
}

func openTextClipboard(owner uintptr) bool {
	if isolatedClipboard != nil {
		return isolatedClipboard.TryLock()
	}
	ok, _, _ := procOpenClipboard.Call(owner)
	return ok != 0
}

func closeTextClipboard() {
	if isolatedClipboard != nil {
		isolatedClipboard.Unlock()
		return
	}
	procCloseClipboard.Call()
}

// Retry only acquisition. Never repeat EmptyClipboard or a partially completed write.
func retryClipboard(open func() bool, wait func(time.Duration)) bool {
	for delay := 8 * time.Millisecond; ; delay *= 2 {
		if open() {
			return true
		}
		if delay > 128*time.Millisecond {
			return false
		}
		wait(delay)
	}
}

// Win32 associates OpenClipboard with the calling thread. RDP delayed rendering
// can block GetClipboardData even after acquisition, so keep both off the UI.
func (d *nativeWindow) clipboardJob(work func() bool, finish func()) bool {
	if d.clipPending {
		d.clipboardError("剪贴板操作进行中，请稍后重试")
		return false
	}
	d.clipPending = true
	owner := d.hwnd
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		opened := retryClipboard(func() bool { return openTextClipboard(owner) }, time.Sleep)
		ok := false
		if opened {
			ok = work()
			closeTextClipboard()
		}
		d.postToUI(func() {
			d.clipPending = false
			switch {
			case !opened:
				d.clipboardError("剪贴板被占用，请稍后重试")
			case !ok:
				d.clipboardError("剪贴板操作失败，请检查可用文本或远程剪贴板")
			default:
				finish()
			}
		})
	}()
	return true
}

func (d *nativeWindow) clipboardError(msg string) {
	if d.settingsDlg.open {
		d.settingsModalToast(msg)
		return
	}
	d.setToast(msg)
}

func (d *nativeWindow) copyForInput(text string, done func()) bool {
	if clipboardWriter != nil || !d.ready || d != nativeUI {
		writer := clipboardWriter
		if writer == nil {
			writer = setClipboardText
		}
		if writer(d.hwnd, text) {
			done()
			return true
		}
		d.clipboardError("复制失败：无法写入系统剪贴板")
		return false
	}
	return d.clipboardJob(func() bool { return writeOpenClipboard(text) }, done)
}

func (d *nativeWindow) readClipboardForInput(apply func(string) bool) bool {
	if clipboardTextReader != nil || !d.ready || d != nativeUI {
		reader := clipboardTextReader
		if reader == nil {
			reader = getClipboardText
		}
		text := reader(d.hwnd)
		return text != "" && apply(text)
	}
	target, mod, view := d.inputTarget(), d.app.module, d.app.api.viewID
	focus, _, _ := settingsGetFocus.Call()
	session := d.app.ssh.activeSession()
	var gen int
	if session != nil {
		gen = session.gen
	}
	var text string
	return d.clipboardJob(func() bool { text = readOpenClipboard(); return text != "" }, func() {
		now, _, _ := settingsGetFocus.Call()
		if focus != now || mod != d.app.module || target != d.inputTarget() || d.ime.active ||
			d.modal.open || d.settingsDlg.open || d.popup != 0 || d.explorerMenu.open ||
			(mod == moduleSQL && target.field.kind == "sql-find-input" && !d.find.open) ||
			(mod == moduleAPI && view != d.app.api.viewID) ||
			(mod == moduleSSH && (session == nil || session != d.app.ssh.activeSession() || gen != session.gen)) {
			d.setToast("输入目标已变化，已取消粘贴")
			return
		}
		if !apply(text) {
			d.setToast("无法粘贴到当前输入位置")
		}
	})
}

func (d *nativeWindow) copyClipboardNotice(text, message string) bool {
	return d.copyForInput(text, func() { d.setToast(message) })
}
