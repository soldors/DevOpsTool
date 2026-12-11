package main

// ssh_host_behavior_windows.go · 主机单击/双击语义与会话标签编号。
//
// 单击：仅选中；该主机已有会话则切到该标签（不新建「已断开」僵尸标签）。
// 双击（或右键「连接」）：新建会话并立即发起连接。

// sshActivateHostSession 激活该主机已存在的会话；没有会话时仅保持选中。
func (d *nativeWindow) sshActivateHostSession(hostID string) {
	s := &d.app.ssh
	s.hostSel = d.sshHostIndexByID(hostID)
	for i, sess := range s.sessions {
		if sess.hostID == hostID {
			s.active = i
			d.invalidate()
			return
		}
	}
	d.invalidate()
}

// sshOpenHostSession 新建会话并立即连接（双击 / 右键连接）。
func (d *nativeWindow) sshOpenHostSession(hostID string) {
	d.newSSHSession(hostID)
	if sess := d.app.ssh.activeSession(); sess != nil {
		sess.status = sshIdle
		d.connectSSH(sess)
	}
}

// sshSessionTitleFor 生成同主机多开时的标签名：host、host #2、host #3 …
func sshSessionTitleFor(existing []*sshSession, hostID string) string {
	n := 0
	for _, sess := range existing {
		if sess.hostID == hostID {
			n++
		}
	}
	if n == 0 {
		return hostID
	}
	return hostID + " #" + itoa(n+1)
}
