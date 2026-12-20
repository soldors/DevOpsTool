package main

import (
	"strings"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core"
	"opstool/internal/core/sshcfg"
)

func sshMenuSection(label string) explorerMenuEntry {
	return explorerMenuEntry{label: label, section: true}
}

func (d *nativeWindow) sshActiveSessions() bool {
	for _, sess := range d.app.ssh.sessions {
		if sess.status == sshConnected || sess.status == sshConnecting || sess.status == sshAwaitTrust || sess.autoReconnectCancel != nil {
			return true
		}
	}
	return false
}

func (d *nativeWindow) openSSHNewMenu() {
	r := d.app.ssh.sidebar.newAnchor
	pt := wapi.POINT{X: r.Left, Y: r.Bottom + d.px(4)}
	if d.hwnd != 0 {
		wapi.ClientToScreen(d.hwnd, &pt)
	}
	d.openContextMenu([]explorerMenuEntry{
		{label: "新建主机", kind: "new", icon: menuIconPlus},
		{label: "新建分组", kind: "new-group", icon: menuIconFolder},
	}, pt.X, pt.Y, func(choice string) { d.handleSSHHostMenu("", choice) })
}

func (d *nativeWindow) sshMoveGroupItems(host *sshHost) []explorerMenuEntry {
	items := []explorerMenuEntry{}
	for _, name := range append(d.app.ssh.sshGroupNames(), "") {
		label := name
		if label == "" {
			label = "未分组"
		}
		current := strings.TrimSpace(host.Group) == name
		items = append(items, explorerMenuEntry{label: label, kind: "move-group:" + name, checked: current, disabled: current})
	}
	return append(items, explorerMenuEntry{sep: true}, explorerMenuEntry{label: "新建分组并移入...", kind: "move-new", icon: menuIconPlus})
}

func (d *nativeWindow) sshHostMenu(host *sshHost) (string, []explorerMenuEntry) {
	disconnect := explorerMenuEntry{label: "断开全部会话", kind: "disconnect", icon: menuIconDisconnect, disabled: !d.sshActiveSessions()}
	if host == nil {
		return "", []explorerMenuEntry{
			{label: "新建主机...", kind: "new", icon: menuIconPlus},
			{label: "刷新", kind: "refresh", icon: menuIconRefresh},
			disconnect,
		}
	}
	auth := "密码"
	if host.authKind == sshAuthKey {
		auth = "私钥"
	}
	return host.name + " · SSH (" + auth + ")", []explorerMenuEntry{
		sshMenuSection("连接"),
		{label: "连接终端", kind: "connect", shortcut: "Enter", icon: menuIconPlay},
		{label: "新建会话", kind: "new-session", shortcut: "Ctrl+Shift+Enter", icon: menuIconPlus},
		{label: "测试连接", kind: "probe", icon: menuIconRefresh},
		{label: "编辑主机...", kind: "edit", icon: menuIconEdit},
		{label: "复制 SSH 命令", kind: "copy", icon: menuIconCopy},
		{sep: true},
		sshMenuSection("会话与工具"),
		{label: "SFTP 文件传输", kind: "sftp", icon: menuIconFolder},
		{label: "复制主机配置", kind: "duplicate", icon: menuIconCopy},
		{label: "查看主机指纹", kind: "fingerprint", icon: menuIconInfo},
		{sep: true},
		sshMenuSection("管理"),
		{label: "移动到分组", kind: "move-group", icon: menuIconFolder, children: d.sshMoveGroupItems(host)},
		{label: "新建主机...", kind: "new", icon: menuIconPlus},
		disconnect,
		{sep: true},
		sshMenuSection("危险操作"),
		{label: "删除主机...", kind: "delete", danger: true, icon: menuIconTrash},
	}
}

func (d *nativeWindow) openSSHHostContextMenu(x, y int32) bool {
	if d.app.module != moduleSSH || d.modal.open || d.confirm.open || d.app.ssh.prompt.open ||
		!inside(d.app.ssh.sidebar.view, x, y) {
		return false
	}
	hit, _ := d.hits.at(x, y)
	d.openSSHSidebarMenu(hit.action, x, y)
	return true
}

