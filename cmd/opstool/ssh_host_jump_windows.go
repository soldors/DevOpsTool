package main

// ssh_host_jump_windows.go · 主机表单的跳板机下拉（复用统一自绘右键菜单）。

import (
	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
)

func windowRectToScreen(hwnd uintptr, r wapi.RECT) wapi.RECT {
	if hwnd == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return r
	}
	var origin wapi.POINT
	if !wapi.ClientToScreen(hwnd, &origin) {
		return r
	}
	return box(r.Left+origin.X, r.Top+origin.Y, r.Right-r.Left, r.Bottom-r.Top)
}

// modalRectToScreen 把当前模态窗客户区坐标矩形换算为屏幕坐标矩形。
func (d *nativeWindow) modalRectToScreen(r wapi.RECT) wapi.RECT {
	if d == nil {
		return r
	}
	return windowRectToScreen(d.modal.hwnd, r)
}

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

func (d *nativeWindow) openSSHJumpMenu(anchor *wapi.RECT) {
	f := &d.app.ssh.hostForm
	items := []explorerMenuEntry{{label: "直连（无跳板机）", kind: "jump:"}}
	for _, h := range d.app.ssh.hosts {
		if h.id == f.editingHostID {
			continue
		}
		items = append(items, explorerMenuEntry{label: h.name + "（" + h.host + "）", kind: "jump:" + h.id})
	}
	a := wapi.RECT{}
	if anchor != nil {
		a = *anchor
	}
	if a.Right <= a.Left || a.Bottom <= a.Top {
		// P30：SSH 主机弹窗已迁 WinUI 视图，调用方必须传入有效屏幕锚点。
		return
	}
	dialog := d.modal.sshHostUI
	d.openTitledContextMenuAt("", items, a.Left, a.Bottom, func(kind string) {
		if d.modal.sshHostUI != dialog {
			return
		}
		if len(kind) < 5 || kind[:5] != "jump:" {
			return
		}
		id := kind[5:]
		if id != "" && (id == f.editingHostID || d.sshHostByID(id) == nil) {
			return
		}
		if dialog != nil {
			dialog.stopTest()
		}
		f.tested = ""
		f.jumpHostID = id
		d.invalidateSSHHostModal()
	}, &a)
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
		id = h.JumpHostID
	}
	return nil
}

func (d *nativeWindow) chooseSSHRoute(anchor *wapi.RECT, set func(string)) {
	items := []explorerMenuEntry{{label: "直连", kind: "route:"}}
	for _, h := range d.app.ssh.hosts {
		items = append(items, explorerMenuEntry{label: h.name + " · " + h.host, kind: "route:" + h.id})
	}
	a := wapi.RECT{}
	if anchor != nil {
		a = *anchor
	}
	if a.Right <= a.Left || a.Bottom <= a.Top {
		if rects := d.modal.connSegRects["sshRoute"]; len(rects) > 0 {
			a = d.modalRectToScreen(rects[0])
		}
	}
	if a.Right <= a.Left || a.Bottom <= a.Top {
		for _, hit := range d.hits.regions {
			if hit.action.kind == "api-ssh-route" {
				a = windowRectToScreen(d.hwnd, hit.rect)
				break
			}
		}
	}
	if a.Right <= a.Left || a.Bottom <= a.Top {
		return
	}
	d.openTitledContextMenuAt("", items, a.Left, a.Bottom, func(k string) {
		if len(k) >= 6 && k[:6] == "route:" {
			set(k[6:])
		}
	}, &a)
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
