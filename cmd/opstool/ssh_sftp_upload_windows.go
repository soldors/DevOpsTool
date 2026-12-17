package main

// ssh_sftp_upload_windows.go · SFTP 上传入口（工具栏选择文件 + 系统拖拽 WM_DROPFILES）。
//
// 上传走真实 SFTP 流式通道（TransferManager.Upload），进度/终态/取消复用
// sftpTransfer 状态与底部进度条；多文件拖拽逐个上传，已有传输进行中时给出
// 明确提示，不静默覆盖。每文件自动进入 sftpPostDrop/startSFTPUpload。

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/ssh"
)

var (
	shell32Proc         = syscall.NewLazyDLL("shell32.dll")
	dragAcceptFilesProc = shell32Proc.NewProc("DragAcceptFiles")
	dragQueryFileWProc  = shell32Proc.NewProc("DragQueryFileW")
	dragQueryPointProc  = shell32Proc.NewProc("DragQueryPoint")
	dragFinishProc      = shell32Proc.NewProc("DragFinish")
)

const wmDropFiles = 0x0233

// sshSFTPFilePicker 可注入的本地文件选择入口（测试避免弹起真实对话框）。
var sshSFTPFilePicker func(title string) (string, bool)

// pickLocalUploadFile 使用系统 GetOpenFileNameW 选择本地文件。
func pickLocalUploadFile(title string) (string, bool) {
	if sshSFTPFilePicker != nil {
		return sshSFTPFilePicker(title)
	}
	buf := make([]uint16, 1024)
	filter := "所有文件 (*.*)\x00*.*\x00\x00"
	var initialDir *uint16
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		initialDir = mustUTF16(home)
	}
	ofn := openFileNameW{
		filter:      mustUTF16(filter),
		filterIndex: 1,
		file:        &buf[0],
		maxFile:     uint32(len(buf)),
		initialDir:  initialDir,
		title:       mustUTF16(title),
		flags:       ofnFileMustExist | ofnPathMustExist | ofnNoChangeDir | ofnExplorer,
	}
	ofn.structSize = uint32(unsafe.Sizeof(ofn))
	ofn.instance = wapi.GetModuleHandleW("")
	ret, _, _ := getOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		return "", false
	}
	p := utf16PtrToString(&buf[0])
	if p == "" {
		return "", false
	}
	return p, true
}

// enableWindowDropFiles 为主窗口启用文件拖放接收（WM_DROPFILES）。
func enableWindowDropFiles(hwnd uintptr) {
	if hwnd != 0 {
		dragAcceptFilesProc.Call(hwnd, 1)
	}
}

// sftpJoinRemote 把文件名拼到当前远端目录（保留 / 根与 . 相对路径语义）。
func sftpJoinRemote(dir, name string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" || dir == "." {
		return name
	}
	if dir == "/" {
		return "/" + name
	}
	return strings.TrimRight(dir, "/") + "/" + name
}

// sftpPickAndUpload 工具栏「上传」：选择本地文件并开始上传。
func (d *nativeWindow) sftpPickAndUpload() {
	sess := d.app.ssh.activeSession()
	if sess == nil || sess.status != sshConnected || !sess.sftpOpen {
		d.setToast("请先连接主机并展开 SFTP 面板")
		d.invalidate()
		return
	}
	if sess.sftpTrans != nil && sess.sftpTrans.pending {
		d.setToast("已有传输进行中，请等待完成或取消后再上传")
		d.invalidate()
		return
	}
	p, ok := pickLocalUploadFile("上传文件到 SSH 主机")
	if !ok || p == "" {
		return
	}
	d.startSFTPUpload(sess, p, false)
}

// startSFTPUpload 校验并把本地文件上传到当前 SFTP 目录。
func (d *nativeWindow) startSFTPUpload(sess *sshSession, localPath string, overwrite bool) bool {
	if sess == nil || sess.status != sshConnected || !sess.sftpOpen {
		return false
	}
	if d.sshLive == nil {
		d.setToast("当前非真实 SSH 会话，无法上传")
		d.invalidate()
		return false
	}
	if sess.sftpTrans != nil && sess.sftpTrans.pending {
		d.setToast("已有传输进行中，请等待完成或取消后再上传")
		d.invalidate()
		return false
	}
	host := d.sshHostByID(sess.hostID)
	if host == nil {
		d.setToast("主机不存在，无法上传")
		d.invalidate()
		return false
	}
	remote := sftpJoinRemote(sess.sftpPath, filepath.Base(localPath))
	return d.beginSFTPUpload(sess, host, localPath, remote, overwrite)
}