func (d *nativeWindow) openSSHSidebarMenu(a action, x, y int32) {
	s := &d.app.ssh
	screen := wapi.POINT{X: x, Y: y}
	if d.hwnd != 0 {
		wapi.ClientToScreen(d.hwnd, &screen)
	}
	switch s.sidebar.tab {
	case sshSidebarSnippets:
		if item := d.sshSnippetByID(a.a); a.kind == "ssh-snippet" && item != nil {
			id := item.ID
			d.openTitledContextMenu(item.Name, []explorerMenuEntry{
				{label: "编辑片段...", kind: "edit", icon: menuIconEdit},
				{label: "重命名...", kind: "rename", icon: menuIconEdit},
				{sep: true},
				{label: "删除片段...", kind: "delete", danger: true, icon: menuIconTrash},
			}, screen.X, screen.Y, func(choice string) {
				switch choice {
				case "edit":
					d.openSSHSnippet(id)
				case "rename":
					if existing := d.sshSnippetByID(id); existing != nil {
						d.showModalValidated(modalInput, "重命名命令片段", "片段名称", existing.Name, "", false, "", "", "保存",
							func(v string) string {
								if strings.TrimSpace(v) == "" {
									return "请输入片段名称"
								}
								if !d.saveSSHSnippet(id, v, existing.Command) {
									return "保存失败"
								}
								return ""
							}, nil)
					}
				case "delete":
					d.showSSHDeleteConfirm("删除命令片段", "确定删除这个命令片段吗？", "删除", func() { d.removeSSHSnippet(id) })
				}
			})
		} else {
			d.openContextMenu([]explorerMenuEntry{{label: "新建命令片段...", kind: "new", icon: menuIconPlus}}, screen.X, screen.Y,
				func(string) { d.openSSHSnippet("") })
		}
	case sshSidebarHistory:
		if a.kind == "ssh-history" {
			s.sidebar.historySel = a.a
			d.invalidate()
		}
		d.openContextMenu([]explorerMenuEntry{{label: "清空连接历史...", kind: "clear", icon: menuIconTrash, danger: true, disabled: len(s.sidebar.History) == 0}},
			screen.X, screen.Y, func(string) {
				d.showSSHDeleteConfirm("清空连接历史", "确定清空全部 SSH 连接历史吗？", "清空", func() {
					next := s.sidebar.sshSidebarData
					next.History = nil
					if d.updateSSHSidebar(next) {
						s.sidebar.historySel = ""
					}
				})
			})
	default:
		if a.kind == "ssh-group" {
			title, items := d.sshGroupMenu(a.a)
			group := a.a
			d.openTitledContextMenu(title, items, screen.X, screen.Y, func(choice string) {
				d.handleSSHGroupMenu(group, choice)
			})
			return
		}
		id := ""
		if a.kind == "ssh-host" || a.kind == "ssh-host-more" {
			id = a.a
			s.hostSel = d.sshHostIndexByID(id)
			d.invalidate()
		}
		title, items := d.sshHostMenu(d.sshHostByID(id))
		d.openTitledContextMenu(title, items, screen.X, screen.Y, func(choice string) { d.handleSSHHostMenu(id, choice) })
	}
}

func (d *nativeWindow) handleSSHHostMenu(id, choice string) {
	switch choice {
	case "move-new":
		d.showSSHGroupNameForm("", id)
		return
	case "new-group":
		d.handleSSHGroupMenu("", "new-group")
		return
	case "new":
		d.openSSHHostForm()
	case "refresh":
		d.refreshSSHHosts()
	case "disconnect":
		// 断开该主机名下全部活跃会话（其余主机不受影响）。
		for _, sess := range d.app.ssh.sessions {
			if sess.hostID != id {
				continue
			}
			if sess.status == sshConnected || sess.status == sshConnecting || sess.status == sshAwaitTrust || sess.autoReconnectCancel != nil {
				d.disconnectSSH(sess)
			}
		}
	}
	host := d.sshHostByID(id)
	if host == nil {
		return
	}
	if name, ok := strings.CutPrefix(choice, "move-group:"); ok {
		d.moveSSHHostToGroup(id, name, false)
		return
	}
	switch choice {
	case "connect":
		d.sshConnectOrActivate(id)
	case "new-session":
		// 强制新建独立会话并立即连接（不受已有会话影响）。
		d.sshOpenHostSession(id)
	case "probe":
		d.probeSSHHost(id)
	case "edit":
		d.openSSHHostEditForm(id)
	case "copy":
		d.sshCopy(sshCopyCommand(*host), "已复制 SSH 命令")
	case "sftp":
		d.sshConnectOrActivate(id)
		if sess := d.app.ssh.activeSession(); sess != nil && sess.hostID == id && !sess.sftpOpen {
			sess.sftpOpen = true
			if sess.status == sshConnected {
				d.refreshSFTPDir(sess)
			}
			d.invalidate()
		}
	case "duplicate":
		d.duplicateSSHHost(*host)
	case "fingerprint":
		msg := "尚未建立信任。首次连接时会显示主机指纹供核对。"
		if d.sshLive != nil && d.sshLive.trust != nil {
			if state, rec := d.sshLive.trust.Check(host.host, atoiPos(host.port)); state == sshcfg.TrustConfirmed {
				msg = rec.Host + "\n" + rec.Algorithm + "\n" + rec.Fingerprint
			}
		}
		d.showConfirm(confirmReadOnly, "主机指纹 · "+host.name, msg, "确定", 0)
	case "delete":
		d.showSSHDeleteConfirm("删除 SSH 主机", "确定删除「"+host.name+"」吗？该主机的全部会话将关闭。", "删除", func() { d.deleteSSHHost(id) })
	}
}

