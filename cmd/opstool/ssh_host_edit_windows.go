package main

// ssh_host_edit_windows.go · 编辑已有 SSH 主机（私钥认证回显 + 原地更新）。
//
// 入口：主机列表行右键「编辑主机…」。打开表单时按 host.authKind 自动切到对应
// 分段，并把私钥路径回填（口令不落主机配置，需用户重新输入或已存于凭据中）。

import (
	"strconv"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

// openSSHHostEditForm 打开「编辑主机」弹窗（预填现有配置）。
func (d *nativeWindow) openSSHHostEditForm(hostID string) bool {
	h := d.sshHostByID(hostID)
	if h == nil {
		d.setToast("主机不存在")
		return false
	}
	authMode := h.authKind
	if authMode != sshAuthKey {
		authMode = sshAuthPassword
	}
	port := strings.TrimSpace(h.port)
	if port == "" {
		port = "22"
	}
	d.app.ssh.hostForm = sshHostForm{
		open:          true,
		authMode:      authMode,
		name:          h.name,
		host:          h.host,
		port:          port,
		user:          h.user,
		keyPath:       h.keyPath,
		credRef:       h.credRef,
		envProd:       h.env == envProd,
		editingHostID: h.id,
		origAuthMode:  authMode,
		origKeyPath:   h.keyPath,
	}
	// 旧档只有 cred:// 引用时，把它回显到私钥路径，保持可编辑。
	if authMode == sshAuthKey && strings.TrimSpace(d.app.ssh.hostForm.keyPath) == "" &&
		strings.HasPrefix(h.credRef, "cred://") {
		d.app.ssh.hostForm.keyPath = h.credRef
	}
	d.openSSHHostModal()
	d.invalidate()
	return true
}

// sshHostUpdateExisting 校验并原地更新主机，随后落盘。成功返回 true。
func (d *nativeWindow) sshHostUpdateExisting() bool {
	f := &d.app.ssh.hostForm
	id := f.editingHostID
	h := d.sshHostByID(id)
	if h == nil {
		f.err = "主机不存在"
		return false
	}
	if strings.TrimSpace(f.name) == "" || strings.TrimSpace(f.host) == "" {
		f.err = "名称和主机不能为空"
		return false
	}
	if p, err := strconv.Atoi(strings.TrimSpace(f.port)); err != nil || p < 1 || p > 65535 {
		f.err = "端口必须是 1-65535 的整数"
		return false
	}
	if strings.TrimSpace(f.user) == "" {
		f.err = "用户名不能为空"
		return false
	}
	// 改名为其它已存在主机时拒绝。
	if name := strings.TrimSpace(f.name); name != h.name {
		for i := range d.app.ssh.hosts {
			if d.app.ssh.hosts[i].id != id && d.app.ssh.hosts[i].name == name {
				f.err = "主机名称已存在"
				return false
			}
		}
	}
	prev := *h
	h.name = strings.TrimSpace(f.name)
	h.host = strings.TrimSpace(f.host)
	h.port = strings.TrimSpace(f.port)
	h.user = strings.TrimSpace(f.user)
	h.credRef = f.credRef
	h.env = sshFormEnv(f)
	h.authKind = f.authMode
	if f.authMode == sshAuthKey {
		if kp := strings.TrimSpace(f.keyPath); !strings.HasPrefix(kp, "cred://") {
			h.keyPath = kp
		}
	} else {
		h.keyPath = ""
	}
	if h.live {
		if err := d.persistLiveSSHHosts(); err != nil {
			*h = prev
			f.err = "无法保存 SSH 主机，原有配置已保留"
			return false
		}
	}
	d.setToast("已更新主机：" + h.name)
	d.invalidate()
	return true
}

var _ = wapi.RECT{}

// openSSHHostContextMenu 在主机行上右键时打开菜单（编辑主机 / 测试连接）。
func (d *nativeWindow) openSSHHostContextMenu(x, y int32) bool {
	if d.app.module != moduleSSH || d.app.ssh.hostForm.open {
		return false
	}
	hit, ok := d.hits.at(x, y)
	if !ok || hit.action.kind != "ssh-host" {
		return false
	}
	d.sshCtxHostID = hit.action.a
	d.openToolPopup("ssh-host-context", box(x-1, y-1, 2, 2))
	return true
}

// sshHostContextItems 返回主机右键菜单项。
func (d *nativeWindow) sshHostContextItems() []toolPopupItem {
	h := d.sshHostByID(d.sshCtxHostID)
	if h == nil {
		return []toolPopupItem{{title: "主机已不存在", disabled: true}}
	}
	return []toolPopupItem{
		{title: "编辑主机…", sub: h.name, value: "edit"},
		{title: "测试连接", value: "probe"},
	}
}
