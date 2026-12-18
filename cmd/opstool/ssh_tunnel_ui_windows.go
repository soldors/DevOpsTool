package main

// ssh_tunnel_ui_windows.go · SSH 工具栏「隧道」入口与列表/启停/复制/新建/删除。
//
// 复用统一自绘右键菜单与模态输入；不引入新的窗口类或颜色常量。
// 真正的转发由 ssh.TunnelManager 完成，此处只做状态投影与命令分发。

import (
	"strconv"
	"strings"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/adapters/ssh"
	"opstool/internal/core"
)

func (d *nativeWindow) sshTunnelRunningCount() int {
	if d.sshLive == nil || d.sshLive.tunnels == nil {
		return 0
	}
	n := 0
	for _, st := range d.sshLive.tunnels.Status() {
		if st.Status == ssh.TunnelRunning || st.Status == ssh.TunnelStarting {
			n++
		}
	}
	return n
}

func tunnelModeLabel(m ssh.TunnelMode) string {
	switch m {
	case ssh.TunnelLocal:
		return "-L"
	case ssh.TunnelRemote:
		return "-R"
	case ssh.TunnelDynamic:
		return "-D"
	}
	return string(m)
}

func tunnelListenLabel(st ssh.TunnelState) string {
	if st.ListenAddr != "" {
		return st.ListenAddr
	}
	if st.Spec.Mode == ssh.TunnelRemote {
		return st.Spec.RemoteHost + ":" + strconv.Itoa(st.Spec.RemotePort)
	}
	bind := strings.TrimSpace(st.Spec.BindAddr)
	if bind == "" {
		bind = "127.0.0.1"
	}
	if st.Spec.Mode == ssh.TunnelDynamic {
		return "socks5://" + bind + ":" + strconv.Itoa(st.Spec.LocalPort)
	}
	return bind + ":" + strconv.Itoa(st.Spec.LocalPort)
}

func tunnelMappingLabel(spec ssh.TunnelSpec) string {
	switch spec.Mode {
	case ssh.TunnelLocal:
		return spec.RemoteHost + ":" + strconv.Itoa(spec.RemotePort)
	case ssh.TunnelRemote:
		return "本地 " + firstNonEmptyString(spec.LocalHost, "127.0.0.1") + ":" + strconv.Itoa(spec.LocalPort)
	case ssh.TunnelDynamic:
		return "SOCKS5"
	}
	return ""
}