// beginSFTPUpload 以确定的本地/远端路径发起上传；目标已存在时弹覆盖确认。
func (d *nativeWindow) beginSFTPUpload(sess *sshSession, host *sshHost, localPath, remotePath string, overwrite bool) bool {
	sess = d.sshSessionByID(sess.id)
	if sess == nil || sess.status != sshConnected || !sess.sftpOpen {
		return false
	}
	if sess.sftpTrans != nil && sess.sftpTrans.pending {
		d.setToast("已有传输进行中，请等待完成或取消后再上传")
		d.invalidate()
		return false
	}
	st, err := os.Lstat(localPath)
	if err != nil {
		d.setToast("无法读取本地文件：" + filepath.Base(localPath))
		d.invalidate()
		return false
	}
	if st.IsDir() {
		d.setToast("暂仅支持上传文件，不支持目录")
		d.invalidate()
		return false
	}
	id, uerr := d.sshLive.upload(sess, host, localPath, remotePath, overwrite)
	if uerr != nil {
		if ssh.IsUploadTargetExists(uerr) && !overwrite {
			d.promptSFTPOverwrite(sess.id, sess.gen, sess.hostID, localPath, remotePath)
			d.invalidate()
			return false
		}
		d.setToast("无法开始上传：" + sshErrText(uerr))
		d.invalidate()
		return false
	}
	sess.sftpTrans = &sftpTransfer{
		id: id, name: filepath.Base(remotePath), upload: true, overwrite: overwrite,
		remotePath: remotePath, pending: true, localPath: localPath,
	}
	d.setToast("开始上传 " + filepath.Base(remotePath))
	d.invalidate()
	return true
}

// promptSFTPOverwrite 目标已存在时弹出覆盖确认；确认后以 Overwrite=true 重传。
func (d *nativeWindow) promptSFTPOverwrite(uiID, gen int, hostID, localPath, remotePath string) {
	if d.hwnd == 0 || d.confirm.open {
		return
	}
	name := filepath.Base(remotePath)
	d.showConfirmWith("覆盖远端文件", "远端已存在「"+name+"」，是否覆盖？", "覆盖", func() {
		cur := d.sshSessionByID(uiID)
		if cur == nil || cur.gen != gen || cur.status != sshConnected || !cur.sftpOpen {
			return
		}
		h := d.sshHostByID(cur.hostID)
		if h == nil {
			return
		}
		d.beginSFTPUpload(cur, h, localPath, remotePath, true)
	})
}

