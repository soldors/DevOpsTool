package main

// D63–D74 · -live SSH/SFTP 的 UI 侧事件处理与动作接线。

import (
	"time"
	"unicode/utf8"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
)

// onLiveSSHOutput 只追加当前会话代次的终端数据。
func (d *nativeWindow) onLiveSSHOutput(uiID, generation int, data []byte) {
	sess := d.sshSessionByID(uiID)
	if sess == nil || sess.gen != generation {
		return
	}
	d.reclaim.lastOutput = time.Now()
	// P2-4：ZMODEM 检测发生在 VT 解析之前；协议字节绝不进入终端网格。
	data = d.sshZmodemFilterOutput(sess, data)
	if len(data) == 0 {
		if d.sshSessionVisibleInPanes(sess) {
			d.invalidateSSHOutput()
		}
		return
	}
	// 记录器接收穿过 ZMODEM 过滤后的原始终端字节（保留 ANSI，由后端清洗）。
	d.sshRecordOutput(sess, data)
	buf := append(sess.terminalTail, data...)
	end := 0
	for end < len(buf) && utf8.FullRune(buf[end:]) {
		_, size := utf8.DecodeRune(buf[end:])
		end += size
	}
	beforeCWD := sess.termCWD
	sshTermFeedVT(sess, string(buf[:end]))
	d.onTerminalCWDChanged(sess, beforeCWD)
	sess.terminalTail = append(sess.terminalTail[:0], buf[end:]...)
	// 同一帧内合并多次输出，绘制或跳转前重算命中（不主动抢滚动位置）。
	if d.app.ssh.find.open && d.app.ssh.find.query != "" && d.app.ssh.activeSession() == sess {
		d.app.ssh.find.dirty = true
	}
	if sess.grid == nil && len(sess.lines) > 2000 {
		trim := len(sess.lines) - 2000
		sess.lines = append([]sshLine(nil), sess.lines[trim:]...)
		sess.curRow = max(0, sess.curRow-trim)
	}
	if d.app.ssh.activeSession() == sess {
		d.resetSSHCursorBlink()
	}
	if d.sshSessionVisibleInPanes(sess) {
		d.invalidateSSHOutput()
	}
}

func (d *nativeWindow) invalidateSSHOutput() {
	if d.app.module == moduleSSH {
		d.sshOutputDirty = true
		d.invalidate()
	}
}

func (d *nativeWindow) onLiveSSHClosed(uiID, generation int, sid core.SSHID, err error) {
	b := d.sshLive
	if b == nil {
		return
	}
	b.mu.Lock()
	if b.uiToSSH[uiID] == sid {
		delete(b.uiToSSH, uiID)
	}
	b.mu.Unlock()
	// 会话已结束：释放为目录浏览缓存的 SFTP 通道（底层 SSH 客户端即将失效）。
	if b.browse != nil && sid != "" {
		b.browse.ReleaseClient(string(sid))
	}
	sess := d.sshSessionByID(uiID)
	if sess == nil || sess.gen != generation {
		return
	}
	d.cancelSSHWork(sess)
	// 阶段二修复：以适配器给出的关闭分类为准，而非 err 是否为空/EOF。
	// 远端正常退出 / 本地主动断开 → 终态，绝不自动重连；仅「意外中断」才考虑。
	kind := ssh.ClassifyClose(err)
	if sess.userDisconnected || kind == ssh.CloseLocal {
		sess.status = sshDisconnected
		sess.lines = append(sess.lines, sshLine{"连接已关闭。", "muted"})
		d.invalidateSSHOutput()
		return
	}
	if kind == ssh.CloseRemoteExit {
		sess.status = sshDisconnected
		sess.lines = append(sess.lines, sshLine{"远端会话已正常退出。", "muted"})
		d.invalidateSSHOutput()
		return
	}
	// 意外中断：记录原因；设置开启时尝试自动重连（代次隔离旧事件）。
	if err != nil {
		sess.lines = append(sess.lines, sshLine{"连接意外中断：" + sshErrText(err), "danger"})
	} else {
		sess.lines = append(sess.lines, sshLine{"连接意外中断。", "danger"})
	}
	if d.scheduleSSHAutoReconnect(sess) {
		d.invalidateSSHOutput()
		return
	}
	sess.status = sshDisconnected
	d.invalidateSSHOutput()
}

// finishInspectConnect 已信任主机：直接建立真实会话。
func (d *nativeWindow) finishInspectConnect(sess *sshSession, host *sshHost) {
	if d.sshLive != nil {
		sess.status = sshConnecting
		sess.lines = append(sess.lines, sshLine{"正在连接 " + host.host + ":" + host.port + " …", "muted"})
		d.sshLive.startSession(sess, host)
		d.invalidate()
	}
}