func firstNonEmptyString(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func (d *nativeWindow) openSSHTunnelMenu() {
	if d.sshLive == nil || d.sshLive.tunnels == nil {
		d.setToast("隧道管理器不可用（演示模式或未初始化）")
		return
	}
	var items []explorerMenuEntry
	states := d.sshLive.tunnels.Status()
	if len(states) == 0 {
		items = append(items, explorerMenuEntry{section: true, label: "隧道"})
		items = append(items, explorerMenuEntry{label: "暂无隧道", disabled: true})
	} else {
		items = append(items, explorerMenuEntry{section: true, label: "隧道列表"})
		for _, st := range states {
			mark := "■"
			if st.Status == ssh.TunnelRunning || st.Status == ssh.TunnelStarting {
				mark = "▶"
			}
			label := mark + " " + st.Spec.Name + "  " + tunnelModeLabel(st.Spec.Mode) + " " + tunnelListenLabel(st) + " → " + tunnelMappingLabel(st.Spec)
			if st.Status == ssh.TunnelError && st.LastError != "" {
				label += "  [" + st.LastError + "]"
			}
			items = append(items, explorerMenuEntry{label: label, kind: "tunnel-toggle:" + st.Spec.ID})
			if st.Status == ssh.TunnelRunning {
				items = append(items, explorerMenuEntry{label: "  复制监听地址", kind: "tunnel-copy:" + st.Spec.ID})
			}
		}
	}
	items = append(items, explorerMenuEntry{sep: true})
	items = append(items, explorerMenuEntry{label: "新建隧道…", kind: "tunnel-new"})
	if len(states) > 0 {
		items = append(items, explorerMenuEntry{label: "编辑隧道…", kind: "tunnel-edit-pick"})
		items = append(items, explorerMenuEntry{label: "删除隧道…", kind: "tunnel-delete-pick"})
	}
	items = append(items, explorerMenuEntry{label: "刷新", kind: "tunnel-refresh"})
	d.openContextMenu(items, d.contextMenuAnchorX(), d.contextMenuAnchorY(), d.handleSSHTunnelMenuChoice)
}

// contextMenuAnchorX/Y 返回当前鼠标位置（菜单弹出点）。
func (d *nativeWindow) contextMenuAnchorX() int32 {
	var pt wapi.POINT
	if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok != 0 {
		return pt.X
	}
	return 0
}

func (d *nativeWindow) contextMenuAnchorY() int32 {
	var pt wapi.POINT
	if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok != 0 {
		return pt.Y
	}
	return 0
}

func (d *nativeWindow) handleSSHTunnelMenuChoice(kind string) {
	switch {
	case kind == "tunnel-refresh":
		d.invalidate()
	case kind == "tunnel-new":
		d.promptSSHTunnel("", nil)
	case kind == "tunnel-edit-pick":
		d.pickSSHTunnel("编辑隧道", func(id string) { d.promptSSHTunnel(id, nil) })
	case kind == "tunnel-delete-pick":
		d.pickSSHTunnel("删除隧道", func(id string) {
			var name string
			for _, st := range d.sshLive.tunnels.Status() {
				if st.Spec.ID == id {
					name = st.Spec.Name
				}
			}
			d.showConfirmWith("删除隧道", "确认删除隧道「"+name+"」？运行中的隧道会先停止。", "删除", func() {
				if err := d.sshLive.tunnels.Remove(id); err != nil {
					d.setToast("删除隧道失败：" + sshErrText(err))
					return
				}
				d.setToast("已删除隧道：" + name)
				d.invalidate()
			})
		})
	case strings.HasPrefix(kind, "tunnel-toggle:"):
		id := strings.TrimPrefix(kind, "tunnel-toggle:")
		for _, st := range d.sshLive.tunnels.Status() {
			if st.Spec.ID != id {
				continue
			}
			stop := st.Status == ssh.TunnelRunning || st.Status == ssh.TunnelStarting
			b := d.sshLive
			b.wg.Add(1)
			go func() {
				defer b.wg.Done()
				var err error
				if stop {
					err = b.tunnels.Stop(id)
				} else {
					err = b.tunnels.Start(b.ctx, id)
				}
				d.postToUI(func() {
					if err != nil {
						d.setToast("隧道操作失败：" + sshErrText(err))
					} else if stop {
						d.setToast("已停止隧道：" + st.Spec.Name)
					} else {
						d.setToast("已启动隧道：" + st.Spec.Name)
					}
					d.invalidate()
				})
			}()
			d.invalidate()
			return
		}
	case strings.HasPrefix(kind, "tunnel-copy:"):
		id := strings.TrimPrefix(kind, "tunnel-copy:")
		for _, st := range d.sshLive.tunnels.Status() {
			if st.Spec.ID == id {
				if clipboardWriter(d.hwnd, tunnelListenLabel(st)) {
					d.setToast("已复制监听地址")
				}
				return
			}
		}
	}
}

func (d *nativeWindow) pickSSHTunnel(title string, onPick func(id string)) {
	var items []explorerMenuEntry
	for _, st := range d.sshLive.tunnels.Status() {
		items = append(items, explorerMenuEntry{label: st.Spec.Name, kind: "pick:" + st.Spec.ID})
	}
	if len(items) == 0 {
		d.setToast("暂无隧道")
		return
	}
	items = append(items, explorerMenuEntry{sep: true}, explorerMenuEntry{label: "取消", kind: "pick:"})
	x, y := d.contextMenuAnchorX(), d.contextMenuAnchorY()
	d.openContextMenu(items, x, y, func(kind string) {
		if strings.HasPrefix(kind, "pick:") && len(kind) > 5 {
			onPick(kind[5:])
		}
	})
}

func (d *nativeWindow) promptSSHTunnel(editID string, _ *ssh.TunnelSpec) {
	var current ssh.TunnelSpec
	if editID != "" {
		for _, st := range d.sshLive.tunnels.Status() {
			if st.Spec.ID == editID {
				current = st.Spec
			}
		}
	}
	d.editTunnelForm(current, func(spec ssh.TunnelSpec) error {
		if d.sshHostByID(spec.HostID) == nil {
			return coreInvalidJump("请选择有效的 SSH 主机")
		}
		var err error
		if editID == "" {
			spec.ID = core.NewID("tunnel")
			err = d.sshLive.tunnels.Add(spec)
		} else {
			spec.ID = editID
			err = d.sshLive.tunnels.Update(spec)
		}
		if err == nil {
			d.invalidate()
		}
		return err
	})
}
