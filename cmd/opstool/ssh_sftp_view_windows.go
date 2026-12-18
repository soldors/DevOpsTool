package main

// ssh_sftp_view_windows.go · SFTP 文件列表的排序/隐藏过滤、滚动与可编辑路径栏。
//
// 列表顺序：目录在前、文件在后，组内按名称不区分大小写升序；以 . 开头的
// 隐藏项默认不显示，打开「隐藏文件」后显示。路径栏点击进入原生单行 EDIT
// （createFlatEdit + 子类），Enter 跳转、Esc/失焦退出并还原有效路径。

import (
	"path"
	"sort"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

// sftpVisibleEntries 返回过滤隐藏项并排序后的条目视图（不修改原切片）。
func sftpVisibleEntries(sess *sshSession) []sftpEntry {
	if sess == nil {
		return nil
	}
	out := make([]sftpEntry, 0, len(sess.sftpEntries))
	for _, e := range sess.sftpEntries {
		if e.name == "." || e.name == ".." {
			continue
		}
		if !sess.sftpShowHidden && strings.HasPrefix(e.name, ".") {
			continue
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.isDir != b.isDir {
			return a.isDir
		}
		la, lb := strings.ToLower(a.name), strings.ToLower(b.name)
		if la != lb {
			return la < lb
		}
		return a.name < b.name
	})
	return out
}

// sftpChromeLayout 计算 SFTP 面板内路径栏/列表/底部传输条矩形（绘制与命中共用）。
func (d *nativeWindow) sftpChromeLayout(r wapi.RECT) (title, pathR, list, footer wapi.RECT, rowH int32) {
	px := d.px
	title = box(r.Left+px(14), r.Top+px(8), px(160), px(22))
	// 路径框右侧预留 56px 给「上级目录 / 刷新」图标按钮。
	pathR = box(r.Left+px(14), r.Top+px(38), max(0, r.Right-r.Left-px(28)-px(56)), px(26))
	rowH = px(32)
	top := pathR.Bottom + px(8)
	bottom := r.Bottom - px(70)
	if bottom < top {
		bottom = top
	}
	list = box(r.Left+px(10), top, max(0, r.Right-r.Left-px(30)), bottom-top)
	footer = box(r.Left+px(12), r.Bottom-px(60), max(0, r.Right-r.Left-px(24)), px(50))
	return
}

// sftpListRows 返回列表可视行数（至少 1）。
func (d *nativeWindow) sftpListRows(list wapi.RECT) int {
	rowH := d.px(32)
	if rowH <= 0 {
		return 1
	}
	return max(1, int((list.Bottom-list.Top)/rowH))
}

// sftpClampScroll 把当前滚动偏移夹紧到合法范围并返回最大偏移。
func (d *nativeWindow) sftpClampScroll(sess *sshSession, list wapi.RECT) int {
	if sess == nil {
		return 0
	}
	total := len(sftpVisibleEntries(sess))
	rows := d.sftpListRows(list)
	maxScroll := max(0, total-rows)
	if sess.sftpScroll < 0 {
		sess.sftpScroll = 0
	}
	if sess.sftpScroll > maxScroll {
		sess.sftpScroll = maxScroll
	}
	return maxScroll
}

// sftpScrollBy 按滚轮步进滚动 SFTP 列表（仅当鼠标位于 SFTP 面板内）。
func (d *nativeWindow) sftpScrollBy(sess *sshSession, delta int32) bool {
	if sess == nil || !sess.sftpOpen || sess.status != sshConnected {
		return false
	}
	term := d.sshTerminalRectForPanel()
	sftpRect := d.sshSFTPRect(term)
	_, _, list, _, _ := d.sftpChromeLayout(sftpRect)
	before := sess.sftpScroll
	steps := int(-delta) * 3 / 120
	if steps == 0 {
		if delta > 0 {
			steps = -1
		} else if delta < 0 {
			steps = 1
		}
	}
	sess.sftpScroll += steps
	d.sftpClampScroll(sess, list)
	return sess.sftpScroll != before
}

// SFTP 路径编辑输入框关联与子类。
var sftpPathOwners sync.Map
var sftpPathProcCB uintptr

func init() { sftpPathProcCB = syscall.NewCallback(sftpPathEditProc) }

// destroySFTPPathEdit 销毁路径编辑子窗（不残留浮动子窗）。
func (d *nativeWindow) destroySFTPPathEdit() {
	s := &d.app.ssh
	if s.sftpPathHwnd != 0 {
		hwnd := s.sftpPathHwnd
		s.sftpPathHwnd = 0
		sftpPathOwners.Delete(hwnd)
		destroyWindowW.Call(hwnd)
	}
}

// abortSFTPPathEdit 放弃路径编辑态并销毁编辑框（会话切换/关闭/收起时调用）。
func (d *nativeWindow) abortSFTPPathEdit() {
	if d == nil || d.app == nil {
		return
	}
	for _, sess := range d.app.ssh.sessions {
		if sess != nil {
			sess.sftpPathEditing = false
		}
	}
	d.destroySFTPPathEdit()
}

// beginSFTPPathEdit 点击路径栏进入编辑态并聚焦全选。
func (d *nativeWindow) beginSFTPPathEdit(sess *sshSession) {
	if sess == nil || sess.status != sshConnected || !sess.sftpOpen {
		return
	}
	s := &d.app.ssh
	sess.sftpPathEditing = true
	if d.hwnd == 0 {
		d.invalidate()
		return
	}
	if s.sftpPathHwnd == 0 {
		edit := d.createFlatEdit(d.hwnd, editAutoHScroll, flatEditUI)
		if edit == 0 {
			sess.sftpPathEditing = false
			return
		}
		sftpPathOwners.Store(edit, d)
		if ok, _, _ := editSubclass.Call(edit, sftpPathProcCB, 91, 0); ok == 0 {
			sftpPathOwners.Delete(edit)
			wapi.DestroyWindow(edit)
			sess.sftpPathEditing = false
			return
		}
		s.sftpPathHwnd = edit
	}
	text := sess.sftpPath
	wapi.SendMessageW(s.sftpPathHwnd, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(text))))
	d.syncSSHSFTPPathEdit(true)
	if s.sftpPathHwnd != 0 {
		wapi.SetFocus(s.sftpPathHwnd)
		wapi.SendMessageW(s.sftpPathHwnd, 0x00B1, 0, ^uintptr(0))
	}
	d.invalidate()
}