// onLiveBrowseDone 应用 SFTP 目录结果（按 UI 会话 + sftpGen 归属）。
func (d *nativeWindow) onLiveBrowseDone(owner browseOwner, listing *ssh.DirListing, state string, err error) {
	sess := d.sshSessionByID(owner.uiID)
	if sess == nil || !sess.sftpOpen || sess.status != sshConnected || sess.sftpGen != owner.generation {
		return
	}
	sess.sftpLoading = false
	if sess.sftpCancel != nil {
		sess.sftpCancel()
		sess.sftpCancel = nil
	}
	if state != "ready" || listing == nil {
		if sess.sftpHasPrev {
			// 路径跳转失败：恢复上一目录与列表，保留用户体验。
			d.restoreSFTPPrevPath(sess, "路径跳转失败，已保留当前目录")
			d.invalidate()
			return
		}
		sess.sftpEntries = nil
		sess.clearSFTPSelection()
		if err != nil {
			d.setToast("目录读取失败：" + sshErrText(err))
		}
		d.invalidate()
		return
	}
	sess.sftpHasPrev = false
	sess.sftpPrevEntries = nil
	sess.sftpEntries = sess.sftpEntries[:0]
	for _, e := range listing.Entries {
		sess.sftpEntries = append(sess.sftpEntries, sftpEntry{
			name: e.Name, isDir: e.IsDir, isSymlink: e.IsSymlink, size: e.Size,
			mode: uint32(e.Mode) & 0o7777, modTime: e.ModTime,
		})
	}
	// 路径以服务器解析的真实绝对路径为准（初次打开的 "." 变为 /root 等）；
	// 请求时的写法保留给在途动作比对目录。
	if listing.Path != "" && listing.Path != sess.sftpPath {
		sess.sftpShownFrom = sess.sftpPath
		sess.sftpPath = listing.Path
	}
	// 目录切换/刷新后滚动回到顶部并清除选中。
	sess.sftpScroll = 0
	sess.clearSFTPSelection()
	if listing.Truncated {
		d.setToast("目录条目过多，已截断显示")
	}
	d.invalidate()
}

// onLiveTransferState 应用下载终态（成功/失败/取消），保留原文件语义由服务处理。
func (d *nativeWindow) onLiveTransferState(uiID int, tid core.TransferID, state string, out *ssh.TransferOutcome, prog *ssh.TransferProgress, err *core.Error, gen ...int) {
	sess := d.sshSessionByID(uiID)
	if sess == nil || sess.sftpTrans == nil || sess.sftpTrans.id != tid || !sess.sftpTrans.pending {
		return
	}
	if len(gen) > 0 && sess.gen != gen[0] {
		return
	}
	if out != nil && sess.sftpTrans != nil && out.Upload {
		sess.sftpTrans.upload = true
	}
	switch state {
	case "running":
		sess.sftpTrans.pending = true
		if prog != nil && prog.Total > 0 {
			sess.sftpTrans.progress = float64(prog.Bytes) / float64(prog.Total)
		}
	case "succeeded":
		sess.sftpTrans.pending = false
		sess.sftpTrans.canceling = false
		sess.sftpTrans.err = ""
		sess.sftpTrans.progress = 1
		if out != nil {
			sess.sftpTrans.localPath = out.LocalPath
			if out.Upload {
				sess.sftpTrans.upload = true
			}
		}
	case "canceled":
		sess.sftpTrans.pending = false
		sess.sftpTrans.canceling = false
		sess.sftpTrans.canceled = true
	case "failed":
		sess.sftpTrans.pending = false
		sess.sftpTrans.canceling = false
		if sess.sftpTrans.upload && !sess.sftpTrans.overwrite && ssh.IsUploadTargetExists(err) {
			// 上传目标已存在（默认拒绝覆盖）：界面确认后以 Overwrite=true 重传。
			d.promptSFTPOverwrite(sess)
			d.invalidate()
			return
		}
		if err != nil {
			sess.sftpTrans.err = err.Message
		} else if sess.sftpTrans.upload {
			sess.sftpTrans.err = "上传失败"
		} else {
			sess.sftpTrans.err = "下载失败"
		}
	}
	if state != "running" {
		// 上传终态：成功刷新目录并推进队列；失败/取消清理队列。
		d.sftpUploadFinished(sess, state)
	}
	d.invalidate()
}

// refreshSFTPDir 按当前模式刷新目录（live 走 BrowseManager，Demo 保持模拟）。
func (d *nativeWindow) refreshSFTPDir(sess *sshSession) {
	if sess == nil {
		return
	}
	if d.sshLive != nil {
		host, ok := d.sftpLiveReady(sess, "读取目录")
		if !ok {
			sess.sftpLoading = false
			if sess.sftpHasPrev {
				d.restoreSFTPPrevPath(sess, "连接已变更，请重新连接")
			}

			return
		}
		// 请求在途期间保留旧条目（失败时恢复上一目录），列表显示加载态而非「（空目录）」。
		sess.sftpLoading = true
		d.sshLive.listDir(sess, host, sess.sftpPath)
		return
	}
	if sess.sftpEntries == nil {
		sess.sftpEntries = mockDirEntries("")
	}
}

// sanitizeTerminalOutput 把控制字符转为安全显示语义：// 保留 \n \t \r（\r 归一为换行前清理），丢弃其他 C0 控制字符（含 ESC 序列的起始）。
// sanitizeTerminalOutput 的单次调用语义由状态机实现承担（见 ssh_term_parser_windows.go）；
// 跨包输出请使用 session 上的 sshTermParser。
