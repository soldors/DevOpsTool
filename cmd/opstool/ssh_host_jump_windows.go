package main

// ssh_host_jump_windows.go · 主机表单的跳板机下拉（复用统一自绘右键菜单）。

import (
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
)

func coreInvalidJump(msg string) error {
	return core.NewError(core.ErrInvalid, "ssh.jump", msg, nil)
}

func (d *nativeWindow) sshJumpLabel() string {
	f := &d.app.ssh.hostForm
	id := f.jumpHostID
	if id == "" {
		return "直连（无跳板机）"
	}
	for _, h := range d.app.ssh.hosts {
		if h.id == id {
			return h.name + "（" + h.host + "）"
		}
	}
	return "直连（无跳板机）"
}

func (d *nativeWindow) openSSHJumpMenu() {
	f := &d.app.ssh.hostForm
	items := []explorerMenuEntry{{label: "直连（无跳板机）", kind: "jump:"}}
	for _, h := range d.app.ssh.hosts {
		if h.id == f.editingHostID {
			continue
		}
		items = append(items, explorerMenuEntry{label: h.name + "（" + h.host + "）", kind: "jump:" + h.id})
	}
	var pt wapi.POINT
	if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return
	}
	d.openContextMenu(items, pt.X, pt.Y, func(kind string) {
		if len(kind) < 5 || kind[:5] != "jump:" {
			return
		}
		id := kind[5:]
		if id != "" {
			for _, h := range d.app.ssh.hosts {
				if h.id == id && h.id == f.editingHostID {
					return
				}
			}
		}
		f.jumpHostID = id
		d.invalidateSSHHostModal()
	})
}

// sshJumpChainValid 供测试与保存前校验（环路/最大跳数由 adapter 再校验一次）。
func sshJumpChainValid(hosts []sshHost, targetID, jumpID string) error {
	if jumpID == "" {
		return nil
	}
	lookup := map[string]sshHost{}
	for _, h := range hosts {
		lookup[h.id] = h
	}
	if _, ok := lookup[jumpID]; !ok {
		return coreInvalidJump("跳板机不存在或已删除：" + jumpID)
	}
	seen := map[string]bool{targetID: true}
	for depth, id := 0, jumpID; id != ""; depth++ {
		if depth >= ssh.MaxJumpHops {
			return coreInvalidJump("跳板机链超过最大 5 跳限制")
		}
		if seen[id] {
			return coreInvalidJump("跳板机链存在环路：" + id)
		}
		seen[id] = true
		h, ok := lookup[id]
		if !ok {
			return coreInvalidJump("跳板机不存在或已删除：" + id)
		}
		id = h.jumpHostID
	}
	return nil
}

func (d *nativeWindow) chooseSSHRoute(set func(string)) {
	items := []explorerMenuEntry{{label: "直连", kind: "route:"}}
	for _, h := range d.app.ssh.hosts {
		items = append(items, explorerMenuEntry{label: h.name + " · " + h.host, kind: "route:" + h.id})
	}
	var pt wapi.POINT
	if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return
	}
	d.openContextMenu(items, pt.X, pt.Y, func(k string) {
		if len(k) >= 6 && k[:6] == "route:" {
			set(k[6:])
		}
	})
}
func (d *nativeWindow) routeLabel(id string) string {
	if id == "" {
		return "直连"
	}
	if h := d.sshHostByID(id); h != nil {
		return "SSH · " + h.name
	}
	return "SSH 主机失效"
}