// cancelSFTPPathEdit 退出编辑态（保留当前有效路径不变）。
func (d *nativeWindow) cancelSFTPPathEdit(sess *sshSession) {
	if sess != nil {
		sess.sftpPathEditing = false
	}
	d.destroySFTPPathEdit()
	if d.hwnd != 0 {
		wapi.SetFocus(d.hwnd)
	}
	d.invalidate()
}

// syncSSHSFTPPathEdit 每帧同步路径编辑框显隐/几何；不满足条件即隐藏销毁。
func (d *nativeWindow) syncSSHSFTPPathEdit(allow bool) {
	s := &d.app.ssh
	hwnd := s.sftpPathHwnd
	if hwnd == 0 {
		return
	}
	sess := s.activeSession()
	if !allow || d.app.module != moduleSSH || sess == nil || !sess.sftpOpen ||
		sess.status != sshConnected || !sess.sftpPathEditing ||
		d.modal.open || d.confirm.open || d.settingsDlg.open || d.app.ssh.prompt.open || d.app.ssh.hostForm.open {
		if sess != nil {
			sess.sftpPathEditing = false
		}
		d.destroySFTPPathEdit()
		return
	}
	term := d.sshTerminalRectForPanel()
	sftpRect := d.sshSFTPRect(term)
	_, pathR, _, _, _ := d.sftpChromeLayout(sftpRect)
	if blockedRect(pathR) {
		sess.sftpPathEditing = false
		d.destroySFTPPathEdit()
		return
	}
	d.layoutFlatSingleLineEdit(hwnd, pathR, flatEditUI, 0)
	showWindowNative.Call(hwnd, 5)
	invalidateRect.Call(hwnd, 0, 1)
}

