package main

// D63–D74 · -live SSH/SFTP 的 UI 侧事件处理与动作接线。

import (
	"strings"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
)

// onLiveSSHOutput 追加真实终端输出（按 sshID + 代次归属；控制字符安全显示）。
func (d *nativeWindow) onLiveSSHOutput(sid core.SSHID, data []byte) {
	b := d.sshLive
	if b == nil {
		return
	}
	b.mu.Lock()
	uiID, ok := b.sshToUI[sid]
	b.mu.Unlock()
	if !ok {
		return
	}
	sess := d.sshSessionByID(uiID)
	if sess == nil {
		return
	}
	text := sanitizeTerminalOutput(string(data))
	if text == "" {
		return
	}
	sess.lines = append(sess.lines, sshLine{text, ""})
	if len(sess.lines) > 2000 {
		sess.lines = sess.lines[len(sess.lines)-2000:]
	}
	d.invalidate()
}

// onLiveSSHClosed 处理会话关闭终态（远端断开/错误）。
func (d *nativeWindow) onLiveSSHClosed(sid core.SSHID, err error) {
	b := d.sshLive
	if b == nil {
		return
	}
	b.mu.Lock()
	uiID, ok := b.sshToUI[sid]
	delete(b.sshToUI, sid)
	for k, v := range b.uiToSSH {
		if v == sid {
			delete(b.uiToSSH, k)
		}
	}
	b.mu.Unlock()
	if !ok {
		return
	}
	sess := d.sshSessionByID(uiID)
	if sess == nil {
		return
	}
	sess.status = sshDisconnected
	if err != nil {
		sess.lines = append(sess.lines, sshLine{"连接已断开：" + sshErrText(err), "danger"})
	} else {
		sess.lines = append(sess.lines, sshLine{"连接已关闭。", "muted"})
	}
	d.invalidate()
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
func (d *nativeWindow) onLiveBrowseDone(uiID int, listing *ssh.DirListing, state string, err *core.Error) {
	sess := d.sshSessionByID(uiID)
	if sess == nil || !sess.sftpOpen {
		return
	}
	if state != "ready" || listing == nil {
		sess.sftpEntries = nil
		if err != nil {
			d.setToast("目录读取失败：" + err.Message)
		}
		d.invalidate()
		return
	}
	sess.sftpEntries = sess.sftpEntries[:0]
	for _, e := range listing.Entries {
		sess.sftpEntries = append(sess.sftpEntries, sftpEntry{name: e.Name, isDir: e.IsDir, size: e.Size})
	}
	if listing.Truncated {
		d.setToast("目录条目过多，已截断显示")
	}
	d.invalidate()
}

// onLiveTransferState 应用下载终态（成功/失败/取消），保留原文件语义由服务处理。
func (d *nativeWindow) onLiveTransferState(uiID int, tid core.TransferID, state string, out *ssh.TransferOutcome, prog *ssh.TransferProgress, err *core.Error) {
	sess := d.sshSessionByID(uiID)
	if sess == nil || sess.sftpTrans == nil {
		return
	}
	switch state {
	case "running":
		sess.sftpTrans.pending = true
		if prog != nil && prog.Total > 0 {
			sess.sftpTrans.progress = float64(prog.Bytes) / float64(prog.Total)
		}
	case "succeeded":
		sess.sftpTrans.pending = false
		sess.sftpTrans.progress = 1
		if out != nil {
			sess.sftpTrans.localPath = out.LocalPath
		}
	case "canceled":
		sess.sftpTrans.pending = false
		sess.sftpTrans.err = "已取消（已保留原文件）"
	case "failed":
		sess.sftpTrans.pending = false
		if err != nil {
			sess.sftpTrans.err = err.Message
		} else {
			sess.sftpTrans.err = "下载失败"
		}
	}
	d.invalidate()
}

// refreshSFTPDir 按当前模式刷新目录（live 走 BrowseManager，Demo 保持模拟）。
func (d *nativeWindow) refreshSFTPDir(sess *sshSession) {
	if sess == nil {
		return
	}
	if d.sshLive != nil {
		host := d.sshHostByID(sess.hostID)
		if host == nil {
			return
		}
		sess.sftpEntries = nil
		d.sshLive.listDir(sess, host, sess.sftpPath)
		return
	}
	if sess.sftpEntries == nil {
		sess.sftpEntries = mockDirEntries("")
	}
}

// sanitizeTerminalOutput 把控制字符转为安全显示语义：// 保留 \n \t \r（\r 归一为换行前清理），丢弃其他 C0 控制字符（含 ESC 序列的起始）。
func sanitizeTerminalOutput(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r == '\r':
			// 回车：忽略（避免覆盖已绘制的行；简化安全显示）
		case r < 0x20 || r == 0x7f:
			// 其他控制字符（含 ANSI ESC）不进入可执行/绘制语义，丢弃。
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
