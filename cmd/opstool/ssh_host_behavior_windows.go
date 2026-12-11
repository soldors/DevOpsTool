package main

// ssh_host_behavior_windows.go · 主机单击/双击语义与会话标签编号。
//
// 单击：仅选中；该主机已有会话则切到该标签（不新建「已断开」僵尸标签）。
// 双击：打开已有会话，或在没有会话时新建并连接。

// sshActivateHostSession 优先激活已连接的会话，其次选择正在连接的会话。
func (d *nativeWindow) sshActivateHostSession(hostID string) *sshSession {
	s := &d.app.ssh
	s.hostSel = d.sshHostIndexByID(hostID)
	d.invalidate()
	if current := s.activeSession(); current != nil && current.hostID == hostID && current.status == sshConnected {
		return current
	}
	selected := -1
	for i, sess := range s.sessions {
		if sess.hostID != hostID {
			continue
		}
		if sess.status == sshConnected {
			selected = i
			break
		}
		if selected < 0 || sess.status == sshConnecting || sess.status == sshAwaitTrust {
			selected = i
		}
	}
	if selected < 0 {
		return nil
	}
	s.active = selected
	return s.sessions[selected]
}

func (d *nativeWindow) onSSHHostDoubleClick(x, y int32) bool {
	if d.modal.open || d.app.ssh.prompt.open {
		return false
	}
	hit, ok := d.hits.at(x, y)
	if !ok {
		return false
	}
	switch hit.action.kind {
	case "ssh-host-open", "ssh-host-probe":
		// 小按钮已经在第一次抬起时执行。
		return true
	case "ssh-host":
		if d.sshHostByID(hit.action.a) == nil {
			return true
		}
		d.app.ssh.downloadsOpen = false
		sess := d.sshActivateHostSession(hit.action.a)
		switch {
		case sess == nil:
			d.sshOpenHostSession(hit.action.a)
		case sess.status == sshConnected:
			d.sshTermFocusViewport(sess)
		case sess.status != sshConnecting && sess.status != sshAwaitTrust:
			d.reconnectSSH()
		}
		return true
	default:
		return false
	}
}

// sshOpenHostSession 新建会话并立即连接。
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