// handleDropFiles 处理 WM_DROPFILES：仅「SSH + 已连接 + SFTP 展开 + 点在面板内」接收。
// 调用方保证 DragFinish 在 defer 中释放 hDrop。
func (d *nativeWindow) handleDropFiles(hDrop uintptr) {
	if hDrop == 0 {
		return
	}
	defer dragFinishProc.Call(hDrop)
	if d == nil || d.app == nil || d.app.module != moduleSSH || d.closed ||
		d.modal.open || d.confirm.open || d.settingsDlg.open || d.app.ssh.prompt.open ||
		d.app.ssh.hostForm.open || d.app.ssh.downloadsOpen {
		return
	}
	sess := d.app.ssh.activeSession()
	if sess == nil || sess.status != sshConnected || !sess.sftpOpen {
		return
	}
	var pt wapi.POINT
	if ok, _, _ := dragQueryPointProc.Call(hDrop, uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return
	}
	term := d.sshTerminalRectForPanel()
	sftpRect := d.sshSFTPRect(term)
	if !inside(sftpRect, pt.X, pt.Y) {
		return
	}
	count, _, _ := dragQueryFileWProc.Call(hDrop, 0xFFFFFFFF, 0, 0)
	if count == 0 {
		return
	}
	var files []string
	for i := uintptr(0); i < count; i++ {
		n, _, _ := dragQueryFileWProc.Call(hDrop, i, 0, 0)
		if n == 0 {
			continue
		}
		buf := make([]uint16, int(n)+1)
		dragQueryFileWProc.Call(hDrop, i, uintptr(unsafe.Pointer(&buf[0])), n+1)
		p := utf16PtrToString(&buf[0])
		if p == "" {
			continue
		}
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		if st.IsDir() {
			d.setToast("暂仅支持上传文件，不支持目录：" + filepath.Base(p))
			continue
		}
		files = append(files, p)
	}
	if len(files) == 0 {
		d.invalidate()
		return
	}
	if d.sshLive == nil {
		d.setToast("当前非真实 SSH 会话，无法上传")
		d.invalidate()
		return
	}
	if sess.sftpTrans != nil && sess.sftpTrans.pending {
		d.setToast("已有传输进行中，请等待完成或取消后再拖入文件")
		d.invalidate()
		return
	}
	// 单任务队列：先传第一个，其余在成功后依次继续。
	first := files[0]
	sess.sftpQueue = append(sess.sftpQueue[:0], files[1:]...)
	if !d.startSFTPUpload(sess, first, false) {
		// 目标已存在会弹覆盖确认：保留队列，确认后继续；纯失败则清空。
		if sess.sftpTrans == nil || !sess.sftpTrans.pending {
			if !d.confirm.open {
				sess.sftpQueue = nil
			}
		}
	}
	d.invalidate()
}

// sftpUploadQueueNext 上传成功后继续队列中的下一个文件。
func (d *nativeWindow) sftpUploadQueueNext(sess *sshSession) {
	if sess == nil || len(sess.sftpQueue) == 0 {
		return
	}
	if sess.status != sshConnected || !sess.sftpOpen {
		sess.sftpQueue = nil
		return
	}
	next := sess.sftpQueue[0]
	sess.sftpQueue = sess.sftpQueue[1:]
	if !d.startSFTPUpload(sess, next, false) {
		if sess.sftpTrans == nil || !sess.sftpTrans.pending {
			if !d.confirm.open {
				sess.sftpQueue = nil
			}
		}
	}
}

// sftpTransferStatusText 返回底部传输卡的文案（区分下载/上传方向与结果）。
func sftpTransferStatusText(t *sftpTransfer) string {
	if t == nil {
		return ""
	}
	verb := "下载"
	if t.upload {
		verb = "上传"
	}
	switch {
	case t.canceling:
		return "正在取消" + verb + "…"
	case t.canceled:
		return "已取消" + verb
	case t.err != "":
		return verb + "失败：" + t.err
	case t.pending:
		return "正在" + verb + " " + t.name
	default:
		return verb + "完成 " + t.name
	}
}

// sftpDropTargetAt 返回可接收拖放上传的会话（用于拖放命中与测试）。
func (d *nativeWindow) sftpDropTargetAt(x, y int32) *sshSession {
	if d == nil || d.app == nil || d.app.module != moduleSSH || d.closed ||
		d.modal.open || d.confirm.open || d.settingsDlg.open || d.app.ssh.prompt.open ||
		d.app.ssh.hostForm.open || d.app.ssh.downloadsOpen {
		return nil
	}
	sess := d.app.ssh.activeSession()
	if sess == nil || sess.status != sshConnected || !sess.sftpOpen {
		return nil
	}
	term := d.sshTerminalRectForPanel()
	sftpRect := d.sshSFTPRect(term)
	if !inside(sftpRect, x, y) {
		return nil
	}
	return sess
}

// sftpUploadFinished 上传终态清理与队列推进（由 onLiveTransferState 调用）。
func (d *nativeWindow) sftpUploadFinished(sess *sshSession, state string) {
	if sess == nil || sess.sftpTrans == nil || !sess.sftpTrans.upload {
		return
	}
	switch state {
	case "succeeded":
		if sess.sftpOpen {
			sess.sftpGen++
			d.refreshSFTPDir(sess)
		}
		d.sftpUploadQueueNext(sess)
	default:
		// 失败/取消：清空待传队列，不静默继续。
		sess.sftpQueue = nil
	}
}