func (d *nativeWindow) refreshSSHHosts() {
	if d.liveDataDir != "" {
		id := ""
		if host := d.sshEmptyTarget(); host != nil {
			id = host.id
		}
		d.loadLiveSSHHosts(d.liveDataDir)
		if d.sshHostsErr != nil {
			return
		}
		d.app.ssh.hostSel = d.sshHostIndexByID(id)
	}
	d.setToast("主机列表已刷新")
	d.invalidate()
}

func (d *nativeWindow) duplicateSSHHost(host sshHost) {
	base := host.name + " 副本"
	host.name = base
	s := &d.app.ssh
	nameUsed := func(name string) bool {
		for _, h := range s.hosts {
			if h.name == name || h.id == name {
				return true
			}
		}
		return false
	}
	for n := 2; nameUsed(host.name); n++ {
		host.name = base + " " + itoa(n)
	}
	host.id = host.name
	var copiedRef core.CredentialRef
	if d.live != nil && d.live.creds != nil && strings.HasPrefix(host.credRef, "cred://ssh/") {
		ref := core.CredentialRef(d.availableSSHCredentialRef(host.name))
		err := d.live.creds.Copy(core.CredentialRef(host.credRef), ref)
		if err != nil && !core.IsKind(err, core.ErrNotFound) {
			d.setToast("无法复制 SSH 凭据")
			return
		}
		if err == nil {
			copiedRef = ref
			host.credRef = string(ref)
		}
	}
	s.hosts = append(s.hosts, host)
	if err := d.persistLiveSSHHosts(); err != nil {
		s.hosts = s.hosts[:len(s.hosts)-1]
		if copiedRef != "" {
			_ = d.live.creds.Delete(copiedRef)
		}
		d.setToast("无法保存 SSH 主机副本")
		return
	}
	s.hostSel = len(s.hosts) - 1
	d.setToast("已创建 " + host.name)
	d.invalidate()
}

func (d *nativeWindow) deleteSSHHost(id string) {
	i := d.sshHostIndexByID(id)
	if i < 0 {
		return
	}
	s := &d.app.ssh
	previous := s.hosts
	host := previous[i]
	s.hosts = append(append([]sshHost(nil), previous[:i]...), previous[i+1:]...)
	if err := d.persistLiveSSHHosts(); err != nil {
		s.hosts = previous
		d.setToast("无法删除 SSH 主机")
		return
	}
	if s.hostSel >= i {
		if s.hostSel == i {
			s.hostSel = -1
		} else {
			s.hostSel--
		}
	}
	if s.prompt.open && s.prompt.hostID == id {
		d.rejectHostKey()
	}
	for j := len(s.sessions) - 1; j >= 0; j-- {
		if s.sessions[j].hostID == id {
			d.closeSSHSession(j)
		}
	}
	message := "已删除 " + host.name
	if d.live != nil && d.live.creds != nil && d.sshHostOwnsCredential(host) {
		if err := d.live.creds.Delete(core.CredentialRef(host.credRef)); err != nil && !core.IsKind(err, core.ErrNotFound) {
			message += "，凭据清理失败"
		}
	}
	d.setToast(message)
	d.invalidate()
}

func (d *nativeWindow) sshHostOwnsCredential(host sshHost) bool {
	// Only credentials created for an SSH host can be released here.
	if !strings.HasPrefix(host.credRef, "cred://ssh/") {
		return false
	}
	for _, h := range d.app.ssh.hosts {
		if h.id != host.id && h.credRef == host.credRef {
			return false
		}
	}
	if d.live != nil && d.live.assets != nil {
		for _, asset := range d.live.assets.List() {
			if string(asset.CredentialRef) == host.credRef {
				return false
			}
		}
	}
	api := &d.app.api
	if api.credRef == host.credRef || api.authDraftRef == host.credRef {
		return false
	}
	for _, collection := range api.collections {
		for _, req := range collection.reqs {
			if req.credRef == host.credRef {
				return false
			}
		}
	}
	for _, env := range api.environments {
		for _, v := range env.vars {
			if v.credRef == host.credRef {
				return false
			}
		}
	}
	return true
}

func (d *nativeWindow) availableSSHCredentialRef(name string) string {
	used := make(map[string]bool)
	if d.live != nil && d.live.creds != nil {
		for _, entry := range d.live.creds.List() {
			used[string(entry.Ref)] = true
		}
	}
	for _, host := range d.app.ssh.hosts {
		used[host.credRef] = true
	}
	base := sshCredRefForHost(name)
	ref := base
	for n := 2; used[ref]; n++ {
		ref = base + "-" + itoa(n)
	}
	return ref
}

func (d *nativeWindow) showSSHDeleteConfirm(title, message, label string, onOK func()) {
	d.showConfirm(confirmDefaultCancel, title, message, label, 0)
	d.confirm.onOK = onOK
}

func (d *nativeWindow) sshMenuFromAnchor(a action) {
	for _, hit := range d.hits.regions {
		if hit.action == a {
			d.openSSHSidebarMenu(a, hit.rect.Left, hit.rect.Bottom)
			return
		}
	}
}