// applySFTPPathSubmit 处理路径栏 Enter：规范化绝对/相对路径并触发 listDir 跳转。
// 失败时由 onLiveBrowseDone 恢复上一目录与列表（保留当前列表 + toast）。
func (d *nativeWindow) applySFTPPathSubmit(sess *sshSession, input string) bool {
	if sess == nil {
		return false
	}
	p := strings.TrimSpace(input)
	if p == "" {
		d.cancelSFTPPathEdit(sess)
		return false
	}
	norm := strings.ReplaceAll(p, "\\", "/")
	if !strings.HasPrefix(norm, "/") {
		if norm == "." || norm == ".." || sess.sftpPath == "" || sess.sftpPath == "." {
			norm = path.Clean(norm)
		} else {
			norm = path.Join(sess.sftpPath, norm)
		}
	} else {
		norm = path.Clean(norm)
	}
	if norm == "" || norm == "." {
		norm = "."
	}
	prev := sess.sftpPath
	if norm == prev {
		d.cancelSFTPPathEdit(sess)
		return true
	}
	sess.sftpPrevPath = prev
	sess.sftpPrevEntries = append([]sftpEntry(nil), sess.sftpEntries...)
	sess.sftpHasPrev = true
	sess.sftpPath = norm
	sess.sftpScroll = 0
	sess.sftpPathEditing = false
	d.destroySFTPPathEdit()
	if d.hwnd != 0 {
		wapi.SetFocus(d.hwnd)
	}
	sess.sftpGen++
	if d.sshLive != nil {
		d.refreshSFTPDir(sess)
	} else {
		// 演示/离屏模式没有真实远端可校验：接受路径并保留当前列表（live 失败会回退）。
		sess.sftpHasPrev = false
		sess.sftpPrevEntries = nil
	}
	d.invalidate()
	return true
}

// restoreSFTPPrevPath 恢复路径跳转前的目录与条目（失败保留当前列表）。
func (d *nativeWindow) restoreSFTPPrevPath(sess *sshSession, message string) {
	if sess == nil || !sess.sftpHasPrev {
		return
	}
	sess.sftpPath = sess.sftpPrevPath
	sess.sftpEntries = append(sess.sftpEntries[:0], sess.sftpPrevEntries...)
	sess.sftpHasPrev = false
	sess.sftpPrevEntries = nil
	sess.sftpScroll = 0
	if message != "" {
		d.setToast(message)
	}
}

// sftpPathEditProc 处理 Enter 跳转 / Esc 退出 / 失焦退出。
func sftpPathEditProc(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	var d *nativeWindow
	if v, ok := sftpPathOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	if msg == 0x0082 { // WM_NCDESTROY
		sftpPathOwners.Delete(hwnd)
		if d != nil && d.app != nil && d.app.ssh.sftpPathHwnd == hwnd {
			d.app.ssh.sftpPathHwnd = 0
		}
	}
	if d == nil || d.app == nil {
		ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
		return ret
	}
	switch msg {
	case 0x0100: // WM_KEYDOWN
		switch wParam {
		case vkEscape:
			d.cancelSFTPPathEdit(d.app.ssh.activeSession())
			return 0
		case vkReturn:
			d.applySFTPPathSubmit(d.app.ssh.activeSession(), nativeEditText(hwnd))
			return 0
		}
	case 0x0102: // WM_CHAR: 吞掉 Tab 与回车换行
		if wParam == '\t' || wParam == '\r' || wParam == '\n' {
			return 0
		}
	case 0x0008: // WM_KILLFOCUS：失焦退出编辑态（路径不改变）
		if sess := d.app.ssh.activeSession(); sess != nil && sess.sftpPathEditing {
			sess.sftpPathEditing = false
			showWindowNative.Call(hwnd, 0)
			d.invalidate()
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
}
